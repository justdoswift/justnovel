package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
)

// SessionError means the site asked for a browser session: a Cloudflare
// challenge, or a request it refused. The user solves it in the browser
// panel.
type SessionError struct{ Message string }

func (e SessionError) Error() string { return e.Message }

// DownloadError is a failed request or an unreadable page.
type DownloadError struct{ Message string }

func (e DownloadError) Error() string { return e.Message }

// BrowserLoader loads a page through the app's browser panel, for requests
// the site refuses to the plain HTTP client.
type BrowserLoader func(ctx context.Context, page string) (string, error)

// Crawler fetches the pages of one source, with the session's cookies and
// the source's retry policy.
type Crawler struct {
	source  Source
	adapter Adapter
	client  *http.Client
	agent   string
	referer string
	browser BrowserLoader
	// byteLoader reads a file through the browser session when the plain
	// request is refused, such as an illustration behind the site's check.
	byteLoader func(context.Context, string) ([]byte, error)
	// browserStreak counts chapters in a row the site refused to the plain
	// HTTP client, so a blocked site is read through the browser at once
	// instead of paying a refused request for every chapter.
	browserStreak int
	// onWait reports a rate-limit wait as it starts (the delay) and as it
	// ends (zero), so the window can count it down instead of looking stuck.
	onWait func(time.Duration)
}

// SetWaitReporter sets what hears about a rate-limit wait.
func (c *Crawler) SetWaitReporter(fn func(time.Duration)) { c.onWait = fn }

// SetByteLoader sets the browser-session file reader used as a fallback for
// illustration downloads.
func (c *Crawler) SetByteLoader(fn func(context.Context, string) ([]byte, error)) {
	c.byteLoader = fn
}

// NewCrawler builds a crawler of the source.
func NewCrawler(source Source, agent, referer string, cookies []*http.Cookie, browser BrowserLoader) *Crawler {
	jar, _ := cookiejar.New(nil)
	if len(cookies) > 0 {
		byHost := map[string][]*http.Cookie{}
		for _, c := range cookies {
			host := strings.TrimPrefix(c.Domain, ".")
			if host == "" {
				host = strings.TrimPrefix(referer, "https://")
				if i := strings.IndexAny(host, "/:"); i >= 0 {
					host = host[:i]
				}
			}
			byHost[host] = append(byHost[host], c)
		}
		for host, list := range byHost {
			u, err := url.Parse("https://" + host + "/")
			if err != nil {
				continue
			}
			jar.SetCookies(u, list)
		}
	}
	if referer != "" {
		if u, err := url.Parse(referer); err == nil {
			if list, ok := cookiesForHost(jar, u); ok {
				jar.SetCookies(u, list)
			}
		}
	}

	return &Crawler{
		source:  source,
		adapter: AdapterFor(source.Kind),
		agent:   agent,
		referer: referer,
		browser: browser,
		client: &http.Client{
			Jar:     jar,
			Timeout: 30 * time.Second,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 10 {
					return errors.New("too many redirects")
				}
				return nil
			},
		},
	}
}

func cookiesForHost(jar http.CookieJar, u *url.URL) ([]*http.Cookie, bool) {
	list := jar.Cookies(u)
	return list, len(list) > 0
}

// FetchCatalog reads the catalog page, preferring the HTML the browser
// panel already shows.
func (c *Crawler) FetchCatalog(ctx context.Context, page string, preferredHTML string) (BookCatalog, error) {
	base, err := url.Parse(page)
	if err != nil {
		return BookCatalog{}, DownloadError{"目录页 URL 无效。"}
	}

	if preferredHTML != "" && !looksLikeChallengePage(preferredHTML) {
		if len(c.adapter.SupplementURLs(base)) > 0 || len(c.adapter.CatalogPageURLs(preferredHTML, base)) > 0 {
			if catalog, err := c.parseWithSupplements(ctx, preferredHTML, base); err == nil {
				return catalog, nil
			}
		} else if catalog, err := c.adapter.ParseCatalog(preferredHTML, base); err == nil && len(catalog.Chapters) > 0 {
			return c.withMetadata(ctx, catalog, preferredHTML, base), nil
		}
	}

	html, _, err := c.fetch(ctx, page, true, nil)
	if err != nil {
		return BookCatalog{}, err
	}
	if looksLikeChallengePage(html) {
		return BookCatalog{}, SessionError{"抓取到的还是 Cloudflare 挑战页。请先在浏览器面板里确认正文页面能正常打开，再重试。"}
	}
	return c.parseWithSupplements(ctx, html, base)
}

