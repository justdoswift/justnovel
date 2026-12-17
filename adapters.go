package main

import (
	"errors"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// shuba69Adapter reads 69shuba's catalog and chapter pages.
type shuba69Adapter struct{}

func (shuba69Adapter) ParseCatalog(html string, base *url.URL) (BookCatalog, error) {
	page := decodeEntities(html)
	title := shuba69Title(page)
	author := shuba69Author(page)
	chapters := shuba69Chapters(page, base)

	if title == "" {
		return BookCatalog{}, errors.New("目录页里没有解析到书名。")
	}
	if len(chapters) == 0 {
		return BookCatalog{}, errors.New("目录页里没有找到章节链接，可能站点结构有变化。")
	}

	return BookCatalog{
		Title:     title,
		Author:    orUnknown(author),
		SourceURL: base.String(),
		Chapters:  chapters,
	}, nil
}

func (shuba69Adapter) ParseChapter(html string, page *url.URL) (Chapter, error) {
	doc := decodeEntities(html)
	title := shuba69ChapterTitle(doc)
	paragraphs := removeLeadingTitles(shuba69Paragraphs(doc, title), title, identityTitle)
	if len(paragraphs) == 0 {
		return Chapter{}, errors.New("章节页 " + page.String() + " 抓到的不是正文页，或没有解析到有效正文。")
	}
	return chapterFrom(title, paragraphs), nil
}

func (shuba69Adapter) SupplementURLs(*url.URL) []*url.URL           { return nil }
func (shuba69Adapter) MetadataURLs(*url.URL) []*url.URL             { return nil }
func (shuba69Adapter) CatalogPageURLs(string, *url.URL) []*url.URL  { return nil }
func (shuba69Adapter) NextChapterPageURL(string, *url.URL) *url.URL { return nil }

func (shuba69Adapter) CoverURL(base *url.URL) *url.URL {
	id := shuba69BookID(base)
	if id == "" {
		return nil
	}
	return coverImageURL("https://cdn.cdnshu.com", id)
}

// shuba69BookID reads the book number of a catalog (/book/<id>/), a chapter
// (/txt/<id>/<n>) or a book page (/book/<id>.htm).
func shuba69BookID(u *url.URL) string {
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 || !allDigits(parts[1]) {
		return ""
	}
	switch {
	case strings.EqualFold(parts[0], "book"):
		return parts[1]
	case strings.EqualFold(parts[0], "txt") && len(parts) >= 3 && allDigits(parts[2]):
		return parts[1]
	}
	return ""
}

// coverImageURL is where each site keeps a book's cover: the same layout on
// every one of them, under the site's own image host.
func coverImageURL(host, id string) *url.URL {
	number, err := strconv.Atoi(id)
	if err != nil {
		return nil
	}
	bucket := itoa(number / 1000)
	u, err := url.Parse(host + "/files/article/image/" + bucket + "/" + id + "/" + id + "s.jpg")
	if err != nil {
		return nil
	}
	return u
}

func shuba69Title(html string) string {
	patterns := []string{
		`<meta[^>]+property=["']og:novel:book_name["'][^>]+content=["']([^"']+)["']`,
		`articlename\s*:\s*'([^']+)'`,
		`articlename\s*:\s*"([^"]+)"`,
		`<h1[^>]*>(.*?)</h1>`,
		`<title>(.*?)</title>`,
	}
	for _, pattern := range patterns {
		if m, ok := firstMatch(pattern, html); ok {
			title := trimParagraph(decodeEntities(stripTags(m)))
			if title != "" {
				return trimParagraph(strings.ReplaceAll(title, "最新章节", ""))
			}
		}
	}
	return ""
}

func shuba69Author(html string) string {
	patterns := []string{
		`<meta[^>]+property=["']og:novel:author["'][^>]+content=["']([^"']+)["']`,
		// The catalog page names the author only in its inline `bookinfo`
		// script: no `作者：` text and no og: meta at all.
		`var\s+bookinfo\s*=\s*\{[^}]*?author\s*:\s*'([^']+)'`,
		`var\s+bookinfo\s*=\s*\{[^}]*?author\s*:\s*"([^"]+)"`,
		// The book page (`/book/<id>.htm`) has the author as a link.
		`作者[：:]\s*<a[^>]*>([^<]+)</a>`,
		`作者[：: ]*</span>\s*<a[^>]*>(.*?)</a>`,
		`作者[：: ]*</span>\s*([^<\n]+)`,
		`作\s*者[：: ]*([^<\n]+)`,
	}
	for _, pattern := range patterns {
		if m, ok := firstMatch(pattern, html); ok {
			if author := trimParagraph(decodeEntities(stripTags(m))); author != "" {
				return author
			}
		}
	}
	return ""
}

func shuba69Chapters(html string, base *url.URL) []ChapterRef {
	matches := allMatches(`<a[^>]+href=["']([^"']*(?:/txt/\d+/\d+[^"']*))["'][^>]*>(.*?)</a>`, html)
	seenURL := map[string]bool{}
	var keys []shuba69Key
	var chapters []ChapterRef
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		href := trimParagraph(m[0])
		title := trimParagraph(decodeEntities(stripTags(m[1])))
		if title == "" || looksLikeNavigation(title) {
			continue
		}
		resolved := resolveURL(base, href)
		if resolved == "" || seenURL[resolved] {
			continue
		}
		seenURL[resolved] = true
		// The site lists some books twice: once under the ids its own
		// catalog now uses, and once under older ids whose titles still
		// carry the old "12." numbering (or are cut short). Both copies
		// have different addresses, so the address alone cannot tell them
		// apart; the title, stripped of that numbering and punctuation,
		// can.
		key := shuba69ChapterKey(title)
		if shuba69SameChapter(keys, key) {
			continue
		}
		keys = append(keys, key)
		chapters = append(chapters, ChapterRef{Title: title, URL: resolved, Order: len(chapters) + 1})
	}
	// The live catalog lists the newest chapter first. Reading order is the
	// other way round, so when the numbers at the two ends descend, reverse
	// the list and renumber it from the first chapter.
	if len(chapters) > 1 {
		first, last := chapterTitleNumber(chapters[0].Title), chapterTitleNumber(chapters[len(chapters)-1].Title)
		if first > 0 && last > 0 && first > last {
			for i, j := 0, len(chapters)-1; i < j; i, j = i+1, j-1 {
				chapters[i], chapters[j] = chapters[j], chapters[i]
			}
			for i := range chapters {
				chapters[i].Order = i + 1
			}
		}
	}
	return chapters
}

// chapterTitleNumber reads the chapter number a title leads with, such as
// the 548 of "第548章 大战", or 0 when the title has no such number.
func chapterTitleNumber(title string) int {
	m, ok := firstMatch(`第\s*(\d+)\s*章`, title)
	if !ok {
		return 0
	}
	n, err := strconv.Atoi(m)
	if err != nil {
		return 0
	}
	return n
}

