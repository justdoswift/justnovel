package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// searchDirectly asks a site for its search results with a plain request.
//
// It reports three things: the books it found, whether the site refused the
// request so the browser has to take over, and a real error. An empty result
// is not an error and does not ask for the browser: the site answered, it just
// has no such book.
func searchDirectly(ctx context.Context, source Source, query string) ([]SearchHit, bool, error) {
	return searchDirectlyWith(ctx, source, query, nil, nil)
}

// SiteSession is what the browser panel holds for a site: the cookies and the
// user agent once a human has passed whatever check the site asks for.
//
// A site that gates its search behind a challenge accepts the plain request
// once that check has been passed in the panel, because the cookie it sets
// travels with the request. Searching with the panel's session is what keeps
// the search from asking for the check on every run.
type SiteSession struct {
	Cookies []*http.Cookie
	Agent   string
}

// searchDirectlyWith asks a site for its search results with a plain request
// that carries session's cookies and user agent, when there is one.
func searchDirectlyWith(ctx context.Context, source Source, query string, session *SiteSession, watch func(host string, cookies []*http.Cookie)) ([]SearchHit, bool, error) {
	// biquge.wiki has no search endpoint to call: its site scans a static
	// index in the browser, and the app scans the same index.
	if source.Kind == SourceBiqugeWiki {
		return searchBiqugeWiki(ctx, query)
	}
	// Most sources try only the typed query. A source with fallbacks (such as
	// one whose search matches titles literally) tries each shorter keyword in
	// turn and stops at the first that finds books.
	var last []SearchHit
	for _, keyword := range source.searchQueries(query) {
		hits, blocked, err := searchDirectlyOnce(ctx, source, keyword, session, watch)
		if err != nil || blocked {
			return hits, blocked, err
		}
		if len(hits) > 0 {
			return hits, false, nil
		}
		last = hits
	}
	return last, false, nil
}

// searchDirectlyOnce asks a site for one keyword's results with a plain
// request that carries session's cookies and user agent, when there is one.
func searchDirectlyOnce(ctx context.Context, source Source, query string, session *SiteSession, watch func(host string, cookies []*http.Cookie)) ([]SearchHit, bool, error) {
	target := source.searchURL(query)
	if target == "" {
		return nil, false, errors.New("这个站点还不支持搜索。")
	}

	req, err := buildSearchRequest(ctx, source, target, query)
	if err != nil {
		return nil, false, err
	}
	if session != nil {
		if session.Agent != "" {
			// The browser's own agent, not a stand-in: the site checked the
			// session against that client.
			req.Header.Set("User-Agent", session.Agent)
		}
		for _, cookie := range session.Cookies {
			req.AddCookie(cookie)
		}
	}

	client := &http.Client{Timeout: 25 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, false, ctx.Err()
		}
		return nil, false, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, false, err
	}
	page := decodePageWithCharset(raw, resp.Header.Get("Content-Type"))

	if resp.StatusCode == http.StatusForbidden || looksLikeChallengePage(page) {
		return nil, true, nil
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, true, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, false, fmt.Errorf("%s 返回了 %d", source.Name, resp.StatusCode)
	}

	// A site that answers its search with something other than a results
	// page (its homepage, a 404) has not searched at all. Saying "no such
	// book" there sends the user to try keyword after keyword against a
	// broken endpoint, so it is reported as the site refusing, which hands
	// the search to the browser panel.
	if !source.answeredSearch(page) {
		return nil, true, nil
	}
	if watch != nil {
		if host := req.URL.Hostname(); host != "" {
			watch(host, resp.Cookies())
		}
	}

	base, err := url.Parse(target)
	if err != nil {
		return nil, false, err
	}
	return source.parseSearch(page, base), false, nil
}

// buildSearchRequest builds the request the site's own form would send. 思兔
// and 69书吧 take a POST form; 飘天文学 takes the query in the URL.
func buildSearchRequest(ctx context.Context, source Source, target, query string) (*http.Request, error) {
	var req *http.Request
	var err error
	if source.Kind == SourceSto9 || source.Kind == SourceShuba69 {
		body := sto9SearchForm(query).Encode()
		if source.Kind == SourceShuba69 {
			body = shuba69SearchForm(query)
		}
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	} else {
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return nil, err
		}
	}

	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	return req, nil
}
