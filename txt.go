package main

import (
	"bytes"
	"strings"
)

// BuildTXT writes the book as one plain UTF-8 text file: a short head with the
// title, the author and where it came from, then the chapters in catalog
// order, each under its own title.
//
// The shape is the one Chinese readers already expect from a .txt novel: the
// chapter title alone on a line, a blank line, then the paragraphs, which are
// separated by blank lines so a reader can split them again. No hard wrap is
// applied, so a reader can reflow the text at any width.
func BuildTXT(settings ExportSettings, chapters []Chapter) ([]byte, error) {
	var b bytes.Buffer
	title := trimParagraph(settings.Title)
	if title == "" {
		title = "Just Novel"
	}
	b.WriteString(title)
	b.WriteString("\n")
	if author := trimParagraph(settings.Author); author != "" {
		b.WriteString("作者：")
		b.WriteString(author)
		b.WriteString("\n")
	}
	if settings.ShowSource {
		if source := trimParagraph(settings.SourceURL); source != "" {
			b.WriteString("来源：")
			b.WriteString(source)
			b.WriteString("\n")
		}
	}
	b.WriteString("\n")

	for _, chapter := range chapters {
		b.WriteString("\n")
		if chapterTitle := trimParagraph(chapter.Title); chapterTitle != "" {
			b.WriteString(chapterTitle)
			b.WriteString("\n\n")
		}
		for _, paragraph := range textParagraphs(chapter.PlainText) {
			b.WriteString(paragraph)
			b.WriteString("\n\n")
		}
	}
	return b.Bytes(), nil
}

// textParagraphs splits a chapter's text into the paragraphs a reader shows,
// dropping the blank lines the sites leave between them.
func textParagraphs(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if line = trimParagraph(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}
