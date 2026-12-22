package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

// update runs fn on the UI thread with the session locked, then redraws.
//
// It is the one funnel for changing state from a goroutine: the lock keeps a
// test's polling (or a second goroutine) from reading a half-applied change,
// and the redraw happens after the change is complete. Without a window
// (tests) it runs inline.
func (s *Session) update(fn func()) {
	run := func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		fn()
	}
	if s.win != nil {
		s.win.Update(run)
		return
	}
	run()
}

// invalidate asks for a frame without changing state.
func (s *Session) invalidate() {
	if s.win != nil {
		s.win.Invalidate()
	}
}

// logfLocked appends a line to the run's log. The caller holds the lock.
func (s *Session) logfLocked(kind LogKind, text, detail string) {
	s.logSeq++
	s.log = append(s.log, LogLine{Seq: s.logSeq, At: time.Now(), Kind: kind, Text: text, Detail: detail})
	if len(s.log) > maxLogLines {
		s.log = s.log[len(s.log)-maxLogLines:]
	}
}

// logChapterLocked records a chapter the crawler took, with how long it took
// and how it was fetched. The caller holds the lock.
func (s *Session) logChapterLocked(order int, title string, transport Transport, took time.Duration) {
	detail := ""
	if transport == TransportBrowser {
		detail = "浏览器回退"
	}
	s.logSeq++
	s.log = append(s.log, LogLine{
		Seq: s.logSeq, At: time.Now(), Kind: LogChapter,
		Text: fmt.Sprintf("%03d  %s", order, title), Detail: detail, Took: took,
	})
	if len(s.log) > maxLogLines {
		s.log = s.log[len(s.log)-maxLogLines:]
	}
}

// logResetLocked clears the log for a new run. The caller holds the lock.
func (s *Session) logResetLocked() {
	s.log = nil
	s.logSeq = 0
}

// Submit is what the one input field does on Enter: a title searches, an
// address opens. It is the only entry point, so the flow the README promises
// is the flow the window offers.
func (s *Session) Submit() {
	s.mu.Lock()
	busy := s.phase.Busy()
	text := trimParagraph(s.input)
	s.mu.Unlock()
	if busy || text == "" {
		return
	}
	if s.looksLikeAddress(text) {
		s.openSource()
		return
	}
	s.search()
}

// looksLikeAddress reports whether the typed text names a page rather than a
// title. An address is anything with a scheme, or that belongs to one of the
// sites.
func (s *Session) looksLikeAddress(text string) bool {
	if strings.Contains(text, "://") {
		return true
	}
	for _, source := range Sources {
		if source.CatalogURL(text) != nil {
			return true
		}
	}
	return false
}

// openSource opens the address in the input and reads its catalog in one
// step. The browser only comes forward if the site demands a human.
func (s *Session) openSource() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.openSourceLocked()
}

func (s *Session) openSourceLocked() {
	page := s.source.CatalogURL(s.input)
	if page == nil {
		// The address may belong to another site: switch to it and try again,
		// so a pasted link never answers "请输入 69 书吧的…".
		if adopted, ok := s.adoptForAddressLocked(s.input); ok {
			s.adoptLocked(adopted)
			page = s.source.CatalogURL(s.input)
		}
	}
	if page == nil {
		s.failLocked(errors.New(s.source.InvalidText))
		return
	}
	if s.phase.Busy() {
		return
	}

	s.input = page.String()

	// Reopening the same catalog to finish a verification must not throw away
	// the chapters already downloaded.
	if s.catalog != nil && s.catalog.SourceURL == page.String() {
		s.navSeq++
		s.panel.OnLoaded(nil)
		s.panel.Open(page.String())
		s.setPhaseLocked(PhaseCatalogReady,
			fmt.Sprintf("目录已保留，共 %d 章，已下载 %d 章。", len(s.catalog.Chapters), len(s.chapters)), "")
		return
	}

	s.resetLocked()
	s.logResetLocked()
	s.logfLocked(LogInfo, "打开目录页", page.String())
	log.Printf("[session] opening catalog %s", page.String())

	// Read the catalog automatically once the page settles. The browser stays
	// out of the way unless the site asks for a human.
	s.navSeq++
	seq := s.navSeq
	op := s.opSeq
	s.setPhaseLocked(PhaseParsing, "正在读取目录…", "")
	s.panel.OnLoaded(func() { s.catalogPageLoaded(seq, op) })
	s.panel.Open(page.String())
}

// cancelAutoResumeLocked drops a scheduled retry: the run it belonged to is
// over, or the user took over. The caller holds the lock.
func (s *Session) cancelAutoResumeLocked() {
	if s.autoResumeAt.IsZero() {
		return
	}
	s.autoResumeAt = time.Time{}
	s.autoResumeGen++
}

// scheduleAutoResumeLocked arranges the next try after a rate limit, and
// reports whether it did. The caller holds the lock.
func (s *Session) scheduleAutoResumeLocked(err error) bool {
	if !isRateLimitError(err) || !s.canResumeLocked() {
		return false
	}
	s.autoResumeAt = time.Now().Add(autoResumeWait)
	s.autoResumeGen++
	gen := s.autoResumeGen
	seconds := int(autoResumeWait.Seconds())
	s.logfLocked(LogWarn, "站点限流", fmt.Sprintf("%d 秒后自动继续；也可以手动继续", seconds))
	go s.countDownAutoResume(gen)
	return true
}

