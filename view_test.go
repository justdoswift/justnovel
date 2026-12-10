package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// testApp builds a window over a session whose browser is a scripted page, so
// every state the view draws can be reached without a real web view.
func testApp(t *testing.T) *app {
	t.Helper()
	return testAppWithPanel(t, &fakePage{})
}

// testAppWithPanel builds a window whose session has a panel backed by a
// scripted page, so the catalog flow can be exercised without a real browser.
func testAppWithPanel(t *testing.T, page *fakePage) *app {
	t.Helper()
	history := NewHistory(filepath.Join(t.TempDir(), "history"))
	panel := newFakePanel(page, SourceFor(SourceShuba69))
	session := NewSession(nil, panel, history, SourceFor(SourceShuba69))
	return newApp(session, panel, history)
}

func TestWindowShowsTheInputAndTheSite(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.view, 1280, 820)

	// The first screen has to say what the app is for and what to do first:
	// the window's name, the one headline, and the one field's instruction.
	for _, want := range []string{
		"书库", "下载一本新书", "粘贴 69 书吧、飘天文学或思兔的书籍页、目录页地址。",
	} {
		if !tt.HasText(want) {
			t.Errorf("window does not show %q; texts: %q", want, tt.Texts())
		}
	}
	if *a.session.Input() != "" {
		t.Errorf("input = %q, want it empty", *a.session.Input())
	}
}

func TestInvalidAddressShowsAnError(t *testing.T) {
	a := testApp(t)

	*a.session.Input() = "https://example.com/not-a-catalog"
	a.session.Submit()

	if a.session.Phase() != PhaseFailed {
		t.Fatalf("phase = %v, want failed for an invalid address", a.session.Phase())
	}
	if a.session.Message() != a.session.Source().InvalidText {
		t.Errorf("message = %q, want %q", a.session.Message(), a.session.Source().InvalidText)
	}
}

// TestCatalogLoadsWithoutASecondPress is the regression for the deadlock that
// made 0.1.1 unable to finish a download: the catalog load waited for a page
// event, and the guard on that event asked whether the app was busy, while the
// phase that waits for the event counted as busy.
func TestCatalogLoadsWithoutASecondPress(t *testing.T) {
	page := &fakePage{
		html: `<html><head>
			<meta property="og:novel:book_name" content="极道天魔"/>
			<meta property="og:novel:author" content="滚开"/>
			</head><body><ul>
			<li><a href="/txt/90028/1">第一章 夜路</a></li>
			<li><a href="/txt/90028/2">第二章 敲门</a></li>
			</ul></body></html>`,
	}
	a := testAppWithPanel(t, page)

	*a.session.Input() = "https://www.69shuba.com/book/90028/"
	a.session.Submit()

	if a.session.Phase() != PhaseParsing {
		t.Fatalf("phase = %v, want parsing right after opening", a.session.Phase())
	}

	// The page settles. Nothing else is pressed.
	page.finishLoad()
	waitFor(t, func() bool { return a.session.Phase() == PhaseCatalogReady })

	catalog := a.session.Catalog()
	if catalog == nil {
		t.Fatal("the catalog was not read")
	}
	if catalog.Title != "极道天魔" || len(catalog.Chapters) != 2 {
		t.Fatalf("catalog = %+v", catalog)
	}
}

// TestStalePageDoesNotReadTheCatalog checks that a page from an earlier
// navigation cannot read a catalog the user no longer wants.
func TestStalePageDoesNotReadTheCatalog(t *testing.T) {
	page := &fakePage{html: `<html><body><ul><li><a href="/txt/90028/1">第一章</a></li></ul></body></html>`}
	a := testAppWithPanel(t, page)

	*a.session.Input() = "https://www.69shuba.com/book/90028/"
	a.session.Submit()
	stale := a.session.navSeq

	// The user opens another book before the first page settles.
	a.session.reset()
	*a.session.Input() = "https://www.69shuba.com/book/1/"
	a.session.Submit()

	a.session.catalogPageLoaded(stale, 0)
	if a.session.Catalog() != nil {
		t.Error("a stale page read a catalog")
	}
}