// maxCatalogPages bounds a paged catalog, so a site that links its last page
// back to the first cannot make the app fetch forever.
const maxCatalogPages = 64

// catalogDocument is one page of a catalog and the address it was fetched
// from, so a link on later pages still resolves against the right address.
type catalogDocument struct {
	html string
	base *url.URL
}

func (c *Crawler) parseWithSupplements(ctx context.Context, primary string, base *url.URL) (BookCatalog, error) {
	primaryCatalog, primaryErr := c.adapter.ParseCatalog(primary, base)

	supplements := c.adapter.SupplementURLs(base)
	documents := []catalogDocument{{html: primary, base: base}}
	seen := map[string]bool{base.String(): true}
	fetchedSupplements := 0
	var supplementErr error
	for _, supplement := range supplements {
		if supplement == nil || seen[supplement.String()] {
			continue
		}
		seen[supplement.String()] = true
		html, _, err := c.fetch(ctx, supplement.String(), true, nil)
		if err != nil {
			supplementErr = err
			continue
		}
		if looksLikeChallengePage(html) {
			supplementErr = SessionError{"完整目录请求仍然返回挑战页。请确认浏览器面板当前能正常打开这个站点后重试。"}
			continue
		}
		documents = append(documents, catalogDocument{html: html, base: supplement})
		fetchedSupplements++
	}

	// A site that pages its catalog on the same book address (速读谷's
	// /<book>/p-2.html and so on) cannot name those pages from the address
	// alone. Ask the page itself for its next link and keep walking until the
	// page says there is no more. A failed page is an error: quietly returning
	// part of a catalog would look like a shorter book.
	for i := 0; i < len(documents); i++ {
		for _, next := range c.adapter.CatalogPageURLs(documents[i].html, documents[i].base) {
			if next == nil || seen[next.String()] {
				continue
			}
			if len(documents) >= maxCatalogPages {
				return BookCatalog{}, DownloadError{fmt.Sprintf("目录页超过 %d 页，已停止读取。", maxCatalogPages)}
			}
			seen[next.String()] = true
			html, _, err := c.fetch(ctx, next.String(), true, nil)
			if err != nil {
				return BookCatalog{}, err
			}
			if looksLikeChallengePage(html) {
				return BookCatalog{}, SessionError{"完整目录请求仍然返回挑战页。请确认浏览器面板当前能正常打开这个站点后重试。"}
			}
			documents = append(documents, catalogDocument{html: html, base: next})
		}
	}

	for _, metadata := range c.adapter.MetadataURLs(base) {
		if html, _, err := c.fetch(ctx, metadata.String(), true, nil); err == nil && !looksLikeChallengePage(html) {
			documents = append(documents, catalogDocument{html: html, base: metadata})
		}
	}

	if len(supplements) > 0 && fetchedSupplements == 0 {
		if supplementErr != nil {
			return BookCatalog{}, supplementErr
		}
		return BookCatalog{}, DownloadError{"完整目录接口没有返回内容。"}
	}

	if len(documents) > 1 {
		htmls := make([]string, 0, len(documents))
		for _, document := range documents {
			htmls = append(htmls, document.html)
		}
		if merged, err := c.adapter.ParseCatalog(strings.Join(htmls, "\n"), base); err == nil && len(merged.Chapters) > 0 {
			return merged, nil
		}
	}

	if primaryErr == nil && len(primaryCatalog.Chapters) > 0 {
		return primaryCatalog, nil
	}
	if primaryErr != nil {
		return BookCatalog{}, primaryErr
	}
	return BookCatalog{}, DownloadError{"目录页里没有找到章节链接，可能站点结构有变化。"}
}

func (c *Crawler) withMetadata(ctx context.Context, catalog BookCatalog, primary string, base *url.URL) BookCatalog {
	urls := c.adapter.MetadataURLs(base)
	if len(urls) == 0 {
		return catalog
	}
	documents := []string{primary}
	for _, metadata := range urls {
		if html, _, err := c.fetch(ctx, metadata.String(), true, nil); err == nil {
			documents = append(documents, html)
		}
	}
	if len(documents) == 1 {
		return catalog
	}
	if merged, err := c.adapter.ParseCatalog(strings.Join(documents, "\n"), base); err == nil && len(merged.Chapters) > 0 {
		return merged
	}
	return catalog
}

