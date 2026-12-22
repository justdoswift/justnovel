package main

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// huanmengAdapter reads 幻梦轻小说 (huanmengacg.com). Its book page
// (/index.php/book/info/<id>) carries the whole volume catalog; its chapter
// pages (/index.php/book_read_<id>_<chapter>.html) scramble paragraphs with
// CSS order and mix in decoy paragraphs whose class is the content's data-c.
type huanmengAdapter struct{}

func (huanmengAdapter) ParseCatalog(html string, base *url.URL) (BookCatalog, error) {
	page := decodeEntities(html)
	title := huanmengTitle(page)
	author := huanmengAuthor(page)
	chapters := huanmengChapters(page, base)
	if title == "" {
		return BookCatalog{}, errors.New("幻梦轻小说目录页里没有解析到书名。")
	}
	if len(chapters) == 0 {
		return BookCatalog{}, errors.New("幻梦轻小说目录页里没有找到章节链接，可能站点结构有变化。")
	}
	return BookCatalog{
		Title:       title,
		Author:      orUnknown(author),
		SourceURL:   base.String(),
		Chapters:    chapters,
		CoverSource: huanmengCoverSource(page, base),
	}, nil
}

func (huanmengAdapter) ParseChapter(html string, page *url.URL) (Chapter, error) {
	doc := decodeEntities(html)
	title := huanmengChapterTitle(doc)
	paragraphs := removeLeadingTitles(huanmengParagraphs(doc), title, identityTitle)
	images := huanmengImages(doc, page)
	imageOnly := false
	if len(paragraphs) == 0 && len(images) > 0 {
		// Volumes in light novels have illustration chapters that hold only
		// images, with no prose at all. Keep a placeholder for text readers,
		// and carry the ordered image list so EPUB can embed them.
		paragraphs = []string{fmt.Sprintf("（本章为插图，共 %d 张）", len(images))}
		imageOnly = true
	}
	if len(paragraphs) == 0 {
		return Chapter{}, errors.New("章节页 " + page.String() + " 抓到的不是正文页，或没有解析到有效正文。")
	}
	chapter := chapterFrom(title, paragraphs)
	chapter.Images = images
	chapter.ImageOnly = imageOnly
	return chapter, nil
}

func (huanmengAdapter) SupplementURLs(*url.URL) []*url.URL           { return nil }
func (huanmengAdapter) MetadataURLs(*url.URL) []*url.URL             { return nil }
func (huanmengAdapter) CatalogPageURLs(string, *url.URL) []*url.URL  { return nil }
func (huanmengAdapter) NextChapterPageURL(string, *url.URL) *url.URL { return nil }

// CoverURL returns nil: a book's cover address is named only in its book
// page, so the catalog carries it as CoverSource.
func (huanmengAdapter) CoverURL(*url.URL) *url.URL { return nil }

// huanmengBookID reads the book number from a book info page
// (/index.php/book/info/<id>) or a chapter page
// (/index.php/book_read_<id>_<chapter>.html).
func huanmengBookID(u *url.URL) string {
	if u == nil {
		return ""
	}
	parts := strings.Split(strings.Trim(strings.ToLower(u.Path), "/"), "/")
	for i := 0; i+2 < len(parts); i++ {
		if parts[i] == "book" && parts[i+1] == "info" && allDigits(parts[i+2]) {
			return parts[i+2]
		}
	}
	if len(parts) > 0 {
		name := parts[len(parts)-1]
		if strings.HasPrefix(name, "book_read_") && strings.HasSuffix(name, ".html") {
			rest := strings.TrimSuffix(strings.TrimPrefix(name, "book_read_"), ".html")
			fields := strings.Split(rest, "_")
			if len(fields) == 2 && allDigits(fields[0]) && allDigits(fields[1]) {
				return fields[0]
			}
		}
	}
	return ""
}