// shuba69Key is what identifies one chapter across the catalog's two copies:
// the title without the old "12." order prefix, punctuation or spaces, and
// whether it carried that prefix at all.
type shuba69Key struct {
	text     string
	numbered bool
}

var (
	reShuba69OrderPrefix = regexp.MustCompile(`^\s*\d+\s*[.、．]\s*`)
	reNonChapterRune     = regexp.MustCompile(`[\p{Punct}\p{P}\p{S}\s]`)
)

// shuba69ChapterKey is a chapter title reduced to what identifies the same
// chapter in both copies: the old "12." order prefix and punctuation are
// dropped, and the "第N章" number stays, so two chapters that share a name
// but not a number keep their distance.
func shuba69ChapterKey(title string) shuba69Key {
	trimmed := reShuba69OrderPrefix.ReplaceAllString(title, "")
	return shuba69Key{
		text:     strings.ToLower(reNonChapterRune.ReplaceAllString(trimmed, "")),
		numbered: trimmed != title,
	}
}

// shuba69SameChapter reports whether key names a chapter already read.
//
// The same title is the same chapter. A shortened title also matches when
// one of the two copies carries the old order prefix: that copy cut long
// titles off ("同人11：…番外1" against "同人11：…番外1——榴弹怕水"). Without the
// prefix, a title that begins with another is a different chapter.
func shuba69SameChapter(keys []shuba69Key, key shuba69Key) bool {
	if key.text == "" {
		return false
	}
	for _, seen := range keys {
		if seen.text == key.text {
			return true
		}
		if !seen.numbered && !key.numbered {
			continue
		}
		if len(key.text) >= 6 && len(seen.text) >= 6 &&
			(strings.HasPrefix(seen.text, key.text) || strings.HasPrefix(key.text, seen.text)) {
			return true
		}
	}
	return false
}

func looksLikeNavigation(title string) bool {
	lowered := strings.ToLower(title)
	for _, token := range []string{"上一章", "下一章", "返回目录", "加入书签"} {
		if strings.Contains(lowered, token) {
			return true
		}
	}
	return false
}

func shuba69ChapterTitle(html string) string {
	patterns := []string{
		`chaptername\s*:\s*'([^']+)'`,
		`<meta[^>]+property=["']og:novel:chapter_name["'][^>]+content=["']([^"']+)["']`,
		`<div[^>]+class=["'][^"']*txtnav[^"']*["'][^>]*>.*?<h1[^>]*>(.*?)</h1>`,
		`<h1[^>]*>(.*?)</h1>`,
		`<title>(.*?)</title>`,
	}
	for _, pattern := range patterns {
		if m, ok := firstMatch(pattern, html); ok {
			title := trimParagraph(decodeEntities(stripTags(m)))
			if title != "" {
				return sanitizeShuba69Title(title)
			}
		}
	}
	return ""
}

func sanitizeShuba69Title(s string) string {
	for _, token := range []string{"_69书吧", "-69书吧", " - 69书吧", "_69shuba", "-69shuba", "最新章节"} {
		s = strings.ReplaceAll(s, token, "")
	}
	return trimParagraph(s)
}

func shuba69Paragraphs(html, title string) []string {
	if body, ok := shuba69TxtnavBody(html); ok {
		return paragraphsFrom(body)
	}

	bodyPatterns := []string{
		`<div[^>]+id=["']chaptercontent["'][^>]*>(.*?)</div>\s*(?:<div[^>]+id=["']bottomlink["']|<div[^>]+class=["']bottom-ad["']|<script)`,
		`<div[^>]+id=["']txt["'][^>]*>(.*?)</div>\s*(?:<div[^>]+class=["']footlink["']|<script)`,
		`<(?:div|section)[^>]+(?:id|class)=["'][^"']*(?:content|chapter|read|text|txt|article)[^"']*["'][^>]*>(.*?)</(?:div|section)>`,
		`<article[^>]*>(.*?)</article>`,
	}
	for _, pattern := range bodyPatterns {
		body, ok := firstMatch(pattern, html)
		if !ok {
			continue
		}
		paragraphs := paragraphsFrom(body)
		if isChapterProse(paragraphs) {
			return paragraphs
		}
	}

	return fallbackProse(html, title)
}

func shuba69TxtnavBody(html string) (string, bool) {
	patterns := []string{
		`<div[^>]+class=["'][^"']*txtnav[^"']*["'][^>]*>(.*?)</div>\s*<div[^>]+class=["'][^"']*page1[^"']*["']`,
		`<div[^>]+class=["'][^"']*txtnav[^"']*["'][^>]*>(.*?)</div>\s*<div[^>]+class=["'][^"']*bottom-ad2[^"']*["']`,
	}
	for _, pattern := range patterns {
		body, ok := firstMatch(pattern, html)
		if !ok || trimParagraph(body) == "" {
			continue
		}
		cleaned := removeMatches(`<h1[^>]*>.*?</h1>`, body)
		cleaned = removeMatches(`<div[^>]+class=["'][^"']*txtinfo[^"']*["'][^>]*>.*?</div>`, cleaned)
		cleaned = removeMatches(`<div[^>]+id=["']txtright["'][^>]*>.*?</div>`, cleaned)
		cleaned = removeMatches(`<div[^>]+class=["'][^"']*contentadv[^"']*["'][^>]*>.*?</div>`, cleaned)
		cleaned = removeMatches(`<div[^>]+class=["'][^"']*bottom-ad[^"']*["'][^>]*>.*?</div>`, cleaned)
		cleaned = removeMatches(`<script.*?</script>`, cleaned)
		if trimParagraph(cleaned) != "" {
			return cleaned, true
		}
	}
	return "", false
}

// fallbackProse reads a chapter from a whole page when no body element was
// found, stopping at the footer's navigation.
func fallbackProse(html, title string) []string {
	page := removeMatches(`<!--.*?-->`, html)
	page = removeMatches(`<script.*?</script>`, page)
	page = removeMatches(`<style.*?</style>`, page)
	page = removeMatches(`<noscript.*?</noscript>`, page)
	page = removeMatches(`<svg.*?</svg>`, page)
	page = replaceMatches(`<br\s*/?>`, page, "\n")
	page = replaceMatches(`</(p|div|section|article|li|h1|h2|h3|tr|td)>`, page, "\n")
	page = collapseNewlines(decodeEntities(stripTags(page)))

	lines := lines(page)
	if len(lines) == 0 {
		return nil
	}

	normalizedTitle := identityHeading(sanitizeShuba69Title(title))
	start := 0
	if normalizedTitle != "" {
		for i, line := range lines {
			if matchesHeading(line, normalizedTitle) {
				start = i + 1
				break
			}
		}
	}
	for start < len(lines) {
		line := lines[start]
		if matchesHeading(line, normalizedTitle) || isMetadataLine(line) {
			start++
			continue
		}
		break
	}

	var collected []string
	for _, line := range lines[min(start, len(lines)):] {
		if isChapterFooterBoundary(line) {
			break
		}
		if isMetadataLine(line) || isNoiseParagraph(line) || matchesHeading(line, normalizedTitle) {
			continue
		}
		if len(collected) == 0 && looksLikeChapterHeading(line) {
			return nil
		}
		collected = append(collected, line)
	}

	if !isChapterProse(collected) || looksLikeNavigationShell(lines, collected) {
		return nil
	}
	return collected
}

