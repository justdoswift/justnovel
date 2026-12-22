package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

// PanelState is what the view reads of the browser panel.
type PanelState struct {
	Status    string
	Title     string
	LastError string
	Loading   bool
	Manual    bool
	Cookies   int
	Loaded    bool
}

// browserPanel is the site's browser: it holds the page the user verifies in,
// hands the app its cookies, and fetches pages the plain HTTP client may not.
//
// The page lives in a window of its own (browserWindow), because the only way
// past a Cloudflare check is a real browser a person can type in. The app's
// window never shows it: the page is a tool beside the app, not a mode of it,
// and putting it away must not stop a download that reads through it.
type browserPanel struct {
	mu        sync.Mutex
	win       *mygo.Window
	view      *mygo.WebView
	browser   *browserWindow
	source    Source
	status    string
	title     string
	lastError string
	loading   bool
	manual    bool
	notified  bool
	loaded    bool
	cookies   int
	userAgent string
	// address is the page's last reported address, for drawing code.
	address string

	// onLoaded runs once each time a page finishes loading. The app sets it
	// per operation and clears it when the operation ends, so a page that
	// settles late cannot start work nobody asked for.
	onLoaded func()
	// onManual runs when the site demands a human.
	onManual func()
	// pendingQuery is a search to submit through the site's own form once the
	// page has loaded, for a site whose search is a POST.
	pendingQuery string
	// finishMu serializes the work a finished page load starts. That work
	// asks the page for its address and HTML, which must happen off the UI
	// thread: doing it inside the WebKit load callback deadlocked the window
	// when a verification page was still running.
	finishMu sync.Mutex
}

// newBrowserPanel builds the panel for a site. The page's web view is attached
// once the browser window makes it, because the window has to exist before the
// page does: a web view that is not placed in a window never loads anything.
func newBrowserPanel(source Source) *browserPanel {
	return &browserPanel{
		source:    source,
		status:    "等待打开页面",
		title:     source.SessionTitle,
		userAgent: "JustNovel",
	}
}

// attach takes the page's web view and the window that shows it, and wires the
// page's events.
func (p *browserPanel) attach(browser *browserWindow, view *mygo.WebView) {
	p.mu.Lock()
	p.browser = browser
	p.view = view
	p.mu.Unlock()
	if view == nil {
		return
	}
	log.Printf("[browser] page attached to browser window")

	view.Page().OnDidFinishLoad(func() {
		// WebKit calls this on the UI thread, inside its own navigation
		// callback. Asking the page for its address or HTML here waits on
		// JavaScript, and while a verification page is still running that
		// wait can never complete: the whole window froze. Run it off the UI
		// thread so the main loop stays free to deliver the page's answer.
		go p.finishedLoading()
	})
	view.Page().OnDidFailLoad(func(err *mygo.LoadError) {
		log.Printf("[browser] load failed: %s (%s)", err.Description, err.URL)
		p.mu.Lock()
		loading := p.loading
		p.lastError = err.Description
		p.mu.Unlock()
		if loading {
			p.set("页面加载失败，请重试。", false)
		}
	})
	view.Page().OnPageTitleUpdated(func(e *mygo.TitleEvent) {
		p.updateTitle(e.Title)
	})
}

// updateTitle records a page title as the page reports it. A challenge page
// briefly titles itself "Just a moment..." while the real page is still on its
// way; treating that as a finished load cleared loading, so the results page
// that followed was dropped as a stray and its results were never read. The
// title is only a hint here: finishedLoading decides when the page has settled
// and what it contains.
func (p *browserPanel) updateTitle(title string) {
	log.Printf("[browser] title: %s", title)
	lowered := strings.ToLower(title)
	blocked := strings.Contains(lowered, "page not found") || strings.Contains(lowered, "just a moment")
	p.mu.Lock()
	p.title = title
	if blocked {
		p.status = "站点返回了拦截页，请完成验证。"
	}
	p.mu.Unlock()
	if blocked {
		p.invalidate()
	}
}