func isHuanmengChapterURL(rawURL, bookID string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host != "huanmengacg.com" && !strings.HasSuffix(host, ".huanmengacg.com") {
		return false
	}
	path := strings.ToLower(u.Path)
	name := path
	if i := strings.LastIndex(path, "/"); i >= 0 {
		name = path[i+1:]
	}
	if !strings.HasPrefix(name, "book_read_") || !strings.HasSuffix(name, ".html") {
		return false
	}
	rest := strings.TrimSuffix(strings.TrimPrefix(name, "book_read_"), ".html")
	fields := strings.Split(rest, "_")
	return len(fields) == 2 && allDigits(fields[0]) && allDigits(fields[1]) && fields[0] == bookID
}

func huanmengTitle(html string) string {
	patterns := []string{
		`<meta[^>]*property="og:title"[^>]*content="([^"]+)"`,
		`<h1[^>]*class="[^"]*name[^"]*"[^>]*>(.*?)</h1>`,
		`<h1[^>]*>(.*?)</h1>`,
		`<title[^>]*>(.*?)</title>`,
	}
	for _, pattern := range patterns {
		title := trimParagraph(decodeEntities(stripTags(firstMatchOr(html, pattern))))
		if title == "" {
			continue
		}
		if strings.HasPrefix(pattern, "<title") {
			if i := strings.IndexAny(title, "-_"); i > 0 {
				title = trimParagraph(title[:i])
			}
		}
		if title != "" {
			return title
		}
	}
	return ""
}

func huanmengAuthor(html string) string {
	raw := firstMatchOr(html, `<meta[^>]*property="og:novel:author"[^>]*content="([^"]+)"`)
	if raw == "" {
		raw = firstMatchOr(html, `<div[^>]*class="[^"]*zx-zuozhe[^"]*"[^>]*>(.*?)</div>`)
	}
	author := trimParagraph(decodeEntities(stripTags(raw)))
	author = strings.TrimPrefix(author, "作者：")
	author = strings.TrimPrefix(author, "作者:")
	return trimParagraph(author)
}

func huanmengCoverSource(html string, base *url.URL) string {
	tag := firstMatchOr(html, `(<div[^>]*class="[^"]*pic-img[^"]*"[^>]*>.*?<img[^>]*>)`)
	if tag == "" {
		return ""
	}
	for _, attr := range []string{"data-original", "src"} {
		value := trimParagraph(decodeEntities(firstMatchOr(tag, attr+`="([^"]+)"`)))
		if value == "" || strings.Contains(value, "nocover") {
			continue
		}
		if resolved := resolveURL(base, value); resolved != "" {
			return resolved
		}
	}
	return ""
}

// huanmengChapters reads the volume groups of the "全部章节" region. The
// site's pager only hides and shows rows already in the page, so every chapter
// is here. The latest-chapters block above repeats some of them; reading only
// the volume groups keeps the reading order and avoids duplicates.
func huanmengChapters(html string, base *url.URL) []ChapterRef {
	bookID := huanmengBookID(base)
	if bookID == "" {
		return nil
	}
	volGroup := regexp.MustCompile(`(?is)<div[^>]*class="[^"]*vol-group[^"]*"[^>]*>`)
	region := html
	if loc := volGroup.FindStringIndex(region); loc != nil {
		region = region[loc[0]:]
		if end := strings.Index(region, `id="pages"`); end >= 0 {
			region = region[:end]
		} else if end := strings.Index(region, "<!-- 小说第三版块结束"); end >= 0 {
			region = region[:end]
		}
	}
	seen := map[string]bool{}
	var chapters []ChapterRef
	for _, block := range volGroup.Split(region, -1) {
		volume := trimParagraph(decodeEntities(stripTags(firstMatchOr(block, `<span[^>]*class="[^"]*vol-name[^"]*"[^>]*>(.*?)</span>`))))
		for _, link := range allMatches(`<a[^>]*href="([^"]*)"[^>]*>(.*?)</a>`, block) {
			href := trimParagraph(decodeEntities(link[0]))
			title := trimParagraph(decodeEntities(stripTags(link[1])))
			if title == "" {
				continue
			}
			resolved := resolveURL(base, href)
			if resolved == "" || seen[resolved] || !isHuanmengChapterURL(resolved, bookID) {
				continue
			}
			// The volume is the chapter's heading on the chapter page; the
			// link text usually names only the chapter inside it.
			if volume != "" && !strings.HasPrefix(title, volume) {
				title = volume + " " + title
			}
			seen[resolved] = true
			chapters = append(chapters, ChapterRef{Title: title, URL: resolved, Order: len(chapters) + 1})
		}
	}
	return chapters
}

