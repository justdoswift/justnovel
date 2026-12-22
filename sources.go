package main

import (
	"net/url"
	"strings"
	"time"
)

// Source describes a site JustNovel reads books from: how its pages are
// addressed, which session it needs, and how fast it may be requested.
type Source struct {
	Kind SourceKind
	Name string
	// ShortName is the name the source menu has room for; empty means Name.
	ShortName   string
	Placeholder string
	Example     string
	IdleDetail  string
	InvalidText string

	// SessionTitle names the site's session in the status panel.
	SessionTitle string
	// HomeURL is the site's front page, which the browser panel opens when a
	// person wants to find a book by hand.
	HomeURL string
	// CookieDomains are the cookie domains the session keeps.
	CookieDomains []string
	// NavHosts are the hosts of the site's own pages.
	NavHosts []string
	// ExpandButton is the element the webview clicks to load the whole
	// catalog, when the site loads it lazily.
	ExpandButton string
	// PrefersSimplified converts the site's text to Simplified Chinese.
	PrefersSimplified bool

	RateLimitCodes   map[int]bool
	RateLimitDelay   time.Duration
	MaxRateLimitWait int
	// RetryRateLimitForever keeps waiting on a rate limit, for a site that
	// answers 429 until it lets the request through.
	RetryRateLimitForever bool
	// DownloadWorkers is how many chapter requests may run at once. Zero uses
	// the app default; a site that rate-limits a burst may need one.
	DownloadWorkers int
	ChapterDelayMin time.Duration
	ChapterDelayMax time.Duration

	// NormalizeCatalog turns a book page, catalog page or chapter page into
	// the catalog page that lists every chapter, or nil when the address is
	// not this site's. It is a field, like SearchURL, so a test can point a
	// source at a local site.
	NormalizeCatalog func(*url.URL) *url.URL
	// SearchURL builds the page that searches this site for a title. The
	// search runs in the browser panel, because the sites either sit behind
	// Cloudflare, take a POST form, or fill their results with script.
	SearchURL func(query string) string
	// ParseSearch reads the search page's links into books.
	ParseSearch func(html string, base *url.URL) []SearchHit
	// SearchMarkers are structural strings only the site's results page
	// carries: what tells a real "no such book" from a broken endpoint
	// answering with an ordinary page.
	SearchMarkers []string
	// SearchFallbacks lists other keywords to try, in order, when the site's
	// search for the query turns up nothing. A site that matches titles
	// literally can miss a query that omits a particle the title carries;
	// a shorter keyword taken from the query can still match.
	SearchFallbacks func(query string) []string
}