func TestReopeningTheSameCatalogKeepsProgress(t *testing.T) {
	page := &fakePage{html: `<html></html>`}
	a := testAppWithPanel(t, page)
	*a.session.Input() = "https://www.69shuba.com/book/90028/"
	a.session.catalog = &BookCatalog{
		Title:     "一本书",
		SourceURL: "https://www.69shuba.com/book/90028/",
		Chapters:  []ChapterRef{{Title: "第一章", Order: 1}, {Title: "第二章", Order: 2}},
	}
	a.session.chapters = []Chapter{{Title: "第一章", Order: 1}}
	a.session.next = 1

	a.session.Submit()

	if len(a.session.Chapters()) != 1 || a.session.Catalog() == nil || a.session.Catalog().Title != "一本书" {
		t.Fatalf("reopening the catalog lost the download: chapters=%d catalog=%v",
			len(a.session.Chapters()), a.session.Catalog())
	}
	if a.session.Phase() != PhaseCatalogReady {
		t.Errorf("phase = %v, want the catalog kept", a.session.Phase())
	}
}

func TestOpeningAChapterPageNormalizesToTheCatalog(t *testing.T) {
	page := &fakePage{html: `<html></html>`}
	a := testAppWithPanel(t, page)
	a.session.adopt(SourceFor(SourcePiaotian))
	*a.session.Input() = "https://www.piaotia.com/html/15/15709/11428790.html"

	a.session.Submit()

	if *a.session.Input() != "https://www.piaotia.com/html/15/15709/" {
		t.Errorf("address = %q, want the catalog page", *a.session.Input())
	}
	if a.session.Phase() != PhaseParsing {
		t.Errorf("phase = %v, want parsing right after opening", a.session.Phase())
	}
}

// TestPastedAddressSwitchesTheSite checks a link from another site does not
// answer "请输入 69 书吧的…".
func TestPastedAddressSwitchesTheSite(t *testing.T) {
	page := &fakePage{html: `<html></html>`}
	a := testAppWithPanel(t, page)

	*a.session.Input() = "https://www.piaotia.com/html/15/15709/"
	a.session.Submit()

	if a.session.Source().Kind != SourcePiaotian {
		t.Fatalf("source = %v, want piaotian", a.session.Source().Kind)
	}
	if a.session.Phase() == PhaseFailed {
		t.Fatalf("a valid piaotian link failed: %q", a.session.Message())
	}
}

func TestStopDownloadKeepsTheHistoryRecord(t *testing.T) {
	a := testApp(t)
	a.session.catalog = &BookCatalog{
		Title:     "一本书",
		Author:    "作者",
		SourceURL: "https://www.69shuba.com/book/1/",
		Chapters:  []ChapterRef{{Title: "第一章", Order: 1}, {Title: "第二章", Order: 2}},
	}
	a.session.chapters = []Chapter{{Title: "第一章", Order: 1, PlainText: "正文"}}
	a.session.setPhase(PhaseDownloading, "", "")

	a.session.stopDownload()

	if a.history.Count() != 1 {
		t.Fatalf("history records = %d, want the stopped download saved", a.history.Count())
	}
	if len(a.session.Chapters()) != 0 || a.session.Phase() != PhaseStopped {
		t.Fatalf("stop left chapters=%d phase=%v", len(a.session.Chapters()), a.session.Phase())
	}
}

func TestSourceSwitchResetsTheBook(t *testing.T) {
	a := testApp(t)
	a.session.catalog = &BookCatalog{Title: "一本书", Chapters: []ChapterRef{{Title: "第一章", Order: 1}}}
	a.session.chapters = []Chapter{{Title: "第一章", Order: 1}}
	a.session.next = 1

	a.session.adopt(SourceFor(SourcePiaotian))

	if a.session.Source().Kind != SourcePiaotian {
		t.Errorf("source = %v", a.session.Source().Kind)
	}
	if a.session.Catalog() != nil || len(a.session.Chapters()) != 0 || a.session.Next() != 0 {
		t.Error("switching sources kept the previous book")
	}
}