// maxChapterPages bounds how many pages one chapter may continue across: a
// site with a loop in its 下一页 links cannot make the app fetch forever.
const maxChapterPages = 32

// FetchChapter reads one chapter, following its later pages when the site
// splits a chapter across several of them, and falling back to the browser
// panel when the site refuses a request.
func (c *Crawler) FetchChapter(ctx context.Context, chapter ChapterRef, onTransport func(Transport)) (Chapter, Transport, error) {
	if onTransport == nil {
		onTransport = func(Transport) {}
	}

	html, transport, err := c.fetchChapterHTML(ctx, chapter.URL, onTransport)
	if err != nil {
		return Chapter{}, transport, chapterError(chapter, err)
	}
	pages := []string{html}
	pageURLs := []*url.URL{mustParseURL(chapter.URL)}
	seen := map[string]bool{pageURLs[0].String(): true}
	for {
		next := c.adapter.NextChapterPageURL(pages[len(pages)-1], pageURLs[len(pageURLs)-1])
		if next == nil {
			break
		}
		if len(pages) >= maxChapterPages {
			return Chapter{}, transport, chapterError(chapter,
				fmt.Errorf("章节分页超过 %d 页，已停止读取。", maxChapterPages))
		}
		key := next.String()
		if seen[key] {
			return Chapter{}, transport, chapterError(chapter,
				errors.New("章节的下一页链接指回了已经读过的页面。"))
		}
		seen[key] = true
		nextHTML, nextTransport, err := c.fetchChapterHTML(ctx, key, onTransport)
		if err != nil {
			return Chapter{}, transport, chapterError(chapter, fmt.Errorf("第 %d 页：%w", len(pages)+1, err))
		}
		pages = append(pages, nextHTML)
		pageURLs = append(pageURLs, next)
		transport = nextTransport
	}

	content, err := c.adapter.ParseChapter(strings.Join(pages, "\n"), pageURLs[0])
	if err != nil {
		return Chapter{}, transport, chapterError(chapter, err)
	}
	content.Order = chapter.Order
	c.fetchChapterImages(ctx, &content)
	return content, transport, nil
}

// fetchChapterImages downloads the chapter's illustrations in reading order.
// A failed illustration never fails the chapter: the text or placeholder stays
// usable, and EPUB writes only the images that actually arrived.
func (c *Crawler) fetchChapterImages(ctx context.Context, content *Chapter) {
	for i := range content.Images {
		image := &content.Images[i]
		if len(image.Data) > 0 || image.URL == "" {
			continue
		}
		data, err := c.fetchImage(ctx, image.URL)
		if err != nil {
			continue
		}
		mediaType, ext, ok := sniffCover(data)
		if !ok {
			continue
		}
		image.Data = data
		image.MediaType = mediaType
		image.Ext = ext
	}
}

func (c *Crawler) fetchImage(ctx context.Context, page string) ([]byte, error) {
	data, err := c.fetchImageHTTP(ctx, page)
	if err == nil {
		return data, nil
	}
	if c.byteLoader != nil {
		if fallback, fallbackErr := c.byteLoader(ctx, page); fallbackErr == nil && len(fallback) > 0 {
			return fallback, nil
		}
	}
	return nil, err
}

func (c *Crawler) fetchImageHTTP(ctx context.Context, page string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, page, nil)
	if err != nil {
		return nil, DownloadError{"图片 URL 无效：" + page}
	}
	agent := c.agent
	if agent == "" {
		agent = "JustNovel"
	}
	req.Header.Set("User-Agent", agent)
	req.Header.Set("Accept", "image/avif,image/webp,image/apng,image/*,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh-Hans;q=0.9,en;q=0.6")
	if c.referer != "" {
		req.Header.Set("Referer", c.referer)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, DownloadError{err.Error()}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, DownloadError{fmt.Sprintf("请求图片 %s 失败：HTTP %d。", page, resp.StatusCode)}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 24<<20))
	if err != nil {
		return nil, DownloadError{err.Error()}
	}
	if len(data) == 0 {
		return nil, DownloadError{"图片内容为空：" + page}
	}
	return data, nil
}