// isChapterProse reports whether lines hold enough prose to be a chapter.
func isChapterProse(lines []string) bool {
	if len(lines) == 0 {
		return false
	}
	var prose []string
	for _, line := range lines {
		if isLikelyProseLine(line) {
			prose = append(prose, line)
		}
	}
	if len(prose) == 0 {
		return false
	}
	return len(prose) >= 2 || len([]rune(strings.Join(prose, ""))) >= 40
}

// isLikelyProseLine reports whether a line reads as prose rather than a label.
func isLikelyProseLine(line string) bool {
	if len([]rune(line)) >= 12 {
		return true
	}
	if len([]rune(line)) >= 5 {
		for _, r := range "，。！？；：“”‘’" {
			if strings.ContainsRune(line, r) {
				return true
			}
		}
	}
	return false
}

func matchesHeading(line, normalizedTitle string) bool {
	if normalizedTitle == "" {
		return false
	}
	normalizedLine := identityHeading(line)
	if normalizedLine == "" {
		return false
	}
	if normalizedLine == normalizedTitle {
		return true
	}
	shorter := min(len([]rune(normalizedLine)), len([]rune(normalizedTitle)))
	if shorter < 6 {
		return false
	}
	return strings.Contains(normalizedLine, normalizedTitle) || strings.Contains(normalizedTitle, normalizedLine)
}

func isMetadataLine(line string) bool {
	lowered := strings.ToLower(line)
	for _, token := range []string{
		"作者", "更新时间", "字数", "首页", "书页", "收藏", "目录", "设置",
		"正序", "倒序", "加入书签", "返回目录", "朗读", "夜间", "白天", "字体", "护眼",
	} {
		if strings.Contains(lowered, token) {
			return true
		}
	}
	return matchesAny(line, `^\d{4}[-/年]\d{1,2}[-/月]\d{1,2}`)
}

func isChapterFooterBoundary(line string) bool {
	lowered := strings.ToLower(line)
	for _, token := range []string{
		"上一章", "下一章", "返回目录", "加入书签", "本章完", "点击下一页", "推荐阅读", "手机阅读",
	} {
		if strings.Contains(lowered, token) {
			return true
		}
	}
	return strings.Contains(lowered, "书签") && strings.Contains(lowered, "目录")
}

func looksLikeChapterHeading(line string) bool {
	return matchesAny(line, `^第[\d零〇一二三四五六七八九十百千两\s]+[章节回卷部篇].*`)
}

func looksLikeNavigationShell(all, collected []string) bool {
	headings, breadcrumbs, prose := 0, 0, 0
	for _, line := range all {
		if looksLikeChapterHeading(line) {
			headings++
		}
		if strings.Contains(line, ">") && strings.Contains(line, "首页") {
			breadcrumbs++
		}
	}
	for _, line := range collected {
		if isLikelyProseLine(line) {
			prose++
		}
	}
	return (headings >= 2 && prose <= 1) || (breadcrumbs > 0 && prose <= 1)
}

func matchesAny(s, pattern string) bool {
	m, ok := firstMatch(pattern, s)
	return ok && m != ""
}

// piaotianAdapter reads 飘天文学's catalog and chapter pages.
type piaotianAdapter struct{}

func (piaotianAdapter) ParseCatalog(html string, base *url.URL) (BookCatalog, error) {
	page := decodeEntities(html)
	title := piaotianTitle(page)
	author := piaotianAuthor(page)
	chapters := piaotianChapters(page, base)

	if title == "" {
		return BookCatalog{}, errors.New("飘天文学目录页里没有解析到书名。")
	}
	if len(chapters) == 0 {
		return BookCatalog{}, errors.New("飘天文学目录页里没有找到章节链接，可能站点结构有变化。")
	}

	return BookCatalog{
		Title:     title,
		Author:    orUnknown(author),
		SourceURL: base.String(),
		Chapters:  chapters,
	}, nil
}

func (piaotianAdapter) ParseChapter(html string, page *url.URL) (Chapter, error) {
	doc := decodeEntities(html)
	title := piaotianChapterTitle(doc)
	paragraphs := removeLeadingTitles(piaotianParagraphs(doc, title), title, identityHeading)
	if len(paragraphs) == 0 {
		return Chapter{}, errors.New("章节页 " + page.String() + " 抓到的不是正文页，或没有解析到有效正文。")
	}
	return chapterFrom(title, paragraphs), nil
}

func (piaotianAdapter) SupplementURLs(*url.URL) []*url.URL           { return nil }
func (piaotianAdapter) MetadataURLs(*url.URL) []*url.URL             { return nil }
func (piaotianAdapter) CatalogPageURLs(string, *url.URL) []*url.URL  { return nil }
func (piaotianAdapter) NextChapterPageURL(string, *url.URL) *url.URL { return nil }

func (piaotianAdapter) CoverURL(base *url.URL) *url.URL {
	id := piaotianBookID(base)
	if id == "" {
		return nil
	}
	return coverImageURL("https://www.piaotia.com", id)
}

// piaotianBookID reads the book number of /bookinfo/<bucket>/<id>.html.
func piaotianBookID(u *url.URL) string {
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) != 3 || !strings.EqualFold(parts[0], "bookinfo") {
		return ""
	}
	id := strings.TrimSuffix(strings.ToLower(parts[2]), ".html")
	if !allDigits(id) {
		return ""
	}
	return id
}

func piaotianTitle(html string) string {
	for _, pattern := range []string{`<title>(.*?)</title>`, `<h1[^>]*>(.*?)</h1>`} {
		m, ok := firstMatch(pattern, html)
		if !ok {
			continue
		}
		title := trimParagraph(decodeEntities(stripTags(m)))
		if title == "" {
			continue
		}
		for _, token := range []string{"无弹窗全文阅读", "最新章节", "_飘天文学", "_PT文学", ",PT文学", "，PT文学"} {
			title = strings.ReplaceAll(title, token, "")
		}
		title = trimParagraph(title)
		if i := strings.IndexAny(title, ",，"); i >= 0 {
			title = trimParagraph(title[:i])
		}
		return title
	}
	return ""
}

func piaotianAuthor(html string) string {
	for _, pattern := range []string{
		`<meta[^>]+name=["']author["'][^>]+content=["']([^"']+)["']`,
		`作者[：: ]*([^<&\n]+)`,
	} {
		if m, ok := firstMatch(pattern, html); ok {
			if author := trimParagraph(decodeEntities(stripTags(m))); author != "" {
				return author
			}
		}
	}
	return ""
}

