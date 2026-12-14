package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Opening a saved record looks at the book as it was left: its catalog, its
// chapters and its own settings come back paused, and carrying it on is the
// person's next move, not something that starts by itself.
func TestOpeningARecordBringsTheBookBackPaused(t *testing.T) {
	useTempDownloads(t)
	history := NewHistory(t.TempDir() + "/history")
	source := SourceFor(SourceShuba69)
	session := NewSession(nil, newFakePanel(&fakePage{}, source), history, source)
	a := newApp(session, nil, history)

	settings := ExportSettings{
		Title: "一本书", Author: "某人", SourceURL: "https://www.69shuba.com/book/1/",
		Total: 6, BodyFont: FontSystem, Format: FormatTXT, Excluded: []int{2},
	}
	catalog := BookCatalog{Title: settings.Title, Author: settings.Author,
		SourceURL: settings.SourceURL, Chapters: sampleRefs(6)}
	history.Save(HistoryRecord{
		ID: "rec", Title: settings.Title, Author: settings.Author,
		SourceURL: settings.SourceURL, TotalChapters: 6, Settings: settings,
		Chapters: sampleChapters(3), ReadChapters: 3, Unfinished: true,
		Catalog: catalog.Chapters, Source: SourceShuba69,
	})

	a.openRecord(history.List()[0])
	if got := session.Phase(); got != PhasePaused {
		t.Fatalf("phase = %v, want paused", got)
	}
	if kept := len(session.Chapters()); kept != 3 {
		t.Errorf("kept %d chapters, want 3", kept)
	}
	if session.Catalog() == nil || len(session.Catalog().Chapters) != 6 {
		t.Errorf("the catalog did not come back: %+v", session.Catalog())
	}
	if !session.CanResume() {
		t.Error("the opened record offers no way to carry on")
	}
	if got := session.Catalog().Settings().Format; got != FormatTXT {
		t.Errorf("format = %q, want txt", got)
	}
	if got := session.Catalog().Settings().Excluded; len(got) != 1 || got[0] != 2 {
		t.Errorf("excluded = %v, want [2]", got)
	}

	// The export leaves the excluded chapter out and keeps the rest.
	session.beginExport(session.Catalog().Settings(), session.Chapters(), "rec", false)
	waitFor(t, func() bool { return session.Phase() == PhaseFinished })
	data, err := os.ReadFile(session.LastSaved())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "第2章") {
		t.Errorf("the excluded chapter is in the export:\n%s", data)
	}
	if !strings.Contains(string(data), "第1章") {
		t.Errorf("the export lost its first chapter:\n%s", data)
	}
}

// Leaving every chapter out is refused rather than written as an empty file.
func TestAnExportWithNoChosenChapterIsRefused(t *testing.T) {
	a := testApp(t)
	a.session.catalog = &BookCatalog{
		Title: "一本书", SourceURL: "https://www.69shuba.com/book/1/",
		Chapters: sampleRefs(3),
	}
	a.session.chapters = sampleChapters(3)

	settings := a.session.catalog.Settings()
	settings.Excluded = []int{1, 2, 3}
	a.session.beginExport(settings, a.session.chapters, "", false)

	if got := a.session.Phase(); got != PhaseFailed {
		t.Fatalf("phase = %v, want failed", got)
	}
	if !strings.Contains(a.session.Message(), "没有") {
		t.Errorf("message = %q", a.session.Message())
	}
}

// Unchecking a chapter keeps its text and leaves it out of the export; only a
// deliberate delete takes the words away. Both are the book's, so the next
// export of the same book behaves the same.
func TestAChapterCanBeLeftOutWithoutDeletingIt(t *testing.T) {
	a := testApp(t)
	a.session.catalog = &BookCatalog{
		Title: "一本书", SourceURL: "https://www.69shuba.com/book/1/",
		Chapters: sampleRefs(3),
	}
	a.session.chapters = sampleChapters(3)

	a.session.toggleChapter(2)
	if kept := len(a.session.Chapters()); kept != 3 {
		t.Fatalf("unchecking dropped a chapter: %d left", kept)
	}
	if !a.session.Excluded()[2] {
		t.Fatal("the chapter is still in the export")
	}

	settings := a.session.catalog.Settings()
	settings.Format = FormatTXT
	a.session.beginExport(settings, a.session.chapters, "", false)
	waitFor(t, func() bool { return a.session.Phase() == PhaseFinished })
	data, err := os.ReadFile(a.session.LastSaved())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "第2章") {
		t.Errorf("the unchecked chapter is in the export:\n%s", data)
	}

	// Deleting is the other thing: the text goes, and the book remembers it is
	// gone so the export never lists a chapter it does not hold.
	a.session.removeChapter(1)
	if kept := len(a.session.Chapters()); kept != 2 {
		t.Errorf("after deleting one, %d chapters are left, want 2", kept)
	}
	if !a.session.Excluded()[1] {
		t.Error("the deleted chapter is still listed for export")
	}
}