// countDownAutoResume redraws once a second while the wait runs, then resumes
// the run if the user has not moved on.
func (s *Session) countDownAutoResume(gen int) {
	for {
		time.Sleep(500 * time.Millisecond)

		s.mu.Lock()
		if gen != s.autoResumeGen || s.autoResumeAt.IsZero() || s.phase != PhaseFailed {
			s.mu.Unlock()
			return
		}
		left := time.Until(s.autoResumeAt)
		if left > 0 {
			s.mu.Unlock()
			s.invalidate()
			continue
		}
		s.autoResumeAt = time.Time{}
		s.autoResumeGen++
		s.mu.Unlock()

		s.logf(LogInfo, "自动继续", "限流等待结束")
		s.resumeDownload()
		return
	}
}

// isRateLimitError reports whether a run stopped because the site refused it
// for a while, rather than because the book or the app is wrong.
func isRateLimitError(err error) bool {
	if err == nil {
		return false
	}
	text := err.Error()
	return strings.Contains(text, "限流") || strings.Contains(text, "HTTP 429") || strings.Contains(text, "429")
}

// Back clears the window back to the shelf: the open book and a search's
// results both go, the source stays, and a run still reading goes to pause
// first.
//
// Leaving the screen of a run is also the way to put it away: the arrow is
// what a person reaches for when they want to stop watching, so it pauses
// rather than either keeping the run on a screen that is no longer there or
// throwing away what it read.
func (s *Session) Back() {
	s.mu.Lock()
	if s.phase == PhaseDownloading {
		s.mu.Unlock()
		s.pauseDownload()
		s.mu.Lock()
	}
	if s.phase.Busy() {
		// A search or an export owns the screen: the arrow is a way out of a
		// screen, not a way to lose work that is still being made.
		s.mu.Unlock()
		return
	}
	s.resetLocked()
	s.hits = nil
	s.logResetLocked()
	// The address that opened the book goes with it: the shelf's one field
	// starts empty, so typing the next title never appends to the last one.
	s.input = ""
	s.invalidate()
	s.mu.Unlock()
}

// CanReadPanelPage reports whether the page the browser shows names a book
// this app can read: offering the button on the site's home page would only
// answer with an error.
func (s *Session) CanReadPanelPage() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.panel == nil || s.phase.Busy() {
		return false
	}
	// The address the panel last reported, not the page itself: this runs
	// while the browser window draws, and asking the page would wait on the
	// main thread that is drawing it.
	page := strings.TrimSpace(s.panel.Address())
	if page == "" || page == "about:blank" {
		return false
	}
	if s.source.CatalogURL(page) != nil {
		return true
	}
	_, ok := s.adoptForAddressLocked(page)
	return ok
}

// OpenHome puts the site's own front page in the browser panel, so a person
// who would rather browse than search can go find the book by hand. The panel
// is useless until it has a page: showing an empty one is what made the empty
// screen's "打开浏览器" do nothing.
func (s *Session) OpenHome() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.panel == nil || s.phase.Busy() {
		return
	}
	if s.source.HomeURL == "" {
		return
	}
	// Reopening the front page must not drop a book that is already open:
	// the panel is a second way into the same work.
	if s.catalog != nil {
		s.panel.Open(s.source.HomeURL)
		return
	}
	s.panel.ClearLoaded()
	s.panel.Configure(s.source)
	s.panel.Open(s.source.HomeURL)
}

// ReadPanelPage reads the book whose page the browser is showing. The user
// reached it by hand — searched on the site, opened the book, opened its
// full catalog — so that page is the answer, and reading it must not depend
// on the address field still naming the book.
func (s *Session) ReadPanelPage() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.panel == nil || s.phase.Busy() {
		return
	}
	// The last address reported by a load event: asking the page itself would
	// wait on the UI thread this click is running on.
	page := strings.TrimSpace(s.panel.Address())
	if page == "" || page == "about:blank" {
		return
	}
	log.Printf("[browser] read page requested: %s", page)
	s.input = page
	s.openSourceLocked()
}

// adoptForAddressLocked finds the site an address belongs to, when it is not
// the current one. The caller holds the lock.
func (s *Session) adoptForAddressLocked(text string) (Source, bool) {
	for _, candidate := range Sources {
		if candidate.Kind == s.source.Kind {
			continue
		}
		if candidate.CatalogURL(text) != nil {
			return candidate, true
		}
	}
	return Source{}, false
}

// catalogPageLoaded reads the catalog after the page settles.
//
// This is the guard that used to deadlock the app: it checked "is the session
// busy", and the phase that waits for exactly this callback counted as busy,
// so the load could never start. It now checks the navigation it belongs to
// and the phase it expects, and nothing else.
func (s *Session) catalogPageLoaded(seq int, op uint64) {
	s.update(func() {
		if !s.operationCurrentLocked(op) || seq != s.navSeq {
			return // a page from an earlier attempt
		}
		if s.phase != PhaseParsing {
			return // the user moved on
		}
		if s.catalog != nil {
			return // already read
		}
		s.readCatalogLocked(op)
	})
}