// Sources lists the sites the app reads, in the order the source menu shows
// them.
var Sources = []Source{
	{
		Kind:             SourceShuba69,
		Name:             "69 书吧",
		ShortName:        "69 书吧",
		Placeholder:      "粘贴目录页或章节页地址",
		Example:          "https://www.69shuba.com/book/90028/",
		IdleDetail:       "粘贴 69 书吧的书籍页、目录页或章节页，回车打开目录。",
		InvalidText:      "请输入 69 书吧的书籍页、目录页或章节页链接。",
		SessionTitle:     "69 书吧会话",
		HomeURL:          "https://www.69shuba.com/",
		CookieDomains:    []string{"69shuba.com"},
		NavHosts:         []string{"69shuba.com"},
		RateLimitCodes:   map[int]bool{429: true},
		RateLimitDelay:   10 * time.Second,
		MaxRateLimitWait: 10,
		ChapterDelayMin:  1500 * time.Millisecond,
		ChapterDelayMax:  3 * time.Second,
		NormalizeCatalog: shuba69CatalogURL,
		SearchURL:        shuba69SearchURL,
		ParseSearch:      parseShuba69Search,
		// A result page carries the results table or the current card list;
		// its homepage, which is what a broken endpoint answers with, has
		// neither.
		SearchMarkers: []string{"<tr", "newbox"},
	},
	{
		Kind:                  SourcePiaotian,
		Name:                  "飘天文学",
		ShortName:             "飘天文学",
		Placeholder:           "粘贴目录页或章节页地址",
		Example:               "https://www.piaotia.com/html/15/15709/",
		IdleDetail:            "粘贴飘天文学的目录页或章节页，回车打开目录。",
		InvalidText:           "请输入飘天文学的目录页或章节页链接。",
		SessionTitle:          "飘天文学会话",
		HomeURL:               "https://www.piaotia.com/",
		CookieDomains:         []string{"piaotia.com"},
		NavHosts:              []string{"piaotia.com"},
		RateLimitCodes:        map[int]bool{429: true},
		RateLimitDelay:        time.Second,
		RetryRateLimitForever: true,
		ChapterDelayMin:       400 * time.Millisecond,
		ChapterDelayMax:       900 * time.Millisecond,
		NormalizeCatalog:      piaotianCatalogURL,
		SearchURL:             piaotianSearchURL,
		ParseSearch:           parsePiaotianSearch,
	},
	{
		Kind:              SourceSto9,
		Name:              "思兔 sto9",
		ShortName:         "思兔",
		Placeholder:       "粘贴目录页或章节页地址",
		Example:           "https://sto9.com/book/13564/index.html",
		IdleDetail:        "输入思兔 sto9 的章节页、书页或目录页 URL。",
		InvalidText:       "请输入有效的思兔 sto9 章节页、书页或目录页链接。",
		SessionTitle:      "思兔 sto9 会话",
		HomeURL:           "https://sto9.com/",
		CookieDomains:     []string{"sto9.com"},
		NavHosts:          []string{"sto9.com"},
		ExpandButton:      "loadmore",
		PrefersSimplified: true,
		RateLimitCodes:    map[int]bool{429: true},
		RateLimitDelay:    2 * time.Second,
		MaxRateLimitWait:  10,
		ChapterDelayMin:   300 * time.Millisecond,
		ChapterDelayMax:   700 * time.Millisecond,
		NormalizeCatalog:  sto9CatalogURL,
		SearchURL:         sto9SearchURL,
		ParseSearch:       parseSto9Search,
	},
	{
		Kind:             SourceBiqugeWiki,
		Name:             "笔趣阁 biquge.wiki",
		ShortName:        "笔趣阁",
		Placeholder:      "粘贴书籍页地址",
		Example:          "https://www.biquge.wiki/book/200243/",
		IdleDetail:       "粘贴 biquge.wiki 的书籍页或阅读页，回车打开目录；输入书名可以直接搜。",
		InvalidText:      "请输入 biquge.wiki 的书籍页或阅读页链接。",
		SessionTitle:     "biquge.wiki 会话",
		HomeURL:          "https://www.biquge.wiki/",
		CookieDomains:    []string{"biquge.wiki"},
		NavHosts:         []string{"biquge.wiki"},
		RateLimitCodes:   map[int]bool{429: true, 503: true},
		RateLimitDelay:   5 * time.Second,
		MaxRateLimitWait: 10,
		ChapterDelayMin:  500 * time.Millisecond,
		ChapterDelayMax:  1200 * time.Millisecond,
		NormalizeCatalog: biqugeWikiCatalogURL,
		SearchURL:        biqugeWikiSearchURL,
	},
	{
		Kind:             SourceSuduguu,
		Name:             "速读谷",
		ShortName:        "速读谷",
		Placeholder:      "粘贴书籍页、目录页或章节页地址",
		Example:          "https://www.suduguu.com/2/",
		IdleDetail:       "粘贴速读谷的书籍页、目录页或章节页，回车打开目录；输入书名可以直接搜。",
		InvalidText:      "请输入速读谷的书籍页、目录页或章节页链接。",
		SessionTitle:     "速读谷会话",
		HomeURL:          "https://www.suduguu.com/",
		CookieDomains:    []string{"suduguu.com"},
		NavHosts:         []string{"suduguu.com"},
		RateLimitCodes:   map[int]bool{429: true, 503: true},
		RateLimitDelay:   4 * time.Second,
		MaxRateLimitWait: 10,
		DownloadWorkers:  1,
		ChapterDelayMin:  1200 * time.Millisecond,
		ChapterDelayMax:  2400 * time.Millisecond,
		NormalizeCatalog: suduguuCatalogURL,
		SearchURL:        suduguuSearchURL,
		ParseSearch:      parseSuduguuSearch,
		SearchMarkers:    []string{"搜索：", "本小说"},
	},
	{
		Kind:             SourceDongtan,
		Name:             "东滩小说",
		ShortName:        "东滩小说",
		Placeholder:      "粘贴目录页或章节页地址",
		Example:          "http://www.dongtanxs.com/dong96761/",
		IdleDetail:       "粘贴东滩小说的目录页或章节页，回车打开目录。",
		InvalidText:      "请输入东滩小说的目录页或章节页链接。",
		SessionTitle:     "东滩小说会话",
		HomeURL:          "http://www.dongtanxs.com/",
		CookieDomains:    []string{"dongtanxs.com"},
		NavHosts:         []string{"dongtanxs.com"},
		RateLimitCodes:   map[int]bool{429: true},
		RateLimitDelay:   2 * time.Second,
		MaxRateLimitWait: 10,
		ChapterDelayMin:  500 * time.Millisecond,
		ChapterDelayMax:  1200 * time.Millisecond,
		NormalizeCatalog: dongtanCatalogURL,
		SearchURL:        dongtanSearchURL,
		ParseSearch:      parseDongtanSearch,
		SearchMarkers:    []string{"so_list bookcase"},
	},
	{
		Kind:             SourceHuanmeng,
		Name:             "幻梦轻小说",
		ShortName:        "幻梦轻小说",
		Placeholder:      "粘贴书籍页或章节页地址",
		Example:          "https://www.huanmengacg.com/index.php/book/info/4967",
		IdleDetail:       "粘贴幻梦轻小说的书籍页或章节页，回车打开目录；输入书名可以直接搜。",
		InvalidText:      "请输入幻梦轻小说的书籍页或章节页链接。",
		SessionTitle:     "幻梦轻小说会话",
		HomeURL:          "https://www.huanmengacg.com/",
		CookieDomains:    []string{"huanmengacg.com"},
		NavHosts:         []string{"huanmengacg.com"},
		RateLimitCodes:   map[int]bool{429: true, 503: true},
		RateLimitDelay:   3 * time.Second,
		MaxRateLimitWait: 10,
		DownloadWorkers:  1,
		ChapterDelayMin:  400 * time.Millisecond,
		ChapterDelayMax:  900 * time.Millisecond,
		NormalizeCatalog: huanmengCatalogURL,
		SearchURL:        huanmengSearchURL,
		ParseSearch:      parseHuanmengSearch,
		SearchFallbacks:  huanmengSearchFallbacks,
		SearchMarkers:    []string{"相关搜索结果"},
	},
}

