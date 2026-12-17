package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSuduguuSearchResults(t *testing.T) {
	base := mustURL(t, "https://www.suduguu.com/i/sor.aspx?key=%E5%87%A1%E4%BA%BA%E4%BF%AE%E4%BB%99%E4%BC%A0")
	source := SourceFor(SourceSuduguu)
	page := fixture(t, "suduguu-search")
	hits := source.parseSearch(page, base)
	if len(hits) != 1 {
		t.Fatalf("hits = %d, want 1", len(hits))
	}
	if hits[0].Title != "凡人修仙传" || hits[0].Author != "忘语" {
		t.Errorf("hit = %q by %q", hits[0].Title, hits[0].Author)
	}
	if want := "https://www.suduguu.com/128/"; hits[0].URL != want {
		t.Errorf("url = %q, want %q", hits[0].URL, want)
	}
	if !source.answeredSearch(page) {
		t.Error("the results page was not recognized as a results page")
	}
	if got := source.SearchURL("凡人 修仙传"); !strings.Contains(got, "key=%E5%87%A1%E4%BA%BA+%E4%BF%AE%E4%BB%99%E4%BC%A0") {
		t.Errorf("search URL = %q", got)
	}
}

func TestSuduguuCatalogReadsAllPages(t *testing.T) {
	base := mustURL(t, "https://www.suduguu.com/2/")
	page := fixture(t, "suduguu-catalog") + "\n" + fixture(t, "suduguu-catalog-p2")
	catalog, err := suduguuAdapter{}.ParseCatalog(page, base)
	if err != nil {
		t.Fatal(err)
	}
	if catalog.Title != "苟在初圣魔门当人材" {
		t.Errorf("title = %q", catalog.Title)
	}
	if catalog.Author != "鹤守月满池" {
		t.Errorf("author = %q", catalog.Author)
	}
	if len(catalog.Chapters) != 1555 {
		t.Fatalf("chapters = %d, want 1555 across both pages", len(catalog.Chapters))
	}
	if got := catalog.Chapters[0]; got.URL != "https://www.suduguu.com/2/1.html" || got.Title != "第1章 百世书" || got.Order != 1 {
		t.Errorf("first chapter = %+v", got)
	}
	if got := catalog.Chapters[999]; got.URL != "https://www.suduguu.com/2/110262.html" {
		t.Errorf("first chapter of page two = %+v", got)
	}
	if got := catalog.Chapters[len(catalog.Chapters)-1]; got.Title != "完结感言+新书预告！" {
		t.Errorf("last chapter = %+v", got)
	}
	if !strings.HasSuffix(catalog.CoverSource, "/files/cover/202508/dedf65db-d057-4a88-9a70-37c90c04cafe.jpg") {
		t.Errorf("cover source = %q", catalog.CoverSource)
	}
	seen := map[string]bool{}
	for i, chapter := range catalog.Chapters {
		if seen[chapter.URL] {
			t.Fatalf("chapter %d repeats URL %s", i+1, chapter.URL)
		}
		seen[chapter.URL] = true
		if chapter.Order != i+1 {
			t.Fatalf("chapter %d has order %d", i+1, chapter.Order)
		}
	}
}