// readCatalogLocked reads the catalog through the browser's cookies. The
// caller holds the lock.
func (s *Session) readCatalogLocked(op uint64) {
	page := s.source.CatalogURL(s.input)
	if page == nil {
		s.failLocked(errors.New(s.source.InvalidText))
		return
	}

	source, panel := s.source, s.panel
	s.setPhaseLocked(PhaseParsing, "正在读取目录…", "")
	log.Printf("[session] reading catalog %s", page.String())
	start := time.Now()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	s.catalogCancel = cancel
	go func() {
		defer cancel()

		html, cookies, agent, err := panel.Sync(ctx)
		if err != nil {
			log.Printf("[session] catalog sync failed after %s: %v", time.Since(start).Round(time.Millisecond), err)
			s.update(func() {
				if s.operationCurrentLocked(op) && s.phase == PhaseParsing {
					s.catalogCancel = nil
					s.catalogFailedLocked(err)
				}
			})
			return
		}

		crawler := NewCrawler(source, agent, page.String(), cookies, panel.LoadHTML)
		catalog, err := crawler.FetchCatalog(ctx, page.String(), html)
		if err == nil {
			// The cover is worth having but never worth failing for.
			s.fetchCover(ctx, source, panel, &catalog)
		}
		if err != nil {
			log.Printf("[session] catalog read failed after %s: %v", time.Since(start).Round(time.Millisecond), err)
			s.update(func() {
				if s.operationCurrentLocked(op) && s.phase == PhaseParsing {
					s.catalogCancel = nil
					s.catalogFailedLocked(err)
				}
			})
			return
		}
		log.Printf("[session] catalog read in %s: %d chapters", time.Since(start).Round(time.Millisecond), len(catalog.Chapters))

		s.update(func() {
			if !s.operationCurrentLocked(op) || s.phase != PhaseParsing {
				return
			}
			s.catalogCancel = nil
			s.panel.ClearLoaded()
			s.keepEditableMetadataLocked(catalog)
			s.logfLocked(LogInfo, "目录已就绪", fmt.Sprintf("共 %d 章", len(s.catalog.Chapters)))
			s.setPhaseLocked(PhaseCatalogReady,
				fmt.Sprintf("目录已就绪，共 %d 章。", len(s.catalog.Chapters)), "")
			// The catalogue is read, so the site's own window has done its
			// job: the person came there to find and open a book, and the
			// window that now has the book is this one. It stays open through
			// a verification, a failure and a retry, so the page is only ever
			// put away on the way into the work it produced.
			s.panel.HideBrowser()
			// A book asked for again is not waiting for another click: the
			// fresh catalog starts downloading as soon as it is in, so the
			// one gesture (重新下载) covers the whole rebuild.
			if s.redownloadPending {
				s.redownloadPending = false
				s.startDownloadLocked()
			}
		})
	}()
}

// fetchCover reads the book's cover through the browser's session. A cover
// the site does not serve leaves the book without one, as before.
func (s *Session) fetchCover(ctx context.Context, source Source, panel Panel, catalog *BookCatalog) {
	base, err := url.Parse(catalog.SourceURL)
	if err != nil {
		return
	}
	cover := AdapterFor(source.Kind).CoverURL(base)
	if cover == nil && catalog.CoverSource != "" {
		// A site that names the cover in the page itself: the address is
		// kept with the catalog, because the book's URL does not carry it.
		cover, _ = url.Parse(catalog.CoverSource)
	}
	if cover == nil {
		return
	}
	data, err := panel.FetchBytes(ctx, cover.String())
	if err != nil {
		return
	}
	mediaType, ext, ok := sniffCover(data)
	if !ok {
		return
	}
	catalog.CoverImage = data
	catalog.CoverType = mediaType
	catalog.CoverExt = ext
}

// catalogFailedLocked reports a catalog that could not be read. The caller
// holds the lock.
func (s *Session) catalogFailedLocked(err error) {
	s.redownloadPending = false
	if needsManualVerification(err) {
		s.logfLocked(LogWarn, "需要人工验证", err.Error())
		s.setPhaseLocked(PhaseFailed, "站点需要人工验证。", err.Error())
		return
	}
	s.logfLocked(LogError, "读取目录失败", err.Error())
	s.failLocked(err)
}

// keepEditableMetadataLocked carries the user's export settings over to a
// freshly parsed catalog. The caller holds the lock.
func (s *Session) keepEditableMetadataLocked(parsed BookCatalog) {
	if s.catalog != nil {
		if namesAuthor(s.catalog.Author) {
			parsed.Author = s.catalog.Author
		}
		parsed.BodyFont = s.catalog.BodyFont
		parsed.FrontPageText = s.catalog.FrontPageText
		parsed.ShowSource = s.catalog.ShowSource
		parsed.CoverImage = s.catalog.CoverImage
		parsed.CoverType = s.catalog.CoverType
		parsed.CoverExt = s.catalog.CoverExt
	}
	if parsed.BodyFont == "" {
		parsed.BodyFont = FontSystem
	}
	if parsed.FrontPageText == "" {
		parsed.FrontPageText = defaultFrontPageBodyText
	}
	s.catalog = &parsed
}