// MenuName is what the source menu shows: the short name when it has one.
func (s Source) MenuName() string {
	if s.ShortName != "" {
		return s.ShortName
	}
	return s.Name
}

// SourceFor returns the source of a kind.
func SourceFor(kind SourceKind) Source {
	for _, s := range Sources {
		if s.Kind == kind {
			return s
		}
	}
	return Sources[0]
}

// OwnPage reports whether the URL is a page of the site.
func (s Source) OwnPage(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Host)
	for _, d := range s.NavHosts {
		if strings.Contains(host, d) {
			return true
		}
	}
	return false
}

// CatalogURL validates the URL the user typed and returns the catalog page
// it names, or nil when it names none.
func (s Source) CatalogURL(rawURL string) *url.URL {
	raw := strings.TrimSpace(rawURL)
	if raw != "" && !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil
	}
	if s.NormalizeCatalog == nil {
		return nil
	}
	return s.NormalizeCatalog(u)
}

// shuba69CatalogURL turns a book page, catalog page or chapter page into the
// catalog page that lists every chapter: /book/<id>/ rather than
// /book/<id>.htm, which holds only the latest few.
func shuba69CatalogURL(u *url.URL) *url.URL {
	host := strings.ToLower(u.Host)
	if !strings.Contains(host, "69shuba.com") {
		return nil
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	var id string
	switch {
	case len(parts) >= 2 && strings.EqualFold(parts[0], "book"):
		id = strings.TrimSuffix(strings.ToLower(parts[1]), ".htm")
	case len(parts) >= 3 && strings.EqualFold(parts[0], "txt"):
		id = parts[1]
	}
	if !allDigits(id) {
		return nil
	}
	catalog, err := url.Parse(u.Scheme + "://" + u.Host + "/book/" + id + "/")
	if err != nil {
		return nil
	}
	return catalog
}

// piaotianCatalogURL turns a catalog page or chapter page into the catalog
// page /html/<class>/<book>/.
func piaotianCatalogURL(u *url.URL) *url.URL {
	host := strings.ToLower(u.Host)
	if !strings.Contains(host, "piaotia.com") {
		return nil
	}
	parts := strings.Split(strings.Trim(strings.ToLower(u.Path), "/"), "/")
	// A book page is /bookinfo/<a>/<b>.html, a catalog is /html/<a>/<b>/, and
	// a chapter is /html/<a>/<b>/<n>.html. All three name the same book.
	if len(parts) == 3 && parts[0] == "bookinfo" {
		parts[2] = strings.TrimSuffix(parts[2], ".html")
		if !allDigits(parts[1]) || !allDigits(parts[2]) {
			return nil
		}
		catalog, err := url.Parse(u.Scheme + "://" + u.Host + "/html/" + parts[1] + "/" + parts[2] + "/")
		if err != nil {
			return nil
		}
		return catalog
	}
	if len(parts) != 3 && len(parts) != 4 {
		return nil
	}
	if parts[0] != "html" || !allDigits(parts[1]) || !allDigits(parts[2]) {
		return nil
	}
	if len(parts) == 4 {
		chapter := strings.TrimSuffix(parts[3], ".html")
		if !allDigits(chapter) {
			return nil
		}
	}
	catalog, err := url.Parse(u.Scheme + "://" + u.Host + "/html/" + parts[1] + "/" + parts[2] + "/")
	if err != nil {
		return nil
	}
	return catalog
}

// sto9CatalogURL turns a chapter page, book page or catalog page of sto9 into
// the catalog page /book/<id>/index.html.
func sto9CatalogURL(u *url.URL) *url.URL {
	host := strings.ToLower(u.Host)
	if host != "sto9.com" && !strings.HasSuffix(host, ".sto9.com") {
		return nil
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil
	}

	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	var bookID string
	switch {
	case len(parts) == 2 && strings.EqualFold(parts[0], "book"):
		id := strings.TrimSuffix(strings.ToLower(parts[1]), ".html")
		if allDigits(id) {
			bookID = id
		}
	case len(parts) == 3 && strings.EqualFold(parts[0], "book") && allDigits(parts[1]) && strings.EqualFold(parts[2], "index.html"):
		bookID = parts[1]
	case len(parts) == 3 && strings.EqualFold(parts[0], "txt") && allDigits(parts[1]):
		chapter := strings.TrimSuffix(strings.ToLower(parts[2]), ".html")
		if allDigits(chapter) {
			bookID = parts[1]
		}
	}
	if bookID == "" {
		return nil
	}

	catalog, err := url.Parse(u.Scheme + "://" + u.Host + "/book/" + bookID + "/index.html")
	if err != nil {
		return nil
	}
	return catalog
}

// biqugeWikiCatalogURL turns a book page, a reader page or a bare book
// number into the book page the app reads the catalog of.
func biqugeWikiCatalogURL(u *url.URL) *url.URL {
	if !strings.Contains(strings.ToLower(u.Host), "biquge.wiki") {
		return nil
	}
	bookID, _ := biqugeWikiBookID(u)
	if bookID == "" {
		return nil
	}
	catalog, err := url.Parse("https://www.biquge.wiki/book/" + bookID + "/")
	if err != nil {
		return nil
	}
	return catalog
}

// suduguuCatalogURL turns a book page, a chapter page or a numbered catalog
// page into the book's first catalog page: /<book>/. A chapter is
// /<book>/<chapter>.html, with later pages adding -2, -3 and so on.
func suduguuCatalogURL(u *url.URL) *url.URL {
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil
	}
	host := strings.ToLower(u.Hostname())
	if host != "suduguu.com" && !strings.HasSuffix(host, ".suduguu.com") {
		return nil
	}
	path := strings.Trim(u.Path, "/")
	if path == "" {
		return nil
	}
	parts := strings.Split(path, "/")
	if len(parts) > 2 || !allDigits(parts[0]) {
		return nil
	}
	if len(parts) == 2 && !suduCatalogPageName(parts[1]) && !suduChapterFileName(parts[1]) {
		return nil
	}
	catalog, err := url.Parse("https://www.suduguu.com/" + parts[0] + "/")
	if err != nil {
		return nil
	}
	return catalog
}