// finishedLoading decides what a finished page load means. It runs off the UI
// thread: asking the page for its address or HTML waits on JavaScript, and
// doing that inside WebKit's load callback could stop the main loop from ever
// delivering the page's answer, freezing the whole window.
func (p *browserPanel) finishedLoading() {
	p.finishMu.Lock()
	defer p.finishMu.Unlock()

	start := time.Now()
	// Record the page even when no operation is waiting for it: a person who
	// navigated by hand still needs the window to offer its read button.
	p.notePage(p.URL())
	p.mu.Lock()
	loading, manual := p.loading, p.manual
	onLoaded := p.onLoaded
	query := p.pendingQuery
	p.pendingQuery = ""
	p.mu.Unlock()
	if !loading {
		return
	}
	log.Printf("[browser] page finished loading, checking content: %s", p.Address())

	// A challenge page also finishes loading. It is not the page the
	// operation asked for, so do not settle on it: ask for a human and
	// wait for the reload that validation triggers. Once the visitor has
	// passed, the site reloads this address with its cookie and the
	// second finish arrives carrying the real page; the challenge check
	// is what separates the two. Settling on the first finish cleared
	// `loading`, so the reload's finish was dropped as a stray and the
	// search waited for a page that had already arrived.
	html := p.eval("document.documentElement.outerHTML")
	if html == "" {
		// The page did not answer within the call's deadline. Do not pretend
		// it loaded and hand an empty page to the operation: keep its query
		// queued and ask for verification, which is the one thing a person
		// can act on.
		if query != "" {
			p.mu.Lock()
			p.pendingQuery = query
			p.mu.Unlock()
		}
		log.Printf("[browser] page finished loading but did not answer; waiting for verification at %s", p.Address())
		p.markManualVerification()
		return
	}
	if looksLikeChallengePage(html) {
		// Keep a pending form search queued: the reload that validation
		// triggers is the page the form has to be submitted from.
		if query != "" {
			p.mu.Lock()
			p.pendingQuery = query
			p.mu.Unlock()
		}
		log.Printf("[browser] challenge page detected at %s, waiting for verification", p.Address())
		p.markManualVerification()
		return
	} else if manual {
		// The challenge is gone: this finish is the page the operation
		// asked for, so the manual flag comes down and it settles below.
		p.mu.Lock()
		p.manual = false
		p.mu.Unlock()
		log.Printf("[browser] verification passed at %s", p.Address())
	}
	// A site whose search is a POST is searched by filling its own form
	// once the page it lives on has loaded. Keep loading on: the results
	// page that follows is the one this operation waits for, and the
	// submit itself is not a result. Clearing loading here made the
	// results' finish event a stray, so the person had to search again.
	if query != "" {
		log.Printf("[browser] submitting search form for %q", query)
		p.set("正在搜索「"+query+"」…", true)
		p.submitSearchForm(query)
		return
	}
	log.Printf("[browser] page loaded in %s: %s", time.Since(start).Round(time.Millisecond), p.Address())
	p.set("页面已加载。", false)

	// A site that blocks the request answers with its own error page,
	// which looks loaded; name it instead of letting the app read a page
	// that holds no catalog.
	go func() {
		text := strings.ToLower(p.eval("document.body ? document.body.innerText.slice(0, 600) : ''"))
		for _, marker := range []string{"page not found", "403 forbidden", "access denied", "just a moment"} {
			if strings.Contains(text, marker) {
				log.Printf("[browser] blocked page marker %q at %s", marker, p.Address())
				p.set("站点返回了拦截页，请完成验证或更换站点。", false)
				return
			}
		}
		if onLoaded != nil {
			log.Printf("[browser] invoking load handler for %s", p.Address())
			onLoaded()
		}
	}()
}

const evalTimeout = 5 * time.Second

var errEvalOnMain = errors.New("browser: page evaluation refused on the UI thread")

// webView returns the page under the panel's lock, nil before it exists.
func (p *browserPanel) webView() *mygo.WebView {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.view
}

// evalValue runs JavaScript off the UI thread with a deadline. Page calls on
// the UI thread can wait on a main loop that is already busy delivering the
// answer, so they are refused rather than allowed to freeze the window.
func (p *browserPanel) evalValue(ctx context.Context, script string) (any, error) {
	if mygo.IsMainThread() {
		log.Printf("[browser] REFUSED page call on the UI thread: %s", scriptSnippet(script))
		return nil, errEvalOnMain
	}
	view := p.webView()
	if view == nil {
		return nil, errors.New("browser: page is not ready")
	}
	start := time.Now()
	timer := time.AfterFunc(2*time.Second, func() {
		log.Printf("[browser] page call still waiting after 2s: %s", scriptSnippet(script))
	})
	value, err := view.Page().EvalContext(ctx, script)
	fired := !timer.Stop()
	took := time.Since(start)
	if fired || took >= time.Second || err != nil {
		log.Printf("[browser] page call finished in %s (err=%v): %s", took.Round(time.Millisecond), err, scriptSnippet(script))
	}
	return value, err
}