// fetchChapterHTML loads one page of a chapter, falling back to the browser
// panel when the site refuses the plain request.
func (c *Crawler) fetchChapterHTML(ctx context.Context, page string, onTransport func(Transport)) (string, Transport, error) {
	if c.browser != nil && c.browserStreak >= 2 {
		onTransport(TransportBrowser)
		if html, ok := c.fetchChapterThroughBrowser(ctx, page); ok {
			c.browserStreak++
			return html, TransportBrowser, nil
		}
	}

	html, transport, err := c.fetch(ctx, page, false, onTransport)
	if err != nil {
		var sessionErr SessionError
		if errors.As(err, &sessionErr) && c.browser != nil {
			onTransport(TransportBrowser)
			browserHTML, browserErr := c.browser(ctx, page)
			if browserErr != nil {
				c.browserStreak = 0
				return "", transport, DownloadError{fmt.Sprintf("请求 %s 失败。%s 浏览器回退也失败：%s",
					page, sessionErr.Error(), browserErr.Error())}
			}
			html, transport = browserHTML, TransportBrowser
			c.browserStreak++
		} else {
			c.browserStreak = 0
			return "", transport, err
		}
	} else {
		c.browserStreak = 0
	}

	if looksLikeChallengePage(html) {
		return "", transport, SessionError{"章节页仍然返回 Cloudflare 挑战页。请确认浏览器面板当前能正常打开这个站点后重试。"}
	}
	return html, transport, nil
}

// fetchChapterThroughBrowser reads a page in the browser panel and checks
// that the adapter can parse it, reporting whether it succeeded.
func (c *Crawler) fetchChapterThroughBrowser(ctx context.Context, page string) (string, bool) {
	html, err := c.browser(ctx, page)
	if err != nil || looksLikeChallengePage(html) {
		return "", false
	}
	if _, err := c.adapter.ParseChapter(html, mustParseURL(page)); err != nil {
		return "", false
	}
	return html, true
}

func chapterError(chapter ChapterRef, err error) error {
	return DownloadError{fmt.Sprintf("第 %d 章《%s》加载失败：%s\n%s", chapter.Order, chapter.Title, err.Error(), chapter.URL)}
}

// fetch requests a page with retries, rate-limit waits and the browser
// fallback the catalog and chapter requests differ in.
func (c *Crawler) fetch(ctx context.Context, page string, isCatalog bool, onTransport func(Transport)) (string, Transport, error) {
	rateLimitWaits := 0
	transientRetries := 0
	rateLimitDeadline := time.Now().Add(45 * time.Second)

	for {
		if err := ctx.Err(); err != nil {
			return "", TransportSession, err
		}

		html, status, retryAfter, err := c.request(ctx, page)
		if err == nil && status == 0 {
			if looksLikeChallengePage(html) {
				return "", TransportSession, SessionError{"返回了 Cloudflare 挑战页。请先在浏览器面板里完成验证。"}
			}
			return html, TransportSession, nil
		}
		if status != 0 {
			if c.source.RateLimitCodes[status] && !isCatalog {
				rateLimitWaits++
				if !c.source.RetryRateLimitForever && rateLimitWaits > c.source.MaxRateLimitWait {
					return "", TransportSession, DownloadError{fmt.Sprintf("请求 %s 失败。已自动重试，当前仍未恢复：HTTP %d。", page, status)}
				}
				if time.Now().After(rateLimitDeadline) {
					return "", TransportSession, DownloadError{fmt.Sprintf("站点持续限流（HTTP %d），已等待 45 秒。请稍后重试，或先在浏览器面板打开章节页。", status)}
				}
				delay := c.source.RateLimitDelay
				if retryAfter > 0 {
					delay = retryAfter
				}
				if remaining := time.Until(rateLimitDeadline); delay > remaining {
					delay = remaining
				}
				if c.onWait != nil {
					c.onWait(delay)
				}
				err := sleepCtx(ctx, delay)
				if c.onWait != nil {
					c.onWait(0)
				}
				if err != nil {
					return "", TransportSession, err
				}
				continue
			}
			if status == http.StatusForbidden {
				return "", TransportSession, SessionError{fmt.Sprintf("请求疑似被站点拦截（HTTP 403）。请确认浏览器面板当前能正常打开该站点后重试。")}
			}
			if status >= 500 && status < 600 && transientRetries < 2 {
				delay := 2 * time.Second
				if transientRetries == 1 {
					delay = 5 * time.Second
				}
				transientRetries++
				if err := sleepCtx(ctx, delay+time.Duration(rand.Int64N(int64(400*time.Millisecond)))); err != nil {
					return "", TransportSession, err
				}
				continue
			}
			return "", TransportSession, DownloadError{fmt.Sprintf("请求 %s 失败：HTTP %d。", page, status)}
		}

		if isTransientNetworkError(err) && transientRetries < 2 {
			delay := 2 * time.Second
			if transientRetries == 1 {
				delay = 5 * time.Second
			}
			transientRetries++
			if err := sleepCtx(ctx, delay); err != nil {
				return "", TransportSession, err
			}
			continue
		}
		return "", TransportSession, DownloadError{err.Error()}
	}
}