// suduCatalogPageName reports whether a catalog page's file name is one of
// the numbered pages the pager links to, e.g. p-2.html or index-2.html.
func suduCatalogPageName(name string) bool {
	name = strings.ToLower(name)
	if name == "index.html" {
		return true
	}
	if !strings.HasSuffix(name, ".html") {
		return false
	}
	stem := strings.TrimSuffix(name, ".html")
	if strings.HasPrefix(stem, "p-") {
		return allDigits(stem[2:])
	}
	if strings.HasPrefix(stem, "index-") {
		return allDigits(stem[len("index-"):])
	}
	return false
}

// suduChapterFileName reports whether a name looks like a chapter file:
// 3737703.html, or 3737703-2.html for a later page of the same chapter.
func suduChapterFileName(name string) bool {
	name = strings.ToLower(name)
	if !strings.HasSuffix(name, ".html") {
		return false
	}
	stem := strings.TrimSuffix(name, ".html")
	if i := strings.IndexByte(stem, '-'); i >= 0 {
		return allDigits(stem[:i]) && allDigits(stem[i+1:])
	}
	return allDigits(stem)
}

// dongtanCatalogURL turns a book page or chapter page into its canonical
// catalog page. A book is /dong<id>/; its chapters live under the existing
// /dongtan<id>/<chapter>.html spelling on the same site.
func dongtanCatalogURL(u *url.URL) *url.URL {
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil
	}
	host := strings.ToLower(u.Hostname())
	if host != "dongtanxs.com" && !strings.HasSuffix(host, ".dongtanxs.com") {
		return nil
	}
	path := strings.Trim(u.Path, "/")
	if path == "" {
		return nil
	}
	parts := strings.Split(path, "/")
	id := dongtanPathBookID(parts[0])
	if id == "" || len(parts) > 2 {
		return nil
	}
	if len(parts) == 2 {
		name := strings.ToLower(parts[1])
		if name != "index.html" {
			if !strings.HasSuffix(name, ".html") || !allDigits(strings.TrimSuffix(name, ".html")) {
				return nil
			}
		}
	}
	catalog, err := url.Parse("http://www.dongtanxs.com/dong" + id + "/")
	if err != nil {
		return nil
	}
	return catalog
}