func huanmengChapterTitle(html string) string {
	patterns := []string{
		`<p[^>]*class="[^"]*style_h1[^"]*"[^>]*>(.*?)</p>`,
		`<h1[^>]*>(.*?)</h1>`,
		`<title[^>]*>(.*?)</title>`,
	}
	for _, pattern := range patterns {
		title := trimParagraph(decodeEntities(stripTags(firstMatchOr(html, pattern))))
		if title == "" {
			continue
		}
		if strings.HasPrefix(pattern, "<title") {
			if i := strings.Index(title, "_"); i >= 0 {
				title = title[i+1:]
			}
			if i := strings.Index(title, "在线无广告版阅读"); i >= 0 {
				title = title[:i]
			}
			title = trimParagraph(title)
		}
		if title != "" {
			return title
		}
	}
	return ""
}

// huanmengImages reads the images inside the chapter's content div in
// reading order. They live in paragraphs carrying the same CSS order as the
// prose; decoy paragraphs with the content's data-c class are dropped.
func huanmengImages(html string, base *url.URL) []ChapterImage {
	matches := allMatches(`<div([^>]*id="content"[^>]*)>(.*?)</div>`, html)
	if len(matches) == 0 {
		return nil
	}
	attrs, body := matches[0][0], matches[0][1]
	noiseClass := trimParagraph(firstMatchOr(attrs, `data-c="([^"]+)"`))
	type piece struct {
		order int
		seq   int
		url   string
	}
	var pieces []piece
	seq := 0
	for _, p := range allMatches(`<p([^>]*)>(.*?)</p>`, body) {
		pAttrs, inner := p[0], p[1]
		if noiseClass != "" {
			cls := firstMatchOr(pAttrs, `class="([^"]*)"`)
			skip := false
			for _, token := range strings.Fields(cls) {
				if token == noiseClass {
					skip = true
					break
				}
			}
			if skip {
				continue
			}
		}
		order := 1 << 30
		if raw := firstMatchOr(pAttrs, `order: *([0-9]+)`); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil {
				order = n
			}
		}
		for _, img := range allMatches(`(<img[^>]*>)`, inner) {
			tag := img[0]
			src := ""
			for _, attr := range []string{"data-original", "data-src", "src"} {
				value := trimParagraph(decodeEntities(firstMatchOr(tag, attr+`="([^"]+)"`)))
				if value == "" || strings.HasPrefix(strings.ToLower(value), "data:") {
					continue
				}
				src = value
				break
			}
			if src == "" {
				continue
			}
			resolved := resolveURL(base, src)
			if resolved == "" {
				continue
			}
			pieces = append(pieces, piece{order: order, seq: seq, url: resolved})
			seq++
		}
	}
	sort.SliceStable(pieces, func(i, j int) bool {
		if pieces[i].order != pieces[j].order {
			return pieces[i].order < pieces[j].order
		}
		return pieces[i].seq < pieces[j].seq
	})
	out := make([]ChapterImage, 0, len(pieces))
	for _, piece := range pieces {
		out = append(out, ChapterImage{URL: piece.url})
	}
	return out
}

func huanmengChromeLine(line string) bool {
	lowered := strings.ToLower(line)
	return strings.Contains(lowered, "huanmengacg.com") || strings.Contains(line, "幻梦轻小说")
}