func piaotianChapters(html string, base *url.URL) []ChapterRef {
	// The catalog is scanned whole rather than inside the 正文卷 wrapper: that
	// wrapper holds nested <div class="list"> blocks, so a non-greedy match on
	// it stops at the first nested </div> and finds no links at all. The
	// chapter filter below is what keeps the site's own navigation out.
	region := html
	matches := allMatches(`<a[^>]+href=["']([^"']+\.html)["'][^>]*>(.*?)</a>`, region)

	seen := map[string]bool{}
	var chapters []ChapterRef
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		href := trimParagraph(m[0])
		title := trimParagraph(decodeEntities(stripTags(m[1])))
		if href == "" || title == "" || strings.EqualFold(href, "index.html") || href == "./" {
			continue
		}
		if !looksLikePiaotianChapter(title) {
			continue
		}
		resolved := resolveURL(base, href)
		if resolved == "" || seen[resolved] {
			continue
		}
		seen[resolved] = true
		chapters = append(chapters, ChapterRef{Title: title, URL: resolved, Order: len(chapters) + 1})
	}
	return chapters
}

func looksLikePiaotianChapter(title string) bool {
	if !strings.Contains(title, "第") || !strings.Contains(title, "章") {
		return false
	}
	for _, token := range []string{"返回目录", "上一章", "下一章", "书页", "书架", "举报", "收藏"} {
		if strings.Contains(title, token) {
			return false
		}
	}
	return true
}

func piaotianChapterTitle(html string) string {
	for _, pattern := range []string{`<h1[^>]*>(.*?)</h1>`, `<title>(.*?)</title>`} {
		m, ok := firstMatch(pattern, html)
		if !ok {
			continue
		}
		title := trimParagraph(decodeEntities(stripTags(m)))
		if title == "" {
			continue
		}
		title = strings.ReplaceAll(title, "PT文学", "")
		title = strings.ReplaceAll(title, "最新章节", "")
		title = trimParagraph(title)
		if i := strings.Index(title, "第"); i >= 0 && strings.Contains(title[i:], "章") {
			return trimParagraph(title[i:])
		}
		if title != "" {
			return title
		}
	}
	return ""
}

func piaotianParagraphs(html, title string) []string {
	bodyPatterns := []string{
		`<div[^>]+class=["']toplink["'][^>]*>.*?</div>(.*?)<div[^>]+class=["']bottomlink["'][^>]*>`,
		`<h1[^>]*>.*?</h1>.*?<div[^>]+class=["']toplink["'][^>]*>.*?</div>(.*?)<div[^>]+class=["']bottomlink["'][^>]*>`,
	}
	for _, pattern := range bodyPatterns {
		body, ok := firstMatch(pattern, html)
		if !ok || trimParagraph(body) == "" {
			continue
		}
		cleaned := removeMatches(`<!--.*?-->`, body)
		cleaned = removeMatches(`<script.*?</script>`, cleaned)
		cleaned = removeMatches(`<table.*?</table>`, cleaned)
		cleaned = removeMatches(`<center.*?</center>`, cleaned)
		cleaned = removeMatches(`<div[^>]+id=["']Commenddiv["'][^>]*>.*?</div>`, cleaned)
		cleaned = removeMatches(`<div[^>]+id=["']feit2["'][^>]*>.*?</div>`, cleaned)
		if trimParagraph(cleaned) == "" {
			continue
		}
		if paragraphs := piaotianParagraphBlocks(cleaned); piaotianProse(paragraphs) {
			return paragraphs
		}
	}

	if body, ok := firstMatch(`<div[^>]+id=["']content["'][^>]*>(.*?)</div>`, html); ok {
		if paragraphs := piaotianParagraphBlocks(body); piaotianProse(paragraphs) {
			return paragraphs
		}
	}

	return piaotianFallback(html, title)
}

func piaotianParagraphBlocks(fragment string) []string {
	normalized := removeMatches(`<!--.*?-->`, fragment)
	normalized = removeMatches(`<script.*?</script>`, normalized)
	normalized = removeMatches(`<style.*?</style>`, normalized)
	normalized = removeMatches(`<noscript.*?</noscript>`, normalized)
	normalized = replaceMatches(`<br\s*/?>\s*<br\s*/?>`, normalized, "\n\n")
	normalized = replaceMatches(`<br\s*/?>`, normalized, "\n")
	normalized = replaceMatches(`</(p|div|section|article|li|h1|h2|h3)>`, normalized, "\n")
	normalized = collapseNewlines(decodeEntities(stripTags(normalized)))

	var out []string
	for _, block := range strings.Split(normalized, "\n\n") {
		block = trimParagraph(block)
		if block == "" || isNoiseParagraph(block) || isMetadataLine(block) {
			continue
		}
		out = append(out, block)
	}
	return out
}

func piaotianProse(paragraphs []string) bool {
	count := 0
	for _, p := range paragraphs {
		if isPiaotianProse(p) {
			count++
		}
	}
	return count >= 2
}

func isPiaotianProse(s string) bool {
	s = trimParagraph(s)
	if s == "" || s == "()" || s == "（）" {
		return false
	}
	for _, token := range []string{"上一章", "下一章", "返回目录", "返回书页", "我的书架", "章节错误", "加入书架", "举报", "PT文学"} {
		if strings.Contains(s, token) {
			return false
		}
	}
	return len([]rune(s)) >= 8
}

func piaotianFallback(html, title string) []string {
	page := removeMatches(`<!--.*?-->`, html)
	page = removeMatches(`<script.*?</script>`, page)
	page = removeMatches(`<style.*?</style>`, page)
	page = removeMatches(`<noscript.*?</noscript>`, page)
	page = replaceMatches(`<br\s*/?>`, page, "\n")
	page = replaceMatches(`</(p|div|section|article|li|h1|h2|h3|tr|td)>`, page, "\n")
	page = collapseNewlines(decodeEntities(stripTags(page)))

	all := lines(page)
	if len(all) == 0 {
		return nil
	}

	normalizedTitle := identityHeading(title)
	var collected []string
	for _, line := range all {
		if isNoiseParagraph(line) || matchesHeading(line, normalizedTitle) {
			continue
		}
		if line == "()" || line == "（ ）" || line == "（）" {
			continue
		}
		if len(collected) > 0 && looksLikePiaotianChapter(line) && strings.Contains(line, "第") {
			break
		}
		collected = append(collected, line)
	}

	if !piaotianProse(collected) {
		return nil
	}
	return collected
}

// sto9Adapter reads 思兔 sto9's catalog and chapter pages, in Simplified
// Chinese.
type sto9Adapter struct{}