// request sends one HTTP request and returns the decoded page, the HTTP
// status, and how long Retry-After asked to wait.
func (c *Crawler) request(ctx context.Context, page string) (string, int, time.Duration, error) {
	// biquge.wiki keeps its catalog and its prose behind a JSON API rather
	// than in its pages; the API's answers are laid out as the HTML every
	// other site already serves, so one parser reads them all.
	if c.source.Kind == SourceBiqugeWiki {
		if html, status, wait, handled, err := c.apibiRequest(ctx, page); handled {
			return html, status, wait, err
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, page, nil)
	if err != nil {
		return "", 0, 0, DownloadError{"URL 无效：" + page}
	}
	agent := c.agent
	if agent == "" {
		agent = "JustNovel"
	}
	req.Header.Set("User-Agent", agent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh-Hans;q=0.9,en;q=0.6")
	if c.referer != "" {
		req.Header.Set("Referer", c.referer)
	}

	resp, err := c.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", 0, 0, ctx.Err()
		}
		return "", 0, 0, DownloadError{err.Error()}
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return "", resp.StatusCode, 0, DownloadError{err.Error()}
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return "", resp.StatusCode, retryAfter(resp.Header.Get("Retry-After")), nil
	}
	return decodePageWithCharset(body, resp.Header.Get("Content-Type")), 0, 0, nil
}

// decodePage reads a page in the encoding it declares, falling back from
// UTF-16 with a byte order mark, through UTF-8, to GB18030, the encoding of
// the older Chinese sites.
func decodePage(body []byte) string { return decodePageWithCharset(body, "") }

// decodePageWithCharset reads a page the way its own declarations say: the
// HTTP Content-Type's charset first, then the page's meta tag, then the bytes
// themselves.
//
// The bytes decide over a declaration that contradicts them, because sites do
// declare utf-8 while sending GBK, and a page whose declaration is trusted
// blindly would be garbage.
//
// Decoding is tolerant on purpose. A body cut short mid-character (a dropped
// connection, a truncated read) used to fail the decoder and fall through to
// the raw bytes, which the window then drew as Latin letters and diamonds:
// one unreadable byte turned a whole chapter into mojibake. Now whatever the
// decoder managed to convert is kept, and only the broken byte becomes a
// replacement character.
func decodePageWithCharset(body []byte, contentType string) string {
	if len(body) >= 2 && ((body[0] == 0xFF && body[1] == 0xFE) || (body[0] == 0xFE && body[1] == 0xFF)) {
		if converted, _, err := transform.Bytes(unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewDecoder(), body); err == nil {
			return string(converted)
		}
	}
	switch declaredCharset(body, contentType) {
	case "utf-8":
		if validUTF8(body) {
			return string(body)
		}
		return decodeNative(body)
	case "gbk", "gb2312", "gb18030":
		if text, ok := utf8WhenLegal(body); ok {
			return text
		}
		return decodeTolerant(body, simplifiedchinese.GB18030.NewDecoder())
	case "big5":
		if text, ok := utf8WhenLegal(body); ok {
			return text
		}
		return decodeTolerant(body, traditionalchinese.Big5.NewDecoder())
	}
	return decodeNative(body)
}

// decodeNative reads a page that declares nothing, judging by its bytes: valid
// UTF-8 is UTF-8, otherwise the Chinese sites' GB18030, and Big5 when that is
// what the bytes turn into.
func decodeNative(body []byte) string {
	if validUTF8(body) {
		return string(body)
	}
	if text := decodeTolerant(body, simplifiedchinese.GB18030.NewDecoder()); plausibleText(text) {
		return text
	}
	if text := decodeTolerant(body, traditionalchinese.Big5.NewDecoder()); plausibleText(text) {
		return text
	}
	return decodeTolerant(body, simplifiedchinese.GB18030.NewDecoder())
}

// decodeTolerant decodes as much as the decoder can, keeping the part it read
// before a bad byte. The result is valid UTF-8 even when the input was not.
func decodeTolerant(body []byte, decoder transform.Transformer) string {
	converted, _, _ := transform.Bytes(decoder, body)
	if len(converted) == 0 {
		return strings.ToValidUTF8(string(body), "\uFFFD")
	}
	return strings.ToValidUTF8(string(converted), "\uFFFD")
}