// The history sheet opens a record the same way the shelf does: the window
// comes back to that download, with its progress, its log and its chapters,
// not a summary that can only export. This is the whole point of the sheet:
// switching between the downloads that were made.
func TestTheHistorySheetSwitchesBackToTheDownload(t *testing.T) {
	a := testApp(t)
	settings := ExportSettings{
		Title: "一本书", Author: "某人", SourceURL: "https://www.69shuba.com/book/1/",
		Total: 6, BodyFont: FontSystem,
	}
	catalog := BookCatalog{Title: settings.Title, Author: settings.Author,
		SourceURL: settings.SourceURL, Chapters: sampleRefs(6)}
	if _, err := a.history.Save(HistoryRecord{
		ID: "rec", Title: settings.Title, Author: settings.Author,
		SourceURL: settings.SourceURL, TotalChapters: 6, Settings: settings,
		Chapters: sampleChapters(3), ReadChapters: 3, Unfinished: true,
		Catalog: catalog.Chapters, Source: SourceShuba69,
	}); err != nil {
		t.Fatal(err)
	}

	a.openHistory()
	a.openRecord(a.history.List()[0])

	if a.showHistory {
		t.Error("the sheet stayed up over the download it opened")
	}
	if got := a.session.Phase(); got != PhasePaused {
		t.Fatalf("phase = %v, want paused at the chapter the run reached", got)
	}
	if got := a.session.Catalog(); got == nil || got.Title != settings.Title {
		t.Fatalf("the window is not on the record's book: %+v", got)
	}
	if kept := len(a.session.Chapters()); kept != 3 {
		t.Errorf("kept %d chapters, want the 3 the record held", kept)
	}
	if !a.session.CanResume() {
		t.Error("the opened download offers no way to carry on")
	}
	if log := a.session.Log(); len(log) == 0 {
		t.Error("the opened download has no log")
	}
}

// A run in flight keeps the window: opening another record over it would
// throw away the chapters it is reading, so the sheet says so and stays up.
func TestTheHistorySheetLeavesARunningDownloadAlone(t *testing.T) {
	a := testApp(t)
	if _, err := a.history.Save(HistoryRecord{
		ID: "rec", Title: "另一本", TotalChapters: 2,
		Settings: ExportSettings{Title: "另一本", SourceURL: "https://www.69shuba.com/book/2/"},
		Chapters: sampleChapters(2), Source: SourceShuba69,
	}); err != nil {
		t.Fatal(err)
	}
	running := BookCatalog{Title: "正在下的书", SourceURL: "https://www.69shuba.com/book/3/",
		Chapters: sampleRefs(2)}
	a.session.catalog = &running
	a.session.chapters = sampleChapters(1)
	a.session.setPhase(PhaseDownloading, "", "")

	a.openHistory()
	a.openRecord(a.history.List()[0])

	if !a.showHistory {
		t.Error("the sheet closed over a run in flight")
	}
	if a.historyError == "" {
		t.Error("the sheet did not say why it stayed")
	}
	if got := a.session.Catalog(); got == nil || got.Title != running.Title {
		t.Errorf("the running download was replaced: %+v", got)
	}
}