func TestSuduguuCatalogPager(t *testing.T) {
	source := SourceFor(SourceSuduguu)
	base := mustURL(t, "https://www.suduguu.com/2/")
	next := (suduguuAdapter{}).CatalogPageURLs(fixture(t, "suduguu-catalog"), base)
	if len(next) != 1 || next[0].String() != "https://www.suduguu.com/2/p-2.html" {
		t.Fatalf("next catalog page = %v", next)
	}
	if next := (suduguuAdapter{}).CatalogPageURLs(fixture(t, "suduguu-catalog-p2"), mustURL(t, next[0].String())); len(next) != 0 {
		t.Errorf("last catalog page still has a next page: %v", next)
	}

	for _, tc := range []struct{ in, want string }{
		{"https://www.suduguu.com/2/", "https://www.suduguu.com/2/"},
		{"https://www.suduguu.com/2", "https://www.suduguu.com/2/"},
		{"https://www.suduguu.com/2/3737703.html", "https://www.suduguu.com/2/"},
		{"https://www.suduguu.com/2/3737703-2.html", "https://www.suduguu.com/2/"},
		{"https://www.suduguu.com/2/p-2.html#dir", "https://www.suduguu.com/2/"},
		{"https://www.suduguu.com/2/index.html", "https://www.suduguu.com/2/"},
		{"suduguu.com/128/", "https://www.suduguu.com/128/"},
	} {
		got := source.CatalogURL(tc.in)
		if got == nil || got.String() != tc.want {
			t.Errorf("CatalogURL(%q) = %v, want %s", tc.in, got, tc.want)
		}
	}
	for _, in := range []string{
		"https://www.suduguu.com/",
		"https://www.suduguu.com/2/nothing.html",
		"https://notsuduguu.com/2/",
		"https://www.suduguu.com/book/2/",
	} {
		if got := source.CatalogURL(in); got != nil {
			t.Errorf("CatalogURL(%q) = %v, want nil", in, got)
		}
	}
}

func TestSuduguuChapterJoinsItsPages(t *testing.T) {
	base := mustURL(t, "https://www.suduguu.com/2/3737703.html")
	page := fixture(t, "suduguu-chapter") + "\n" + fixture(t, "suduguu-chapter-p2")
	chapter, err := (suduguuAdapter{}).ParseChapter(page, base)
	if err != nil {
		t.Fatal(err)
	}
	if chapter.Title != "第1454章 番外十三 虚瞑之外！ (完)" {
		t.Errorf("title = %q", chapter.Title)
	}
	if !strings.HasPrefix(chapter.PlainText, "司祟缓缓睁开了双眼。") {
		t.Errorf("first paragraph = %.80q", chapter.PlainText)
	}
	// Both the end of the first page and the start of the second page are
	// here, in that order; without joining, one of these would be missing.
	first := strings.Index(chapter.PlainText, "初圣赢两次。")
	second := strings.Index(chapter.PlainText, "都是开挂的。")
	if first < 0 || second < 0 || first >= second {
		t.Errorf("prose did not continue across pages: first=%d second=%d", first, second)
	}
	if strings.Count(chapter.PlainText, "第1454章 番外十三 虚瞑之外！") > 0 {
		t.Errorf("chapter heading repeated as prose: %.120q", chapter.PlainText)
	}

	next := (suduguuAdapter{}).NextChapterPageURL(fixture(t, "suduguu-chapter"), base)
	if next == nil || next.String() != "https://www.suduguu.com/2/3737703-2.html" {
		t.Errorf("next page = %v", next)
	}
}

func TestDongtanSearchResults(t *testing.T) {
	base := mustURL(t, "http://www.dongtanxs.com/s.php?ie=utf-8&q=%E5%87%A1%E4%BA%BA%E4%BF%AE%E4%BB%99%E4%BC%A0")
	source := SourceFor(SourceDongtan)
	page := fixture(t, "dongtan-search")
	hits := source.parseSearch(page, base)
	if len(hits) == 0 {
		t.Fatal("no hits")
	}
	if hits[0].Title != "凡人修仙传" || hits[0].Author != "忘语" {
		t.Errorf("first hit = %q by %q", hits[0].Title, hits[0].Author)
	}
	if want := "http://www.dongtanxs.com/dong44012/"; hits[0].URL != want {
		t.Errorf("first url = %q, want %q", hits[0].URL, want)
	}
	if !source.answeredSearch(page) {
		t.Error("the results page was not recognized as a results page")
	}
	if got := source.SearchURL("凡人 修仙传"); !strings.Contains(got, "q=%E5%87%A1%E4%BA%BA+%E4%BF%AE%E4%BB%99%E4%BC%A0") {
		t.Errorf("search URL = %q", got)
	}
}