// TestSearchFieldOpensAnAddress types into the toolbar's search field, the
// one input of the empty window, and checks the address is opened.
func TestSearchFieldOpensAnAddress(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.view, 1280, 820)

	// Click the start field by its box, not a coordinate: the field sits on
	// the page, centred, and moves with the window.
	rect, ok := tt.Find("下载地址或书名")
	if !ok {
		t.Fatalf("no start field; texts: %q", tt.Texts())
	}
	tt.ClickAt(rect.X+rect.W/2, rect.Y+rect.H/2)
	tt.Type("https://www.69shuba.com/book/90028/")
	tt.Key(0, ui.KeyEnter)

	if got := *a.session.Input(); got != "https://www.69shuba.com/book/90028/" {
		t.Fatalf("input = %q, want the typed address", got)
	}
	if a.session.Phase() != PhaseParsing {
		t.Fatalf("phase = %v, want parsing after Enter", a.session.Phase())
	}
}

// TestSearchFieldOnABookStartsEmpty checks a book screen carries no second
// address field, and that going back to the shelf clears the address that
// opened the book.
func TestSearchFieldOnABookStartsEmpty(t *testing.T) {
	a := testApp(t)
	*a.session.Input() = "https://www.69shuba.com/book/1/"
	a.session.catalog = &BookCatalog{
		Title:     "一本书",
		SourceURL: "https://www.69shuba.com/book/1/",
		Chapters:  []ChapterRef{{Title: "第一章", Order: 1}},
	}
	a.session.setPhase(PhaseCatalogReady, "", "")

	// No field while a book is open: the book is the subject, and the way to
	// the next one is the arrow back, not a second address box.
	tt := ui.NewTester(a.view, 1280, 820)
	if _, ok := tt.Find("下载地址或书名"); ok {
		t.Fatal("the book screen should not carry a second address field")
	}

	// Back to the shelf, and the address that opened the book is gone, so
	// typing the next title never appends to it.
	a.session.Back()
	if got := *a.session.Input(); got != "" {
		t.Fatalf("input = %q after Back, want it cleared", got)
	}
	if a.session.Catalog() != nil {
		t.Fatal("Back left the book open")
	}
}

// TestPickingAResultRowOpensTheBook clicks a row of the results list, rather
// than calling the session directly.
func TestPickingAResultRowOpensTheBook(t *testing.T) {
	a := testApp(t)
	*a.session.Input() = "一本书"
	a.session.hits = []SearchHit{{
		Title: "一本书", Author: "作者", URL: "https://www.69shuba.com/book/1/",
	}}

	tt := ui.NewTester(a.view, 1280, 820)
	if err := tt.Click("一本书"); err != nil {
		t.Fatal(err)
	}
	if a.session.Phase() != PhaseParsing {
		t.Fatalf("phase = %v, want parsing after the row click", a.session.Phase())
	}
	if got := *a.session.Input(); got != "https://www.69shuba.com/book/1/" {
		t.Fatalf("input = %q, want the book's address", got)
	}
}