// Revealing a saved book has to work for a record too. A record keeps the
// file's name, not the path it was written to, and handing that name to
// Finder opened nothing at all: the button looked broken.
func TestRevealingASavedBookFindsItFromARecordName(t *testing.T) {
	dir := t.TempDir()
	original := downloadsDir
	downloadsDir = func() string { return dir }
	t.Cleanup(func() { downloadsDir = original })

	book := filepath.Join(dir, "一本书.epub")
	if err := os.WriteFile(book, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	// The name alone, as a record stores it, resolves to the file.
	target, isDir, ok := revealTarget("一本书.epub")
	if !ok || isDir || target != book {
		t.Errorf("revealTarget(name) = %q, dir=%v, ok=%v; want %q", target, isDir, ok, book)
	}

	// The file was moved or deleted: the folder it was written in is still
	// worth showing, and it must not be the app's working directory.
	if err := os.Remove(book); err != nil {
		t.Fatal(err)
	}
	target, isDir, ok = revealTarget("一本书.epub")
	if !ok || !isDir || target != dir {
		t.Errorf("revealTarget(missing) = %q, dir=%v, ok=%v; want the folder %q", target, isDir, ok, dir)
	}

	// Nothing exported yet: there is nothing to reveal.
	if _, _, ok := revealTarget(""); ok {
		t.Error("revealTarget(\"\") claims something to show")
	}
}

// Opening a record names the file it was exported as, with the folder it was
// written to, so the footer's folder button works on a book opened from the
// history rather than only right after an export.
func TestOpeningARecordKeepsTheExportedPath(t *testing.T) {
	dir := t.TempDir()
	original := downloadsDir
	downloadsDir = func() string { return dir }
	t.Cleanup(func() { downloadsDir = original })

	a := testApp(t)
	if _, err := a.history.Save(HistoryRecord{
		ID: "rec", Title: "一本书", TotalChapters: 2,
		Settings: ExportSettings{Title: "一本书", SourceURL: "https://www.69shuba.com/book/1/"},
		Chapters: sampleChapters(2), ExportName: "一本书.epub", Source: SourceShuba69,
	}); err != nil {
		t.Fatal(err)
	}
	a.openRecord(a.history.List()[0])

	want := filepath.Join(dir, "一本书.epub")
	if got := a.session.LastSaved(); got != want {
		t.Errorf("last saved = %q, want %q", got, want)
	}
}

// A file that is no longer where it was written says so in the log instead of
// leaving the button looking broken. Nothing is opened: the test must not put
// a Finder window on the person's screen.
func TestRevealingAMissingFileSaysSo(t *testing.T) {
	dir := t.TempDir()
	original := downloadsDir
	downloadsDir = func() string { return filepath.Join(dir, "gone") }
	t.Cleanup(func() { downloadsDir = original })

	a := testApp(t)
	a.session.lastSaved = filepath.Join(dir, "gone", "一本书.epub")
	a.revealSaved()

	found := false
	for _, line := range a.session.Log() {
		if strings.Contains(line.Text+line.Detail, "一本书.epub") && strings.Contains(line.Detail, "移动") {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("no log line said the file was missing; log: %+v", a.session.Log())
	}
}

// The footer's folder button opens Finder on the book. A record opened from
// the history is the case that did nothing before: it named the file without
// the folder, so the click had to reach Finder with a whole path.
func TestTheFolderButtonRevealsTheBookOpenedFromHistory(t *testing.T) {
	dir := t.TempDir()
	originalDownloads, originalOpen := downloadsDir, openInFinder
	downloadsDir = func() string { return dir }
	var calls [][]string
	openInFinder = func(args ...string) error {
		calls = append(calls, args)
		return nil
	}
	t.Cleanup(func() { downloadsDir, openInFinder = originalDownloads, originalOpen })

	// The book was saved somewhere other than Downloads, which is what the
	// record's path is for: the name alone would send Finder to Downloads and
	// show a folder the book is not in.
	other := t.TempDir()
	book := filepath.Join(other, "一本书.epub")
	if err := os.WriteFile(book, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := testApp(t)
	if _, err := a.history.Save(HistoryRecord{
		ID: "rec", Title: "一本书", TotalChapters: 2,
		Settings: ExportSettings{Title: "一本书", SourceURL: "https://www.69shuba.com/book/1/"},
		Chapters: sampleChapters(2), ExportName: "一本书.epub", ExportPath: book,
		Source: SourceShuba69,
	}); err != nil {
		t.Fatal(err)
	}
	a.openRecord(a.history.List()[0])

	tt := ui.NewTester(a.view, 1280, 820)
	if err := tt.Click("打开文件夹"); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 {
		t.Fatalf("Finder was asked %d times, want once; calls: %v", len(calls), calls)
	}
	if got := calls[0]; len(got) != 2 || got[0] != "-R" || got[1] != book {
		t.Errorf("Finder asked for %v, want [-R %s]", got, book)
	}
}
