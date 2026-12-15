package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestEndToEndSearchCatalogDownloadExport runs the whole flow against a fake
// site: search a title, read the catalog, download every chapter, and write
// the EPUB. It is the test the old code could not pass, because the catalog
// step deadlocked before the download could start.
func TestEndToEndSearchCatalogDownloadExport(t *testing.T) {
	server := newFakeSite(t, 3)
	defer server.Close()
	useTempDownloads(t)

	source := fakeSource(server)

	history := NewHistory(filepath.Join(t.TempDir(), "history"))
	page := &fakePage{}
	panel := newFakePanel(page, source)
	session := NewSession(nil, panel, history, source)
	window := newApp(session, panel, history)

	// 1. Search.
	*session.Input() = "极道天魔"
	session.Submit()
	waitFor(t, func() bool { return session.Phase() == PhaseIdle && len(session.Hits()) > 0 })

	hits := session.Hits()
	if len(hits) != 1 {
		t.Fatalf("%d hits, want the one book", len(hits))
	}
	if hits[0].Title != "极道天魔" {
		t.Errorf("hit title = %q", hits[0].Title)
	}

	// 2. Open it. The catalog is read from the page the panel settles on.
	page.setHTML(server.catalogHTML())
	session.pickHit(hits[0])
	if session.Phase() != PhaseParsing {
		t.Fatalf("phase = %v, want parsing after picking a book", session.Phase())
	}
	page.finishLoad()
	waitFor(t, func() bool { return session.Phase() == PhaseCatalogReady })

	catalog := session.Catalog()
	if catalog == nil || len(catalog.Chapters) != 3 {
		t.Fatalf("catalog = %+v, want 3 chapters", catalog)
	}

	// 3. Download. The crawler reads the fake site directly.
	session.startDownload()
	waitFor(t, func() bool { return session.Phase() == PhaseFinished })

	if len(session.Chapters()) != 3 {
		t.Fatalf("%d chapters downloaded, want 3", len(session.Chapters()))
	}
	for _, chapter := range session.Chapters() {
		if chapter.TookMs <= 0 {
			t.Errorf("chapter %d has no fetch time recorded", chapter.Order)
		}
	}
	// The times are part of the saved book, so reopening history keeps them.
	if records := history.List(); len(records) == 0 {
		t.Fatal("the downloaded book was not saved in history")
	} else if record, ok := history.Get(records[0].ID); !ok {
		t.Fatal("the history record cannot be read back")
	} else {
		for _, chapter := range record.Chapters {
			if chapter.TookMs <= 0 {
				t.Errorf("history lost chapter %d's fetch time", chapter.Order)
			}
		}
	}
	if session.LastSaved() == "" {
		t.Fatal("the book was not written")
	}

	// 4. The EPUB holds the three chapters.
	data, err := os.ReadFile(session.LastSaved())
	if err != nil {
		t.Fatal(err)
	}
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, file := range reader.File {
		names[file.Name] = true
	}
	for _, want := range []string{
		"mimetype",
		"OEBPS/content.opf",
		"OEBPS/nav.xhtml",
		"OEBPS/chapter-001.xhtml",
		"OEBPS/chapter-002.xhtml",
		"OEBPS/chapter-003.xhtml",
	} {
		if !names[want] {
			t.Errorf("the EPUB is missing %q", want)
		}
	}

	// 5. The history holds the book once, and can export it again.
	if history.Count() != 1 {
		t.Errorf("%d history records, want 1", history.Count())
	}
	summary := history.List()[0]
	if summary.ProgressLabel() != "3 / 3" || !summary.Complete() {
		t.Errorf("history summary = %+v", summary)
	}
	_ = window
}

// TestEndToEndKeepsTheHistoryToTheDownloadedChapters checks a partial run is
// saved as partial, not as a complete book.
func TestEndToEndKeepsTheHistoryToTheDownloadedChapters(t *testing.T) {
	server := newFakeSite(t, 2)
	defer server.Close()
	useTempDownloads(t)

	source := fakeSource(server)
	history := NewHistory(filepath.Join(t.TempDir(), "history"))
	page := &fakePage{html: server.catalogHTML()}
	panel := newFakePanel(page, source)
	session := NewSession(nil, panel, history, source)

	*session.Input() = server.URL + "/book/90028/"
	session.Submit()
	page.finishLoad()
	waitFor(t, func() bool { return session.Phase() == PhaseCatalogReady })

	if session.Catalog() == nil || len(session.Catalog().Chapters) != 2 {
		t.Fatalf("catalog = %+v", session.Catalog())
	}

	// Save what a stopped run would have kept.
	session.chapters = []Chapter{{Title: "第一章 夜路", Order: 1, PlainText: "正文"}}
	session.next = 1
	session.stopDownload()

	list := history.List()
	if len(list) != 1 {
		t.Fatalf("%d records, want the stopped run saved", len(list))
	}
	if list[0].Complete() {
		t.Error("a partial run is stored as complete")
	}
	if list[0].ProgressLabel() != "1 / 2" {
		t.Errorf("progress = %q, want 1 / 2", list[0].ProgressLabel())
	}
}

