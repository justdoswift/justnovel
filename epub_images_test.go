package main

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func TestBuildEPUBEmbedsChapterImages(t *testing.T) {
	jpegImage := []byte("\xff\xd8\xff\xe0justnovel-image")
	chapters := []Chapter{
		{Title: "第一卷 后记", PlainText: "后记正文。", Order: 14},
		{
			Title:     "第一卷 插图",
			PlainText: "（本章为插图，共 1 张）",
			Order:     15,
			ImageOnly: true,
			Images: []ChapterImage{{
				URL:       "https://example.com/a.jpg",
				Data:      jpegImage,
				MediaType: "image/jpeg",
				Ext:       "jpg",
			}},
		},
	}
	data, err := BuildEPUB(ExportSettings{Title: "一本书", Total: 2, BodyFont: FontSystem}, chapters)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}

	opf := readZipFile(t, reader, "OEBPS/content.opf")
	for _, want := range []string{`id="image-1"`, `href="images/chapter-002-01.jpg"`, `media-type="image/jpeg"`} {
		if !strings.Contains(opf, want) {
			t.Errorf("package document missing %q: %s", want, opf)
		}
	}
	if got := readZipFile(t, reader, "OEBPS/images/chapter-002-01.jpg"); got != string(jpegImage) {
		t.Errorf("embedded image bytes = %q", got)
	}
	chapter := readZipFile(t, reader, "OEBPS/chapter-015.xhtml")
	if !strings.Contains(chapter, `<img src="images/chapter-002-01.jpg" alt="插图 1"/>`) {
		t.Errorf("chapter does not reference the image: %s", chapter)
	}
	if strings.Contains(chapter, "本章为插图") {
		t.Errorf("placeholder text should not appear with images: %s", chapter)
	}
	style := readZipFile(t, reader, "OEBPS/stylesheet.css")
	if !strings.Contains(style, ".illustration img") {
		t.Errorf("stylesheet has no illustration rules: %s", style)
	}
}

func TestBuildEPUBKeepsIllustrationPlaceholderWithoutImageBytes(t *testing.T) {
	chapters := []Chapter{{
		Title:     "第一卷 插图",
		PlainText: "（本章为插图，共 1 张）",
		Order:     1,
		ImageOnly: true,
		Images:    []ChapterImage{{URL: "https://example.com/missing.jpg"}},
	}}
	data, err := BuildEPUB(ExportSettings{Title: "一本书", Total: 1, BodyFont: FontSystem}, chapters)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	chapter := readZipFile(t, reader, "OEBPS/chapter-001.xhtml")
	if !strings.Contains(chapter, "（本章为插图，共 1 张）") {
		t.Errorf("placeholder disappeared with no image bytes: %s", chapter)
	}
	if strings.Contains(chapter, "<img") {
		t.Errorf("chapter references an image that was not fetched: %s", chapter)
	}
	if opf := readZipFile(t, reader, "OEBPS/content.opf"); strings.Contains(opf, `id="image-`) {
		t.Errorf("package lists an image that was not fetched: %s", opf)
	}
}