// TestDeletingHistoryAsksFirst checks the history's destructive action opens
// a confirmation, and that the record survives until it is confirmed.
func TestDeletingHistoryAsksFirst(t *testing.T) {
	a := testApp(t)
	record := HistoryRecord{
		Title: "一本书", Author: "作者", SourceURL: "https://www.69shuba.com/book/1/",
		TotalChapters: 2, Chapters: []Chapter{{Title: "第一章", Order: 1}},
	}
	if _, err := a.history.Save(record); err != nil {
		t.Fatal(err)
	}

	tt := ui.NewTester(a.view, 1280, 820)
	if err := tt.Click("历史"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("删除记录"); err != nil {
		t.Fatal(err)
	}
	if !a.pendingDelete {
		t.Fatal("the delete did not ask for confirmation")
	}
	if a.history.Count() != 1 {
		t.Fatal("the record was deleted before it was confirmed")
	}
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	if a.history.Count() != 0 {
		t.Fatal("the record was not deleted after confirmation")
	}
}

// hasLabel reports whether the window shows an element labeled or showing
// label, whole: Find matches exactly, unlike HasText, which would also match
// the empty screen's "打开浏览器".
func hasLabel(tt *ui.Tester, label string) bool {
	_, ok := tt.Find(label)
	return ok
}

// TestBrowserControlAppearsAfterAPageLoads checks the browser control is
// there once there is a page to show, and that it toggles the panel.
func TestBrowserControlAppearsAfterAPageLoads(t *testing.T) {
	a := testApp(t)
	// Find matches a whole label, which is what tells the toolbar's toggle
	// from the empty screen's "打开浏览器": both contain the word.
	if tt := ui.NewTester(a.view, 1280, 820); hasLabel(tt, "浏览器") {
		t.Fatal("the browser control shows before a page has loaded")
	}

	a.panel.Open("https://www.69shuba.com/book/90028/")
	tt := ui.NewTester(a.view, 1280, 820)
	if !hasLabel(tt, "浏览器") {
		t.Fatal("the browser control is missing after the page loaded")
	}

	a.showBrowser = true
	tt = ui.NewTester(a.view, 1280, 820)
	if !hasLabel(tt, "收起浏览器") {
		t.Fatal("the browser control does not offer to hide the panel")
	}
}

// TestChaptersDialogRemovesAChapter checks the edit mode hides the per-chapter
// action until it is entered.
func TestChaptersDialogRemovesAChapter(t *testing.T) {
	a := testApp(t)
	a.session.catalog = &BookCatalog{Title: "一本书", Author: "作者", SourceURL: "https://www.69shuba.com/book/1/", Chapters: []ChapterRef{
		{Title: "第一章", Order: 1}, {Title: "第二章", Order: 2},
	}}
	a.session.chapters = []Chapter{{Title: "第一章", Order: 1}, {Title: "第二章", Order: 2}}
	a.session.setPhase(PhaseFinished, "完成", "")

	a.showChapters = true
	tt := ui.NewTester(a.view, 1280, 820)
	if !tt.HasText("已下载章节") || !tt.HasText("第一章") {
		t.Fatalf("chapter dialog missing; texts: %q", tt.Texts())
	}

	if err := tt.Click("编辑"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("移除"); err != nil {
		t.Fatal(err)
	}
	if len(a.session.Chapters()) != 1 || a.session.Chapters()[0].Order != 2 {
		t.Fatalf("chapters after delete = %v, want the second only", a.session.Chapters())
	}
	if !tt.HasText("1 章") {
		t.Errorf("count not updated; texts: %q", tt.Texts())
	}
}

func TestExportDialogShowsSettings(t *testing.T) {
	a := testApp(t)
	a.session.catalog = &BookCatalog{Title: "一本书", Author: "作者", SourceURL: "https://www.69shuba.com/book/1/", Chapters: []ChapterRef{{Title: "第一章", Order: 1}}}
	a.session.chapters = []Chapter{{Title: "第一章", Order: 1}}

	a.openExportDialog()
	tt := ui.NewTester(a.view, 1280, 820)
	if !a.showExport {
		t.Fatal("the export dialog did not open")
	}
	for _, want := range []string{"导出设置", "作者", "正文字体", "首页说明", "封面", "取消"} {
		if !tt.HasText(want) {
			t.Errorf("export dialog missing %q; texts: %q", want, tt.Texts())
		}
	}

	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	if a.showExport {
		t.Error("the export dialog stayed open")
	}
}

func TestHistoryDialogListsSavedRecords(t *testing.T) {
	a := testApp(t)
	record := HistoryRecord{
		Title: "一本书", Author: "作者", SourceURL: "https://www.69shuba.com/book/1/",
		TotalChapters: 2, Chapters: []Chapter{{Title: "第一章", Order: 1}},
	}
	if _, err := a.history.Save(record); err != nil {
		t.Fatal(err)
	}

	tt := ui.NewTester(a.view, 1280, 820)
	if err := tt.Click("历史"); err != nil {
		t.Fatal(err)
	}
	if !a.showHistory {
		t.Fatal("the history dialog did not open")
	}
	for _, want := range []string{"下载历史", "一本书", "1 / 2", "部分 EPUB", "删除记录", "导出 EPUB"} {
		if !tt.HasText(want) {
			t.Errorf("history dialog missing %q; texts: %q", want, tt.Texts())
		}
	}
}

// TestPrimaryActionFollowsThePhase checks the footer's one filled button is
// named for the next step, and never offers to export a book it already
// exported: the run's actions live in the footer, and only one of them is
// filled at a time.
func TestPrimaryActionFollowsThePhase(t *testing.T) {
	a := testApp(t)
	a.session.catalog = &BookCatalog{Title: "一本书", SourceURL: "https://www.69shuba.com/book/1/", Chapters: []ChapterRef{
		{Title: "第一章", Order: 1}, {Title: "第二章", Order: 2},
	}}

	shown := func() string {
		tt := ui.NewTester(a.view, 1280, 820)
		for _, label := range []string{"开始下载", "暂停", "继续下载", "再导出一份"} {
			if _, ok := tt.Find(label); ok {
				return label
			}
		}
		return ""
	}

	a.session.setPhase(PhaseCatalogReady, "", "")
	if got := shown(); got != "开始下载" {
		t.Errorf("catalog ready action = %q, want 开始下载", got)
	}

	a.session.setPhase(PhaseDownloading, "", "")
	if got := shown(); got != "暂停" {
		t.Errorf("downloading action = %q, want 暂停", got)
	}

	a.session.chapters = []Chapter{{Title: "第一章", Order: 1}}
	a.session.setPhase(PhasePaused, "", "")
	if got := shown(); got != "继续下载" {
		t.Errorf("paused action = %q, want 继续下载", got)
	}

	a.session.setPhase(PhaseFinished, "", "")
	if got := shown(); got != "再导出一份" {
		t.Errorf("finished action = %q, want 再导出一份", got)
	}
}

// TestBrowserSearchKeepsThePanelOpen is the regression for a search that
// closed the panel before the user could solve the site's check.
func TestBrowserSearchKeepsThePanelOpen(t *testing.T) {
	a := testApp(t)

	a.session.searchThroughBrowser("武道")

	if !a.session.WantsPanel() {
		t.Error("the panel is not in front during a browser search")
	}
	if !a.panelVisible() {
		t.Error("the window would not draw the panel")
	}
	if a.session.Phase() != PhaseSearching {
		t.Errorf("phase = %v, want searching", a.session.Phase())
	}
}

// TestEmptySearchDoesNotOpenTheBrowser checks a site that simply has no such
// book is not treated as a blocked request.
func TestEmptySearchDoesNotOpenTheBrowser(t *testing.T) {
	a := testApp(t)
	a.session.setPhase(PhaseSearching, "", "")

	a.session.finishSearch(nil)

	if a.session.WantsPanel() {
		t.Error("the browser opened for an empty result")
	}
	if a.session.Phase() != PhaseIdle {
		t.Errorf("phase = %v, want idle", a.session.Phase())
	}
	if !strings.Contains(a.session.Message(), "没有找到") {
		t.Errorf("message = %q, want it to say nothing was found", a.session.Message())
	}
}

// TestBrowserSearchGivesUpWhenThePageNeverLoads is the regression for a search
// that sat on "处理中…" forever behind a Cloudflare check: the page never
// fired its load event, so nothing ever read the results.
func TestBrowserSearchGivesUpWhenThePageNeverLoads(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the browser search deadline")
	}
	a := testApp(t)
	a.session.searchThroughBrowser("极道天魔")
	if a.session.Phase() != PhaseSearching {
		t.Fatalf("phase = %v, want searching", a.session.Phase())
	}

	// The page never settles. The deadline has to end the search anyway.
	waitFor(t, func() bool { return a.session.Phase() == PhaseFailed }, browserSearchTimeout+10*time.Second)

	if !strings.Contains(a.session.Message(), "没有加载完") {
		t.Errorf("message = %q, want it to say the page did not load", a.session.Message())
	}
	if a.session.Busy() {
		t.Error("the session is still busy after the deadline")
	}
}

// TestFinishedSearchDoesNotCancelDownload is the regression for the shared
// cancel slot: finishing a search used to clear the download's cancellation,
// making Pause a no-op.
func TestFinishedSearchDoesNotCancelDownload(t *testing.T) {
	a := testApp(t)
	a.session.catalog = &BookCatalog{Title: "一本书", SourceURL: "https://www.69shuba.com/book/1/", Chapters: sampleRefs(3)}
	a.session.chapters = sampleChapters(1)
	a.session.next = 1
	ctx, cancel := context.WithCancel(context.Background())
	a.session.downloadCancel = cancel
	defer cancel()

	a.session.mu.Lock()
	a.session.searchCancel = func() {}
	a.session.mu.Unlock()
	a.session.setPhase(PhaseSearching, "", "")
	a.session.finishSearch([]SearchHit{{Title: "结果"}})
	a.session.setPhase(PhaseDownloading, "", "")

	a.session.pauseDownload()
	if ctx.Err() == nil {
		t.Fatal("finishing a search left the download uncancellable")
	}
	if a.session.Phase() != PhasePaused {
		t.Fatalf("phase = %v, want paused", a.session.Phase())
	}
}

// TestOldBrowserSearchResultIsIgnored checks that an old page load cannot
// replace the results of a newer search in the same phase.
func TestOldBrowserSearchResultIsIgnored(t *testing.T) {
	a := testApp(t)
	a.session.searchThroughBrowser("旧书")
	old := a.session.searchGeneration()
	a.session.searchThroughBrowser("新书")
	a.session.readSearchResults(old)
	if len(a.session.Hits()) != 0 {
		t.Fatal("an old browser search replaced the current results")
	}
	if a.session.Phase() != PhaseSearching {
		t.Fatalf("phase = %v, want the newer search to remain active", a.session.Phase())
	}
}

// TestPauseTakesEffectImmediately is the regression for a pause that stopped
// the download but left the window saying "暂停下载": the phase only changed
// when the download goroutine noticed the cancellation.
func TestPauseTakesEffectImmediately(t *testing.T) {
	a := testApp(t)
	a.session.catalog = &BookCatalog{
		Title:     "一本书",
		SourceURL: "https://www.69shuba.com/book/1/",
		Chapters:  sampleRefs(100),
	}
	a.session.chapters = sampleChapters(20)
	a.session.next = 20
	a.session.setPhase(PhaseDownloading, "", "")

	a.session.pauseDownload()

	if a.session.Phase() != PhasePaused {
		t.Fatalf("phase = %v, want paused the moment it was pressed", a.session.Phase())
	}
	if a.session.Busy() {
		t.Error("a paused session still reports itself busy")
	}
	if !a.session.CanResume() {
		t.Error("a paused run should offer to continue")
	}
	if !strings.Contains(a.session.Message(), "20 / 100") {
		t.Errorf("message = %q, want the kept count", a.session.Message())
	}
	// The record has to be on disk, so a quit right after a pause loses nothing.
	if a.history.Count() != 1 {
		t.Errorf("history records = %d, want the paused run saved", a.history.Count())
	}
	if got := a.history.List()[0].ProgressLabel(); got != "20 / 100" {
		t.Errorf("saved progress = %q, want 20 / 100", got)
	}
}

// TestPauseThenResumeContinuesFromTheKeptChapter checks the run picks up where
// the pause left it.
func TestPauseThenResumeContinuesFromTheKeptChapter(t *testing.T) {
	a := testApp(t)
	a.session.catalog = &BookCatalog{
		Title:     "一本书",
		SourceURL: "https://www.69shuba.com/book/1/",
		Chapters:  sampleRefs(100),
	}
	a.session.chapters = sampleChapters(20)
	a.session.next = 20
	a.session.setPhase(PhaseDownloading, "", "")

	a.session.pauseDownload()
	if !a.session.CanResume() {
		t.Fatal("a paused run cannot resume")
	}
	if a.session.Next() != 20 {
		t.Errorf("next = %d, want 20", a.session.Next())
	}
}

func TestMinimumWindowKeepsPrimaryControlsVisible(t *testing.T) {
	a := testApp(t)
	a.session.catalog = &BookCatalog{
		Title:  "苟在武道世界成圣之一个特别长的书名用来检查工具栏收缩",
		Author: "南山南", SourceURL: "https://www.69shuba.com/book/90028/",
		Chapters: sampleRefs(120),
	}
	a.session.chapters = sampleChapters(47)
	a.session.setPhase(PhasePaused, "已暂停", "")
	tt := ui.NewTester(a.view, 980, 620)
	for _, label := range []string{"历史", "更多", "继续下载"} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("%s is missing at the minimum window size", label)
		}
		// The window's controls live at its two edges: History and the menu
		// in the toolbar, the run's action in the footer.
		if r.X < 0 || r.Y < 0 || r.X+r.W > 980 || r.Y+r.H > 620 {
			t.Errorf("%s is clipped or outside the window: %+v", label, r)
		}
	}
}

