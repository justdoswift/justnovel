package main

import (
	"os"
	"strings"
	"testing"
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

	a.openRecent(history.List()[0])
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