func scriptSnippet(script string) string {
	text := strings.Join(strings.Fields(script), " ")
	runes := []rune(text)
	if len(runes) > 120 {
		return string(runes[:120]) + "…"
	}
	return text
}

// State is what the view shows of the panel.
func (p *browserPanel) State() PanelState {
	p.mu.Lock()
	defer p.mu.Unlock()
	return PanelState{Status: p.status, Title: p.title, LastError: p.lastError,
		Loading: p.loading, Manual: p.manual, Cookies: p.cookies, Loaded: p.loaded}
}

// Configure points the panel at a site, clearing its page state.
func (p *browserPanel) Configure(source Source) {
	p.mu.Lock()
	p.source = source
	p.title = source.SessionTitle
	p.status = "等待打开页面"
	p.lastError = ""
	p.manual = false
	p.loaded = false
	p.onLoaded = nil
	p.pendingQuery = ""
	p.mu.Unlock()
	p.invalidate()
}

func (p *browserPanel) set(status string, loading bool) {
	p.mu.Lock()
	p.status = status
	p.loading = loading
	p.mu.Unlock()
	p.invalidate()
}

func (p *browserPanel) invalidate() {
	p.mu.Lock()
	browser := p.browser
	p.mu.Unlock()
	// The app's window draws the page's state too (which page is open, whether
	// it is loading), so it redraws with the browser's own window.
	if p.win != nil {
		p.win.Invalidate()
	}
	if browser != nil {
		browser.Invalidate()
	}
}

// BrowserVisible reports whether the site's own window is on screen, so the
// app's window can say so in its toolbar.
func (p *browserPanel) BrowserVisible() bool {
	p.mu.Lock()
	browser := p.browser
	p.mu.Unlock()
	return browser != nil && browser.Visible()
}

// ShowBrowser brings the site's own window forward.
func (p *browserPanel) ShowBrowser() {
	p.mu.Lock()
	browser := p.browser
	loaded := p.loaded
	home := p.source.HomeURL
	p.mu.Unlock()
	// A browser window with nothing in it is a white field: the person who
	// opens it wants the site, and the site's front page is where its search
	// box and its books are. The page is opened after the window is up and the
	// view exists, because at the first press of the button neither is there
	// yet, and loading it here only queued work behind a view still being made.
	if browser != nil {
		browser.Show()
	}
	if !loaded && home != "" {
		p.openWhenReady(home)
	}
}

// openWhenReady opens a page once the panel has a view to show it in.
//
// A press before the first page exists reaches here with no view at all, and a
// view that is being made arrives a turn later. This waits for that turn rather
// than dropping the address, and gives up rather than waiting forever if the
// engine never comes.
func (p *browserPanel) openWhenReady(page string) {
	go func() {
		p.mu.Lock()
		browser := p.browser
		p.mu.Unlock()
		if browser == nil {
			return
		}
		// One wait, on the page itself: no polling, and no second attempt to
		// make the page from here.
		if browser.ensureView() {
			p.Open(page)
		}
	}()
}

// HideBrowser puts the site's own window away, keeping its page.
func (p *browserPanel) HideBrowser() {
	p.mu.Lock()
	browser := p.browser
	p.mu.Unlock()
	if browser != nil {
		browser.Hide()
	}
}

// Open shows a page in the panel, where the user solves the site's
// verification.
func (p *browserPanel) Open(page string) {
	log.Printf("[browser] open page: %s", page)
	p.mu.Lock()
	p.lastError = ""
	p.manual = false
	p.notified = false
	p.loaded = true
	p.status = "正在打开页面，请确认内容正常显示。"
	p.loading = true
	p.mu.Unlock()

	if view := p.webView(); view != nil {
		if err := view.Page().LoadURL(page); err != nil {
			log.Printf("[browser] load page failed: %v", err)
		}
	}
	p.invalidate()
}