// search runs the input as a title on the current site. It asks the site
// directly first, because two of the three answer a plain request; only when
// that is refused does the browser panel open so a human can get through.
func (s *Session) search() {
	s.mu.Lock()
	query := trimParagraph(s.input)
	if query == "" || s.phase.Busy() {
		s.mu.Unlock()
		return
	}
	if s.source.SearchURL == nil {
		s.failLocked(errors.New("这个站点还不支持搜索，请粘贴地址。"))
		s.mu.Unlock()
		return
	}

	// A new search supersedes the previous one, including its browser timer.
	if s.searchCancel != nil {
		s.searchCancel()
		s.searchCancel = nil
	}
	if s.searchDeadline != nil {
		s.searchDeadline.Stop()
		s.searchDeadline = nil
	}
	s.opSeq++
	s.hits = nil
	s.logResetLocked()
	s.logfLocked(LogInfo, "搜索", query)

	ctx, cancel := context.WithTimeout(context.Background(), searchTimeout)
	s.searchCancel = cancel
	op := s.opSeq
	s.panelSearch = false
	s.setPhaseLocked(PhaseSearching, fmt.Sprintf("正在 %s 搜索「%s」…", s.source.Name, query), "")

	source := s.source
	panel := s.panel
	log.Printf("[session] searching %q via HTTP on %s", query, source.Name)
	s.mu.Unlock()

	go func() {
		defer cancel()
		// Search with the panel's own session: once a human has passed the
		// site's check there, its cookie is what proves it, and the search
		// stops asking for the check again. Reading the cookie store blocks,
		// so it happens here, off the UI thread, like the download's reads.
		var session *SiteSession
		if panel != nil {
			if cookies := panel.Cookies(); len(cookies) > 0 {
				session = &SiteSession{Cookies: cookies, Agent: panel.Agent()}
			}
		}
		watch := func(host string, cookies []*http.Cookie) {
			// The site set a cookie on this answer (a passed check, a
			// session): keep it with the rest of the site's cookies so the
			// next request travels with it.
			s.keepCookies(host, cookies)
		}
		hits, blocked, err := searchDirectlyWith(ctx, source, query, session, watch)
		s.update(func() {
			if !s.operationCurrentLocked(op) || s.phase != PhaseSearching {
				return // cancelled, or replaced by a newer search
			}
			s.searchCancel = nil
			switch {
			case err != nil && ctx.Err() != nil:
				s.logfLocked(LogWarn, "搜索超时", err.Error())
				s.setPhaseLocked(PhaseIdle, "搜索超时。站点可能需要验证，请在浏览器面板里完成后再搜一次。", "")
			case err != nil:
				s.logfLocked(LogError, "搜索失败", err.Error())
				s.failLocked(err)
			case blocked:
				s.searchThroughBrowserLocked(query, op)
			default:
				s.finishSearchForOperationLocked(op, hits)
			}
		})
	}()
}

// keepCookies stores the cookies a site set on a search answer, so the check
// a human passed in the panel, or a session the site renewed, travels with
// every later request instead of being asked for again.
func (s *Session) keepCookies(host string, cookies []*http.Cookie) {
	if len(cookies) == 0 {
		return
	}
	for _, c := range cookies {
		if c.Name == "" {
			continue
		}
		domain := c.Domain
		if domain == "" {
			domain = host
		}
		entry := mygo.Cookie{
			Name:     c.Name,
			Value:    c.Value,
			Domain:   domain,
			Path:     c.Path,
			Secure:   c.Secure,
			HTTPOnly: c.HttpOnly,
		}
		if !c.Expires.IsZero() {
			entry.Expires = c.Expires
		}
		// A failed write is not worth failing the search over: the next
		// search simply asks the browser again.
		_ = mygo.Cookies.Set(entry)
	}
}

// searchTimeout bounds one search, so a site that never answers cannot leave
// the window waiting. It is a context deadline, not a sleeping goroutine: a
// second search cancels the first instead of being killed by it.
const searchTimeout = 45 * time.Second

// searchThroughBrowser runs the search in the panel, for a site that will not
// answer a plain request.
func (s *Session) searchThroughBrowser(query string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.opSeq++
	s.searchThroughBrowserLocked(query, s.opSeq)
}

func (s *Session) searchThroughBrowserLocked(query string, op uint64) {
	s.panelSearch = true
	s.searchQueries = s.source.searchQueries(query)
	s.searchIndex = 0
	s.openBrowserSearchLocked(op)
}

// openBrowserSearchLocked points the panel at the keyword the browser search
// is on. The first keyword is what the person typed; later ones are shorter
// fallbacks tried only when the site answered the previous one with no books.
func (s *Session) openBrowserSearchLocked(op uint64) {
	if len(s.searchQueries) == 0 || s.searchIndex >= len(s.searchQueries) {
		return
	}
	query := s.searchQueries[s.searchIndex]
	log.Printf("[session] searching %q in browser on %s", query, s.source.Name)
	s.panelSearch = true
	if s.searchIndex == 0 {
		s.setPhaseLocked(PhaseSearching, fmt.Sprintf("在浏览器里搜索「%s」…", query), "")
	} else {
		s.setPhaseLocked(PhaseSearching, fmt.Sprintf("「%s」没有结果，正在用「%s」再搜…", s.searchQueries[0], query), "")
	}
	s.panel.OnLoaded(func() { s.readSearchResults(op) })
	if s.source.Kind == SourceSto9 || s.source.Kind == SourceShuba69 {
		s.panel.Open(s.source.HomeURL)
		s.panel.SubmitSearchAfterLoad(query)
	} else {
		s.panel.Open(s.source.searchURL(query))
	}
	// The search runs in the site's own window, so that window has to come
	// forward: the app's window only spins, and a person who cannot see the
	// page has nothing to do about a check it is asking for. Leaving it in the
	// background made the first search of a session look like a hang, and the
	// page it had quietly loaded passed the check, so the second try answered
	// over plain HTTP and looked like the first one had simply failed.
	s.panel.ShowBrowser()
	s.armSearchDeadline(op)
}

