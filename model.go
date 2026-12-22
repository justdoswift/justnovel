package main

import (
	"net/url"
	"slices"
	"strconv"
	"time"
)

// SourceKind identifies a site JustNovel can read books from.
type SourceKind string

const (
	SourceShuba69  SourceKind = "shuba69"
	SourcePiaotian SourceKind = "piaotian"
	SourceSto9     SourceKind = "sto9"
	// SourceBiqugeWiki is biquge.wiki, whose chapters come from a JSON API
	// rather than from the page itself.
	SourceBiqugeWiki SourceKind = "biqugewiki"
	// SourceSuduguu is 速读谷, whose catalog paginates and whose chapters
	// can span several pages.
	SourceSuduguu SourceKind = "suduguu"
	// SourceDongtan is dongtanxs.com, whose whole catalog lives on the book page.
	SourceDongtan SourceKind = "dongtanxs"
	// SourceHuanmeng is huanmengacg.com (幻梦轻小说), whose book page carries
	// the whole volume catalog and whose chapter pages are scrambled by CSS
	// order and sprinkled with decoy paragraphs.
	SourceHuanmeng SourceKind = "huanmengacg"
)

// FontPreset chooses the body font of an exported book.
type FontPreset string

const (
	FontSystem   FontPreset = "system"
	FontPingFang FontPreset = "pingFang"
	FontSongti   FontPreset = "songti"
	FontKaiti    FontPreset = "kaiti"
	FontHeiti    FontPreset = "heiti"
)

// FontPresets lists the body fonts of the export settings, in the order the
// dialog shows them.
var FontPresets = []FontPreset{FontSystem, FontPingFang, FontSongti, FontKaiti, FontHeiti}

// DisplayName is the name the settings show for the preset.
func (f FontPreset) DisplayName() string {
	switch f {
	case FontPingFang:
		return "苹方"
	case FontSongti:
		return "宋体"
	case FontKaiti:
		return "楷体"
	case FontHeiti:
		return "黑体"
	default:
		return "系统字体"
	}
}

// CSSFamily is the font-family the exported stylesheet uses for the preset.
func (f FontPreset) CSSFamily() string {
	switch f {
	case FontPingFang:
		return `"PingFang SC", "Hiragino Sans GB", sans-serif`
	case FontSongti:
		return `"Songti SC", "STSong", serif`
	case FontKaiti:
		return `"Kaiti SC", "STKaiti", serif`
	case FontHeiti:
		return `"Hiragino Sans GB", "Heiti SC", sans-serif`
	default:
		return `-apple-system, BlinkMacSystemFont, "PingFang SC", serif`
	}
}

const defaultFrontPageBodyText = "由 Just Novel 生成，用于个人离线阅读。"

// ChapterRef is a chapter of a catalog, before its text is downloaded.
type ChapterRef struct {
	Title string `json:"title"`
	URL   string `json:"url"`
	Order int    `json:"order"`
}

// ChapterImage is one illustration in a downloaded chapter.
type ChapterImage struct {
	URL       string `json:"url,omitempty"`
	Data      []byte `json:"data,omitempty"`
	MediaType string `json:"mediaType,omitempty"`
	Ext       string `json:"ext,omitempty"`
}

// Chapter is a downloaded chapter.
type Chapter struct {
	Title     string `json:"title"`
	PlainText string `json:"plainText"`
	Order     int    `json:"order"`
	// TookMs is how long fetching this chapter took, for the chapter list's
	// elapsed-time column. Older records have none.
	TookMs int64 `json:"tookMs,omitempty"`
	// Images are illustrations in reading order. ImageOnly marks a chapter
	// whose text is just the placeholder for those illustrations.
	Images    []ChapterImage `json:"images,omitempty"`
	ImageOnly bool           `json:"imageOnly,omitempty"`
}

// Took is the chapter's fetch time.
func (c Chapter) Took() time.Duration {
	return time.Duration(c.TookMs) * time.Millisecond
}

