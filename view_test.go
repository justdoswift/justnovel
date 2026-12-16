package main

import (
	"context"
	"errors"
	"fmt"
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

	// The first screen has to say what to do: the one headline above the field
	// does it, and the field's own placeholder names what goes in it. The bar
	// above names nothing, because the page below is already the app being
	// introduced.
	for _, want := range []string{"下载一本新书", "下载地址或书名"} {
		if !tt.HasText(want) {
			t.Errorf("window does not show %q; texts: %q", want, tt.Texts())
		}
	}
	// The instruction line under the headline is gone: the field's placeholder
	// already says what goes in it.
	if tt.HasText("粘贴书籍页或目录页地址。") {
		t.Errorf("the shelf still carries the instruction line; texts: %q", tt.Texts())
	}
	for _, unwanted := range []string{"书库", "下载网络小说为 EPUB"} {
		if tt.HasText(unwanted) {
			t.Errorf("the library bar still says %q", unwanted)
		}
	}
	if *a.session.Input() != "" {
		t.Errorf("input = %q, want it empty", *a.session.Input())
	}
}

// A long recent-download list scrolls inside the window instead of being cut
// off at the bottom edge.
func TestTheRecentListScrollsWhenThereAreManyBooks(t *testing.T) {
	a := testApp(t)
	for i := 0; i < 24; i++ {
		rec := HistoryRecord{
			Title:         fmt.Sprintf("第%d本下载记录", i+1),
			Author:        "作者",
			SourceURL:     fmt.Sprintf("https://www.69shuba.com/book/%d/", 100+i),
			TotalChapters: 100,
			Chapters:      sampleChapters(1),
			CreatedAt:     time.Now(),
			UpdatedAt:     time.Now(),
		}
		if _, err := a.history.Save(rec); err != nil {
			t.Fatal(err)
		}
	}
	records := a.history.List()
	bottom := records[len(records)-1].Title

	tt := ui.NewTester(a.view, 1280, 820)
	tt.Frame()
	before, ok := tt.Find(bottom)
	if !ok {
		t.Fatalf("bottom record %q is not laid out; texts: %q", bottom, tt.Texts())
	}
	if before.Y < 700 {
		t.Fatalf("bottom record starts at %.0f, want it below the visible list", before.Y)
	}

	tt.Scroll(640, 500, 0, 1200)
	tt.Frame()
	after, ok := tt.Find(bottom)
	if !ok {
		t.Fatalf("bottom record %q disappeared after scrolling; texts: %q", bottom, tt.Texts())
	}
	if after.Y >= before.Y {
		t.Fatalf("bottom record stayed at %.0f after scrolling, want it moved up", after.Y)
	}
	if after.Y+after.H > 820 {
		t.Errorf("bottom record ends at %.0f after scrolling, still below the window", after.Y+after.H)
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

// TestDeletingCurrentDownloadRecordFromMenu checks the open book's more menu
// can remove its saved record, after confirmation, and leaves the book screen.
func TestDeletingCurrentDownloadRecordFromMenu(t *testing.T) {
	a := testApp(t)
	record := HistoryRecord{
		Title: "一本书", Author: "作者", SourceURL: "https://www.69shuba.com/book/1/",
		TotalChapters: 2,
		Chapters:      []Chapter{{Title: "第一章", Order: 1, PlainText: "正文"}},
		Catalog: []ChapterRef{
			{Title: "第一章", Order: 1},
			{Title: "第二章", Order: 2},
		},
		ReadChapters: 1,
		Unfinished:   true,
		Source:       SourceShuba69,
	}
	if _, err := a.history.Save(record); err != nil {
		t.Fatal(err)
	}
	a.openRecord(a.history.List()[0])

	tt := ui.NewTester(a.view, 1280, 820)
	tt.Frame()
	if err := tt.Click("更多"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("删除下载记录"); err != nil {
		t.Fatal(err)
	}
	if !a.pendingDelete || !a.pendingDeleteCurrent {
		t.Fatal("the menu delete did not ask for confirmation")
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
	if a.session.Catalog() != nil || a.session.Phase() != PhaseIdle {
		t.Fatalf("after deleting the record the window should return to the shelf; phase = %v", a.session.Phase())
	}
}

// hasLabel reports whether the window shows an element labeled or showing
// label, whole: Find matches exactly, unlike HasText, which would also match
// the empty screen's "打开浏览器".
func hasLabel(tt *ui.Tester, label string) bool {
	_, ok := tt.Find(label)
	return ok
}

// TestTheBrowserControlTogglesTheBrowserWindow checks the window's one control
// for the site's page opens and puts away the browser's own window.
//
// The page is not drawn in this window any more, so the control is always
// there: it is the way back to a page a search left open behind the app.
func TestTheBrowserControlTogglesTheBrowserWindow(t *testing.T) {
	a := testApp(t)
	panel := a.panel.(*fakePanel)
	// The shelf has no browser control; a book's screen does, because a page a
	// search left behind has to be reachable from the work it belongs to.
	a.session.catalog = &BookCatalog{
		Title: "一本书", SourceURL: "https://www.69shuba.com/book/1/",
		Chapters: sampleRefs(20),
	}
	a.session.setPhase(PhaseCatalogReady, "目录已就绪。", "")

	tt := ui.NewTester(a.view, 1280, 820)
	if !hasLabel(tt, "浏览器") {
		t.Fatalf("the browser control is missing; texts: %q", tt.Texts())
	}

	// It opens the browser's window.
	rect, ok := tt.Find("浏览器")
	if !ok {
		t.Fatal("the browser control has no box")
	}
	tt.ClickAt(rect.X+rect.W/2, rect.Y+rect.H/2)
	tt.Frame()
	if !panel.BrowserVisible() {
		t.Fatal("pressing the control did not show the browser window")
	}

	// And puts it away again, without losing the page.
	tt = ui.NewTester(a.view, 1280, 820)
	if !hasLabel(tt, "收起浏览器") {
		t.Fatalf("the control does not offer to put the browser away; texts: %q", tt.Texts())
	}
	rect, _ = tt.Find("收起浏览器")
	tt.ClickAt(rect.X+rect.W/2, rect.Y+rect.H/2)
	tt.Frame()
	if panel.BrowserVisible() {
		t.Fatal("pressing the control again did not put the browser away")
	}
}

// The book's chapters live in the main screen once downloaded: ticking a row
// keeps its text but leaves it out of the export, editing reveals the per-row
// delete, and deleting drops the text.
func TestChapterListEditsInTheBookScreen(t *testing.T) {
	a := testApp(t)
	a.session.catalog = &BookCatalog{Title: "一本书", Author: "作者", SourceURL: "https://www.69shuba.com/book/1/", Chapters: []ChapterRef{
		{Title: "第一章", Order: 1}, {Title: "第二章", Order: 2},
	}}
	a.session.chapters = []Chapter{
		{Title: "第一章", Order: 1, PlainText: "第一章正文。", TookMs: 1200},
		{Title: "第二章", Order: 2, PlainText: "第二章正文。", TookMs: 850},
	}
	a.session.setPhase(PhaseFinished, "完成", "")
	a.session.logf(LogInfo, "打开目录页", "https://www.69shuba.com/book/1/")

	tt := ui.NewTester(a.view, 1280, 820)
	tt.Frame()
	for _, want := range []string{"章节", "导出 2 / 2 章", "第一章", "1200 ms", "850 ms"} {
		if !tt.HasText(want) {
			t.Errorf("chapter list missing %q; texts: %q", want, tt.Texts())
		}
	}
	for _, unwanted := range []string{"运行日志", "打开目录页"} {
		if tt.HasText(unwanted) {
			t.Errorf("chapter page still shows a separate log %q; texts: %q", unwanted, tt.Texts())
		}
	}
	// Outside edit mode the list is for reading: no ticks and no delete.
	if tt.HasText("导出 第一章") || tt.HasText("删掉 第一章") {
		t.Errorf("non-edit mode shows edit controls; texts: %q", tt.Texts())
	}
	titleBefore, ok := tt.Find("第一章")
	if !ok {
		t.Fatal("no first chapter title")
	}
	if heading, ok := tt.Find("章节"); !ok {
		t.Fatal("no chapter heading")
	} else if abs32(titleBefore.X-heading.X) > 0.5 {
		t.Errorf("chapter title starts at %.1f, heading at %.1f; want the same left edge", titleBefore.X, heading.X)
	}
	timeBefore, ok := tt.Find("1200 ms")
	if !ok {
		t.Fatal("no elapsed time for chapter 1")
	}
	otherTime, _ := tt.Find("850 ms")

	// Clicking the row opens the chapter's text; the text stays untouched.
	if err := tt.Click("查看 第一章"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.readerOpen {
		t.Fatal("clicking a chapter did not open its text")
	}
	if !tt.HasText("第一章正文。") || !tt.HasText("第 1 章 · 耗时 1200 ms") {
		t.Errorf("reader does not show the chapter and its time; texts: %q", tt.Texts())
	}
	if err := tt.Click("关闭"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.readerOpen {
		t.Error("the reader stayed open after 关闭")
	}

	// Edit mode adds the tick and delete action without moving the title or
	// the time: both controls own fixed slots in the row.
	tt = ui.NewTester(a.view, 1280, 820)
	tt.Frame()
	if err := tt.Click("编辑"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !a.chapterEditing {
		t.Fatal("编辑 did not enter edit mode")
	}
	for _, want := range []string{"导出 第一章", "删掉 第一章", "导出 第二章", "删掉 第二章"} {
		if !tt.HasText(want) {
			t.Errorf("edit mode missing %q; texts: %q", want, tt.Texts())
		}
	}
	titleAfter, ok := tt.Find("第一章")
	if !ok {
		t.Fatal("no first chapter title in edit mode")
	}
	timeAfter, ok := tt.Find("1200 ms")
	if !ok {
		t.Fatal("no elapsed time in edit mode")
	}
	if abs32(titleAfter.X-titleBefore.X) > 0.5 || abs32(titleAfter.Y-titleBefore.Y) > 0.5 {
		t.Errorf("title moved between modes: %+v -> %+v", titleBefore, titleAfter)
	}
	if abs32(timeAfter.X-timeBefore.X) > 0.5 || abs32(timeAfter.Y-timeBefore.Y) > 0.5 {
		t.Errorf("elapsed time moved between modes: %+v -> %+v", timeBefore, timeAfter)
	}
	if abs32((timeAfter.X+timeAfter.W)-(otherTime.X+otherTime.W)) > 0.5 {
		t.Errorf("elapsed-time column is not right aligned: %+v vs %+v", timeAfter, otherTime)
	}
	if del, ok := tt.Find("删掉 第一章"); !ok {
		t.Fatal("no delete action for chapter 1")
	} else if del.X < timeAfter.X+timeAfter.W {
		t.Errorf("delete action at %.1f overlaps or precedes the time ending at %.1f", del.X, timeAfter.X+timeAfter.W)
	}

	// Unchecking the first chapter leaves the text in the book.
	if err := tt.Click("导出 第一章"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.readerOpen {
		t.Error("ticking the export box opened the reader too")
	}
	if kept := len(a.session.Chapters()); kept != 2 {
		t.Fatalf("unchecking dropped a chapter: %d left", kept)
	}
	if excluded := a.session.Excluded(); !excluded[1] {
		t.Error("the first chapter is not left out of the export")
	}
	if !tt.HasText("导出 1 / 2 章") {
		t.Errorf("the count did not follow the tick; texts: %q", tt.Texts())
	}

	// Deleting drops the text and stays in edit mode for the next row.
	if err := tt.Click("删掉 第一章"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.readerOpen {
		t.Error("pressing delete opened the reader")
	}
	if kept := a.session.Chapters(); len(kept) != 1 || kept[0].Order != 2 {
		t.Fatalf("chapters after delete = %v, want the second only", kept)
	}

	// Leaving edit mode hides both controls again.
	if err := tt.Click("完成"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if tt.HasText("导出 第二章") || tt.HasText("删掉 第二章") {
		t.Errorf("leaving edit mode kept its controls; texts: %q", tt.Texts())
	}

	// Once chapters exist the page is one chapter list; it does not grow a
	// second log list beneath it.
	if tt.HasText("运行日志") || tt.HasText("打开目录页") {
		t.Errorf("the chapter page grew a second log list; texts: %q", tt.Texts())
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
	for _, want := range []string{"导出设置", "EPUB", "作者", "正文字体", "首页说明", "封面", "取消", "将导出 1 章"} {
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
	for _, record := range []HistoryRecord{
		{
			ID: "a", Title: "一本书", Author: "作者", SourceURL: "https://www.69shuba.com/book/1/",
			TotalChapters: 2, Chapters: []Chapter{{Title: "第一章", Order: 1}},
		},
		{
			ID: "b", Title: "另一本书", Author: "作者", SourceURL: "https://www.69shuba.com/book/2/",
			TotalChapters: 2, Chapters: []Chapter{{Title: "第一章", Order: 1}},
		},
	} {
		if _, err := a.history.Save(record); err != nil {
			t.Fatal(err)
		}
	}

	tt := ui.NewTester(a.view, 1280, 820)
	if err := tt.Click("历史"); err != nil {
		t.Fatal(err)
	}
	if !a.showHistory {
		t.Fatal("the history dialog did not open")
	}
	for _, want := range []string{"下载历史", "一本书", "1 / 2", "部分 EPUB", "删除记录", "打开记录"} {
		if !tt.HasText(want) {
			t.Errorf("history dialog missing %q; texts: %q", want, tt.Texts())
		}
	}

	// A click on a row only switches the sheet to that record: the sheet
	// stays up and the window behind it keeps what it was showing.
	before := a.session.Catalog()
	if err := tt.Click("一本书"); err != nil {
		t.Fatal(err)
	}
	if !a.showHistory {
		t.Error("clicking a row closed the sheet; only 打开记录 should")
	}
	if a.selectedID != "a" {
		t.Errorf("selected record = %q, want the clicked one", a.selectedID)
	}
	if a.session.Catalog() != before {
		t.Error("clicking a row opened the record instead of only choosing it")
	}

	// The footer's button is what opens it: the sheet leaves, and the window
	// comes back to that download.
	if err := tt.Click("打开记录"); err != nil {
		t.Fatal(err)
	}
	if a.showHistory {
		t.Error("the sheet stayed up over the download it opened")
	}
	if got := a.session.Catalog(); got == nil || got.Title != "一本书" {
		t.Errorf("the window is not on the chosen record: %+v", got)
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

// TestAPlainSearchDoesNotFlashTheBrowser is the regression for the window that
// jumped to the site's page and straight back on the first search of a book:
// every search counted as a browser search while the plain one in flight
// brought the page forward and the answer then took it away.
func TestAPlainSearchDoesNotFlashTheBrowser(t *testing.T) {
	a := testApp(t)
	*a.session.Input() = "极道天魔"

	a.session.search()

	if a.session.Phase() != PhaseSearching {
		t.Fatalf("phase = %v, want searching", a.session.Phase())
	}
	if a.session.WantsPanel() {
		t.Error("a plain search brought the site's page forward")
	}
	if a.browserOpen() {
		t.Error("the browser window opened during a plain search")
	}
	// The plain search then finds nothing, which is what the test cannot wait
	// for: the network is not reachable from it.
	a.session.cancelSearch()
	if a.session.WantsPanel() {
		t.Error("the page is still wanted after the search ended")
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
	if a.session.Phase() != PhaseSearching {
		t.Errorf("phase = %v, want searching", a.session.Phase())
	}
}

// TestBrowserSearchShowsTheSiteWindow guards the first search of a session: the
// search runs in the site's own window, so that window has to come forward.
// Left in the background it looked like the app had hung, and the page it
// loaded in the meantime passed the check, so the second try answered over
// plain HTTP and the first looked as if it had failed.
func TestBrowserSearchShowsTheSiteWindow(t *testing.T) {
	a := testApp(t)
	panel, ok := a.panel.(*fakePanel)
	if !ok {
		t.Fatalf("panel = %T, want the scripted one", a.panel)
	}
	if panel.BrowserVisible() {
		t.Fatal("the site's window is up before anything asked for it")
	}

	a.session.searchThroughBrowser("极道天魔")

	if !panel.BrowserVisible() {
		t.Error("the site's window stayed in the background during a browser search")
	}

	// Once the results are the app's own list, the site's window steps back
	// instead of covering that list.
	panel.page.setHTML(`<table><tr><td><a href="/book/1/">极道天魔</a></td><td>x</td><td>滚开</td></tr></table>`)
	panel.page.finishLoad()
	if panel.BrowserVisible() {
		t.Error("the site's window stayed in front over the results it produced")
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

// The library with nothing open has no footer: a bar carrying only a rule and
// a notice under the page read as a stray strip. A book's screen keeps its bar,
// which is where the way back and the run's actions live.
func TestTheLibraryHasNoFooter(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.view, 1180, 760)
	tt.Frame()
	for _, text := range tt.Texts() {
		if strings.Contains(text, "只抓取") || strings.Contains(text, "有权访问") {
			t.Errorf("the library still carries a footer notice: %q", text)
		}
	}
	if _, ok := tt.Find("返回"); ok {
		t.Error("the library offers a way back with nothing behind it")
	}

	// A book's screen has both: the way back at the corner and its action.
	a.session.catalog = &BookCatalog{
		Title: "一本书", SourceURL: "https://www.69shuba.com/book/1/",
		Chapters: sampleRefs(20),
	}
	a.session.setPhase(PhaseCatalogReady, "目录已就绪。", "")
	tt2 := ui.NewTester(a.view, 1180, 760)
	tt2.Frame()
	if _, ok := tt2.Find("返回"); !ok {
		t.Error("the book's screen has no way back")
	}
	if _, ok := tt2.Find("开始下载"); !ok {
		t.Error("the book's screen has no footer action")
	}
}

// The catalog screen names the book's newest chapter, so the person can tell
// at a glance how far the source has got before starting the run.
func TestTheCatalogScreenShowsTheLatestChapter(t *testing.T) {
	a := testApp(t)
	a.session.catalog = &BookCatalog{
		Title: "一本书", SourceURL: "https://www.69shuba.com/book/1/",
		Chapters: []ChapterRef{
			{Title: "第1章 开始", Order: 1},
			{Title: "第3章 终章", Order: 3},
			{Title: "第2章 继续", Order: 2},
		},
	}
	a.session.setPhase(PhaseCatalogReady, "目录已就绪，共 3 章。", "")
	tt := ui.NewTester(a.view, 1180, 760)
	tt.Frame()
	if !tt.HasText("最新一章") || !tt.HasText("第3章 终章") {
		t.Fatalf("catalog screen does not name the latest chapter; texts: %q", tt.Texts())
	}
	if tt.HasText("目录已就绪，共 3 章。") {
		t.Errorf("catalog screen repeats the count instead of naming the latest chapter; texts: %q", tt.Texts())
	}

	// With an empty catalog there is no latest chapter to name, so the
	// screen still says what happened.
	a.session.catalog.Chapters = nil
	a.session.setPhase(PhaseCatalogReady, "这个目录是空的。", "")
	tt2 := ui.NewTester(a.view, 1180, 760)
	tt2.Frame()
	if !tt2.HasText("这个目录是空的。") {
		t.Errorf("empty catalog screen lost its message; texts: %q", tt2.Texts())
	}
}

// The library says what to do next and nothing about a run it no longer
// shows: a failure that arrives after the way back must not paint the empty
// page red, and the page keeps no footer to carry it.
func TestTheLibraryKeepsNoNoticeFromAFinishedRun(t *testing.T) {
	a := testApp(t)
	catalog := BookCatalog{
		Title:     "一本书",
		SourceURL: "https://www.69shuba.com/book/1/",
		Chapters:  sampleRefs(100),
	}
	a.session.catalog = &catalog
	a.session.chapters = sampleChapters(20)
	a.session.next = 20
	a.session.setPhase(PhaseDownloading, "", "")

	// The way back pauses the run and clears the book from the window.
	a.session.Back()

	// A worker's answer lands after that, as one that was already in flight
	// does, and names the failure it found.
	a.session.failDownload(errors.New("站点持续限流（HTTP 429）。"),
		sampleChapters(20), 20, TransportSession, catalog, "")

	tt := ui.NewTester(a.view, 1180, 760)
	tt.Frame()
	for _, text := range tt.Texts() {
		if strings.Contains(text, "下载中断") {
			t.Errorf("the library still reports a run it does not show: %q", text)
		}
	}
	if got := a.session.Phase(); got != PhaseIdle {
		t.Errorf("phase = %v, want the shelf left idle", got)
	}
}

// The record reads newest first: the chapter that just landed is the top line,
// not the one at the foot of three hundred rows of history.
func TestTheRecordReadsNewestFirst(t *testing.T) {
	a := testApp(t)
	a.session.catalog = &BookCatalog{
		Title:     "一本书",
		SourceURL: "https://www.69shuba.com/book/1/",
		Chapters:  sampleRefs(100),
	}
	for i := 0; i < 20; i++ {
		a.session.logChapterLocked(i+1, fmt.Sprintf("第%d章", i+1), TransportSession, 0)
	}
	a.session.setPhase(PhaseDownloading, "", "")

	tt := ui.NewTester(a.view, 1180, 760)
	tt.Frame()

	last, ok := tt.Find("第20章")
	if !ok {
		t.Fatalf("the newest chapter is not on screen; texts: %q", tt.Texts())
	}
	first, ok := tt.Find("第19章")
	if !ok {
		t.Fatalf("the chapter below the newest is not on screen; texts: %q", tt.Texts())
	}
	if last.Y > first.Y {
		t.Errorf("the newest line sits at y=%.0f, below the older one at y=%.0f", last.Y, first.Y)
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

// The browser window carries one button, and it reads the page the person
// reached: the book they found by hand must not need the address field.
func TestTheBrowserReadsThePageItShows(t *testing.T) {
	a := testApp(t)
	*a.session.Input() = "https://www.69shuba.com/book/90028/"
	panel := a.panel.(*fakePanel)
	panel.mu.Lock()
	panel.loaded = true
	panel.title = "苟在武道世界成圣最新章节列表"
	panel.mu.Unlock()
	panel.page.setURL("https://www.69shuba.com/book/90028/")

	b := &browserWindow{}
	b.setRead(
		func() { a.session.ReadPanelPage() },
		func() (PanelState, bool) { return panel.State(), a.session.CanReadPanelPage() },
		func() {},
	)

	tt := ui.NewTester(b.draw, 1100, 820)
	tt.Frame()
	if !tt.HasText("读取这个目录") {
		t.Fatalf("no read button; texts: %q", tt.Texts())
	}
	rect, ok := tt.Find("读取这个目录")
	if !ok {
		t.Fatal("the read button has no box")
	}
	// The button ends the header row: it is on the right of the window, not
	// floating over the page.
	if rect.X < 550 || rect.X+rect.W > 1100 {
		t.Errorf("button box = %+v, want it on the right of the window", rect)
	}

	// Pressing it reads the page the browser shows.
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

// A quit closes every window, and the browser's close is how the app gets past
// it. Intercepting that close cancelled the quit: the app's window was already
// gone and the process stayed, with nothing on screen.
func TestTheBrowserLetsAQuitCloseIt(t *testing.T) {
	b := &browserWindow{}

	if b.letsCloseGo() {
		t.Error("closing the browser window on its own would go through, want it put away")
	}

	b.noteQuit()
	if !b.letsCloseGo() {
		t.Error("the browser window kept a quit from closing it")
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

// The toolbar's controls are one set: every one of them is the same square of
// icon, at any window width, and the name follows the pointer rather than
// sitting on the bar. Sizing them by a label made three controls of two
// widths, and an icon carrying a word next to one that did not.
func TestTheToolbarControlsAreOneShape(t *testing.T) {
	a := testApp(t)
	if panel, ok := a.panel.(*fakePanel); ok {
		panel.mu.Lock()
		panel.loaded = true
		panel.mu.Unlock()
	}
	// A book screen carries all three: the way to the browser, the history and
	// the fold of secondary actions.
	a.session.catalog = &BookCatalog{
		Title: "一本书", SourceURL: "https://www.69shuba.com/book/1/",
		Chapters: sampleRefs(20),
	}
	a.session.chapters = sampleChapters(2)
	a.session.setPhase(PhasePaused, "已暂停", "")
	for _, width := range []int{1280, 980} {
		tt := ui.NewTester(a.view, width, 760)
		tt.Frame()
		widths := map[string]float32{}
		for _, label := range []string{"历史", "更多", "浏览器"} {
			rect, ok := tt.Find(label)
			if !ok {
				t.Fatalf("at %dpt there is no %s control", width, label)
			}
			widths[label] = rect.W
		}
		for label, got := range widths {
			if got < 27 || got > 29 {
				t.Errorf("at %dpt the %s control is %.0fpt wide, want one 28pt icon square",
					width, label, got)
			}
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
	message, ok := tt.Find("打开后可以挑章节或再次导出，也可以在原位置重新读一遍。")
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

// A running download keeps the same chapter list, with each finished chapter's
// time at the right. It does not swap to the log table when the person resumes.
func TestChapterListStaysWhileDownloading(t *testing.T) {
	a := testApp(t)
	a.session.catalog = &BookCatalog{
		Title: "一本书", Author: "作者", SourceURL: "https://www.69shuba.com/book/1/",
		Chapters: sampleRefs(5),
	}
	a.session.chapters = []Chapter{
		{Title: "第一章", Order: 1, PlainText: "正文一", TookMs: 1200},
		{Title: "第二章", Order: 2, PlainText: "正文二", TookMs: 850},
	}
	a.session.next = 2
	a.session.setPhase(PhaseDownloading, "", "")
	a.session.logf(LogInfo, "继续下载", "从第 3 章开始，已有 2 章")

	tt := ui.NewTester(a.view, 1280, 820)
	tt.Frame()
	for _, want := range []string{"第一章", "第二章", "1200 ms", "850 ms", "导出 2 / 2 章"} {
		if !tt.HasText(want) {
			t.Errorf("downloading chapter page missing %q; texts: %q", want, tt.Texts())
		}
	}
	if tt.HasText("继续下载") || tt.HasText("运行日志") {
		t.Errorf("the downloading chapter page fell back to a log view; texts: %q", tt.Texts())
	}
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
