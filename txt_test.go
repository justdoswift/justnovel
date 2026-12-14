package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A text export is the book in the order it was read: title, author, then each
// chapter under its own title with its paragraphs separated by blank lines, so
// a reader can split them again.
func TestATextExportReadsLikeANovel(t *testing.T) {
	settings := ExportSettings{
		Title:      "苟在武道世界成圣",
		Author:     "南山南",
		SourceURL:  "https://www.69shuba.com/book/90028/",
		ShowSource: true,
		Format:     FormatTXT,
	}
	chapters := []Chapter{
		{Order: 1, Title: "第1章 乱世", PlainText: "第一段。\n\n第二段。"},
		{Order: 2, Title: "第2章 老宅", PlainText: "第三段。"},
	}

	data, err := BuildTXT(settings, chapters)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)

	for _, want := range []string{
		"苟在武道世界成圣",
		"作者：南山南",
		"来源：https://www.69shuba.com/book/90028/",
		"第1章 乱世",
		"第一段。",
		"第二段。",
		"第2章 老宅",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the export lacks %q:\n%s", want, text)
		}
	}

	// The catalog's order is the file's order.
	if strings.Index(text, "第1章 乱世") > strings.Index(text, "第2章 老宅") {
		t.Error("the chapters are out of order")
	}

	// A paragraph is a line of its own, with a blank line after it: that is
	// what a reader splits on.
	if !strings.Contains(text, "第一段。\n\n") {
		t.Errorf("paragraphs are not separated by a blank line:\n%s", text)
	}

	// The chapter title stands alone, not glued to the first paragraph.
	if strings.Contains(text, "第1章 乱世\n第一段。") {
		t.Errorf("the chapter title has no blank line under it:\n%s", text)
	}
}

// The source line is the book's, not the export's: it is written only when the
// person asked for it.
func TestATextExportCanLeaveTheSourceOut(t *testing.T) {
	data, err := BuildTXT(ExportSettings{Title: "一本书", Format: FormatTXT},
		[]Chapter{{Order: 1, Title: "第1章", PlainText: "正文。"}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "来源：") {
		t.Errorf("an export nobody asked for a source in still has one:\n%s", data)
	}
}

// The run writes the format the sheet chose: a text book lands as .txt with the
// chapters in it, not as an EPUB with a .txt name.
func TestExportWritesATextFile(t *testing.T) {
	useTempDownloads(t)
	a := testApp(t)
	a.session.catalog = &BookCatalog{
		Title:     "一本书",
		Author:    "某人",
		SourceURL: "https://www.69shuba.com/book/1/",
		Chapters:  sampleRefs(2),
	}
	a.session.chapters = []Chapter{
		{Order: 1, Title: "第1章 乱世", PlainText: "第一段。"},
		{Order: 2, Title: "第2章 老宅", PlainText: "第二段。"},
	}
	a.session.next = 2

	settings := a.session.catalog.Settings()
	settings.Format = FormatTXT
	a.session.beginExport(settings, a.session.chapters, "", false)

	waitFor(t, func() bool { return a.session.Phase() == PhaseFinished })

	saved := a.session.LastSaved()
	if filepath.Ext(saved) != ".txt" {
		t.Fatalf("saved %q, want a .txt", saved)
	}
	data, err := os.ReadFile(saved)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"第1章 乱世", "第一段。", "第2章 老宅", "第二段。"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("the file lacks %q:\n%s", want, data)
		}
	}
}

// A shelf row names the file the record becomes: a book exported as text must
// not still call itself an EPUB.
func TestTheShelfNamesTheFormatItSaves(t *testing.T) {
	cases := []struct {
		downloaded, total int
		format            ExportFormat
		want              string
	}{
		{320, 320, FormatEPUB, "完整 EPUB"},
		{320, 320, FormatTXT, "完整 TXT"},
		{12, 320, FormatEPUB, "部分 EPUB"},
		{12, 320, FormatTXT, "部分 TXT"},
		{12, 320, "", "部分 EPUB"},
	}
	for _, c := range cases {
		if got := completeLabelFor(c.downloaded, c.total, c.format); got != c.want {
			t.Errorf("%d/%d %q = %q, want %q", c.downloaded, c.total, c.format, got, c.want)
		}
	}
}
