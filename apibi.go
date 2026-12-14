package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// biquge.wiki is a static index of books whose chapters live behind a JSON
// API, so the pages themselves carry no catalog and no prose. The app reads
// the site's three API calls and lays them out as the HTML the rest of the
// program already knows how to parse: a catalog page with one link per
// chapter, and a chapter page with the prose in #content.
//
// The API takes its arguments as one AES-CBC encrypted token. The key is a
// constant the site's own front end ships, not a secret, and it is the same
// for every visitor.
const apibiKey = "394c2c3202da6270a3dc22cf70418a51"

// apibiHost and apibiBooks are variables so a test can point the API at a
// local server and read a whole book without touching the network.
var (
	apibiHost  = "https://apibi.cc"
	apibiBooks = "https://www.biquge.wiki"
)

// apibiToken encrypts one call's arguments the way the site's front end does:
// JSON, AES-128-CBC with the key's second half and the first half as the IV,
// then base64. The field order matters because the ciphertext is what the
// server compares against its own copy.
func apibiToken(params any) (string, error) {
	raw, err := json.Marshal(params)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher([]byte(apibiKey[16:32]))
	if err != nil {
		return "", err
	}
	padded := pkcs7Pad(raw, block.BlockSize())
	out := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, []byte(apibiKey[:16])).CryptBlocks(out, padded)
	return base64.StdEncoding.EncodeToString(out), nil
}

func pkcs7Pad(data []byte, size int) []byte {
	padding := size - len(data)%size
	out := make([]byte, len(data)+padding)
	copy(out, data)
	for i := len(data); i < len(out); i++ {
		out[i] = byte(padding)
	}
	return out
}

// apibiGet calls one API path and decodes its JSON into out.
func (c *Crawler) apibiGet(ctx context.Context, path string, params any, out any) (int, time.Duration, error) {
	token, err := apibiToken(params)
	if err != nil {
		return 0, 0, DownloadError{err.Error()}
	}
	target := apibiHost + "/api/" + path + "?token=" + url.QueryEscape(token)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return 0, 0, DownloadError{err.Error()}
	}
	agent := c.agent
	if agent == "" {
		agent = "JustNovel"
	}
	req.Header.Set("User-Agent", agent)
	req.Header.Set("Accept", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, 0, ctx.Err()
		}
		return 0, 0, DownloadError{err.Error()}
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return resp.StatusCode, 0, DownloadError{err.Error()}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return resp.StatusCode, retryAfter(resp.Header.Get("Retry-After")), nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return 0, 0, DownloadError{"接口返回的不是预期的数据：" + err.Error()}
	}
	return 0, 0, nil
}

// apibiBookInfo is what /api/book says about a book.
type apibiBookInfo struct {
	Title  string `json:"title"`
	Author string `json:"author"`
	Full   string `json:"full"`
}

// apibiBookList is the chapter names, in reading order, from /api/booklist.
type apibiBookList struct {
	List []string `json:"list"`
}

// apibiChapter is one chapter from /api/chapter.
type apibiChapter struct {
	ChapterID   int    `json:"chapterid"`
	ChapterName string `json:"chaptername"`
	Title       string `json:"title"`
	Author      string `json:"author"`
	Txt         string `json:"txt"`
}

// apibiParams are the two shapes the API takes. They are structs rather than
// maps so the JSON keeps the field order the token is checked against.
type apibiBookParams struct {
	ID int `json:"id"`
}

type apibiChapterParams struct {
	ID        int `json:"id"`
	ChapterID int `json:"chapterid"`
}

// biqugeWikiBookID reads the book number of a catalog (/book/<id>/) or a
// reader page (/reader?novelId=<id>&chapter=<n>). It reads the address's
// shape only: whether the host is the site's is the source's question.
func biqugeWikiBookID(u *url.URL) (bookID string, chapter int) {
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) >= 2 && strings.EqualFold(parts[0], "book") {
		id := strings.TrimSuffix(strings.ToLower(parts[1]), ".html")
		if allDigits(id) {
			return id, 0
		}
	}
	if strings.EqualFold(strings.Trim(u.Path, "/"), "reader") {
		id := u.Query().Get("novelId")
		if !allDigits(id) {
			return "", 0
		}
		n, _ := strconv.Atoi(u.Query().Get("chapter"))
		return id, n
	}
	return "", 0
}

