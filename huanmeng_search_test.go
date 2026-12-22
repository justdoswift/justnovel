package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

// The site matches titles literally, so a query that dropped "的" finds
// nothing. The app should try shorter prefixes/suffixes and find the book.
func TestHuanmengDirectSearchFallsBackToShorterKeyword(t *testing.T) {
	found := fixture(t, "huanmeng-search")
	empty := "<html><body>以下是“x”的相关搜索结果（0）</body></html>"
	var mu sync.Mutex
	var requested []string
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.URL.Query().Get("key")
		mu.Lock()
		requested = append(requested, key)
		mu.Unlock()
		if key == "实力至上主义" {
			io.WriteString(w, found)
			return
		}
		io.WriteString(w, empty)
	}))
	defer site.Close()

	source := SourceFor(SourceHuanmeng)
	source.SearchURL = func(query string) string {
		return site.URL + "/index.php/book/search?action=search&key=" + url.QueryEscape(query)
	}
	hits, blocked, err := searchDirectly(t.Context(), source, "实力至上主义教室")
	if err != nil || blocked {
		t.Fatalf("hits=%d blocked=%v err=%v", len(hits), blocked, err)
	}
	if len(hits) != 1 || hits[0].Title != "欢迎来到实力至上主义的教室" {
		t.Fatalf("hits = %+v", hits)
	}
	mu.Lock()
	got := append([]string(nil), requested...)
	mu.Unlock()
	if len(got) < 2 || got[0] != "实力至上主义教室" || got[len(got)-1] != "实力至上主义" {
		t.Errorf("keywords tried = %q", got)
	}
}

// A browser search whose first result page has no books tries the next
// fallback keyword in the same panel, and the real results page becomes the
// app's clickable list instead of leaving the person on the site's page.
func TestHuanmengBrowserSearchFallsBackAndShowsHits(t *testing.T) {
	a := testApp(t)
	a.session.source = SourceFor(SourceHuanmeng)
	panel, ok := a.panel.(*fakePanel)
	if !ok {
		t.Fatalf("panel = %T, want the scripted one", a.panel)
	}
	keyOf := func(raw string) string {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatalf("panel URL = %q: %v", raw, err)
		}
		return u.Query().Get("key")
	}
	query := "实力至上主义教室"
	a.session.searchThroughBrowser(query)
	if got := keyOf(panel.page.URL()); got != query {
		t.Fatalf("first browser keyword = %q, want %q", got, query)
	}
	empty := "<html><body>以下是“x”的相关搜索结果（0）</body></html>"
	results := fixture(t, "huanmeng-search")
	for i := 0; i < 6 && len(a.session.Hits()) == 0; i++ {
		if keyOf(panel.page.URL()) == "实力至上主义" {
			panel.page.setHTML(results)
		} else {
			panel.page.setHTML(empty)
		}
		panel.page.finishLoad()
		if a.session.Phase() != PhaseSearching && len(a.session.Hits()) == 0 {
			t.Fatalf("browser search ended without hits (phase %v, message %q)", a.session.Phase(), a.session.Message())
		}
	}
	hits := a.session.Hits()
	if len(hits) != 1 || hits[0].Title != "欢迎来到实力至上主义的教室" {
		t.Fatalf("hits = %+v, want the book from the fallback keyword", hits)
	}
	if panel.BrowserVisible() {
		t.Error("the browser stayed in front over the app's own results list")
	}
	if a.session.Phase() != PhaseIdle {
		t.Errorf("phase = %v, want idle", a.session.Phase())
	}
}

// A challenge page briefly titles itself "Just a moment..." while the real
// page is still loading. That title must not clear loading: the results page
// that follows would be ignored and its hits never shown.
func TestAChallengeTitleDoesNotEndTheLoad(t *testing.T) {
	panel := newBrowserPanel(SourceFor(SourceHuanmeng))
	panel.Open("https://www.huanmengacg.com/index.php/book/search?action=search&key=test")
	if !panel.State().Loading {
		t.Fatal("a freshly opened page is not loading")
	}
	panel.updateTitle("Just a moment...")
	state := panel.State()
	if !state.Loading {
		t.Error("a challenge title cleared loading; the real results page would be ignored")
	}
	if state.Title != "Just a moment..." {
		t.Errorf("title = %q", state.Title)
	}
	if !strings.Contains(state.Status, "验证") {
		t.Errorf("status = %q, want it to ask for verification", state.Status)
	}
}