// BookCatalog is the table of contents of a book.
type BookCatalog struct {
	Title         string       `json:"title"`
	Author        string       `json:"author"`
	SourceURL     string       `json:"sourceURL"`
	Chapters      []ChapterRef `json:"chapters"`
	BodyFont      FontPreset   `json:"bodyFont"`
	FrontPageText string       `json:"frontPageText"`
	ShowSource    bool         `json:"showSource"`
	CoverImage    []byte       `json:"coverImage,omitempty"`
	// CoverSource is the cover's address, for a site that names one the app
	// cannot work out from the book's URL.
	CoverSource string `json:"coverSource,omitempty"`
	CoverType   string `json:"coverType,omitempty"`
	CoverExt    string `json:"coverExt,omitempty"`
	// Format is what this book is exported as; empty means EPUB.
	Format ExportFormat `json:"format,omitempty"`
	// Excluded lists the chapters left out of the export, by order.
	Excluded []int `json:"excluded,omitempty"`
}

// HasCover reports whether the catalog carries a cover image.
func (c BookCatalog) HasCover() bool { return len(c.CoverImage) > 0 }

// ExportFormat is the file a run is written as. A reader that takes EPUB
// takes TXT as well, and a TXT is what a plain text reader, a watch or a
// phone's built-in books app opens without any of EPUB's structure.
type ExportFormat string

const (
	FormatEPUB ExportFormat = "epub"
	FormatTXT  ExportFormat = "txt"
	// FormatAZW3 is the Kindle's own format, written by converting the EPUB
	// with Calibre, which the app looks for on this machine.
	FormatAZW3 ExportFormat = "azw3"
)

// Ext is the file extension of the format, without the dot.
func (f ExportFormat) Ext() string {
	switch f {
	case FormatTXT:
		return "txt"
	case FormatAZW3:
		return "azw3"
	}
	return "epub"
}

// Name is what the format is called in the window.
func (f ExportFormat) Name() string {
	switch f {
	case FormatTXT:
		return "TXT"
	case FormatAZW3:
		return "AZW3"
	}
	return "EPUB"
}

// ParseExportFormat reads a stored format, defaulting to EPUB: every record
// written before TXT existed says nothing, and meant an EPUB.
func ParseExportFormat(text string) ExportFormat {
	switch ExportFormat(text) {
	case FormatTXT:
		return FormatTXT
	case FormatAZW3:
		return FormatAZW3
	}
	return FormatEPUB
}

// ExportSettings are the title page settings an export uses.
type ExportSettings struct {
	Title      string
	Author     string
	SourceURL  string
	Total      int
	BodyFont   FontPreset
	FrontText  string
	ShowSource bool
	CoverImage []byte
	CoverType  string
	CoverExt   string
	Format     ExportFormat
	// Excluded names the chapters this book leaves out of its export: a
	// chapter that is a notice from the site, or one the person does not
	// want in the book, without deleting what was downloaded.
	Excluded []int
}

// Settings builds the export settings of the catalog.
func (c BookCatalog) Settings() ExportSettings {
	return ExportSettings{
		Title:      c.Title,
		Author:     c.Author,
		SourceURL:  c.SourceURL,
		Total:      len(c.Chapters),
		BodyFont:   c.BodyFont,
		FrontText:  c.FrontPageText,
		ShowSource: c.ShowSource,
		CoverImage: c.CoverImage,
		CoverType:  c.CoverType,
		CoverExt:   c.CoverExt,
		Format:     c.Format,
		Excluded:   slices.Clone(c.Excluded),
	}
}

