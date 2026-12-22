package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Job is one download run: everything it needs, by value, so the loop never
// reads a field the UI thread may be changing underneath it.
type Job struct {
	Source   Source
	Catalog  BookCatalog
	Start    int
	Done     []Chapter
	RecordID string
}

// Total is how many chapters the book has.
func (j Job) Total() int { return len(j.Catalog.Chapters) }

// checkpointEvery is how often a run writes its progress to the history: every
// this many chapters, or every checkpointInterval, whichever comes first. A
// long book therefore never rewrites the whole record on every chapter, and a
// short one still saves promptly.
const (
	checkpointEvery    = 50
	checkpointInterval = 2 * time.Minute
)

// runDownload is the download loop. It owns no UI state: it reports through
// update, and every decision it makes is about the job it was handed.
func (s *Session) runDownload(ctx context.Context, job Job, _ *Crawler) {
	total := job.Total()
	done := slices.Clone(job.Done)
	recordID := job.RecordID
	transport := TransportSession
	lastCheckpoint := time.Now()
	sinceCheckpoint := 0

	// read is how far into the catalog the run has got: the chapters it kept
	// belong to everything before it, and a chapter the site answered with
	// nothing is still behind it.
	read := job.Start
	checkpoint := func() {
		s.mu.Lock()
		// A run stopped on purpose has already had its record written from the
		// UI thread. A checkpoint that gets the lock after that would put this
		// goroutine's own, older count back over it, and it would write after
		// the stop returned, with the record already handed to the window.
		if s.stopping.Load() {
			s.mu.Unlock()
			return
		}
		recordID = s.saveHistoryLocked(job.Catalog, done, read, recordID)
		s.mu.Unlock()
		lastCheckpoint = time.Now()
		sinceCheckpoint = 0
	}

	pacer := NewPacer(job.Source.ChapterDelayMin, job.Source.ChapterDelayMax)
	// One web view serves every fallback, so the workers take turns there.
	var gate sync.Mutex
	loader := func(ctx context.Context, page string) (string, error) {
		gate.Lock()
		defer gate.Unlock()
		return s.panel.LoadHTML(ctx, page)
	}

	workers := downloadWorkers
	if job.Source.DownloadWorkers > 0 {
		workers = job.Source.DownloadWorkers
	}
	if total-job.Start < workers*2 {
		workers = 1
	}
	var completed atomic.Int64
	completed.Store(int64(len(done)))
	var halt atomic.Bool

	work := make(chan int)
	results := make(chan chapterResult, workers)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// One crawler per worker: it remembers a run of browser fallbacks.
			crawler := NewCrawler(job.Source, s.panel.Agent(), job.Catalog.SourceURL, s.panel.Cookies(), loader)
			crawler.SetByteLoader(s.panel.FetchBytes)
			for index := range work {
				if ctx.Err() != nil || halt.Load() {
					return
				}
				if err := pacer.Wait(ctx); err != nil {
					return
				}
				chapter := job.Catalog.Chapters[index]
				started := time.Now()
				s.reportCurrent(int(completed.Load()), total, chapter, TransportSession)

				used := TransportSession
				content, used, err := crawler.FetchChapter(ctx, chapter, func(t Transport) {
					used = t
					if t == TransportBrowser {
						s.update(func() {
							if s.stopping.Load() {
								return
							}
							s.logfLocked(LogFallback, "切换到浏览器抓取", fmt.Sprintf("%03d  %s", chapter.Order, chapter.Title))
						})
					}
					s.reportCurrent(int(completed.Load()), total, chapter, t)
				})
				took := time.Since(started)
				if err != nil {
					pacer.Throttled()
				} else {
					pacer.Settled()
				}
				select {
				case results <- chapterResult{index: index, chapter: chapter, content: content, transport: used, took: took, err: err}:
				case <-ctx.Done():
					return
				}
				if err != nil {
					return
				}
			}
		}()
	}

	go func() {
		defer close(work)
		for i := job.Start; i < total; i++ {
			select {
			case work <- i:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() {
		wg.Wait()
		close(results)
	}()

	// The results come back in whatever order the workers finish; the book is
	// written in the catalog's order, so chapters are appended only when
	// everything before them is in hand.
	pending := make(map[int]chapterResult, workers)
	next := job.Start
	var failure error
	for result := range results {
		if result.err != nil && failure == nil {
			failure = result.err
			halt.Store(true)
		}
		pending[result.index] = result
		for {
			ready, ok := pending[next]
			if !ok {
				break
			}
			delete(pending, next)
			if ready.err != nil {
				break
			}
			next++
			read = next
			ms := ready.took.Milliseconds()
			if ms == 0 && ready.took > 0 {
				ms = 1 // a sub-millisecond local answer still shows a time
			}
			ready.content.TookMs = ms
			done = append(done, ready.content)
			transport = ready.transport
			sinceCheckpoint++
			completed.Store(int64(len(done)))

			if sinceCheckpoint >= checkpointEvery || time.Since(lastCheckpoint) >= checkpointInterval || len(done) == total {
				checkpoint()
			}

			chapter := ready.chapter
			took := ready.took
			used := ready.transport
			completedNow := len(done)
			s.update(func() {
				if s.stopping.Load() || s.phase != PhaseDownloading {
					return
				}
				s.chapters = slices.Clone(done)
				s.next = next
				s.recordID = recordID
				s.logChapterLocked(chapter.Order, chapter.Title, used, took)
				s.progress = &Progress{
					Completed: completedNow, Total: total,
					CurrentTitle: chapter.Title, CurrentIndex: chapter.Order,
					Transport: used,
					LastTitle: chapter.Title, LastIndex: chapter.Order, HasLast: true,
				}
			})
		}
		if failure != nil {
			break
		}
	}

	// A run stopped on purpose writes no checkpoint: the stop already saved
	// what it kept, and a checkpoint here would overwrite the record the quit
	// wrote with the goroutine's own, later count.
	if !s.stopped() {
		checkpoint()
	}
	if s.stopped() {
		return
	}
	if failure != nil {
		s.failDownload(failure, done, next, transport, job.Catalog, recordID)
		return
	}
	if ctx.Err() != nil {
		s.pause(done, next, transport, job.Catalog, recordID)
		return
	}

	// The run reads every catalog entry, but a chapter that was skipped, or
	// that the site answered with no body, is not in done. Reporting the end
	// of the catalog as a finished book left the count at 99.97% and an
	// export named "partial" with no account of what was missing, so a book
	// with holes ends as a failure that names them: the gap is the thing a
	// person has to act on, not a percentage to puzzle over.
	missing := missingOrders(job.Start, total, done)
	message := fmt.Sprintf("已下载全部 %d 章，正在生成 EPUB。", total)
	if len(missing) > 0 {
		message = fmt.Sprintf("已下载 %d / %d 章，缺 %d 章，正在生成 EPUB。", len(done), total, len(missing))
	}

	s.update(func() {
		if s.stopping.Load() {
			return
		}
		s.chapters = slices.Clone(done)
		s.next = total
		s.recordID = recordID
		s.progress = &Progress{
			Completed: len(done), Total: total,
			Transport: transport,
			LastTitle: lastTitle(done), LastIndex: lastOrder(done), HasLast: len(done) > 0,
		}
		if len(missing) > 0 {
			// A gap is left exactly where a run can act on it: back at the
			// failed chapter, with the way to retry or skip it in the footer.
			s.setPhaseLocked(PhaseFailed,
				fmt.Sprintf("有 %d 章没有下载下来。", len(missing)),
				formatMissing(missing, job.Catalog))
			s.next = missing[0] - 1
			s.logfLocked(LogError, "缺少章节", formatMissing(missing, job.Catalog))
			s.invalidate()
			return
		}
		s.setPhaseLocked(PhaseBuilding, message, "")
	})

	if len(done) == 0 {
		s.update(func() {
			if s.stopping.Load() {
				return
			}
			s.setPhaseLocked(PhaseFinished, "没有成功下载的章节，未生成 EPUB。", "")
		})
		return
	}
	s.beginExport(job.Catalog.Settings(), slices.Clone(done), recordID, false)
}

// missingOrders returns the catalog orders from start to total that done does
// not hold, in order. A run that skipped a chapter, or got an empty body, has
// a hole at that order even though everything after it arrived.
func missingOrders(start, total int, done []Chapter) []int {
	have := make(map[int]bool, len(done))
	for _, chapter := range done {
		have[chapter.Order] = true
	}
	var missing []int
	for order := start + 1; order <= total; order++ {
		if !have[order] {
			missing = append(missing, order)
		}
	}
	return missing
}

// formatMissing names the chapters a run could not read, as a sentence.
func formatMissing(orders []int, catalog BookCatalog) string {
	const shown = 3
	var parts []string
	for i, order := range orders {
		if i == shown {
			parts = append(parts, fmt.Sprintf("等 %d 章", len(orders)))
			break
		}
		title := ""
		if order-1 >= 0 && order-1 < len(catalog.Chapters) {
			title = catalog.Chapters[order-1].Title
		}
		if title == "" {
			parts = append(parts, fmt.Sprintf("第 %d 章", order))
			continue
		}
		parts = append(parts, title)
	}
	return strings.Join(parts, "、")
}

// downloadWorkers is how many chapters a run reads at once. The pacer still
// starts one request at a time, a gap apart, so the site sees the same rhythm
// it would from a single reader; the workers only overlap the wait with
// reading the answer.
const downloadWorkers = 2

// chapterResult is one finished fetch, as a worker hands it back.
type chapterResult struct {
	index     int
	chapter   ChapterRef
	content   Chapter
	transport Transport
	took      time.Duration
	err       error
}

// reportCurrent publishes the chapter in flight. The completed count comes
// from the collector, so a worker never reads the run's chapters itself.
func (s *Session) reportCurrent(completed int, total int, chapter ChapterRef, transport Transport) {
	s.update(func() {
		if s.stopping.Load() {
			return
		}
		s.progress = &Progress{
			Completed: completed, Total: total,
			CurrentTitle: chapter.Title, CurrentIndex: chapter.Order,
			Transport: transport,
		}
	})
}

// stopped reports whether the run was cancelled on purpose.
func (s *Session) stopped() bool {
	return s.stopping.Load()
}

// pause keeps what the run downloaded and stops on the next chapter.
//
// It only reports when the session is still downloading: a pause the user
// pressed has already set the phase and saved the record on the UI thread, and
// this must not overwrite the newer count with the goroutine's older one.
func (s *Session) pause(done []Chapter, next int, transport Transport, catalog BookCatalog, recordID string) {
	s.update(func() {
		if s.phase != PhaseDownloading {
			return
		}
		recordID = s.saveHistoryLocked(catalog, done, next, recordID)
		s.chapters = slices.Clone(done)
		s.next = next
		s.recordID = recordID
		s.logfLocked(LogWarn, "已暂停", fmt.Sprintf("保留 %d / %d 章", len(done), len(catalog.Chapters)))
		s.progress = &Progress{
			Completed: len(done), Total: len(catalog.Chapters),
			CurrentTitle: nextTitle(catalog, next), CurrentIndex: nextOrder(catalog, next),
			Transport: transport,
			LastTitle: lastTitle(done), LastIndex: lastOrder(done), HasLast: len(done) > 0,
		}
		s.setPhaseLocked(PhasePaused, fmt.Sprintf("已暂停，保留 %d / %d 章。", len(done), len(catalog.Chapters)), "")
	})
}

// failDownload records why the run stopped and what can be done about it.
//
// It only reports while the window still shows the book it read: a person who
// went back to the shelf has already paused and cleared the session, and an
// answer still in flight when they did would otherwise land on the empty
// library as the failure of a run it no longer shows.
func (s *Session) failDownload(err error, done []Chapter, next int, transport Transport, catalog BookCatalog, recordID string) {
	s.update(func() {
		if s.catalog == nil || s.catalog.SourceURL != catalog.SourceURL {
			return
		}
		recordID = s.saveHistoryLocked(catalog, done, next, recordID)
		s.chapters = slices.Clone(done)
		s.next = next
		s.recordID = recordID
		s.lastErr = err
		s.logfLocked(LogError, "下载中断", err.Error())
		s.progress = &Progress{
			Completed: len(done), Total: len(catalog.Chapters),
			CurrentTitle: nextTitle(catalog, next), CurrentIndex: nextOrder(catalog, next),
			Transport: transport,
			LastTitle: lastTitle(done), LastIndex: lastOrder(done), HasLast: len(done) > 0,
		}
		s.setPhaseLocked(PhaseFailed, "下载中断。", err.Error())
		// The run's goroutine has ended, so its cancel is spent: leaving it
		// set made CanResume report a run still in flight, and the one action
		// that could pick the book back up was never drawn.
		s.downloadCancel = nil
		// A failure replaces any retry the previous one scheduled: only the
		// newest reason decides whether the run waits by itself.
		s.cancelAutoResumeLocked()
		if s.scheduleAutoResumeLocked(err) {
			s.message = "站点限流，稍后自动继续。"
		}
	})
}