func (sto9Adapter) ParseCatalog(html string, base *url.URL) (BookCatalog, error) {
	catalogURL := base
	if normalized := sto9CatalogURL(base); normalized != nil {
		catalogURL = normalized
	}

	title := toSimplified(sto9Title(html))
	author := toSimplified(sto9Author(html))
	chapters := sto9Chapters(html, catalogURL)

	if title == "" {
		return BookCatalog{}, errors.New("思兔 sto9 目录页里没有解析到书名。")
	}
	if len(chapters) == 0 {
		return BookCatalog{}, errors.New("思兔 sto9 目录页里没有找到章节链接，可能站点结构有变化。")
	}
	for i, chapter := range chapters {
		if chapter.Order != i+1 {
			return BookCatalog{}, errors.New("思兔 sto9 完整目录尚未加载：只解析到 " + itoa(len(chapters)) + " 章。请重新同步会话。")
		}
	}

	return BookCatalog{
		Title:     title,
		Author:    orUnknown(author),
		SourceURL: catalogURL.String(),
		Chapters:  chapters,
	}, nil
}

func (sto9Adapter) ParseChapter(html string, page *url.URL) (Chapter, error) {
	title := toSimplified(sto9ChapterTitle(html))
	raw := sto9ChapterParagraphs(html)
	paragraphs := make([]string, 0, len(raw))
	for _, p := range raw {
		paragraphs = append(paragraphs, toSimplified(p))
	}
	paragraphs = removeLeadingTitles(paragraphs, title, identityTitle)

	total := len([]rune(strings.Join(paragraphs, "")))
	if len(paragraphs) == 0 || total < 20 {
		return Chapter{}, errors.New("章节页 " + page.String() + " 抓到的不是正文页，或没有解析到有效正文。")
	}
	return chapterFrom(title, paragraphs), nil
}

func (sto9Adapter) SupplementURLs(base *url.URL) []*url.URL {
	bookID := sto9BookID(base)
	if bookID == "" {
		return nil
	}
	u, err := url.Parse(base.Scheme + "://" + base.Host + "/ajax_novels/chapterlist/" + bookID + ".html")
	if err != nil {
		return nil
	}
	return []*url.URL{u}
}

func (sto9Adapter) CoverURL(base *url.URL) *url.URL {
	id := sto9BookID(base)
	if id == "" {
		return nil
	}
	return coverImageURL("https://sto9.com", id)
}

func (sto9Adapter) MetadataURLs(base *url.URL) []*url.URL {
	bookID := sto9BookID(base)
	if bookID == "" {
		return nil
	}
	u, err := url.Parse(base.Scheme + "://" + base.Host + "/book/" + bookID + ".html")
	if err != nil {
		return nil
	}
	return []*url.URL{u}
}

func (sto9Adapter) CatalogPageURLs(string, *url.URL) []*url.URL  { return nil }
func (sto9Adapter) NextChapterPageURL(string, *url.URL) *url.URL { return nil }

// sto9BookID reads the book number of a catalog page.
func sto9BookID(u *url.URL) string {
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) != 3 || !strings.EqualFold(parts[0], "book") || !allDigits(parts[1]) || !strings.EqualFold(parts[2], "index.html") {
		return ""
	}
	return parts[1]
}

func sto9Title(html string) string {
	patterns := []string{
		`<meta[^>]+property=["']og:novel:book_name["'][^>]+content=["']([^"']+)["']`,
		`<meta[^>]+content=["']([^"']+)["'][^>]+property=["']og:novel:book_name["']`,
		`<div[^>]+class=["'][^"']*booknav2[^"']*["'][^>]*>.*?<h1[^>]*>(.*?)</h1>`,
		`<title[^>]*>(.*?)</title>`,
	}
	for _, pattern := range patterns {
		m, ok := firstMatch(pattern, html)
		if !ok {
			continue
		}
		title := trimParagraph(decodeEntities(stripTags(m)))
		if i := strings.Index(title, "|"); i >= 0 {
			title = title[:i]
		}
		for _, token := range []string{"繁體最新章節列表", "繁体最新章节列表", "最新章節列表", "最新章节列表"} {
			title = strings.ReplaceAll(title, token, "")
		}
		if title = trimParagraph(title); title != "" {
			return title
		}
	}
	return ""
}

func sto9Author(html string) string {
	patterns := []string{
		`<meta[^>]+property=["']og:novel:author["'][^>]+content=["']([^"']+)["']`,
		`<meta[^>]+content=["']([^"']+)["'][^>]+property=["']og:novel:author["']`,
		`作者\s*[：:]\s*<a[^>]*>(.*?)</a>`,
		`作者\s*[：:]\s*([^<\r\n]+)`,
	}
	for _, pattern := range patterns {
		if m, ok := firstMatch(pattern, html); ok {
			if author := trimParagraph(decodeEntities(stripTags(m))); author != "" {
				return author
			}
		}
	}
	return ""
}

func sto9Chapters(html string, base *url.URL) []ChapterRef {
	bookID := sto9BookID(base)
	if bookID == "" {
		return nil
	}

	matches := allMatches(`<li[^>]*data-num\s*=\s*["']?(\d+)["']?[^>]*>\s*<a[^>]+href\s*=\s*["']([^"']+)["'][^>]*>(.*?)</a>`, html)

	byOrder := map[int]ChapterRef{}
	orderByURL := map[string]int{}
	for _, m := range matches {
		if len(m) < 3 {
			continue
		}
		order := atoi(m[0])
		if order <= 0 {
			continue
		}
		title := toSimplified(trimParagraph(decodeEntities(stripTags(m[2]))))
		resolved := resolveURL(base, trimParagraph(m[1]))
		if title == "" || resolved == "" || !isSto9ChapterURL(resolved, bookID) {
			continue
		}
		if existing, ok := byOrder[order]; ok && orderByURL[existing.URL] == order {
			delete(orderByURL, existing.URL)
		}
		if previous, ok := orderByURL[resolved]; ok && previous != order {
			delete(byOrder, previous)
		}
		byOrder[order] = ChapterRef{Title: title, URL: resolved, Order: order}
		orderByURL[resolved] = order
	}

	orders := make([]int, 0, len(byOrder))
	for order := range byOrder {
		orders = append(orders, order)
	}
	sort.Ints(orders)

	chapters := make([]ChapterRef, 0, len(orders))
	for _, order := range orders {
		chapters = append(chapters, byOrder[order])
	}
	return chapters
}

func isSto9ChapterURL(rawURL, bookID string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Host)
	if host != "sto9.com" && !strings.HasSuffix(host, ".sto9.com") {
		return false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) != 3 || !strings.EqualFold(parts[0], "txt") || parts[1] != bookID {
		return false
	}
	chapter := strings.TrimSuffix(strings.ToLower(parts[2]), ".html")
	return allDigits(chapter)
}

func sto9ChapterTitle(html string) string {
	patterns := []string{
		`<div[^>]+class=["'][^"']*txtnav[^"']*["'][^>]*>.*?<h1[^>]*>(.*?)</h1>`,
		`<h1[^>]*>(.*?)</h1>`,
		`<title[^>]*>(.*?)</title>`,
	}
	for _, pattern := range patterns {
		m, ok := firstMatch(pattern, html)
		if !ok {
			continue
		}
		title := trimParagraph(decodeEntities(stripTags(m)))
		if i := strings.Index(title, "|"); i >= 0 {
			title = title[:i]
		}
		if i := strings.LastIndex(title, "_"); i >= 0 {
			if suffix := trimParagraph(title[i+1:]); suffix != "" {
				title = suffix
			}
		}
		if title = trimParagraph(title); title != "" {
			return title
		}
	}
	return ""
}