// The browser panel carries one button, and it reads the page the user
// reached: the book they found by hand must not need the address field.
func TestBrowserPanelReadsThePageItShows(t *testing.T) {
	a := testApp(t)
	*a.session.Input() = "https://www.69shuba.com/book/90028/"
	a.session.catalog = &BookCatalog{
		Title:     "苟在武道世界成圣",
		Author:    "南山南",
		SourceURL: "https://www.69shuba.com/book/90028/",
		Chapters:  sampleRefs(3),
	}
	a.session.setPhase(PhaseCatalogReady, "目录已就绪，共 3 章。", "")
	a.showBrowser = true
	panel := a.panel.(*fakePanel)
	panel.mu.Lock()
	panel.loaded = true
	panel.title = "苟在武道世界成圣最新章节列表"
	panel.mu.Unlock()
	panel.page.setURL("https://www.69shuba.com/book/90028/")

	tt := ui.NewTester(a.view, 1280, 820)
	tt.Frame()
	if !tt.HasText("读取这个目录") {
		t.Fatalf("no read button; texts: %q", tt.Texts())
	}
	rect, ok := tt.Find("读取这个目录")
	if !ok {
		t.Fatal("the read button has no box")
	}
	// The button ends the panel's header row: it is inside the window and on
	// the right half, not floating over the page.
	if rect.X < 640 || rect.X+rect.W > 1280 {
		t.Errorf("button box = %+v, want it on the right of the window", rect)
	}

	// Pressing it reads the page the panel shows.
	page := &fakePage{}
	page.setHTML(`<html><head><meta property="og:novel:book_name" content="新书"/></head><body><ul><li><a href="/txt/90028/1">第一章</a></li></ul></body></html>`)
	page.setURL("https://www.69shuba.com/book/90028/")
	panel.page = page
	tt.ClickAt(rect.X+rect.W/2, rect.Y+rect.H/2)
	tt.Frame()
	if a.session.Phase() != PhaseParsing && a.session.Phase() != PhaseCatalogReady {
		t.Errorf("phase = %v after pressing read, want parsing", a.session.Phase())
	}
}

