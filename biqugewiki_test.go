package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The site keeps its catalog and its prose behind a JSON API. The app lays
// those answers out as HTML, so this walks the whole way: the token the API
// checks, the catalog page built from the book's name and its chapter list,
// and one chapter's prose.
func TestBiqugeWikiReadsItsAPIAcrossTheWholeBook(t *testing.T) {
	server := newBiqugeWikiTestServer(t)
	oldHost, oldBooks := apibiHost, apibiBooks
	apibiHost, apibiBooks = server.URL, server.URL
	t.Cleanup(func() { apibiHost, apibiBooks = oldHost, oldBooks })

	source := SourceFor(SourceBiqugeWiki)
	crawler := NewCrawler(source, "JustNovel", "", nil, nil)

	page := source.CatalogURL("https://www.biquge.wiki/book/200243/")
	if page == nil {
		t.Fatal("the book page was not recognized")
	}
	catalog, err := crawler.FetchCatalog(context.Background(), page.String(), "")
	if err != nil {
		t.Fatal(err)
	}
	if catalog.Title != "一本书" || catalog.Author != "某人" {
		t.Errorf("title/author = %q / %q", catalog.Title, catalog.Author)
	}
	if len(catalog.Chapters) != 3 {
		t.Fatalf("chapters = %d, want 3", len(catalog.Chapters))
	}
	if catalog.CoverSource != "https://pic.example/cover.jpg" {
		t.Errorf("cover = %q", catalog.CoverSource)
	}
	// Each chapter link has to point back at the reader page, in order.
	if got := catalog.Chapters[1]; got.Order != 2 || !strings.Contains(got.URL, "chapter=2") {
		t.Errorf("second chapter = %+v", got)
	}

	chapter, _, err := crawler.FetchChapter(context.Background(), catalog.Chapters[1], nil)
	if err != nil {
		t.Fatal(err)
	}
	if chapter.Title != "第2章 继续" {
		t.Errorf("chapter title = %q", chapter.Title)
	}
	if chapter.PlainText != "第一段。\n\n第二段。\n\n第三段。" {
		t.Errorf("chapter text = %q", chapter.PlainText)
	}
}

// The reader page and the book page are both ways into the same catalog, and
// a bare book number is a third.
func TestBiqugeWikiCatalogAddresses(t *testing.T) {
	source := SourceFor(SourceBiqugeWiki)
	for _, raw := range []string{
		"https://www.biquge.wiki/book/200243/",
		"https://www.biquge.wiki/book/200243",
		"https://www.biquge.wiki/reader?novelId=200243&chapter=7",
		"biquge.wiki/book/200243/",
	} {
		got := source.CatalogURL(raw)
		if got == nil || got.String() != "https://www.biquge.wiki/book/200243/" {
			t.Errorf("CatalogURL(%q) = %v", raw, got)
		}
	}
	if got := source.CatalogURL("https://www.biquge.wiki/search?q=剑来"); got != nil {
		t.Errorf("a search page was taken for a book: %v", got)
	}
	if got := source.CatalogURL("https://www.69shuba.com/book/90028/"); got != nil {
		t.Errorf("another site's book was accepted: %v", got)
	}
}

// decodeTokenForTest undoes the token the way the site's server does, so a
// test can check what the app actually asked for.
func decodeTokenForTest(t *testing.T, token string) map[string]any {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(token)
	if err != nil {
		t.Fatalf("token is not base64: %v", err)
	}
	block, err := aes.NewCipher([]byte(apibiKey[16:32]))
	if err != nil {
		t.Fatal(err)
	}
	out := make([]byte, len(raw))
	cipher.NewCBCDecrypter(block, []byte(apibiKey[:16])).CryptBlocks(out, raw)
	if len(out) == 0 {
		t.Fatal("token decrypted to nothing")
	}
	padding := int(out[len(out)-1])
	if padding == 0 || padding > len(out) {
		t.Fatalf("token has no padding: %q", out)
	}
	var params map[string]any
	if err := json.Unmarshal(out[:len(out)-padding], &params); err != nil {
		t.Fatalf("token is not JSON: %v (%q)", err, out[:len(out)-padding])
	}
	return params
}