// OnLoaded sets what runs when a page finishes loading.
func (p *browserPanel) OnLoaded(fn func()) {
	p.mu.Lock()
	p.onLoaded = fn
	p.mu.Unlock()
}

// ClearLoaded drops the load handler, so a page that settles after the
// operation ended starts nothing.
func (p *browserPanel) ClearLoaded() {
	p.OnLoaded(nil)
}

// OnManual sets what runs when the site demands a human.
func (p *browserPanel) OnManual(fn func()) {
	p.mu.Lock()
	p.onManual = fn
	p.mu.Unlock()
}

// HTML is the page the panel is showing, as the site sent it.
func (p *browserPanel) HTML() string {
	return p.eval("document.documentElement.outerHTML")
}

// URL is the address the panel is showing.
//
// This asks the page, which waits on the main thread: it is for code running
// off the main thread, such as reading the page a person asked for. Drawing
// code reads Address instead, which never waits.
func (p *browserPanel) URL() string {
	return p.eval("location.href")
}

// Address is the address the panel last reported, without asking the page.
//
// The page's load events keep it current, and drawing code reads this: a view
// that asked the page for its address ran a call that waits on the main
// thread, and drawing happens on that same thread, so it waited on itself.
func (p *browserPanel) Address() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.address
}

// notePage records the address a finished load landed on. It runs on the load
// goroutine and redraws the browser window, so a page opened by hand gets the
// same read button as one an operation opened.
func (p *browserPanel) notePage(address string) {
	if address == "" {
		return
	}
	p.mu.Lock()
	changed := p.address != address
	p.address = address
	p.loaded = true
	loading := p.loading
	p.mu.Unlock()
	if changed && !loading {
		p.invalidate()
	}
}

// SubmitSearchAfterLoad fills the site's own search form and submits it, for a
// site whose search is a POST the panel cannot be pointed at directly.
func (p *browserPanel) SubmitSearchAfterLoad(query string) {
	p.mu.Lock()
	p.pendingQuery = query
	p.mu.Unlock()
}

// submitSearchForm types the query into the site's search box and submits the
// form, which is how a POST search has to be started from inside the page.
func (p *browserPanel) submitSearchForm(query string) {
	script := fmt.Sprintf(`(function(){
		var q = %q;
		var input = document.querySelector('input[name="searchkey"]');
		if (!input) { return 'no-input'; }
		input.value = q;
		var form = input.form;
		if (form) { HTMLFormElement.prototype.submit.call(form); return 'submitted'; }
		return 'no-form';
	})()`, query)
	p.eval(script)
}

func (p *browserPanel) eval(script string) string {
	ctx, cancel := context.WithTimeout(context.Background(), evalTimeout)
	defer cancel()
	value, err := p.evalValue(ctx, script)
	if err != nil {
		return ""
	}
	if str, ok := value.(string); ok {
		return str
	}
	if value == nil {
		return ""
	}
	return fmt.Sprint(value)
}

// Sync reads the panel's cookies and page, after loading a lazily built
// catalog if the site has one.
func (p *browserPanel) Sync(ctx context.Context) (html string, cookies []*http.Cookie, agent string, err error) {
	p.set("正在同步会话...", true)

	if err := p.expandCatalog(ctx); err != nil {
		return "", nil, "", err
	}

	html = p.eval("document.documentElement.outerHTML")
	cookies = p.Cookies()
	agent = p.eval("navigator.userAgent")
	if agent == "" {
		agent = "JustNovel"
	}

	title := p.eval("document.title")
	if title == "" {
		title = p.source.SessionTitle
	}

	p.mu.Lock()
	p.userAgent = agent
	p.cookies = len(cookies)
	p.loading = false
	p.loaded = html != ""
	p.title = title
	if len(cookies) == 0 {
		p.status = "页面会话已同步。"
	} else {
		p.status = fmt.Sprintf("已同步 %d 个 Cookie。", len(cookies))
	}
	p.manual = false
	p.notified = false
	p.mu.Unlock()
	p.invalidate()

	return html, cookies, agent, nil
}