// ApplySettings writes the edited settings back into the catalog.
func (c *BookCatalog) ApplySettings(s ExportSettings) {
	c.Title, c.Author, c.SourceURL = s.Title, s.Author, s.SourceURL
	c.BodyFont, c.FrontPageText, c.ShowSource = s.BodyFont, s.FrontText, s.ShowSource
	c.CoverImage, c.CoverType, c.CoverExt = s.CoverImage, s.CoverType, s.CoverExt
	c.Format = s.Format
	c.Excluded = slices.Clone(s.Excluded)
}

// HistoryRecord is one saved download, kept so it can be exported again.
type HistoryRecord struct {
	ID           string     `json:"id"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
	LastExported *time.Time `json:"lastExportedAt,omitempty"`
	ExportName   string     `json:"lastExportFileName,omitempty"`
	// ExportPath is where the last export was written. The file's name alone
	// is not enough to find it once the person has moved it, and a path that
	// is only a name made the reveal button do nothing.
	ExportPath    string         `json:"lastExportPath,omitempty"`
	Title         string         `json:"title"`
	Author        string         `json:"author"`
	SourceURL     string         `json:"sourceURL"`
	TotalChapters int            `json:"totalChapters"`
	Settings      ExportSettings `json:"settings"`
	Chapters      []Chapter      `json:"chapters"`
	// Unfinished marks a record the run did not finish: paused, interrupted,
	// or cut off by quitting the app. It is what the shelf offers to carry on
	// from, and what makes a history entry a resume point rather than a book.
	Unfinished bool `json:"unfinished,omitempty"`
	// ReadChapters is the run's progress: how many chapters of the catalog
	// were read, whether or not each one kept content. A chapter the site
	// answered with nothing still counts as behind us, so resuming never
	// re-reads it.
	ReadChapters int `json:"readChapters,omitempty"`
	// Chapters are the whole catalog, kept so that a run can be resumed after
	// the app quit without reading the site's catalog page again.
	Catalog []ChapterRef `json:"catalog,omitempty"`
	// Source is the site the book came from, by kind, so a resumed run reads
	// the same site even when the app is looking at another one.
	Source SourceKind `json:"source,omitempty"`
}

// Summary is the record without its chapters: what the history list reads, so
// opening the list never deserializes a whole book.
func (r HistoryRecord) Summary() HistorySummary {
	return HistorySummary{
		ID:            r.ID,
		CreatedAt:     r.CreatedAt,
		UpdatedAt:     r.UpdatedAt,
		LastExported:  r.LastExported,
		ExportName:    r.ExportName,
		ExportPath:    r.ExportPath,
		Title:         r.Title,
		Author:        r.Author,
		SourceURL:     r.SourceURL,
		TotalChapters: r.TotalChapters,
		Downloaded:    len(r.Chapters),
		Unfinished:    r.Unfinished,
		ReadChapters:  r.ReadChapters,
		Format:        r.Settings.Format,
	}
}

// HistorySummary is one row of the history list.
type HistorySummary struct {
	ID            string     `json:"id"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
	LastExported  *time.Time `json:"lastExportedAt,omitempty"`
	ExportName    string     `json:"lastExportFileName,omitempty"`
	ExportPath    string     `json:"lastExportPath,omitempty"`
	Title         string     `json:"title"`
	Author        string     `json:"author"`
	SourceURL     string     `json:"sourceURL"`
	TotalChapters int        `json:"totalChapters"`
	Downloaded    int        `json:"downloaded"`
	// Unfinished is whether the run can be carried on from this record, and
	// ReadChapters how far into the catalog it got.
	Unfinished   bool `json:"unfinished,omitempty"`
	ReadChapters int  `json:"readChapters,omitempty"`
	// Format is what this book was last exported as, so the row can say so.
	Format ExportFormat `json:"format,omitempty"`
}

// Downloaded counts the chapters the record holds.
func (r HistoryRecord) Downloaded() int { return len(r.Chapters) }

// ProgressLabel is the "done / total" text of the record.
func (r HistoryRecord) ProgressLabel() string { return progressLabel(len(r.Chapters), r.TotalChapters) }