func TestDongtanCatalog(t *testing.T) {
	base := mustURL(t, "http://www.dongtanxs.com/dong96761/")
	catalog, err := (dongtanAdapter{}).ParseCatalog(fixture(t, "dongtan-catalog"), base)
	if err != nil {
		t.Fatal(err)
	}
	if catalog.Title != "苟在初圣魔门当人材" {
		t.Errorf("title = %q", catalog.Title)
	}
	if catalog.Author != "鹤守月满池" {
		t.Errorf("author = %q", catalog.Author)
	}
	if len(catalog.Chapters) != 1565 {
		t.Fatalf("chapters = %d, want 1565", len(catalog.Chapters))
	}
	if got := catalog.Chapters[0].Title; got != "请假一天，顺便调整更新时间" {
		t.Errorf("first chapter = %q", got)
	}
	if got := catalog.Chapters[len(catalog.Chapters)-1]; got.Title != "完结感言+新书预告！" || got.URL != "http://www.dongtanxs.com/dongtan96761/51029056.html" {
		t.Errorf("last chapter = %+v", got)
	}
	seen := map[string]bool{}
	for i, chapter := range catalog.Chapters {
		if seen[chapter.URL] {
			t.Fatalf("chapter %d repeats URL %s", i+1, chapter.URL)
		}
		seen[chapter.URL] = true
		if chapter.Order != i+1 {
			t.Fatalf("chapter %d has order %d", i+1, chapter.Order)
		}
	}
	if got := (dongtanAdapter{}).CoverURL(base); got == nil || got.String() != "http://www.dongtanxs.com/files/article/image/96/96761/96761s.jpg" {
		t.Errorf("cover = %v", got)
	}
}

func TestDongtanChapter(t *testing.T) {
	base := mustURL(t, "http://www.dongtanxs.com/dongtan96761/47500675.html")
	chapter, err := (dongtanAdapter{}).ParseChapter(fixture(t, "dongtan-chapter"), base)
	if err != nil {
		t.Fatal(err)
	}
	if chapter.Title != "第六十五章 究天人之变，惊觉！" {
		t.Errorf("title = %q", chapter.Title)
	}
	if !strings.Contains(chapter.PlainText, "就在姬雄英‘幸得奇遇’的同时") {
		t.Error("prose is missing")
	}
	for _, noise := range []string{"dongtanxs.com", "请记住本书首发域名", "上一章", "下一章"} {
		if strings.Contains(chapter.PlainText, noise) {
			t.Errorf("noise %q kept in chapter", noise)
		}
	}
}

func TestDongtanCatalogURL(t *testing.T) {
	source := SourceFor(SourceDongtan)
	for _, tc := range []struct{ in, want string }{
		{"http://www.dongtanxs.com/dong96761/", "http://www.dongtanxs.com/dong96761/"},
		{"www.dongtanxs.com/dong96761/", "http://www.dongtanxs.com/dong96761/"},
		{"https://www.dongtanxs.com/dongtan96761/47500675.html", "http://www.dongtanxs.com/dong96761/"},
		{"http://m.dongtanxs.com/dong96761/index.html", "http://www.dongtanxs.com/dong96761/"},
	} {
		got := source.CatalogURL(tc.in)
		if got == nil || got.String() != tc.want {
			t.Errorf("CatalogURL(%q) = %v, want %s", tc.in, got, tc.want)
		}
	}
	for _, in := range []string{
		"http://www.dongtanxs.com/",
		"http://www.dongtanxs.com/dongtan96761/nothing.html",
		"http://notdongtanxs.com/dong96761/",
		"http://www.dongtanxs.com/dongtan/",
	} {
		if got := source.CatalogURL(in); got != nil {
			t.Errorf("CatalogURL(%q) = %v, want nil", in, got)
		}
	}
}