// useTempDownloads points exports at a temporary directory for the duration of
// a test, so a test run never writes a book into the user's real Downloads
// folder.
func useTempDownloads(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	original := downloadsDir
	downloadsDir = func() string { return dir }
	t.Cleanup(func() { downloadsDir = original })
}

// fakeSource is 69shuba's parser pointed at a local site, so the whole flow
// can run without touching the network.
func fakeSource(site *fakeSite) Source {
	source := SourceFor(SourceShuba69)
	source.NormalizeCatalog = func(u *url.URL) *url.URL {
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) >= 2 && strings.EqualFold(parts[0], "book") {
			id := strings.TrimSuffix(strings.ToLower(parts[1]), ".htm")
			if allDigits(id) {
				return &url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/book/" + id + "/"}
			}
		}
		return nil
	}
	source.SearchURL = func(query string) string { return site.URL + "/search?q=" + url.QueryEscape(query) }
	source.ParseSearch = parseShuba69Search
	// A local site needs no politeness delay; the real one keeps its own.
	source.ChapterDelayMin = 0
	source.ChapterDelayMax = 0
	return source
}

// fakeSite is a stand-in for one of the sites: a search page, a catalog page
// and the chapters it lists.
type fakeSite struct {
	*httptest.Server
	chapters int
}

// newFakeSite starts a site with a book of n chapters.
func newFakeSite(t *testing.T, chapters int) *fakeSite {
	t.Helper()
	site := &fakeSite{chapters: chapters}

	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `<html><body><table>
			<tr><td><a href="/book/90028/">极道天魔</a></td><td>最新章节</td><td>滚开</td></tr>
			</table></body></html>`)
	})
	mux.HandleFunc("/book/90028/", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, site.catalogHTML())
	})
	for i := 1; i <= chapters; i++ {
		i := i
		mux.HandleFunc(chapterPath(i), func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, chapterHTMLFor(i))
		})
	}

	site.Server = httptest.NewServer(mux)
	return site
}

// catalogHTML is the book's catalog page.
func (s *fakeSite) catalogHTML() string {
	var b strings.Builder
	b.WriteString(`<html><head>
		<meta property="og:novel:book_name" content="极道天魔"/>
		<meta property="og:novel:author" content="滚开"/>
		</head><body><ul>`)
	for i := 1; i <= s.chapters; i++ {
		b.WriteString(`<li><a href="` + chapterPath(i) + `">第` + itoa(i) + `章 夜路</a></li>`)
	}
	b.WriteString(`</ul></body></html>`)
	return b.String()
}

// chapterPath is the address of a chapter on the fake site.
func chapterPath(n int) string { return "/txt/90028/" + itoa(n) }

// chapterHTMLFor is a chapter page with two paragraphs.
func chapterHTMLFor(n int) string {
	return `<html><body><h1>第` + itoa(n) + `章 夜路</h1>
		<div id="chaptercontent">第` + itoa(n) + `章的第一段正文，长度足够通过校验。<br/><br/>
		第` + itoa(n) + `章的第二段正文，同样足够长。<br/></div>
		<div id="bottomlink"></div></body></html>`
}

// TestDownloadLoopWritesCheckpoints checks a run saves progress as it goes,
// rather than only at the end.
func TestDownloadLoopWritesCheckpoints(t *testing.T) {
	server := newFakeSite(t, checkpointEvery+1)
	defer server.Close()
	useTempDownloads(t)

	source := fakeSource(server)
	history := NewHistory(filepath.Join(t.TempDir(), "history"))
	page := &fakePage{html: server.catalogHTML()}
	panel := newFakePanel(page, source)
	session := NewSession(nil, panel, history, source)

	*session.Input() = server.URL + "/book/90028/"
	session.Submit()
	page.finishLoad()
	waitFor(t, func() bool { return session.Phase() == PhaseCatalogReady })

	// The run writes a checkpoint at the chapter count, so a book this long
	// is saved before it finishes.
	session.startDownload()
	waitFor(t, func() bool {
		return history.Count() > 0 && len(history.List()) > 0 && history.List()[0].Downloaded >= checkpointEvery
	}, 30*time.Second)

	list := history.List()
	if len(list) == 0 || list[0].Downloaded < checkpointEvery {
		t.Fatalf("history = %+v, want a checkpoint at %d chapters", list, checkpointEvery)
	}
	session.stopDownload()
}