// armSearchDeadline ends a browser search that never answers.
//
// A site behind Cloudflare can leave the page loading forever: the load event
// never fires, so nothing reads the results and the window sits on "处理中…"
// with no way out. The deadline turns that into a message the user can act on
// (solve the check, then search again) instead of a spinner that never stops.
func (s *Session) armSearchDeadline(op uint64) {
	if s.searchDeadline != nil {
		s.searchDeadline.Stop()
	}
	s.searchDeadline = time.AfterFunc(browserSearchTimeout, func() {
		s.update(func() {
			if !s.operationCurrentLocked(op) || s.phase != PhaseSearching {
				return // it answered, or the user moved on
			}
			s.searchDeadline = nil
			s.panel.ClearLoaded()
			s.logfLocked(LogWarn, "搜索超时", "站点页面没有加载完")
			s.setPhaseLocked(PhaseFailed, "站点页面没有加载完，可能需要人工验证。",
				"在浏览器面板里完成验证后，再搜索一次。")
		})
	})
}

// browserSearchTimeout bounds a search that has to run in the browser. It is
// longer than searchTimeout because a human may have to solve a check.
const browserSearchTimeout = 90 * time.Second

// readSearchResults parses what the panel is showing into books.
func (s *Session) readSearchResults(op uint64) {
	// Ask the page off the UI thread: a page call from the thread that draws
	// the window waits on itself. It runs in the load handler's goroutine.
	start := time.Now()
	html := s.panel.HTML()
	base := mustParseURL(s.panel.URL())
	log.Printf("[browser] search results read in %s from %s", time.Since(start).Round(time.Millisecond), base)
	s.update(func() {
		if !s.operationCurrentLocked(op) || s.phase != PhaseSearching {
			return
		}
		hits := s.source.parseSearch(html, base)
		if len(hits) == 0 && s.searchIndex+1 < len(s.searchQueries) {
			s.searchIndex++
			s.openBrowserSearchLocked(op)
			return
		}
		s.finishSearchForOperationLocked(op, hits)
	})
}

// finishSearch records the outcome. An empty result is a result: it says the
// site has no such book, which is not a request failure and must not open the
// browser.
func (s *Session) finishSearch(hits []SearchHit) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.finishSearchForOperationLocked(s.opSeq, hits)
}

// finishSearchForOperationLocked applies a result only if it belongs to the
// active search. The caller holds the lock.
func (s *Session) finishSearchForOperationLocked(op uint64, hits []SearchHit) {
	if !s.operationCurrentLocked(op) || s.phase != PhaseSearching {
		return
	}
	s.finishSearchLocked(hits)
}

// searchGeneration is the operation token a search result must carry. Tests
// and browser callbacks use it to prove an old result cannot win a race.
func (s *Session) searchGeneration() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.opSeq
}

func (s *Session) finishSearchLocked(hits []SearchHit) {
	if s.searchDeadline != nil {
		s.searchDeadline.Stop()
		s.searchDeadline = nil
	}
	s.searchQueries = nil
	s.searchIndex = 0
	s.panel.ClearLoaded()
	s.hits = hits
	if len(hits) == 0 {
		s.logfLocked(LogWarn, "没有结果", "换个关键词或换个站点。")
		s.setPhaseLocked(PhaseIdle, "没有找到这本书，换个关键词或换个站点。", "")
		return
	}
	s.logfLocked(LogInfo, "找到结果", fmt.Sprintf("%d 本", len(hits)))
	s.setPhaseLocked(PhaseIdle, "", "")
	// The results are now the app's own list, so the site's window has done
	// its job and steps back: left in front, it covered the list the search
	// had just produced. An empty result keeps it, because the person's next
	// step there is to look on the site itself.
	s.panel.HideBrowser()
}

// pickHit opens a book the search found.
func (s *Session) pickHit(hit SearchHit) {
	s.mu.Lock()
	if s.phase.Busy() {
		s.mu.Unlock()
		return
	}
	s.hits = nil
	s.input = hit.URL
	s.openSourceLocked()
	s.mu.Unlock()
}

// cancelSearch drops the results and returns to the empty state.
func (s *Session) cancelSearch() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.searchCancel != nil {
		s.searchCancel()
		s.searchCancel = nil
	}
	if s.searchDeadline != nil {
		s.searchDeadline.Stop()
		s.searchDeadline = nil
	}
	s.hits = nil
	s.input = ""
	s.setPhaseLocked(PhaseIdle, "", "")
}

// startDownload begins the book from its first chapter.
func (s *Session) startDownload() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.startDownloadLocked()
}