// TestCrawlerFollowsSuduguuPages covers the generic paging additions: a
// catalog whose next page is only named by a link, and a chapter whose prose
// continues on a second page. Both pages must be read; the chapter must be
// joined in reading order rather than keeping only the first page.
func TestCrawlerFollowsSuduguuPages(t *testing.T) {
	var catalogPageTwoHits int
	mux := http.NewServeMux()
	mux.HandleFunc("/2/", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `<html><head><title>一本书-速读谷</title></head><body>
			<div class="itemtxt"><h1><a href="/2/">一本书</a></h1></div>
			<p>作者：<a href="/zuozhe/?tag=x">某人</a></p>
			<div id="list"><ul>
				<li><a href="/2/1.html">第1章 开始</a></li>
				<li><a href="/2/2.html">第2章 继续</a></li>
			</ul></div>
			<div id="pages"><a class="gr" href="p-2.html#dir">下一页</a></div>
		</body></html>`)
	})
	mux.HandleFunc("/2/p-2.html", func(w http.ResponseWriter, r *http.Request) {
		catalogPageTwoHits++
		io.WriteString(w, `<html><body>
			<div id="list"><ul>
				<li><a href="/2/3.html">第3章 结束</a></li>
			</ul></div>
			<div id="pages"><span class="gr">下一页</span></div>
		</body></html>`)
	})
	mux.HandleFunc("/2/1.html", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `<html><body>
			<div class="submenu"><h1><a href="/2/">一本书</a> &gt; 第1章 开始</h1></div>
			<div class="con"><p>第1章 开始</p><p>第一页的正文在这里，已经足够长。</p></div>
			<div class="prenext"><span><a href="/2/1-2.html">下一页</a></span></div>
		</body></html>`)
	})
	mux.HandleFunc("/2/1-2.html", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `<html><body>
			<div class="submenu"><h1><a href="/2/">一本书</a> &gt; 第1章 开始（2）</h1></div>
			<div class="con"><p>第二页的正文接着上一页讲完。</p></div>
			<div class="prenext"><span><a href="/2/2.html">下一章</a></span></div>
		</body></html>`)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	base := server.URL + "/2/"
	crawler := NewCrawler(SourceFor(SourceSuduguu), "", base, nil, nil)
	catalog, err := crawler.FetchCatalog(context.Background(), base, "")
	if err != nil {
		t.Fatal(err)
	}
	if catalog.Title != "一本书" || catalog.Author != "某人" {
		t.Errorf("catalog = %+v", catalog)
	}
	if len(catalog.Chapters) != 3 {
		t.Fatalf("chapters = %d, want 3 across both catalog pages", len(catalog.Chapters))
	}
	if catalog.Chapters[2].URL != server.URL+"/2/3.html" || catalog.Chapters[2].Order != 3 {
		t.Errorf("third chapter = %+v", catalog.Chapters[2])
	}
	if catalogPageTwoHits != 1 {
		t.Errorf("catalog page two was fetched %d times, want 1", catalogPageTwoHits)
	}

	chapter, _, err := crawler.FetchChapter(context.Background(), catalog.Chapters[0], nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(chapter.PlainText, "第一页的正文") || !strings.Contains(chapter.PlainText, "第二页的正文") {
		t.Fatalf("chapter did not join its two pages: %q", chapter.PlainText)
	}
	if strings.Index(chapter.PlainText, "第一页的正文") >= strings.Index(chapter.PlainText, "第二页的正文") {
		t.Errorf("chapter pages are out of reading order: %q", chapter.PlainText)
	}
	if strings.Count(chapter.PlainText, "第1章 开始") != 0 {
		t.Errorf("chapter heading kept as prose: %q", chapter.PlainText)
	}
	if chapter.Order != 1 {
		t.Errorf("chapter order = %d, want 1", chapter.Order)
	}
}

func TestHomePageIsNotASearchResultForNewSources(t *testing.T) {
	for _, source := range []Source{SourceFor(SourceSuduguu), SourceFor(SourceDongtan)} {
		if source.answeredSearch(`<html><head><title>首页</title></head><body><nav>首页</nav></body></html>`) {
			t.Errorf("%s took an arbitrary page for its results", source.Name)
		}
	}
}