// Cookies reads the site's cookies from the app's cookie store, HTTPOnly ones
// included.
func (p *browserPanel) Cookies() []*http.Cookie {
	var out []*http.Cookie
	seen := map[string]bool{}
	for _, domain := range p.source.CookieDomains {
		list, err := mygo.Cookies.List(mygo.CookieFilter{Domain: domain})
		if err != nil {
			continue
		}
		for _, c := range list {
			key := c.Name + "|" + c.Domain + "|" + c.Path
			if seen[key] {
				continue
			}
			seen[key] = true
			cookie := &http.Cookie{
				Name:     c.Name,
				Value:    c.Value,
				Path:     c.Path,
				Domain:   c.Domain,
				Secure:   c.Secure,
				HttpOnly: c.HTTPOnly,
			}
			if !c.Expires.IsZero() {
				cookie.Expires = c.Expires
			}
			out = append(out, cookie)
		}
	}
	return out
}

// Agent is the browser's user agent, for the HTTP client's requests.
func (p *browserPanel) Agent() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.userAgent == "" {
		return "JustNovel"
	}
	return p.userAgent
}

// expandCatalog clicks the site's button that loads the whole chapter list,
// and waits for it to finish.
func (p *browserPanel) expandCatalog(ctx context.Context) error {
	button := p.source.ExpandButton
	if button == "" || p.webView() == nil {
		return nil
	}

	script := fmt.Sprintf(`(() => {
		const button = document.getElementById(%q);
		if (!button) return 'ready';
		if (!(button.textContent || '').includes('正在')) button.click();
		return 'waiting';
	})()`, button)
	if p.eval(script) == "ready" {
		return nil
	}

	p.set("正在加载完整目录...", true)
	for i := 0; i < 60; i++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
		if p.eval(fmt.Sprintf(`document.getElementById(%q) ? 'waiting' : 'ready'`, button)) == "ready" {
			return nil
		}
	}
	// The site's complete-catalog endpoint is the fallback: sto9's adapter
	// reads it directly, so a button that never settles must not block the
	// sync.
	p.set("完整目录按钮没有响应，继续读取目录...", true)
	return nil
}

// LoadHTML navigates the panel to a page and returns the HTML the browser
// rendered, waiting out Cloudflare's checks. It is the crawler's browser
// fallback.
func (p *browserPanel) LoadHTML(ctx context.Context, page string) (string, error) {
	view := p.webView()
	if view == nil {
		return "", DownloadError{"浏览器会话不可用。"}
	}
	p.mu.Lock()
	p.loaded = true
	p.mu.Unlock()

	if sameNavigation(p.eval("location.href"), page) {
		html := p.eval("document.documentElement.outerHTML")
		if html != "" && !looksLikeChallengePage(html) {
			return html, nil
		}
	}

	// Once the browser has passed the site's verification, a same-origin
	// fetch carries its cookies and fingerprint without navigating the panel
	// away from the catalog. It is much faster than loading every chapter as
	// a page, and falls back to a navigation when the site refuses it.
	if html, ok := p.fetchInPage(ctx, page); ok {
		return html, nil
	}

	p.set("正在通过浏览器会话加载 "+fileNameOf(page)+"...", true)
	if err := view.Page().LoadURL(page); err != nil {
		return "", DownloadError{"浏览器会话没有成功发起加载。"}
	}

	deadline := time.Now().Add(45 * time.Second)
	challenges := 0
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(400 * time.Millisecond):
		}

		html := p.eval("document.documentElement.outerHTML")
		current := p.eval("location.href")
		if html == "" {
			continue
		}
		if looksLikeChallengePage(html) {
			challenges++
			p.set("站点正在完成 Cloudflare 验证，等待自动跳转...", true)
			if challenges >= 3 {
				p.markManualVerification()
			}
			continue
		}
		ready := p.eval("document.readyState")
		if ready != "complete" && ready != "interactive" {
			continue
		}
		if current != "" && p.source.OwnPage(current) && !sameNavigation(current, page) {
			continue
		}
		p.mu.Lock()
		p.loading = false
		p.manual = false
		p.status = "浏览器会话已拿到章节内容。"
		p.mu.Unlock()
		p.invalidate()
		return html, nil
	}

	return "", SessionError{"浏览器会话仍停留在 Cloudflare 挑战页。请先在浏览器面板完成验证后重试。"}
}