// waitFor polls a condition until it holds or the timeout passes.
func waitFor(t *testing.T, done func() bool, timeout ...time.Duration) {
	t.Helper()
	limit := 10 * time.Second
	if len(timeout) > 0 {
		limit = timeout[0]
	}
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		if done() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("the condition did not hold in time")
}

// A book reached by hand in the browser — search on the site, open the book,
// open its full catalog — is read from the page the panel shows. Before this
// the only way in was the address field, so the panel could sit on the right
// book with nothing to click.
func TestReadPanelPageReadsTheBookTheBrowserShows(t *testing.T) {
	server := newFakeSite(t, 4)
	defer server.Close()
	useTempDownloads(t)

	source := fakeSource(server)
	history := NewHistory(filepath.Join(t.TempDir(), "history"))
	page := &fakePage{}
	panel := newFakePanel(page, source)
	session := NewSession(nil, panel, history, source)

	// The browser is on the book's catalog page, and the address field is
	// empty: the user never typed this address.
	page.setHTML(server.catalogHTML())
	page.setURL(server.URL + "/book/90028/")
	if *session.Input() != "" {
		t.Fatalf("input = %q, want empty", *session.Input())
	}

	session.ReadPanelPage()
	if session.Phase() != PhaseParsing {
		t.Fatalf("phase = %v, want parsing", session.Phase())
	}
	page.finishLoad()
	waitFor(t, func() bool { return session.Phase() == PhaseCatalogReady })

	catalog := session.Catalog()
	if catalog == nil || len(catalog.Chapters) != 4 {
		t.Fatalf("catalog = %+v, want 4 chapters", catalog)
	}
}

// Once the catalogue is read the site's own window has done its job, so it is
// put away: the person opened it to find and open a book, and from here the
// book is in this window. A window left open over the work made them close it
// by hand every time.
func TestReadingTheCatalogPutsTheBrowserAway(t *testing.T) {
	server := newFakeSite(t, 4)
	defer server.Close()
	useTempDownloads(t)

	source := fakeSource(server)
	history := NewHistory(filepath.Join(t.TempDir(), "history"))
	page := &fakePage{}
	panel := newFakePanel(page, source)
	session := NewSession(nil, panel, history, source)

	page.setHTML(server.catalogHTML())
	page.setURL(server.URL + "/book/90028/")
	panel.ShowBrowser()
	if !panel.BrowserVisible() {
		t.Fatal("the browser is not showing before the read")
	}

	session.ReadPanelPage()
	page.finishLoad()
	waitFor(t, func() bool { return session.Phase() == PhaseCatalogReady })
	if panel.BrowserVisible() {
		t.Error("the browser is still showing after the catalogue was read")
	}
}