// newBiqugeWikiTestServer stands in for the site's API and its book page.
func newBiqugeWikiTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/book/") {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write([]byte(`<html><head><meta property="og:image" content="https://pic.example/cover.jpg"></head></html>`))
			return
		}
		token := r.URL.Query().Get("token")
		if token == "" {
			t.Errorf("%s was called without a token", r.URL.Path)
			return
		}
		params := decodeTokenForTest(t, token)
		switch r.URL.Path {
		case "/api/book":
			if params["id"] != float64(200243) {
				t.Errorf("book asked for %v", params["id"])
			}
			json.NewEncoder(w).Encode(map[string]any{
				"id": "200243", "title": "一本书", "author": "某人", "full": "连载",
			})
		case "/api/booklist":
			json.NewEncoder(w).Encode(map[string]any{
				"list": []string{"第1章 开始", "第2章 继续", "第3章 结束"},
			})
		case "/api/chapter":
			if params["chapterid"] != float64(2) {
				t.Errorf("chapter asked for %v", params["chapterid"])
			}
			json.NewEncoder(w).Encode(map[string]any{
				"chapterid": 2, "chaptername": "第2章 继续", "title": "一本书",
				"txt": "第一段。\n第二段。\n\n第三段。",
			})
		default:
			t.Errorf("unexpected call %s", r.URL.Path)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

// Pasting a biquge.wiki address into the one field is how a book is opened:
// the app has to recognise the site, switch to it, and read the catalog from
// the API without anyone choosing a source first.
func TestOpeningABiqugeWikiAddressReadsItsCatalog(t *testing.T) {
	server := newBiqugeWikiTestServer(t)
	oldHost, oldBooks := apibiHost, apibiBooks
	apibiHost, apibiBooks = server.URL, server.URL
	t.Cleanup(func() { apibiHost, apibiBooks = oldHost, oldBooks })

	page := &fakePage{}
	a := testAppWithPanel(t, page)
	*a.session.Input() = "https://www.biquge.wiki/book/200243/"
	a.session.openSource()
	// The window reads the catalog once the page it opened settles; here the
	// page is a stand-in, and the catalog itself comes from the API.
	page.finishLoad()
	waitFor(t, func() bool {
		phase := a.session.Phase()
		return phase == PhaseCatalogReady || phase == PhaseFailed
	})
	if got := a.session.Phase(); got != PhaseCatalogReady {
		t.Fatalf("phase = %v, want the catalog ready; last error: %v", got, a.session.LastErr())
	}
	if got := a.session.Source().Kind; got != SourceBiqugeWiki {
		t.Errorf("source = %q, want the biquge.wiki source", got)
	}
	catalog := a.session.Catalog()
	if catalog == nil || catalog.Title != "一本书" || len(catalog.Chapters) != 3 {
		t.Fatalf("catalog = %+v", catalog)
	}
}

// The field searches one site at a time, and the menu under it is how the
// site changes. A title typed before the switch is searched again on the new
// site, because the point of switching is to look for the same book there.
func TestChoosingASourceSearchesTheSameTitleOnTheNewSite(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/data/search-meta.json":
			io.WriteString(w, `{"chunks": 1}`)
		case "/data/search-docs-0.json":
			io.WriteString(w, `[{"id": 1, "t": "武道宗师", "a": "爱潜水的乌贼"}, {"id": 2, "t": "别的书", "a": "某人"}]`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	oldBooks := apibiBooks
	apibiBooks = server.URL
	t.Cleanup(func() { apibiBooks = oldBooks })

	a := testApp(t)
	*a.session.Input() = "武道"

	if !a.session.ChooseSource(SourceBiqugeWiki) {
		t.Fatal("the source was not switched")
	}
	if got := a.session.Source().Kind; got != SourceBiqugeWiki {
		t.Errorf("source = %q", got)
	}
	if got := *a.session.Input(); got != "武道" {
		t.Errorf("the title was lost: %q", got)
	}
	// The same title is looked for on the site just chosen, not on the one
	// the window was on before.
	waitFor(t, func() bool { return a.session.Phase() != PhaseSearching })
	if got := a.session.Phase(); got != PhaseIdle {
		t.Fatalf("phase = %v, want the results of the new site's search", got)
	}
	hits := a.session.Hits()
	if len(hits) != 1 || hits[0].Title != "武道宗师" {
		t.Fatalf("hits = %+v, want the book from the new site", hits)
	}
}

// An open book keeps its site: switching under it would throw away the
// chapters already read.
func TestChoosingASourceLeavesAnOpenBookAlone(t *testing.T) {
	a := testApp(t)
	a.session.catalog = &BookCatalog{
		Title: "一本书", SourceURL: "https://www.69shuba.com/book/1/", Chapters: sampleRefs(2),
	}
	if a.session.ChooseSource(SourcePiaotian) {
		t.Error("the source changed under an open book")
	}
	if got := a.session.Source().Kind; got != SourceShuba69 {
		t.Errorf("source = %q", got)
	}
	if a.session.Catalog() == nil {
		t.Error("the open book was dropped")
	}
}

// The site has no search endpoint: its page scans static JSON shards of the
// whole library. The app scans the same shards, in parallel batches, and
// stops once it has enough matches.
func TestBiqugeWikiSearchesItsStaticIndex(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/data/search-meta.json":
			io.WriteString(w, `{"chunks": 3}`)
		case "/data/search-docs-0.json":
			io.WriteString(w, `[{"id": 1, "t": "海贼之银狐大将", "a": "农夫一拳"}, {"id": 2, "t": "斗破：我不是魂天帝", "a": "逆风心"}]`)
		case "/data/search-docs-1.json":
			io.WriteString(w, `[{"id": 3, "t": "谁让这只摄魂怪进霍格沃茨的！", "a": "灵山莫远求"}, {"id": 4, "t": "绍宋", "a": "榴弹怕水"}]`)
		case "/data/search-docs-2.json":
			io.WriteString(w, `[{"id": 4, "t": "绍宋", "a": "榴弹怕水"}, {"id": 5, "t": "绍宋之后", "a": "别人"}]`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	oldBooks := apibiBooks
	apibiBooks = server.URL
	t.Cleanup(func() { apibiBooks = oldBooks })

	hits, blocked, err := searchBiqugeWiki(context.Background(), "绍宋")
	if err != nil {
		t.Fatal(err)
	}
	if blocked {
		t.Error("a plain search was reported as blocked")
	}
	if len(hits) != 2 {
		t.Fatalf("hits = %d (%+v), want 2: the duplicate id once, plus 绍宋之后", len(hits), hits)
	}
	if hits[0].Title != "绍宋" || hits[0].Author != "榴弹怕水" || hits[0].URL != server.URL+"/book/4/" {
		t.Errorf("first hit = %+v", hits[0])
	}
	if hits[1].Title != "绍宋之后" {
		t.Errorf("second hit = %+v", hits[1])
	}

	// A title nobody has is an empty answer, not an error.
	none, _, err := searchBiqugeWiki(context.Background(), "不存在的书名")
	if err != nil {
		t.Fatal(err)
	}
	if len(none) != 0 {
		t.Errorf("hits for a missing title = %+v", none)
	}
}

// Searching through the session goes the same way: the input is a title, the
// current source is biquge.wiki, and the hits come back as books to open.
func TestSearchingABookTitleOnBiqugeWiki(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/data/search-meta.json":
			io.WriteString(w, `{"chunks": 1}`)
		case "/data/search-docs-0.json":
			io.WriteString(w, `[{"id": 200243, "t": "谁让这只摄魂怪进霍格沃茨的！", "a": "灵山莫远求"}]`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	oldBooks := apibiBooks
	apibiBooks = server.URL
	t.Cleanup(func() { apibiBooks = oldBooks })

	a := testApp(t)
	a.session.mu.Lock()
	a.session.source = SourceFor(SourceBiqugeWiki)
	a.session.mu.Unlock()
	*a.session.Input() = "摄魂怪"
	a.session.Submit()
	waitFor(t, func() bool {
		p := a.session.Phase()
		return p != PhaseSearching
	})
	if got := a.session.Phase(); got != PhaseIdle {
		t.Fatalf("phase = %v, want the results to be in", got)
	}
	hits := a.session.Hits()
	if len(hits) != 1 || hits[0].Title != "谁让这只摄魂怪进霍格沃茨的！" {
		t.Fatalf("hits = %+v", hits)
	}
}