// huanmengParagraphs reads the chapter text. Each paragraph carries its
// real position in a style="order:N" attribute; decoy paragraphs (different
// wording, same order range) carry the class named by the content div's
// data-c attribute and are dropped.
func huanmengParagraphs(html string) []string {
	matches := allMatches(`<div([^>]*id="content"[^>]*)>(.*?)</div>`, html)
	if len(matches) == 0 {
		return nil
	}
	attrs, body := matches[0][0], matches[0][1]
	noiseClass := trimParagraph(firstMatchOr(attrs, `data-c="([^"]+)"`))
	type piece struct {
		order int
		text  string
	}
	var pieces []piece
	for _, p := range allMatches(`<p([^>]*)>(.*?)</p>`, body) {
		pAttrs, inner := p[0], p[1]
		if noiseClass != "" {
			cls := firstMatchOr(pAttrs, `class="([^"]*)"`)
			skip := false
			for _, token := range strings.Fields(cls) {
				if token == noiseClass {
					skip = true
					break
				}
			}
			if skip {
				continue
			}
		}
		order := 1 << 30
		if raw := firstMatchOr(pAttrs, `order: *([0-9]+)`); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil {
				order = n
			}
		}
		for _, line := range paragraphsFrom(inner) {
			if huanmengChromeLine(line) {
				continue
			}
			pieces = append(pieces, piece{order: order, text: line})
		}
	}
	sort.SliceStable(pieces, func(i, j int) bool { return pieces[i].order < pieces[j].order })
	out := make([]string, 0, len(pieces))
	for _, piece := range pieces {
		out = append(out, piece.text)
	}
	return out
}

// huanmengSearchURL searches 幻梦轻小说 by title. Its form submits GET to
// /index.php/book/search with the keyword in key.
func huanmengSearchURL(query string) string {
	return "https://www.huanmengacg.com/index.php/book/search?action=search&key=" + url.QueryEscape(query)
}

// parseHuanmengSearch reads the result cards: each book is a dl whose h3
// links to /index.php/book/info/<id> with the title as its text, and whose
// author follows the user icon in the next line.
func parseHuanmengSearch(html string, base *url.URL) []SearchHit {
	page := decodeEntities(html)
	var hits []SearchHit
	for _, block := range allMatches(`<dl[^>]*>(.*?)</dl>`, page) {
		content := block[0]
		links := allMatches(`<h3[^>]*>.*?<a[^>]*href="([^"]+)"[^>]*>(.*?)</a>`, content)
		if len(links) == 0 {
			continue
		}
		title := trimParagraph(decodeEntities(stripTags(links[0][1])))
		href := trimParagraph(decodeEntities(links[0][0]))
		if title == "" || href == "" {
			continue
		}
		target := absolute(base, href)
		u, err := url.Parse(target)
		if err != nil || huanmengBookID(u) == "" {
			continue
		}
		author := firstMatchOr(content, `<i[^>]*fa-user-circle-o[^>]*>.*?</i>([^<\r\n]+)`)
		author = trimParagraph(decodeEntities(stripTags(author)))
		hits = append(hits, SearchHit{Title: title, Author: author, URL: target})
	}
	return dedupeHits(hits)
}

// huanmengSearchFallbacks lists shorter keywords to try when the site's
// literal search finds nothing. Readers often leave out a particle such as
// "的" that the title carries; a prefix or suffix of the typed query still
// matches the title as a contiguous substring.
func huanmengSearchFallbacks(query string) []string {
	runes := []rune(trimParagraph(query))
	if len(runes) < 4 {
		return nil
	}
	const minLen = 3
	const maxCandidates = 12
	var out []string
	for n := len(runes) - 1; n >= minLen && len(out) < maxCandidates; n-- {
		prefix := trimParagraph(string(runes[:n]))
		suffix := trimParagraph(string(runes[len(runes)-n:]))
		if prefix != "" {
			out = append(out, prefix)
		}
		if suffix != "" && suffix != prefix && len(out) < maxCandidates {
			out = append(out, suffix)
		}
	}
	return out
}