// startDownloadLocked begins the book from its first chapter. The caller
// holds the lock.
func (s *Session) startDownloadLocked() {
	if s.catalog == nil || s.phase.Busy() {
		return
	}
	s.chapters = nil
	s.next = 0
	s.recordID = ""
	s.launchDownloadLocked()
}

// Redownload reads the book's catalog again from its site and downloads it
// from the first chapter. A finished book can be rebuilt this way after the
// site changed its catalog, such as a chapter it listed twice, or a chapter
// fixed since the last run: the catalog the window holds is thrown away, a
// fresh one is read the same way a pasted address is, and once it is in the
// run starts on its own.
func (s *Session) Redownload() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.catalog == nil || s.phase.Busy() {
		return
	}
	page := s.catalog.SourceURL
	if page == "" {
		return
	}
	s.input = page
	// Clearing the book first is what makes openSourceLocked read the site
	// again: the same address already open is normally kept, because
	// reopening it to pass a verification must not throw the chapters away.
	s.resetLocked()
	s.openSourceLocked()
	if s.phase == PhaseParsing {
		s.redownloadPending = true
	}
}

// resumeDownload continues from the chapter the run stopped on.
func (s *Session) resumeDownload() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.catalog == nil || s.phase.Busy() {
		return
	}
	s.launchDownloadLocked()
}

// ResumeRecord brings a saved run back and carries it on: the chapters kept,
// the catalog it was reading, and the position it had reached, all from the
// record the app wrote before it was paused or quit.
//
// The site is adopted first, because a resumed run has to read the site the
// book came from rather than whichever one the window happens to show.
func (s *Session) ResumeRecord(record HistoryRecord) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.phase.Busy() {
		return
	}
	s.resetLocked()
	s.logResetLocked()
	// The site the book came from, after the reset: adopting it resets too,
	// and the book that follows belongs to that site.
	s.adoptLocked(SourceFor(record.Source))

	kept := slices.Clone(record.Chapters)
	// A record is opened as it was left: the catalog it read, the chapters it
	// kept, and where it had got to. A record from before the catalog was
	// kept still has its chapters, so the catalog is rebuilt from them and
	// the book opens read-only rather than not at all.
	refs := slices.Clone(record.Catalog)
	if len(refs) == 0 {
		for _, chapter := range kept {
			refs = append(refs, ChapterRef{Title: chapter.Title, Order: chapter.Order})
		}
	}
	settings := record.Settings
	if settings.Title == "" {
		settings.Title = record.Title
	}
	if settings.Author == "" {
		settings.Author = record.Author
	}
	if settings.SourceURL == "" {
		settings.SourceURL = record.SourceURL
	}
	book := BookCatalog{
		Title:         settings.Title,
		Author:        settings.Author,
		SourceURL:     settings.SourceURL,
		Chapters:      refs,
		BodyFont:      settings.BodyFont,
		FrontPageText: settings.FrontText,
		ShowSource:    settings.ShowSource,
		CoverImage:    settings.CoverImage,
		CoverType:     settings.CoverType,
		CoverExt:      settings.CoverExt,
		Format:        settings.Format,
		Excluded:      slices.Clone(settings.Excluded),
	}
	if book.BodyFont == "" {
		book.BodyFont = FontSystem
	}
	if book.FrontPageText == "" {
		book.FrontPageText = defaultFrontPageBodyText
	}
	next := record.ReadChapters
	if next > len(book.Chapters) {
		next = len(book.Chapters)
	}
	if next < len(kept) {
		next = len(kept)
	}

	s.catalog = &book
	s.chapters = kept
	s.next = next
	s.recordID = record.ID
	if record.ExportPath != "" {
		s.lastSaved = record.ExportPath
	} else if record.ExportName != "" {
		// Records written before the path was kept hold only the name; the
		// book was saved into Downloads, so that is where to look.
		s.lastSaved = filepath.Join(downloadsDir(), record.ExportName)
	}
	s.progress = &Progress{
		Completed: len(kept), Total: len(book.Chapters),
		CurrentTitle: nextTitle(book, next), CurrentIndex: nextOrder(book, next),
		LastTitle: lastTitle(kept), LastIndex: lastOrder(kept), HasLast: len(kept) > 0,
	}
	s.input = book.SourceURL
	// The record's chapters are the run's own tape as far as it goes: without
	// them the log of a resumed run started at the chapter it resumed on, and
	// the ones the record already held looked as if they had been lost.
	for _, chapter := range kept {
		s.logChapterLocked(chapter.Order, chapter.Title, TransportSession, 0)
	}

	// Opening a record is looking at it, not restarting it: the book comes
	// back exactly as it was left, paused, with the way to carry it on in the
	// footer. A run that restarted by itself here would read the site again
	// the moment someone opened the history to look.
	left := next < len(book.Chapters)
	switch {
	case left && record.Unfinished:
		s.logfLocked(LogInfo, "打开记录", fmt.Sprintf("读到第 %d 章，保留 %d 章", next+1, len(kept)))
		s.setPhaseLocked(PhasePaused,
			fmt.Sprintf("已保留 %d / %d 章，可以接着下载。", len(kept), len(book.Chapters)), "")
	case left:
		// Every chapter was read but some were not kept: the run ended with a
		// hole, and opening it puts the cursor back where the gap is.
		s.next = firstMissingOrder(book, kept)
		s.logfLocked(LogInfo, "打开记录", fmt.Sprintf("保留 %d / %d 章", len(kept), len(book.Chapters)))
		s.setPhaseLocked(PhaseFailed,
			fmt.Sprintf("有 %d 章没有下载下来。", len(book.Chapters)-len(kept)), "")
	default:
		s.logfLocked(LogInfo, "打开记录", fmt.Sprintf("共 %d 章", len(book.Chapters)))
		s.setPhaseLocked(PhaseFinished,
			fmt.Sprintf("%s 已导出：%s", ParseExportFormat(string(book.Format)).Name(), record.ExportName), "")
	}
	s.invalidate()
}