// FetchBytes reads a file through the page's own fetch, the way a cover is
// read: the session the user got past the site's check answers it, and the
// bytes never touch the app's own network stack.
func (p *browserPanel) FetchBytes(ctx context.Context, page string) ([]byte, error) {
	if p.webView() == nil {
		return nil, DownloadError{"浏览器会话不可用。"}
	}
	script := fmt.Sprintf(`(async () => {
		try {
			const response = await fetch(%q, {credentials: 'include', redirect: 'follow'});
			const buffer = new Uint8Array(await response.arrayBuffer());
			let text = '';
			for (let i = 0; i < buffer.length; i += 8192) {
				text += String.fromCharCode.apply(null, buffer.subarray(i, i + 8192));
			}
			return {status: response.status, data: btoa(text)};
		} catch (error) {
			return {status: 0, data: '', error: String(error)};
		}
	})()`, page)

	value, err := p.evalValue(ctx, script)
	if err != nil {
		return nil, DownloadError{"读取封面失败：" + err.Error()}
	}
	result, ok := value.(map[string]any)
	if !ok {
		return nil, DownloadError{"读取封面失败。"}
	}
	status, _ := result["status"].(float64)
	data, _ := result["data"].(string)
	if status < 200 || status >= 300 || data == "" {
		return nil, DownloadError{fmt.Sprintf("读取封面失败（HTTP %.0f）。", status)}
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil || len(raw) == 0 {
		return nil, DownloadError{"读取封面失败：图片数据无效。"}
	}
	return raw, nil
}

// fetchInPage reads a page with the browser's own fetch, so the request
// carries the session's cookies and browser fingerprint without navigating
// the panel. It reports false when the site refuses the fetch or answers
// with a challenge, in which case LoadHTML navigates to the page.
func (p *browserPanel) fetchInPage(ctx context.Context, page string) (string, bool) {
	if p.webView() == nil {
		return "", false
	}
	current := p.eval("location.href")
	if current == "" || current == "about:blank" {
		return "", false
	}

	script := fmt.Sprintf(`try {
		const response = await fetch(%q, {
			credentials: 'include',
			redirect: 'follow',
			headers: {'Accept': 'text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8'}
		});
		const text = await response.text();
		return {status: response.status, url: response.url, text: text};
	} catch (error) {
		return {status: 0, url: '', text: '', error: String(error)};
	}`, page)

	value, err := p.evalValue(ctx, script)
	if err != nil {
		return "", false
	}
	result, ok := value.(map[string]any)
	if !ok {
		return "", false
	}
	status, _ := result["status"].(float64)
	text, _ := result["text"].(string)
	if status < 200 || status >= 300 || text == "" || looksLikeChallengePage(text) {
		return "", false
	}

	p.mu.Lock()
	p.loading = false
	p.manual = false
	p.status = "浏览器会话已拿到章节内容。"
	p.mu.Unlock()
	p.invalidate()
	return text, true
}

func (p *browserPanel) markManualVerification() {
	p.mu.Lock()
	first := !p.notified
	p.manual = true
	p.notified = true
	p.status = "检测到 Cloudflare 验证，请在浏览器面板完成验证。"
	onManual := p.onManual
	p.mu.Unlock()
	log.Printf("[browser] manual verification requested, showing browser window")
	p.invalidate()

	// The one moment the browser has to be in front of the user.
	if onManual != nil {
		onManual()
	}

	if first && mygo.NotificationsSupported() {
		note := mygo.NewNotification(mygo.NotificationOptions{
			Title: "需要完成 Cloudflare 验证",
			Body:  "检测到站点触发了 Cloudflare 验证，请在浏览器面板中完成人工验证，然后重试。",
		})
		go func() { _ = note.Show() }()
	}
}

// WebView is the native view the window places.
func (p *browserPanel) WebView() *mygo.WebView { return p.webView() }

// sameNavigation compares two URLs by host and path, ignoring the query and
// the fragment.
func sameNavigation(a, b string) bool {
	ua, ub := mustParseURL(a), mustParseURL(b)
	if ua.Host == "" || ub.Host == "" {
		return false
	}
	return strings.EqualFold(ua.Host, ub.Host) && strings.TrimSuffix(ua.Path, "/") == strings.TrimSuffix(ub.Path, "/")
}

// fileNameOf is the last path segment of a page, for the panel's status line.
func fileNameOf(page string) string {
	u := mustParseURL(page)
	if u.Path == "" {
		return u.Host
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	return parts[len(parts)-1]
}