// A rate-limited run says how long until it continues by itself.
func TestTheRateLimitCountdownIsShown(t *testing.T) {
	a := testApp(t)
	a.session.catalog = &BookCatalog{
		Title:     "苟在武道世界成圣",
		Author:    "南山南",
		SourceURL: "https://www.69shuba.com/book/90028/",
		Chapters:  sampleRefs(3),
	}
	a.session.chapters = sampleChapters(1)
	a.session.next = 1
	a.session.setPhase(PhaseFailed, "下载中断。", "站点持续限流（HTTP 429）。")
	a.session.progress = &Progress{Completed: 1, Total: 3, CurrentTitle: "第二章"}
	a.session.autoResumeAt = time.Now().Add(27 * time.Second)

	tt := ui.NewTester(a.view, 1280, 820)
	tt.Frame()
	found := false
	for _, text := range tt.Texts() {
		if strings.Contains(text, "秒后自动继续") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("no countdown; texts: %q", tt.Texts())
	}
}

// The toolbar follows the window's width, not the pane's: at the default
// 1180pt window the controls keep their names, and only a genuinely narrow
// window drops them to icons.
func TestTheToolbarKeepsItsLabelsAtTheDefaultWidth(t *testing.T) {
	a := testApp(t)
	if panel, ok := a.panel.(*fakePanel); ok {
		panel.mu.Lock()
		panel.loaded = true
		panel.mu.Unlock()
	}
	for _, size := range []struct {
		w       int
		compact bool
	}{{1280, false}, {980, true}} {
		tt := ui.NewTester(a.view, size.w, 760)
		tt.Frame()
		rect, ok := tt.Find("历史")
		if !ok {
			t.Fatalf("at %dpt there is no history control", size.w)
		}
		// A compact control is its 28pt icon; a labelled one is wider.
		if got := rect.W < 40; got != size.compact {
			t.Errorf("at %dpt the history control is %vpt wide, compact = %v, want %v",
				size.w, rect.W, got, size.compact)
		}
	}
}