// firstMissingOrder returns the catalog index of the first chapter the run
// never kept, or the end of the catalog when nothing is missing.
func firstMissingOrder(book BookCatalog, kept []Chapter) int {
	have := make(map[int]bool, len(kept))
	for _, chapter := range kept {
		have[chapter.Order] = true
	}
	for i, ref := range book.Chapters {
		if !have[ref.Order] {
			return i
		}
	}
	return len(book.Chapters)
}

// skipChapter drops the chapter that failed and continues.
func (s *Session) skipChapter() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.catalog == nil || s.phase.Busy() || s.next >= len(s.catalog.Chapters) {
		return
	}
	s.next++
	s.launchDownloadLocked()
}

// launchDownloadLocked starts the run from s.next, keeping what is already
// done. The caller holds the lock.
func (s *Session) launchDownloadLocked() {
	catalog := *s.catalog
	if catalog.BodyFont == "" {
		catalog.BodyFont = FontSystem
	}

	job := Job{
		Source:   s.source,
		Catalog:  catalog,
		Start:    s.next,
		Done:     slices.Clone(s.chapters),
		RecordID: s.recordID,
	}

	ctx, cancel := context.WithCancel(context.Background())
	s.downloadCancel = cancel
	s.stopping.Store(false)
	s.cancelAutoResumeLocked()
	s.startedAt = time.Now()
	s.startCount = len(job.Done)
	s.setPhaseLocked(PhaseDownloading, "", "")

	if job.Start == 0 {
		s.logResetLocked()
		s.logfLocked(LogInfo, "开始下载", fmt.Sprintf("%s · 共 %d 章", catalog.Title, len(catalog.Chapters)))
	} else {
		s.logfLocked(LogInfo, "继续下载", fmt.Sprintf("从第 %d 章开始，已有 %d 章", job.Start+1, len(job.Done)))
	}

	crawler := NewCrawler(s.source, s.panel.Agent(), catalog.SourceURL, s.panel.Cookies(), s.panel.LoadHTML)
	done := make(chan struct{})
	s.downloadDone = done
	go func() {
		defer close(done)
		s.runDownload(ctx, job, crawler)
	}()
}

// waitDownloadLeaves waits for the run's goroutine to finish, so a stop reports
// the run ended only once nothing of it is still writing.
//
// The caller must not hold the lock: the goroutine takes it to report, and
// waiting for it from there would wait on itself.
func (s *Session) waitDownloadLeaves(done chan struct{}) {
	if done == nil {
		return
	}
	// A chapter can be in the middle of a fetch the site is slow to answer, and
	// the caller is a click or a quit: the wait is bounded, and the checks the
	// goroutine makes after the lock are what keep a late write out.
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
}

// pauseDownload pauses a running download, keeping what it downloaded.
//
// The phase changes here, on the UI thread, not when the download goroutine
// notices the cancellation. Pausing is a user action: the button has to become
// "继续下载" the moment it is pressed. Waiting for the goroutine to report back
// left the window saying "暂停下载" over a download that had already stopped.
func (s *Session) pauseDownload() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.phase != PhaseDownloading {
		return
	}

	// Keep what is downloaded before the run is asked to stop, so the record
	// on disk matches the count the window shows.
	if s.catalog != nil && len(s.chapters) > 0 {
		s.recordID = s.saveHistoryLocked(*s.catalog, s.chapters, s.next, s.recordID)
	}

	if s.downloadCancel != nil {
		s.downloadCancel()
		s.downloadCancel = nil
	}
	total := 0
	if s.catalog != nil {
		total = len(s.catalog.Chapters)
	}
	s.progress = &Progress{
		Completed: len(s.chapters), Total: total,
		CurrentTitle: nextTitle(*s.catalog, s.next), CurrentIndex: nextOrder(*s.catalog, s.next),
		LastTitle: lastTitle(s.chapters), LastIndex: lastOrder(s.chapters), HasLast: len(s.chapters) > 0,
	}
	s.logfLocked(LogWarn, "已暂停", fmt.Sprintf("保留 %d / %d 章", len(s.chapters), total))
	s.setPhaseLocked(PhasePaused, fmt.Sprintf("已暂停，保留 %d / %d 章。", len(s.chapters), total), "")
}