// utf8WhenLegal returns the body as text when it is already valid UTF-8 and
// carries something beyond ASCII: a page whose declaration says GBK cannot be
// a GBK page if its bytes are legal UTF-8 Chinese.
func utf8WhenLegal(body []byte) (string, bool) {
	if !validUTF8(body) {
		return "", false
	}
	for _, r := range string(body) {
		if r > 127 {
			return string(body), true
		}
	}
	return "", false
}

// plausibleText reports whether a decode reads as text rather than noise: most
// characters are printable, and few of them are replacements.
func plausibleText(text string) bool {
	runes := []rune(text)
	if len(runes) == 0 {
		return false
	}
	bad := 0
	for _, r := range runes {
		if r == '\uFFFD' || (r < 32 && r != '\n' && r != '\r' && r != '\t') {
			bad++
		}
	}
	return float64(bad)/float64(len(runes)) < 0.1
}

// declaredCharset reads the encoding a page names, from the HTTP header or
// from its own meta tag.
func declaredCharset(body []byte, contentType string) string {
	if charset := charsetFromContentType(contentType); charset != "" {
		return charset
	}
	head := body
	if len(head) > 4096 {
		head = head[:4096]
	}
	return charsetFromMeta(strings.ToLower(string(head)))
}

// charsetFromContentType reads charset=utf-8 from a Content-Type header.
func charsetFromContentType(contentType string) string {
	lowered := strings.ToLower(contentType)
	i := strings.Index(lowered, "charset=")
	if i < 0 {
		return ""
	}
	value := lowered[i+len("charset="):]
	value = strings.TrimLeft(value, "\"' ")
	end := strings.IndexAny(value, ";\">' ")
	if end >= 0 {
		value = value[:end]
	}
	return normalizeCharset(value)
}

// charsetFromMeta reads the declared charset of a lowercased page head.
func charsetFromMeta(head string) string {
	const key = "charset="
	for start := 0; ; {
		i := strings.Index(head[start:], key)
		if i < 0 {
			return ""
		}
		value := head[start+i+len(key):]
		value = strings.TrimLeft(value, "\"' ")
		end := strings.IndexAny(value, ";\">' ")
		if end >= 0 {
			value = value[:end]
		}
		if charset := normalizeCharset(value); charset != "" {
			return charset
		}
		start += i + len(key)
	}
}

// normalizeCharset maps the names the sites use onto the few encodings this
// reader implements.
func normalizeCharset(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "utf-8", "utf8":
		return "utf-8"
	case "gbk", "gb2312", "gb18030", "x-gbk", "cp936":
		return "gbk"
	case "big5", "big5-hkscs", "cp950":
		return "big5"
	}
	return ""
}

func validUTF8(b []byte) bool {
	return strings.ToValidUTF8(string(b), "\uFFFD") == string(b)
}

func retryAfter(value string) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(value); err == nil && seconds >= 0 {
		return time.Duration(seconds) * time.Second
	}
	if when, err := http.ParseTime(value); err == nil {
		if d := time.Until(when); d > 0 {
			return d
		}
	}
	return 0
}

func isTransientNetworkError(err error) bool {
	message := strings.ToLower(err.Error())
	for _, token := range []string{
		"timeout", "connection reset", "connection refused", "broken pipe",
		"network is unreachable", "no such host", "eof", "tls handshake",
	} {
		if strings.Contains(message, token) {
			return true
		}
	}
	return false
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// looksLikeChallengePage reports whether the page asks the visitor to prove
// it is a person before it answers.
//
// 69shuba gates its search behind a Cloudflare Turnstile widget: the page
// renders the check, posts the token to /verify.php, writes the cookie it gets
// back and reloads. A plain request cannot pass that, so the page it gets is a
// small shell with none of the site's content. It is not an error and not an
// empty answer either: it means only a browser can read this page.
func looksLikeChallengePage(html string) bool {
	lowered := strings.ToLower(html)
	return strings.Contains(lowered, "just a moment") ||
		strings.Contains(lowered, "cf_chl_opt") ||
		strings.Contains(lowered, "enable javascript and cookies to continue") ||
		strings.Contains(lowered, "turnstile.render") ||
		strings.Contains(lowered, "challenges.cloudflare.com/turnstile")
}

func mustParseURL(raw string) *url.URL {
	u, err := url.Parse(raw)
	if err != nil {
		return &url.URL{}
	}
	return u
}