// ProgressLabel is the "done / total" text of the summary.
func (s HistorySummary) ProgressLabel() string { return progressLabel(s.Downloaded, s.TotalChapters) }

func progressLabel(done, total int) string {
	return strconv.Itoa(done) + " / " + strconv.Itoa(total)
}

// SourceHost is the host of the record's page, shown in its details.
func (r HistoryRecord) SourceHost() string { return hostOf(r.SourceURL) }

// SourceHost is the host of the summary's page.
func (s HistorySummary) SourceHost() string { return hostOf(s.SourceURL) }

func hostOf(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return rawURL
	}
	return u.Host
}

// Complete reports whether every chapter of the book was downloaded.
func (r HistoryRecord) Complete() bool { return len(r.Chapters) >= r.TotalChapters }

// Complete reports whether the summary covers the whole book.
func (s HistorySummary) Complete() bool { return s.Downloaded >= s.TotalChapters }

// CanResume reports whether the run behind this record stopped in the middle,
// so the shelf can offer to carry it on rather than only to export it.
func (s HistorySummary) CanResume() bool {
	return s.Unfinished && s.ReadChapters < s.TotalChapters
}

// Transport is how a chapter page was fetched.
type Transport int

const (
	TransportSession Transport = iota
	TransportBrowser
)

// Title names the transport for the status panel.
func (t Transport) Title() string {
	if t == TransportBrowser {
		return "浏览器回退"
	}
	return "普通请求"
}

// Detail explains the transport.
func (t Transport) Detail() string {
	if t == TransportBrowser {
		return "请求疑似被拦截，已切换到浏览器会话抓取。"
	}
	return "正在直接请求章节页面；遇到短暂网络波动或临时限流时会自动等待并重试。"
}

// Progress is a snapshot of a running download.
type Progress struct {
	Completed    int
	Total        int
	CurrentTitle string
	CurrentIndex int
	Transport    Transport
	LastTitle    string
	LastIndex    int
	HasLast      bool
}

// Fraction is how much of the book is downloaded, from 0 to 1.
func (p Progress) Fraction() float64 {
	if p.Total <= 0 {
		return 0
	}
	done := min(max(p.Completed, 0), p.Total)
	return float64(done) / float64(p.Total)
}

// Phase is the one state the work is in.
//
// Everything the window shows about progress is derived from it. There is no
// separate "searching" or "running" flag: two flags that both mean "busy" is
// exactly how the catalog load used to deadlock against itself.
type Phase int

const (
	PhaseIdle Phase = iota
	PhaseSearching
	PhaseParsing
	PhaseCatalogReady
	PhaseDownloading
	PhasePaused
	PhaseBuilding
	PhaseFinished
	PhaseFailed
	PhaseStopped
)

// Busy reports whether the work blocks a new one from starting. It is the only
// definition of "busy" in the app.
func (p Phase) Busy() bool {
	switch p {
	case PhaseSearching, PhaseParsing, PhaseDownloading, PhaseBuilding:
		return true
	}
	return false
}

// Title is the headline of the status panel.
func (p Phase) Title() string {
	switch p {
	case PhaseSearching:
		return "正在搜索"
	case PhaseParsing:
		return "正在解析目录"
	case PhaseCatalogReady:
		return "目录已就绪"
	case PhaseDownloading:
		return "正在下载章节"
	case PhasePaused:
		return "已暂停"
	case PhaseBuilding:
		return "正在生成 EPUB"
	case PhaseFinished:
		return "流程完成"
	case PhaseStopped:
		return "已停止"
	case PhaseFailed:
		return "需要处理"
	default:
		return "准备开始"
	}
}

// Outcome reports whether the phase is a result the user acts on, rather than
// work in flight.
func (p Phase) Outcome() bool {
	switch p {
	case PhaseCatalogReady, PhasePaused, PhaseFinished, PhaseFailed, PhaseStopped:
		return true
	}
	return false
}