// stopDownload clears the download, keeping its history record.
func (s *Session) stopDownload() {
	s.mu.Lock()
	s.stopping.Store(true)
	if s.downloadCancel != nil {
		s.downloadCancel()
		s.downloadCancel = nil
	}
	if s.catalog != nil && len(s.chapters) > 0 {
		s.saveHistoryLocked(*s.catalog, s.chapters, s.next, s.recordID)
	}
	s.chapters = nil
	s.next = 0
	s.recordID = ""
	s.progress = nil
	s.setPhaseLocked(PhaseStopped, "已停止，当前下载进度已清空。", "")
	done := s.downloadDone
	s.mu.Unlock()

	// The run is only over when its goroutine is: a stop that returned while a
	// chapter was still in flight left it writing a checkpoint afterwards, over
	// the record the stop had just saved.
	s.waitDownloadLeaves(done)
}

// saveHistoryLocked stores what is downloaded so far, and returns the record's
// ID. The caller holds the lock.
//
// A record written while the run still has chapters to read also carries what
// it takes to carry the run on later: the whole catalog, how far into it the
// run got, and the site it came from. That is what makes pausing, or quitting
// the app mid-download, a pause rather than a loss.
func (s *Session) saveHistoryLocked(catalog BookCatalog, chapters []Chapter, read int, recordID string) string {
	if len(chapters) == 0 || s.history == nil {
		return recordID
	}
	settings := catalog.Settings()
	record := HistoryRecord{
		ID:            recordID,
		Title:         settings.Title,
		Author:        settings.Author,
		SourceURL:     settings.SourceURL,
		TotalChapters: settings.Total,
		Settings:      settings,
		Chapters:      slices.Clone(chapters),
		Source:        s.source.Kind,
	}
	if read < len(catalog.Chapters) {
		record.Unfinished = true
		record.ReadChapters = read
		record.Catalog = slices.Clone(catalog.Chapters)
	}
	id, err := s.history.Save(record)
	if err != nil {
		return recordID
	}
	return id
}

// unfinishedLocked reports whether the run behind the session's chapters has
// more to read. A paused, interrupted or merely running download does; a
// finished or exported one does not.
func (s *Session) unfinishedLocked() bool {
	switch s.phase {
	case PhaseDownloading, PhasePaused, PhaseFailed, PhaseStopped:
		return s.catalog != nil && s.next < len(s.catalog.Chapters)
	}
	return false
}

// saveOnQuit writes the run's record one last time, so quitting in the middle
// of a download is a pause the next launch can carry on from.
//
// The run is stopped first: a goroutine still reading chapters would write
// over this record as its own count grew, and the record has to be the one
// the window last showed. Stopping marks the run as stopped on purpose, so the
// loop leaves without changing the phase it was in.
func (s *Session) saveOnQuit() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.history == nil || s.catalog == nil || len(s.chapters) == 0 {
		s.mu.Unlock()
		return
	}
	if s.phase != PhaseDownloading && s.phase != PhasePaused && s.phase != PhaseFailed {
		s.mu.Unlock()
		return
	}
	if s.downloadCancel != nil {
		s.stopping.Store(true)
		s.downloadCancel()
		s.downloadCancel = nil
	}
	s.recordID = s.saveHistoryLocked(*s.catalog, s.chapters, s.next, s.recordID)
	done := s.downloadDone
	s.mu.Unlock()

	// The quit's record is the last one: the run's goroutine has to be gone
	// before the app closes, or a checkpoint it had in flight lands after this.
	s.waitDownloadLeaves(done)
}

// removeChapter drops a downloaded chapter from the export.
func (s *Session) removeChapter(order int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.phase.Busy() {
		return
	}
	// Deleting the chapter's text is the one edit that cannot be undone by
	// ticking it again: the export leaves a chapter out by unchecking it, and
	// only a deliberate delete takes the words away.
	chapters := s.chapters[:0]
	for _, chapter := range s.chapters {
		if chapter.Order != order {
			chapters = append(chapters, chapter)
		}
	}
	s.chapters = chapters
	if s.catalog != nil {
		// A chapter whose text is gone is out of the export too, or the
		// export would list a chapter it does not contain.
		excluded := append(s.catalog.Excluded, order)
		slices.Sort(excluded)
		s.catalog.Excluded = excluded
		s.recordID = s.saveHistoryLocked(*s.catalog, s.chapters, s.next, s.recordID)
	}
}

// Excluded is the set of chapters the book's export leaves out, by order.
func (s *Session) Excluded() map[int]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[int]bool, len(s.catalogExcluded()))
	for _, order := range s.catalogExcluded() {
		out[order] = true
	}
	return out
}

// catalogExcluded is the book's list of chapters left out of its export.
func (s *Session) catalogExcluded() []int {
	if s.catalog == nil {
		return nil
	}
	return s.catalog.Excluded
}

// toggleChapter puts one chapter into the export or takes it out, and keeps
// the choice with the book so the next export leaves it the same way.
func (s *Session) toggleChapter(order int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.catalog == nil || s.phase.Busy() {
		return
	}
	kept := s.catalog.Excluded[:0]
	found := false
	for _, excluded := range s.catalog.Excluded {
		if excluded == order {
			found = true
			continue
		}
		kept = append(kept, excluded)
	}
	if !found {
		kept = append(kept, order)
		slices.Sort(kept)
	}
	s.catalog.Excluded = kept
	s.recordID = s.saveHistoryLocked(*s.catalog, s.chapters, s.next, s.recordID)
}