// huanmengCatalogURL turns a huanmengacg.com book page or chapter page into
// the book info page that lists every chapter. The site's catalog pager is
// client-side, so the single book page already holds the whole book.
func huanmengCatalogURL(u *url.URL) *url.URL {
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil
	}
	host := strings.ToLower(u.Hostname())
	if host != "huanmengacg.com" && !strings.HasSuffix(host, ".huanmengacg.com") {
		return nil
	}
	id := huanmengBookID(u)
	if id == "" {
		return nil
	}
	catalog, err := url.Parse("https://www.huanmengacg.com/index.php/book/info/" + id)
	if err != nil {
		return nil
	}
	return catalog
}

// dongtanPathBookID reads the book number from either spelling the site uses
// in its paths: /dong<id>/ for a catalog and /dongtan<id>/ for its chapters.
func dongtanPathBookID(segment string) string {
	lowered := strings.ToLower(segment)
	if strings.HasPrefix(lowered, "dongtan") {
		if id := lowered[len("dongtan"):]; allDigits(id) {
			return id
		}
		return ""
	}
	if strings.HasPrefix(lowered, "dong") {
		if id := lowered[len("dong"):]; allDigits(id) {
			return id
		}
	}
	return ""
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// Adapter parses the pages of one site.
type Adapter interface {
	// ParseCatalog reads the book title, author and chapters.
	ParseCatalog(html string, base *url.URL) (BookCatalog, error)
	// ParseChapter reads one chapter's title and paragraphs.
	ParseChapter(html string, page *url.URL) (Chapter, error)
	// SupplementURLs are pages holding the rest of a lazily loaded catalog.
	SupplementURLs(base *url.URL) []*url.URL
	// CatalogPageURLs reads the next paginated catalog page from the page
	// just fetched, or nil when this is the last one. It is for sites whose
	// page count cannot be named from the book URL alone.
	CatalogPageURLs(html string, page *url.URL) []*url.URL
	// NextChapterPageURL is the next page of the same chapter when a site
	// splits one chapter across several pages, or nil when it ends here.
	NextChapterPageURL(html string, page *url.URL) *url.URL
	// MetadataURLs are pages carrying the book's title and author, when the
	// catalog page lacks them.
	MetadataURLs(base *url.URL) []*url.URL
	// CoverURL is the book's cover, when the address names a book.
	CoverURL(base *url.URL) *url.URL
}

// AdapterFor returns the parser of a source.
func AdapterFor(kind SourceKind) Adapter {
	switch kind {
	case SourcePiaotian:
		return piaotianAdapter{}
	case SourceSto9:
		return sto9Adapter{}
	case SourceBiqugeWiki:
		return biqugeWikiAdapter{}
	case SourceSuduguu:
		return suduguuAdapter{}
	case SourceDongtan:
		return dongtanAdapter{}
	case SourceHuanmeng:
		return huanmengAdapter{}
	default:
		return shuba69Adapter{}
	}
}
