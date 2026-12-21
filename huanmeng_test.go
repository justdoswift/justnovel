package main

import (
	"strings"
	"testing"
)

func TestHuanmengSearchResults(t *testing.T) {
	base := mustURL(t, "https://www.huanmengacg.com/index.php/book/search?action=search&key=test")
	source := SourceFor(SourceHuanmeng)
	page := fixture(t, "huanmeng-search")
	hits := source.parseSearch(page, base)
	if len(hits) != 1 {
		t.Fatalf("hits = %d, want 1", len(hits))
	}
	if hits[0].Title != "欢迎来到实力至上主义的教室" || hits[0].Author != "衣笠彰梧" {
		t.Errorf("hit = %q by %q", hits[0].Title, hits[0].Author)
	}
	if want := "https://www.huanmengacg.com/index.php/book/info/4967"; hits[0].URL != want {
		t.Errorf("url = %q, want %q", hits[0].URL, want)
	}
	if !source.answeredSearch(page) {
		t.Error("the results page was not recognized as a results page")
	}
	if got := source.SearchURL("实力 至上"); !strings.Contains(got, "key=%E5%AE%9E%E5%8A%9B+%E8%87%B3%E4%B8%8A") {
		t.Errorf("search URL = %q", got)
	}
}

func TestHuanmengCatalog(t *testing.T) {
	base := mustURL(t, "https://www.huanmengacg.com/index.php/book/info/4967")
	catalog, err := (huanmengAdapter{}).ParseCatalog(fixture(t, "huanmeng-catalog"), base)
	if err != nil {
		t.Fatal(err)
	}
	if catalog.Title != "欢迎来到实力至上主义的教室" {
		t.Errorf("title = %q", catalog.Title)
	}
	if catalog.Author != "衣笠彰梧" {
		t.Errorf("author = %q", catalog.Author)
	}
	if len(catalog.Chapters) != 515 {
		t.Fatalf("chapters = %d, want 515", len(catalog.Chapters))
	}
	if got := catalog.Chapters[0]; got.Title != "第一卷 KEYWORDS" || got.URL != "https://www.huanmengacg.com/index.php/book_read_4967_1726.html" || got.Order != 1 {
		t.Errorf("first chapter = %+v", got)
	}
	last := catalog.Chapters[len(catalog.Chapters)-1]
	if last.Title != "第二十八卷 三年级篇 5 实教festa2026特典 三者三样" || last.URL != "https://www.huanmengacg.com/index.php/book_read_4967_4903.html" || last.Order != 515 {
		t.Errorf("last chapter = %+v", last)
	}
	if !strings.HasSuffix(catalog.CoverSource, "/image/A/1973s.jpg") {
		t.Errorf("cover source = %q", catalog.CoverSource)
	}
	seen := map[string]bool{}
	for i, chapter := range catalog.Chapters {
		if chapter.URL == "" || seen[chapter.URL] {
			t.Fatalf("chapter %d repeats or lacks URL: %q", i+1, chapter.URL)
		}
		seen[chapter.URL] = true
		if chapter.Order != i+1 {
			t.Fatalf("chapter %d has order %d", i+1, chapter.Order)
		}
	}
}

func TestHuanmengChapter(t *testing.T) {
	base := mustURL(t, "https://www.huanmengacg.com/index.php/book_read_4967_1726.html")
	chapter, err := (huanmengAdapter{}).ParseChapter(fixture(t, "huanmeng-chapter"), base)
	if err != nil {
		t.Fatal(err)
	}
	if chapter.Title != "第一卷 KEYWORDS" {
		t.Errorf("title = %q", chapter.Title)
	}
	for _, noise := range []string{"周围的空气仿佛凝固了一般", "一切似乎都在朝着意想不到的方向发展", "他深吸一口气", "幻梦轻小说", "huanmengacg.com"} {
		if strings.Contains(chapter.PlainText, noise) {
			t.Errorf("paragraphs still contain noise %q", noise)
		}
	}
	first := strings.Index(chapter.PlainText, "高度育成高中")
	second := strings.Index(chapter.PlainText, "99．9%能够就职于期望的工作")
	third := strings.Index(chapter.PlainText, "高度育成大学附属高中最大的特征")
	if first < 0 || second < 0 || third < 0 || !(first < second && second < third) {
		t.Errorf("paragraphs were not restored in reading order: indexes %d, %d, %d", first, second, third)
	}
}

func TestHuanmengCatalogURL(t *testing.T) {
	source := SourceFor(SourceHuanmeng)
	for _, tc := range []struct{ in, want string }{
		{"https://www.huanmengacg.com/index.php/book/info/4967", "https://www.huanmengacg.com/index.php/book/info/4967"},
		{"https://www.huanmengacg.com/index.php/book/info/4967/", "https://www.huanmengacg.com/index.php/book/info/4967"},
		{"https://www.huanmengacg.com/index.php/book_read_4967_1726.html", "https://www.huanmengacg.com/index.php/book/info/4967"},
		{"www.huanmengacg.com/index.php/book/info/4967", "https://www.huanmengacg.com/index.php/book/info/4967"},
		{"http://www.huanmengacg.com/index.php/book_read_4967_1726.html", "https://www.huanmengacg.com/index.php/book/info/4967"},
	} {
		got := source.CatalogURL(tc.in)
		if got == nil || got.String() != tc.want {
			t.Errorf("CatalogURL(%q) = %v, want %s", tc.in, got, tc.want)
		}
	}
	for _, in := range []string{
		"https://www.huanmengacg.com/",
		"https://www.huanmengacg.com/index.php/book/info/abc",
		"https://www.huanmengacg.com/index.php/book_read_4967_abc.html",
		"https://not-huanmengacg.com/index.php/book/info/4967",
	} {
		if got := source.CatalogURL(in); got != nil {
			t.Errorf("CatalogURL(%q) = %v, want nil", in, got)
		}
	}
}
