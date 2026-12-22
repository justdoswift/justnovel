package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHuanmengIllustrationChapterIsReadable(t *testing.T) {
	base := mustURL(t, "https://www.huanmengacg.com/index.php/book_read_4967_1740.html")
	chapter, err := (huanmengAdapter{}).ParseChapter(fixture(t, "huanmeng-illustration"), base)
	if err != nil {
		t.Fatalf("illustration chapter was rejected: %v", err)
	}
	if chapter.Title != "第一卷 插图" {
		t.Errorf("title = %q", chapter.Title)
	}
	if !strings.Contains(chapter.PlainText, "15") || !strings.Contains(chapter.PlainText, "插图") {
		t.Errorf("plain text = %q, want the illustration count", chapter.PlainText)
	}
	for _, noise := range []string{"周围的空气仿佛凝固了一般", "一切似乎都在朝着意想不到的方向发展", "他深吸一口气", "幻梦轻小说", "huanmengacg.com"} {
		if strings.Contains(chapter.PlainText, noise) {
			t.Errorf("illustration chapter kept noise %q", noise)
		}
	}
	if !chapter.ImageOnly {
		t.Error("illustration chapter should be marked image-only")
	}
	if len(chapter.Images) != 15 {
		t.Fatalf("images = %d, want 15", len(chapter.Images))
	}
	if got := chapter.Images[0].URL; got != "https://picture.302258.xyz/1/1973/69759/84737.jpeg" {
		t.Errorf("first image = %q", got)
	}
	if got := chapter.Images[1].URL; got != "https://picture.302258.xyz/1/1973/69759/84738.jpeg" {
		t.Errorf("second image = %q", got)
	}
	if got := chapter.Images[len(chapter.Images)-1].URL; got != "https://picture.302258.xyz/1/1973/69759/84751.jpeg" {
		t.Errorf("last image = %q", got)
	}
}

func TestCrawlerFetchesChapterImages(t *testing.T) {
	first := []byte("\xff\xd8\xff\xe0first-image")
	second := []byte("\xff\xd8\xff\xe0second-image")
	mux := http.NewServeMux()
	mux.HandleFunc("/index.php/book_read_4967_1740.html", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `<html><body><p class="style_h1">第一卷 插图</p>
			<div id="content" data-c="r69562c9">
				<p style="order:1002"><img src="/img/2.jpeg"></p>
				<p style="order:1001"><img src="/img/1.jpeg"></p>
				<p style="order:1004"><img src="/img/missing.jpeg"></p>
				<p style="order:1003" class="r69562c9"><img src="/img/noise.jpeg"></p>
			</div></body></html>`)
	})
	mux.HandleFunc("/img/1.jpeg", func(w http.ResponseWriter, r *http.Request) { w.Write(first) })
	mux.HandleFunc("/img/2.jpeg", func(w http.ResponseWriter, r *http.Request) { w.Write(second) })
	mux.HandleFunc("/img/missing.jpeg", func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	mux.HandleFunc("/img/noise.jpeg", func(w http.ResponseWriter, r *http.Request) {
		t.Error("decoy image was requested")
		w.Write(first)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	source := SourceFor(SourceHuanmeng)
	crawler := NewCrawler(source, "JustNovel test", server.URL+"/index.php/book/info/4967", nil, nil)
	chapter, _, err := crawler.FetchChapter(context.Background(), ChapterRef{
		Title: "第一卷 插图",
		URL:   server.URL + "/index.php/book_read_4967_1740.html",
		Order: 15,
	}, nil)
	if err != nil {
		t.Fatalf("illustration chapter failed: %v", err)
	}
	if chapter.Order != 15 || !chapter.ImageOnly {
		t.Errorf("chapter order/flag = %d/%v", chapter.Order, chapter.ImageOnly)
	}
	if len(chapter.Images) != 3 {
		t.Fatalf("images = %d, want 3 in reading order", len(chapter.Images))
	}
	if string(chapter.Images[0].Data) != string(first) {
		t.Errorf("first image bytes = %q", chapter.Images[0].Data)
	}
	if string(chapter.Images[1].Data) != string(second) {
		t.Errorf("second image bytes = %q", chapter.Images[1].Data)
	}
	if chapter.Images[0].MediaType != "image/jpeg" || chapter.Images[0].Ext != "jpg" {
		t.Errorf("first image type = %q/%q", chapter.Images[0].MediaType, chapter.Images[0].Ext)
	}
	if len(chapter.Images[2].Data) != 0 {
		t.Errorf("missing image should stay empty, got %d bytes", len(chapter.Images[2].Data))
	}
}