func sto9ChapterParagraphs(html string) []string {
	body, ok := firstMatch(`<div[^>]+class=["'][^"']*txtnav[^"']*["'][^>]*>(.*?)<div[^>]+class=["'][^"']*page1[^"']*["'][^>]*>`, html)
	if !ok {
		return nil
	}

	normalized := removeMatches(`<h1[^>]*>.*?</h1>`, body)
	normalized = removeMatches(`<div[^>]+class=["'][^"']*(txtright|txtad|txtcenter)[^"']*["'][^>]*>.*?</div>`, normalized)
	normalized = removeMatches(`<script[^>]*>.*?</script>`, normalized)
	normalized = removeMatches(`<style[^>]*>.*?</style>`, normalized)
	normalized = removeMatches(`<noscript[^>]*>.*?</noscript>`, normalized)
	normalized = replaceMatches(`<br\s*/?>`, normalized, "\n")
	normalized = replaceMatches(`</(p|div|section|article)>`, normalized, "\n")
	normalized = collapseNewlines(decodeEntities(stripTags(normalized)))

	var out []string
	for _, line := range strings.Split(normalized, "\n") {
		line = trimParagraph(line)
		if line == "" || isNoiseParagraph(line) {
			continue
		}
		out = append(out, line)
	}
	return out
}

// resolveURL resolves href against base and returns its absolute form.
func resolveURL(base *url.URL, href string) string {
	ref, err := url.Parse(strings.TrimSpace(href))
	if err != nil {
		return ""
	}
	return base.ResolveReference(ref).String()
}

// unnamedAuthor is what a book says when its site names no author: the
// app's own name, not an English placeholder in a Chinese book.
const unnamedAuthor = "Just Novel"

func orUnknown(s string) string {
	if s == "" {
		return unnamedAuthor
	}
	return s
}

// namesAuthor reports whether an author is a real name rather than a
// placeholder. Records saved before unnamedAuthor still say "Unknown".
func namesAuthor(author string) bool {
	return author != "" && author != unnamedAuthor && author != "Unknown"
}

func itoa(n int) string {
	return strconv.Itoa(n)
}

func atoi(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return n
}

// biqugeWikiAdapter reads the pages the app builds from biquge.wiki's API:
// one catalog page with a link per chapter, and one chapter page whose prose
// sits in #content.
type biqugeWikiAdapter struct{}

func (biqugeWikiAdapter) ParseCatalog(html string, base *url.URL) (BookCatalog, error) {
	page := decodeEntities(html)
	title := metaContent(page, "og:novel:book_name")
	author := metaContent(page, "og:novel:author")
	cover := metaContent(page, "og:image")

	matches := allMatches(`<a[^>]+href=["']([^"']*reader\?novelId=\d+[^"']*)["'][^>]*>(.*?)</a>`, page)
	seen := map[string]bool{}
	var chapters []ChapterRef
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		href := trimParagraph(m[0])
		name := trimParagraph(stripTags(m[1]))
		if name == "" {
			continue
		}
		resolved := resolveURL(base, href)
		if resolved == "" || seen[resolved] {
			continue
		}
		seen[resolved] = true
		chapters = append(chapters, ChapterRef{Title: name, URL: resolved, Order: len(chapters) + 1})
	}
	if title == "" {
		return BookCatalog{}, errors.New("书籍页里没有解析到书名。")
	}
	if len(chapters) == 0 {
		return BookCatalog{}, errors.New("书籍页里没有找到章节，可能站点接口有变化。")
	}
	return BookCatalog{
		Title:       title,
		Author:      orUnknown(author),
		SourceURL:   base.String(),
		Chapters:    chapters,
		CoverSource: cover,
	}, nil
}

func (biqugeWikiAdapter) ParseChapter(html string, page *url.URL) (Chapter, error) {
	doc := decodeEntities(html)
	title := trimParagraph(stripTags(firstMatchOr(doc, `<h1[^>]*>(.*?)</h1>`)))
	body := firstMatchOr(doc, `<div[^>]+id=["']content["'][^>]*>(.*?)</div>`)
	paragraphs := paragraphsFrom(body)
	if len(paragraphs) == 0 {
		return Chapter{}, errors.New("章节页没有解析到正文。")
	}
	return chapterFrom(title, paragraphs), nil
}

func (biqugeWikiAdapter) SupplementURLs(*url.URL) []*url.URL           { return nil }
func (biqugeWikiAdapter) MetadataURLs(*url.URL) []*url.URL             { return nil }
func (biqugeWikiAdapter) CatalogPageURLs(string, *url.URL) []*url.URL  { return nil }
func (biqugeWikiAdapter) NextChapterPageURL(string, *url.URL) *url.URL { return nil }

// CoverURL names no address: this site's covers are hashed file names the
// book's URL does not carry. The catalog page names the cover instead, and
// the catalog keeps it.
func (biqugeWikiAdapter) CoverURL(*url.URL) *url.URL { return nil }

// metaContent reads one Open Graph value from a page's head.
func metaContent(html, property string) string {
	pattern := `<meta[^>]+property=["']` + regexp.QuoteMeta(property) + `["'][^>]+content=["']([^"']+)["']`
	return trimParagraph(decodeEntities(firstMatchOr(html, pattern)))
}

// firstMatchOr returns the first capture of a pattern, or "".
func firstMatchOr(html, pattern string) string {
	if m, ok := firstMatch(pattern, html); ok {
		return m
	}
	return ""
}

// suduguuAdapter reads 速读谷's catalog and chapter pages. A catalog has
// numbered pages, and one chapter can continue across several numbered pages.
type suduguuAdapter struct{}

func (suduguuAdapter) ParseCatalog(html string, base *url.URL) (BookCatalog, error) {
	page := decodeEntities(html)
	title := suduguuTitle(page)
	author := suduguuAuthor(page)
	chapters := suduguuChapters(page, base)
	if title == "" {
		return BookCatalog{}, errors.New("速读谷目录页里没有解析到书名。")
	}
	if len(chapters) == 0 {
		return BookCatalog{}, errors.New("速读谷目录页里没有找到章节链接，可能站点结构有变化。")
	}
	return BookCatalog{
		Title:       title,
		Author:      orUnknown(author),
		SourceURL:   base.String(),
		Chapters:    chapters,
		CoverSource: suduguuCoverSource(page, base),
	}, nil
}

func (suduguuAdapter) ParseChapter(html string, page *url.URL) (Chapter, error) {
	doc := decodeEntities(html)
	title := suduguuChapterTitle(doc)
	paragraphs := removeLeadingTitles(suduguuParagraphs(doc), title, identityTitle)
	if len(paragraphs) == 0 {
		return Chapter{}, errors.New("章节页 " + page.String() + " 抓到的不是正文页，或没有解析到有效正文。")
	}
	return chapterFrom(title, paragraphs), nil
}