// While a request waits out a rate limit, the window counts it down instead
// of showing a spinner that looks stuck.
func TestARateLimitWaitIsCountedDown(t *testing.T) {
	a := testApp(t)
	a.session.catalog = &BookCatalog{
		Title: "苟在武道世界成圣", Author: "南山南",
		SourceURL: "https://www.69shuba.com/book/90028/", Chapters: sampleRefs(3),
	}
	a.session.setPhase(PhaseDownloading, "", "")
	a.session.progress = &Progress{Completed: 0, Total: 3, CurrentTitle: "第一章"}
	a.session.noteWait(8 * time.Second)

	tt := ui.NewTester(a.view, 1180, 760)
	tt.Frame()
	found := false
	for _, text := range tt.Texts() {
		if strings.Contains(text, "秒后") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("no wait countdown; texts: %q", tt.Texts())
	}
}

// The history sheet is as tall as what it holds: three records used to leave
// a field of white under the details.
func TestTheHistorySheetFitsItsContent(t *testing.T) {
	a := testApp(t)
	for i := 0; i < 3; i++ {
		id := "r" + itoa(i)
		a.historyList = append(a.historyList, HistorySummary{
			ID: id, Title: "第" + itoa(i) + "本", Author: "作者",
			SourceURL: "https://www.69shuba.com/book/1/", TotalChapters: 10, Downloaded: 10,
			CreatedAt: time.Now(), UpdatedAt: time.Now(),
		})
	}
	a.selectedID = "r0"
	a.showHistory = true

	tt := ui.NewTester(a.view, 1180, 760)
	tt.Frame()
	message, ok := tt.Find("此记录保存了完整下载内容，你可以直接再次导出文件。")
	if !ok {
		t.Fatalf("no detail message; texts: %q", tt.Texts())
	}
	footer, ok := tt.Find("关闭")
	if !ok {
		t.Fatal("no close button")
	}
	// A divider, its gaps and the footer's own height sit between them; a
	// stretched sheet leaves hundreds of points instead.
	if gap := footer.Y - (message.Y + message.H); gap > 80 {
		t.Errorf("%.0fpt of empty space under the details, want it to fit its content", gap)
	}
}