// A download paused part-way is carried on after the app is quit and started
// again: the record holds the catalog and the position, so the second launch
// reads only what is left instead of starting the book over.
func TestAPausedDownloadCarriesOnAfterARestart(t *testing.T) {
	server := newFakeSite(t, 40)
	defer server.Close()
	useTempDownloads(t)

	source := fakeSource(server)
	// The fake site answers instantly, so the run needs a pace slow enough to
	// be quit in the middle: a run that is already over has nothing to carry
	// on.
	source.ChapterDelayMin = 60 * time.Millisecond
	source.ChapterDelayMax = 60 * time.Millisecond
	history := NewHistory(filepath.Join(t.TempDir(), "history"))
	page := &fakePage{}
	panel := newFakePanel(page, source)
	session := NewSession(nil, panel, history, source)

	page.setHTML(server.catalogHTML())
	page.setURL(server.URL + "/book/90028/")
	session.ReadPanelPage()
	page.finishLoad()
	waitFor(t, func() bool { return session.Phase() == PhaseCatalogReady })

	// Three chapters, then a quit in the middle of the run.
	session.startDownload()
	waitFor(t, func() bool { return len(session.Chapters()) >= 3 })
	session.saveOnQuit()

	saved, ok := history.Get(history.List()[0].ID)
	if !ok {
		t.Fatal("the quit left no record")
	}
	if !saved.Unfinished {
		t.Fatal("the record does not say the run was unfinished")
	}
	if len(saved.Catalog) != 40 {
		t.Fatalf("catalog kept = %d chapters, want the whole book", len(saved.Catalog))
	}
	if saved.ReadChapters < 3 || saved.ReadChapters >= 40 {
		t.Fatalf("read chapters = %d, want the run's position", saved.ReadChapters)
	}

	// A new app, the same history: the shelf offers the record, and resuming
	// it finishes the book.
	a := newApp(NewSession(nil, newFakePanel(&fakePage{}, source), history, source), nil, history)
	summary := history.List()[0]
	if !summary.CanResume() {
		t.Fatalf("the shelf does not offer to resume: %+v", summary)
	}
	a.openRecord(summary)
	// Opening a record looks at it rather than restarting it: the book comes
	// back paused at the chapter the run had reached.
	if got := a.session.Phase(); got != PhasePaused {
		t.Fatalf("phase after opening the record = %v, want paused", got)
	}
	if kept := len(a.session.Chapters()); kept == 0 || kept >= 40 {
		t.Fatalf("the opened record kept %d chapters, want the part it had", kept)
	}
	a.session.resumeDownload()
	waitFor(t, func() bool {
		p := a.session.Phase()
		// Finished, not building: the EPUB is written by another goroutine, and
		// a test that left at Building tore its temporary directory down under
		// a file that was still being written.
		return p == PhaseFinished || p == PhaseFailed || p == PhaseStopped || p == PhasePaused
	})
	if got := a.session.Phase(); got == PhaseFailed {
		t.Fatalf("the resumed run failed: %q", a.session.Message())
	}
	if kept := len(a.session.Chapters()); kept != 40 {
		t.Errorf("chapters after resuming = %d, want the whole book", kept)
	}

	// The chapters the record already held are the run's own tape: a resumed
	// run that logged only from where it resumed made them look lost.
	first := false
	for _, line := range a.session.Log() {
		if line.Kind == LogChapter && strings.Contains(line.Text, "第1章") {
			first = true
			break
		}
	}
	if !first {
		t.Error("the resumed run's log does not carry the chapters the record already held")
	}
}

// The book's cover comes from the site, through the browser's session, so a
// downloaded book has one without the user picking a file.
func TestCatalogTakesItsCoverFromTheSite(t *testing.T) {
	server := newFakeSite(t, 2)
	defer server.Close()
	useTempDownloads(t)

	source := fakeSource(server)
	history := NewHistory(filepath.Join(t.TempDir(), "history"))
	page := &fakePage{}
	panel := newFakePanel(page, source)
	session := NewSession(nil, panel, history, source)

	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 8)...)
	page.cover = png
	page.setHTML(server.catalogHTML())

	session.pickHit(SearchHit{Title: "极道天魔", URL: server.URL + "/book/90028/"})
	page.finishLoad()
	waitFor(t, func() bool { return session.Phase() == PhaseCatalogReady })

	catalog := session.Catalog()
	if catalog == nil || len(catalog.CoverImage) == 0 {
		t.Fatal("the catalog has no cover")
	}
	if catalog.CoverType != "image/png" || catalog.CoverExt != "png" {
		t.Errorf("cover type = %q/%q, want image/png/png", catalog.CoverType, catalog.CoverExt)
	}
}

// A rate limit is a wait, not a dead end: the run schedules its own retry and
// says how long it is, while the manual continue stays available.
func TestARateLimitedRunSchedulesItsOwnRetry(t *testing.T) {
	server := newFakeSite(t, 3)
	defer server.Close()
	useTempDownloads(t)

	source := fakeSource(server)
	history := NewHistory(filepath.Join(t.TempDir(), "history"))
	page := &fakePage{}
	panel := newFakePanel(page, source)
	session := NewSession(nil, panel, history, source)

	page.setHTML(server.catalogHTML())
	page.setURL(server.URL + "/book/90028/")
	session.ReadPanelPage()
	page.finishLoad()
	waitFor(t, func() bool { return session.Phase() == PhaseCatalogReady })

	catalog := *session.Catalog()
	session.failDownload(errors.New("站点持续限流（HTTP 429），已等待 45 秒。"), nil, 0, TransportSession, catalog, "")

	if session.Phase() != PhaseFailed {
		t.Fatalf("phase = %v, want failed", session.Phase())
	}
	if left := session.AutoResumeLeft(); left <= 0 || left > int(autoResumeWait.Seconds()) {
		t.Fatalf("auto resume in %d s, want 1..%d", left, int(autoResumeWait.Seconds()))
	}
	if !session.CanResume() {
		t.Error("the manual continue is gone while the retry is scheduled")
	}

	// An ordinary failure is not retried by itself: the user has to look.
	session.failDownload(errors.New("第 3 章《夜路》加载失败：HTTP 404"), nil, 2, TransportSession, catalog, "")
	if left := session.AutoResumeLeft(); left != 0 {
		t.Errorf("auto resume in %d s after an ordinary failure", left)
	}
	// But the book can be picked back up by hand: the failed run's cancel is
	// spent, and leaving it set hid the only action that continues.
	if !session.CanResume() {
		t.Error("a failed run offers no way to try the chapter again")
	}
}

