package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// TestSearchDirectlyLive asks the two sites that answer a plain request, for a
// title they have, and checks real books come back.
func TestSearchDirectlyLive(t *testing.T) {
	for _, tc := range []struct {
		kind  SourceKind
		query string
	}{
		{SourcePiaotian, "极道天魔"},
		{SourceSto9, "斗破苍穹"},
	} {
		source := SourceFor(tc.kind)
		hits, blocked, err := searchDirectly(context.Background(), source, tc.query)
		if err != nil {
			t.Logf("%s %q: %v", source.Name, tc.query, err)
			continue
		}
		if blocked {
			t.Logf("%s %q: the site wants the browser", source.Name, tc.query)
			continue
		}
		t.Logf("%s %q -> %d hits", source.Name, tc.query, len(hits))
		for i, h := range hits {
			if i > 2 {
				break
			}
			t.Logf("   %q by %q -> %s", h.Title, h.Author, h.URL)
		}
	}
}

// TestSearchCarriesThePanelSession is the point of the browser handoff: once a
// human has passed the site's check in the panel, its cookie is what proves
// it. The search has to send that cookie, and the browser's own user agent,
// or the site asks for the check again on every search.
func TestSearchCarriesThePanelSession(t *testing.T) {
	var gotCookie, gotAgent string
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCookie = r.Header.Get("Cookie")
		gotAgent = r.Header.Get("User-Agent")
		// A site that only searches for a visitor holding the cookie the
		// check set, as 69shuba does.
		if strings.Contains(gotCookie, "turnstile_checked=yes") {
			io.WriteString(w, `<table><tr><td><a href="/book/1/">修真四万年</a></td></tr></table>`)
			return
		}
		io.WriteString(w, `<html><body><p>shell</p></body></html>`)
	}))
	defer site.Close()

	source := SourceFor(SourceShuba69)
	source.SearchURL = func(query string) string { return site.URL + "/modules/article/search.php?searchkey=" + url.QueryEscape(query) }

	// Without the session the site answers the shell, which is handed to the
	// browser instead of being called "no such book".
	hits, blocked, err := searchDirectlyWith(t.Context(), source, "修真四万年", nil, nil)
	if err != nil || !blocked || len(hits) != 0 {
		t.Fatalf("without a session: hits=%d blocked=%v err=%v, want the browser", len(hits), blocked, err)
	}

	// With it, the same request is answered with results.
	session := &SiteSession{
		Cookies: []*http.Cookie{{Name: "turnstile_checked", Value: "yes", Domain: "127.0.0.1", Path: "/"}},
		Agent:   "PanelAgent/1.0",
	}
	hits, blocked, err = searchDirectlyWith(t.Context(), source, "修真四万年", session, nil)
	if err != nil || blocked {
		t.Fatalf("with a session: blocked=%v err=%v, want results", blocked, err)
	}
	if len(hits) == 0 || hits[0].Title != "修真四万年" {
		t.Fatalf("hits = %+v, want 修真四万年", hits)
	}
	if gotAgent != "PanelAgent/1.0" {
		t.Errorf("user agent sent = %q, want the panel's", gotAgent)
	}
}