func (suduguuAdapter) SupplementURLs(*url.URL) []*url.URL { return nil }
func (suduguuAdapter) MetadataURLs(*url.URL) []*url.URL   { return nil }
func (suduguuAdapter) CoverURL(*url.URL) *url.URL         { return nil }

// CatalogPageURLs follows the 下一页 link of the pager. The next page is
// /<book>/p-2.html, then p-3.html, and so on; the link carries no more
// information than that, which is why it has to be read from each page.
func (suduguuAdapter) CatalogPageURLs(html string, page *url.URL) []*url.URL {
	bookID := suduguuBookID(page)
	if bookID == "" {
		return nil
	}
	for _, block := range allMatches(`<div[^>]+id=["']pages["'][^>]*>(.*?)</div>`, html) {
		for _, link := range anchors(block[0]) {
			if trimParagraph(link.Text) != "下一页" {
				continue
			}
			next := resolveURL(page, link.Href)
			if next == "" {
				continue
			}
			u := mustParseURL(next)
			u.Fragment = ""
			if isSuduguuCatalogPage(u, bookID) && strings.EqualFold(u.Host, page.Host) {
				return []*url.URL{u}
			}
		}
	}
	return nil
}

// NextChapterPageURL follows only the "下一页" link inside the chapter's
// navigation, never "下一章": later pages of the same chapter share the
// chapter's number in the file name with a -2, -3 suffix.
func (suduguuAdapter) NextChapterPageURL(html string, page *url.URL) *url.URL {
	bookID, baseName := suduguuChapterPage(page)
	if bookID == "" || baseName == "" {
		return nil
	}
	for _, block := range allMatches(`<div[^>]+class=["'][^"']*\bprenext\b[^"']*["'][^>]*>(.*?)</div>`, html) {
		for _, link := range anchors(block[0]) {
			if trimParagraph(link.Text) != "下一页" {
				continue
			}
			next := resolveURL(page, link.Href)
			if next == "" {
				continue
			}
			u := mustParseURL(next)
			u.Fragment = ""
			nextBookID, nextBaseName := suduguuChapterPage(u)
			if strings.EqualFold(u.Host, page.Host) && nextBookID == bookID && nextBaseName == baseName {
				return u
			}
		}
	}
	return nil
}

// suduguuBookID reads the number of /<book>/ or /<book>/<chapter>.html.
func suduguuBookID(u *url.URL) string {
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) == 0 || !allDigits(parts[0]) {
		return ""
	}
	return parts[0]
}

// suduguuChapterPage splits /<book>/<chapter>-<page>.html into the book and
// the chapter's own stem. The stem is shared by every page of the chapter.
func suduguuChapterPage(u *url.URL) (bookID, baseName string) {
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) != 2 || !allDigits(parts[0]) || !suduChapterFileName(parts[1]) {
		return "", ""
	}
	stem := strings.TrimSuffix(strings.ToLower(parts[1]), ".html")
	if i := strings.IndexByte(stem, '-'); i >= 0 {
		stem = stem[:i]
	}
	return parts[0], stem
}

func isSuduguuCatalogPage(u *url.URL, bookID string) bool {
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	return len(parts) == 2 && parts[0] == bookID && suduCatalogPageName(parts[1])
}

func isSuduguuChapterURL(rawURL, bookID string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) != 2 || parts[0] != bookID {
		return false
	}
	name := strings.ToLower(parts[1])
	if !strings.HasSuffix(name, ".html") {
		return false
	}
	return allDigits(strings.TrimSuffix(name, ".html"))
}

func suduguuTitle(html string) string {
	patterns := []string{
		`<div[^>]+class=["'][^"']*\bitemtxt\b[^"']*["'][^>]*>.*?<h1[^>]*>(?:.*?)<a[^>]*>(.*?)</a>`,
		`<h1[^>]*>(?:.*?)<a[^>]*>(.*?)</a>`,
		`<title>(.*?)</title>`,
	}
	for _, pattern := range patterns {
		title := trimParagraph(decodeEntities(stripTags(firstMatchOr(html, pattern))))
		if title == "" {
			continue
		}
		if pattern == `<title>(.*?)</title>` {
			if i := strings.Index(title, "-"); i > 0 {
				title = trimParagraph(title[:i])
			}
		}
		if title != "" {
			return title
		}
	}
	return ""
}

func suduguuAuthor(html string) string {
	patterns := []string{
		`<a[^>]+href=["'][^"']*zuozhe[^"']*["'][^>]*>\s*作者[：:]\s*(.*?)</a>`,
		`作者[：:]\s*(?:<[^>]+>\s*)*([^<&\r\n]+)`,
	}
	for _, pattern := range patterns {
		if author := trimParagraph(decodeEntities(stripTags(firstMatchOr(html, pattern)))); author != "" {
			return author
		}
	}
	return ""
}

// suduguuChapters reads only the full #list blocks. The same page has a
// smaller "latest chapters" list above it, which would otherwise put three
// recent chapters before chapter one and give them their wrong reading order.
func suduguuChapters(html string, base *url.URL) []ChapterRef {
	bookID := suduguuBookID(base)
	if bookID == "" {
		return nil
	}
	seen := map[string]bool{}
	var chapters []ChapterRef
	for _, block := range allMatches(`<div[^>]+id=["']list["'][^>]*>(.*?)</div>`, html) {
		for _, link := range allMatches(`<a[^>]*href\s*=\s*["']([^"']+)["'][^>]*>(.*?)</a>`, block[0]) {
			title := trimParagraph(decodeEntities(stripTags(link[1])))
			if title == "" {
				continue
			}
			resolved := resolveURL(base, trimParagraph(link[0]))
			if resolved == "" || seen[resolved] || !isSuduguuChapterURL(resolved, bookID) {
				continue
			}
			seen[resolved] = true
			chapters = append(chapters, ChapterRef{Title: title, URL: resolved, Order: len(chapters) + 1})
		}
	}
	return chapters
}

func suduguuCoverSource(html string, base *url.URL) string {
	src := firstMatchOr(html, `<img[^>]+src=["']([^"']*/files/cover/[^"']+)["']`)
	if src == "" {
		return ""
	}
	return resolveURL(base, decodeEntities(src))
}

func suduguuChapterTitle(html string) string {
	h1 := trimParagraph(decodeEntities(stripTags(firstMatchOr(html, `<h1[^>]*>(.*?)</h1>`))))
	if i := strings.LastIndex(h1, ">"); i >= 0 {
		h1 = trimParagraph(h1[i+1:])
	}
	if h1 != "" {
		return h1
	}
	title := trimParagraph(decodeEntities(stripTags(firstMatchOr(html, `<title>(.*?)</title>`))))
	if i := strings.Index(title, "第"); i >= 0 {
		return trimParagraph(title[i:])
	}
	return title
}