// Two chapters are read at once, and the book is still written in the
// catalog's order when the later one finishes first.
func TestChaptersArriveInOrderWithTwoWorkers(t *testing.T) {
	var inFlight, peak atomic.Int64
	mux := http.NewServeMux()
	chapters := 6
	mux.HandleFunc("/book/90028/", func(w http.ResponseWriter, r *http.Request) {
		var b strings.Builder
		b.WriteString(`<html><head><meta property="og:novel:book_name" content="极道天魔"/></head><body><ul>`)
		for i := 1; i <= chapters; i++ {
			b.WriteString(`<li><a href="` + chapterPath(i) + `">第` + itoa(i) + `章 夜路</a></li>`)
		}
		b.WriteString(`</ul></body></html>`)
		io.WriteString(w, b.String())
	})
	for i := 1; i <= chapters; i++ {
		i := i
		mux.HandleFunc(chapterPath(i), func(w http.ResponseWriter, r *http.Request) {
			now := inFlight.Add(1)
			for {
				old := peak.Load()
				if now <= old || peak.CompareAndSwap(old, now) {
					break
				}
			}
			defer inFlight.Add(-1)
			// The first chapter is the slow one, so the others finish first.
			if i == 1 {
				time.Sleep(120 * time.Millisecond)
			} else {
				time.Sleep(20 * time.Millisecond)
			}
			io.WriteString(w, chapterHTMLFor(i))
		})
	}
	server := httptest.NewServer(mux)
	defer server.Close()
	useTempDownloads(t)

	source := fakeSource(&fakeSite{Server: server, chapters: chapters})
	history := NewHistory(filepath.Join(t.TempDir(), "history"))
	page := &fakePage{}
	panel := newFakePanel(page, source)
	session := NewSession(nil, panel, history, source)

	page.setHTML(`<html><head><meta property="og:novel:book_name" content="极道天魔"/></head><body><ul>` +
		`<li><a href="/txt/90028/1">第1章</a></li><li><a href="/txt/90028/2">第2章</a></li>` +
		`<li><a href="/txt/90028/3">第3章</a></li><li><a href="/txt/90028/4">第4章</a></li>` +
		`<li><a href="/txt/90028/5">第5章</a></li><li><a href="/txt/90028/6">第6章</a></li></ul></body></html>`)
	page.setURL(server.URL + "/book/90028/")
	session.ReadPanelPage()
	page.finishLoad()
	waitFor(t, func() bool { return session.Phase() == PhaseCatalogReady })

	session.startDownload()
	waitFor(t, func() bool { return session.Phase() == PhaseFinished })

	got := session.Chapters()
	if len(got) != chapters {
		t.Fatalf("%d chapters, want %d", len(got), chapters)
	}
	for i, chapter := range got {
		if chapter.Order != i+1 {
			t.Fatalf("chapter %d has order %d: out of order", i, chapter.Order)
		}
	}
	if peak.Load() < 2 {
		t.Errorf("peak in-flight requests = %d, want two chapters at once", peak.Load())
	}
}

// The history sheet shows a record's details without decoding its chapters:
// a 3000-chapter book used to be parsed on every frame.
func TestHistoryMetaSkipsTheChapters(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "history")
	h := NewHistory(dir)
	chapters := make([]Chapter, 500)
	for i := range chapters {
		chapters[i] = Chapter{Title: "第" + itoa(i+1) + "章", Order: i + 1, PlainText: "正文"}
	}
	id, err := h.Save(HistoryRecord{
		Title: "大书", Author: "作者", SourceURL: "https://www.69shuba.com/book/1/",
		TotalChapters: 500, Chapters: chapters,
	})
	if err != nil {
		t.Fatal(err)
	}

	meta, ok := h.Meta(id)
	if !ok {
		t.Fatal("no record")
	}
	if meta.Title != "大书" || meta.Author != "作者" || meta.TotalChapters != 500 {
		t.Errorf("meta = %+v", meta)
	}
	if len(meta.Chapters) != 0 {
		t.Errorf("meta carries %d chapters, want none", len(meta.Chapters))
	}
}