// apibiRequest answers a biquge.wiki page from the site's API, reporting
// whether it handled the address. Anything else, such as a search page, is
// left to the plain HTTP request.
func (c *Crawler) apibiRequest(ctx context.Context, page string) (htmlText string, status int, wait time.Duration, handled bool, err error) {
	u, parseErr := url.Parse(page)
	if parseErr != nil {
		return "", 0, 0, false, nil
	}
	bookID, chapter := biqugeWikiBookID(u)
	if bookID == "" {
		return "", 0, 0, false, nil
	}
	if chapter > 0 {
		text, status, wait, err := c.apibiChapterPage(ctx, bookID, chapter)
		return text, status, wait, true, err
	}
	text, status, wait, err := c.apibiCatalogPage(ctx, bookID)
	return text, status, wait, true, err
}

// apibiCatalogPage lays the book's name and its chapter list out as one
// catalog page.
func (c *Crawler) apibiCatalogPage(ctx context.Context, bookID string) (string, int, time.Duration, error) {
	id, err := strconv.Atoi(bookID)
	if err != nil {
		return "", 0, 0, DownloadError{"书号不是数字：" + bookID}
	}
	var info apibiBookInfo
	if status, wait, err := c.apibiGet(ctx, "book", apibiBookParams{ID: id}, &info); err != nil || status != 0 {
		return "", status, wait, err
	}
	var list apibiBookList
	if status, wait, err := c.apibiGet(ctx, "booklist", apibiBookParams{ID: id}, &list); err != nil || status != 0 {
		return "", status, wait, err
	}
	if len(list.List) == 0 {
		return "", 0, 0, DownloadError{"这个书号没有章节，可能已被下架。"}
	}

	var b strings.Builder
	b.WriteString("<html><head>")
	if info.Title != "" {
		fmt.Fprintf(&b, `<meta property="og:novel:book_name" content="%s">`, html.EscapeString(info.Title))
	}
	if info.Author != "" {
		fmt.Fprintf(&b, `<meta property="og:novel:author" content="%s">`, html.EscapeString(info.Author))
	}
	if cover := c.biqugeWikiCover(ctx, bookID); cover != "" {
		fmt.Fprintf(&b, `<meta property="og:image" content="%s">`, html.EscapeString(cover))
	}
	b.WriteString("</head><body><div class=\"chapter-list\">")
	for i, name := range list.List {
		fmt.Fprintf(&b, `<a href="%s/reader?novelId=%s&amp;chapter=%d">%s</a>`,
			apibiBooks, bookID, i+1, html.EscapeString(strings.TrimSpace(name)))
	}
	b.WriteString("</div></body></html>")
	return b.String(), 0, 0, nil
}

// biqugeWikiCover reads the book page's own cover address. The API does not
// carry one, and the file name is a hash, so the page is the only place that
// names it. A page that cannot be read leaves the book without a cover.
func (c *Crawler) biqugeWikiCover(ctx context.Context, bookID string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apibiBooks+"/book/"+bookID+"/", nil)
	if err != nil {
		return ""
	}
	agent := c.agent
	if agent == "" {
		agent = "JustNovel"
	}
	req.Header.Set("User-Agent", agent)
	resp, err := c.client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return ""
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return ""
	}
	return metaContent(decodePage(body), "og:image")
}

// apibiChapterPage lays one chapter out as a page whose prose sits in
// #content, one paragraph per line, the way the site's own reader shows it.
func (c *Crawler) apibiChapterPage(ctx context.Context, bookID string, chapter int) (string, int, time.Duration, error) {
	id, err := strconv.Atoi(bookID)
	if err != nil {
		return "", 0, 0, DownloadError{"书号不是数字：" + bookID}
	}
	var ch apibiChapter
	if status, wait, err := c.apibiGet(ctx, "chapter", apibiChapterParams{ID: id, ChapterID: chapter}, &ch); err != nil || status != 0 {
		return "", status, wait, err
	}
	text := strings.TrimSpace(ch.Txt)
	if text == "" {
		return "", 0, 0, DownloadError{"这一章没有正文，可能被站点清空。"}
	}

	var b strings.Builder
	b.WriteString("<html><body>")
	fmt.Fprintf(&b, "<h1>%s</h1>", html.EscapeString(strings.TrimSpace(ch.ChapterName)))
	b.WriteString(`<div id="content">`)
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			fmt.Fprintf(&b, "<p>%s</p>", html.EscapeString(line))
		}
	}
	b.WriteString("</div></body></html>")
	return b.String(), 0, 0, nil
}