// suduguuParagraphs reads every .con body in the HTML. The crawler joins all
// pages of a chapter before parsing, so each .con in the joined HTML is one
// page's prose.
func suduguuParagraphs(html string) []string {
	var out []string
	for _, block := range allMatches(`<div[^>]+class=["'][^"']*\bcon\b[^"']*["'][^>]*>(.*?)</div>`, html) {
		out = append(out, paragraphsFrom(block[0])...)
	}
	return out
}

// dongtanAdapter reads 东滩小说's book page and chapter pages. Its entire
// catalog is one long 正文卷 list on the book page.
type dongtanAdapter struct{}

func (dongtanAdapter) ParseCatalog(html string, base *url.URL) (BookCatalog, error) {
	page := decodeEntities(html)
	title := dongtanTitle(page)
	author := dongtanAuthor(page)
	chapters := dongtanChapters(page, base)
	if title == "" {
		return BookCatalog{}, errors.New("东滩小说目录页里没有解析到书名。")
	}
	if len(chapters) == 0 {
		return BookCatalog{}, errors.New("东滩小说目录页里没有找到章节链接，可能站点结构有变化。")
	}
	return BookCatalog{
		Title:     title,
		Author:    orUnknown(author),
		SourceURL: base.String(),
		Chapters:  chapters,
	}, nil
}

func (dongtanAdapter) ParseChapter(html string, page *url.URL) (Chapter, error) {
	doc := decodeEntities(html)
	title := dongtanChapterTitle(doc)
	paragraphs := removeLeadingTitles(dongtanParagraphs(doc), title, identityTitle)
	if len(paragraphs) == 0 {
		return Chapter{}, errors.New("章节页 " + page.String() + " 抓到的不是正文页，或没有解析到有效正文。")
	}
	return chapterFrom(title, paragraphs), nil
}

func (dongtanAdapter) SupplementURLs(*url.URL) []*url.URL           { return nil }
func (dongtanAdapter) MetadataURLs(*url.URL) []*url.URL             { return nil }
func (dongtanAdapter) CatalogPageURLs(string, *url.URL) []*url.URL  { return nil }
func (dongtanAdapter) NextChapterPageURL(string, *url.URL) *url.URL { return nil }

func (dongtanAdapter) CoverURL(base *url.URL) *url.URL {
	id := dongtanBookID(base)
	if id == "" {
		return nil
	}
	return coverImageURL("http://www.dongtanxs.com", id)
}

func dongtanBookID(u *url.URL) string {
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) == 0 {
		return ""
	}
	return dongtanPathBookID(parts[0])
}

func dongtanTitle(html string) string {
	patterns := []string{
		`<meta[^>]+property=["']og:title["'][^>]+content=["']([^"']+)["']`,
		`<meta[^>]+content=["']([^"']+)["'][^>]+property=["']og:title["']`,
		`<div[^>]+class=["'][^"']*\binfo\b[^"']*["'][^>]*>.*?<h2[^>]*>(.*?)</h2>`,
		`<title[^>]*>(.*?)</title>`,
	}
	for _, pattern := range patterns {
		title := trimParagraph(decodeEntities(stripTags(firstMatchOr(html, pattern))))
		if title == "" {
			continue
		}
		if pattern == `<title[^>]*>(.*?)</title>` {
			if i := strings.Index(title, "("); i > 0 {
				title = trimParagraph(title[:i])
			}
			if i := strings.Index(title, "最新章节"); i > 0 {
				title = trimParagraph(title[:i])
			}
		}
		if title != "" {
			return title
		}
	}
	return ""
}

func dongtanAuthor(html string) string {
	patterns := []string{
		`<span[^>]*>\s*作者[：:]\s*(.*?)</span>`,
		`作者[：:]\s*<a[^>]*>(.*?)</a>`,
		`作者[：:]\s*([^<&\r\n]+)`,
	}
	for _, pattern := range patterns {
		if author := trimParagraph(decodeEntities(stripTags(firstMatchOr(html, pattern)))); author != "" {
			return author
		}
	}
	return ""
}

// dongtanChapters reads the 正文卷 part of the catalog. The page repeats the
// latest dozen chapters above it; reading only the main volume keeps those
// copies at the end of the book where they belong, rather than inserting
// them before chapter one.
func dongtanChapters(html string, base *url.URL) []ChapterRef {
	bookID := dongtanBookID(base)
	if bookID == "" {
		return nil
	}
	region := html
	if start := strings.Index(region, "正文卷"); start >= 0 {
		region = region[start:]
		if end := strings.Index(region, "</dt>"); end >= 0 {
			region = region[end:]
		}
		if end := strings.Index(region, "</dl>"); end >= 0 {
			region = region[:end]
		}
	}
	seen := map[string]bool{}
	var chapters []ChapterRef
	for _, link := range allMatches(`<dd[^>]*>\s*<a\b[^>]*href\s*=\s*["']([^"']+)["'][^>]*>(.*?)</a>`, region) {
		title := trimParagraph(decodeEntities(stripTags(link[1])))
		if title == "" {
			continue
		}
		resolved := resolveURL(base, trimParagraph(link[0]))
		if resolved == "" || seen[resolved] || !isDongtanChapterURL(resolved, bookID) {
			continue
		}
		seen[resolved] = true
		chapters = append(chapters, ChapterRef{Title: title, URL: resolved, Order: len(chapters) + 1})
	}
	return chapters
}

func isDongtanChapterURL(rawURL, bookID string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) != 2 || !strings.EqualFold(parts[0], "dongtan"+bookID) {
		return false
	}
	name := strings.ToLower(parts[1])
	if !strings.HasSuffix(name, ".html") {
		return false
	}
	return allDigits(strings.TrimSuffix(name, ".html"))
}

func dongtanChapterTitle(html string) string {
	patterns := []string{
		`<div[^>]+class=["'][^"']*\bcontent\b[^"']*["'][^>]*>\s*<h1[^>]*>(.*?)</h1>`,
		`<h1[^>]*>(.*?)</h1>`,
		`<title[^>]*>(.*?)</title>`,
	}
	for _, pattern := range patterns {
		title := trimParagraph(decodeEntities(stripTags(firstMatchOr(html, pattern))))
		if title == "" {
			continue
		}
		if pattern == `<title[^>]*>(.*?)</title>` {
			if i := strings.Index(title, "_"); i >= 0 {
				title = trimParagraph(title[:i])
			}
		}
		if title != "" {
			return title
		}
	}
	return ""
}

func dongtanParagraphs(html string) []string {
	body := firstMatchOr(html, `<div[^>]+id=["']content["'][^>]*>(.*?)</div>`)
	if body == "" {
		return nil
	}
	var out []string
	for _, paragraph := range paragraphsFrom(body) {
		lowered := strings.ToLower(paragraph)
		if strings.Contains(lowered, "dongtanxs.com") || strings.Contains(paragraph, "请记住本书首发域名") {
			continue
		}
		out = append(out, paragraph)
	}
	return out
}