// TestTheHistoryListHugsItsRows checks the record column ends with its last
// row: the panel used to stretch to the row's height, so two records sat on
// a tall grey plate with a blank half under them.
func TestTheHistoryListHugsItsRows(t *testing.T) {
	a := testApp(t)
	for i := 0; i < 2; i++ {
		a.historyList = append(a.historyList, HistorySummary{
			ID: "r" + itoa(i), Title: "第" + itoa(i) + "本", Author: "作者",
			SourceURL: "https://www.69shuba.com/book/1/", TotalChapters: 10, Downloaded: 10,
			CreatedAt: time.Now(), UpdatedAt: time.Now(),
		})
	}
	a.selectedID = "r0"
	a.showHistory = true

	tt := ui.NewTester(a.view, 1280, 820)
	tt.Frame()
	row, ok := tt.Find("第1本")
	if !ok {
		t.Fatalf("no history row; texts: %q", tt.Texts())
	}
	// The panel's padding below the last row is 4pt plus its corner, so a
	// point 24pt under the row is already past the surface.
	r, g, b, _ := tt.Image().At(int(row.X+10), int(row.Y+row.H+24)).RGBA()
	if r>>8 == 0xf2 && g>>8 == 0xf2 && b>>8 == 0xf7 {
		t.Fatal("the record column still paints the fill surface past its last row")
	}
}
