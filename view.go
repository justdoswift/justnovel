package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"
)

// The visual system: a quiet reading surface with a few floating controls.
// Glass belongs to the window furniture; the catalog, the log, the sheets
// and the primary action stay opaque so long reading sessions keep their
// contrast. The J seal and system blue remain the only brand accents.
// sidebarWidth is the library's fixed width. The title bar band and the
// toolbar row share one height, so the sidebar and the content start on the
// same line under the traffic lights, as a native source list does.
const (
	sidebarWidth  float32 = 232
	titleBarBand  float32 = 52
	contentRowH   float32 = 28
	sidebarRowH   float32 = 30
)

var (
	canvas     = ui.Hex("#eef0f4")
	contentBg  = ui.Hex("#ffffff")
	fill       = ui.Hex("#f2f2f7")
	fillStrong = ui.Hex("#e8e8ed")

	textMain    = ui.Hex("#1d1d1f")
	textSoft    = ui.Hex("#6e6e73")
	textFaint   = ui.Hex("#86868b")
	textSidebar = ui.Hex("#56565b")

	separator       = ui.RGBA(0, 0, 0, 0.08)
	separatorStrong = ui.RGBA(0, 0, 0, 0.16)

	accent    = ui.Hex("#007aff")
	accentInk = ui.Hex("#ffffff")
	// accentText is the darker blue for blue words: #007aff on white is
	// 3.9:1, under what an 11–12pt label needs to be read.
	accentText = ui.Hex("#0057b8")
	seal       = ui.Hex("#b3402f")
	danger     = ui.Hex("#ff3b30")
	warning    = ui.Hex("#ff9500")
	success    = ui.Hex("#34c759")

	dangerText  = ui.Hex("#d70015")
	warningText = ui.Hex("#8a4b00")
	successText = ui.Hex("#1e7a34")

	selection       = ui.RGBA(0, 122, 255, 0.12)
	selectionStrong = ui.RGBA(0, 122, 255, 0.18)
	progressBg      = ui.RGBA(0, 0, 0, 0.08)
	sheetShadow     = ui.RGBA(30, 41, 59, 0.18)
	// Chrome tinted toward the canvas it floats over: the sidebar and the
	// toolbar read as material, not as two more white panels beside the
	// reading surface.
	chromeTint = ui.RGBA(228, 231, 236, 0.55)

	inactiveSelection = ui.Hex("#cfcecc")
)

var theme = func() *ui.Theme {
	t := ui.LightTheme()
	t.Background = contentBg
	t.Surface = contentBg
	t.SurfaceHover = fill
	t.SurfacePressed = fillStrong
	t.Border = separatorStrong
	t.Text = textMain
	// Placeholders and disabled labels still have to be read: textFaint is
	// for icons and decoration, not for 11–13pt words.
	t.TextMuted = textSoft
	t.Accent = accent
	t.AccentHover = ui.Hex("#0068d9")
	t.AccentPressed = ui.Hex("#0057b8")
	t.AccentText = accentInk
	t.InactiveAccent = ui.Hex("#d1d1d6")
	t.Danger = danger
	t.Warning = warning
	t.Success = success
	t.Selection = selection
	t.Focus = ui.RGBA(0, 122, 255, 0.35)
	t.FocusRingWidth = 3
	t.FocusRingOffset = 2
	t.Inverse = textMain
	t.InverseText = contentBg
	t.Radius = 8
	t.Spacing = 4
	t.FontSize = 13
	t.Scrollbar = ui.RGBA(0, 0, 0, 0.20)
	return t
}()

// chromeFill is the flat color the window furniture sits on. It is the color
// the native material resolves to on a light desktop, so the headless renders
// and older macOS still show the chrome the real window shows.
var chromeFill = ui.Hex("#ececee")

// chromeMaterial paints the window furniture: the native material where the
// system provides one, and the flat fallback otherwise, so the sidebar and
// the toolbar never disagree.
func chromeMaterial(c *ui.Context, e ui.Element) ui.Element {
	if c.Vibrancy() {
		return glassChrome(e)
	}
	return e.Background(chromeFill)
}

// glassChrome is the window furniture's material: the sidebar and the title
// bar band read as one surface above the white content, as in a native
// source-list window. The tint keeps a step of gray so the furniture still
// separates from the content where the system draws no blur (headless
// renders, older macOS).
func glassChrome(e ui.Element) ui.Element {
	return e.Material(glass.Glass{Tint: chromeTint, Clarity: 0.12})
}

// One stroke weight, round caps, drawn on a 16 grid — the whole icon set.
var (
	iconCheck   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M3.2 8.6 6.6 12 12.8 4.6"/></svg>`))
	iconRetry   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M13 8a5 5 0 1 1-1.5-3.6"/><path d="M13 2.8v3.4h-3.4"/></svg>`))
	iconSwap    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M2.5 5.5h9M9 2.8l2.7 2.7L9 8.2"/><path d="M13.5 10.5h-9M7 7.8l-2.7 2.7L7 13.2"/></svg>`))
	iconWarn    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M8 2.4 14.6 13H1.4L8 2.4z"/><path d="M8 6.6v3.2"/><path d="M8 11.4h.01"/></svg>`))
	iconError   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="8" r="5.6"/><path d="M8 5.4v3.4"/><path d="M8 11h.01"/></svg>`))
	iconInfo    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="8" r="5.6"/><path d="M8 7.4v3.2"/><path d="M8 5h.01"/></svg>`))
	iconChevron = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M6 3.5 10.5 8 6 12.5"/></svg>`))
	iconHistory = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="8" r="5.6"/><path d="M8 4.8V8l2.2 1.4"/></svg>`))
	iconGlobe   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="8" r="5.6"/><path d="M2.6 8h10.8"/><path d="M8 2.4c1.7 1.6 2.6 3.5 2.6 5.6S9.7 12 8 13.6C6.3 12 5.4 10.1 5.4 8S6.3 4 8 2.4z"/></svg>`))
	iconMore    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="currentColor"><circle cx="3.2" cy="8" r="1.2"/><circle cx="8" cy="8" r="1.2"/><circle cx="12.8" cy="8" r="1.2"/></svg>`))
	iconFolder  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M2.6 4.3h3.6l1.4 1.8h5.8v6a1 1 0 0 1-1 1H3.6a1 1 0 0 1-1-1z"/></svg>`))
	iconBookBig = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="48" height="48" viewBox="0 0 48 48" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round"><path d="M9 7h26a4.5 4.5 0 0 1 4.5 4.5V42H13.5A4.5 4.5 0 0 1 9 37.5z"/><path d="M9 37.5A4.5 4.5 0 0 1 13.5 33H39.5"/><path d="M16.5 7v26"/><path d="M22.5 15h10"/></svg>`))
)

// view draws the window: the library on the left, the work on the right.
func (a *app) view(c *ui.Context) {
	c.SetTheme(theme)
	// The window's material shows wherever the view paints nothing: the
	// sidebar and the title bar band. Where the system draws no material
	// (headless renders, older macOS) the root still needs a surface, or the
	// sidebar would show the raw drawable.
	if c.Vibrancy() {
		c.Root().Background(ui.Transparent)
	} else {
		c.Root().Background(chromeFill)
	}

	bar := c.TitleBar()
	ui.Row(c).Fill().AlignItems(ui.Stretch).Children(func() {
		a.sidebar(c, bar)
		ui.Box(c).Width(1).Shrink(0).Background(separator)
		a.pane(c)
	})

	a.exportDialog(c)
	a.historyDialog(c)
	a.chaptersDialog(c)
	a.stopAlert(c)
	a.deleteAlert(c)
}

// sidebar is the library: the recent downloads and the sites, as the source
// list of a native window, with the window's material showing through.
func (a *app) sidebar(c *ui.Context, bar ui.TitleBar) {
	// The sidebar runs square into its 1px divider and on up to the top
	// edge, beside the traffic lights, as a source list does: no floating
	// card, no rounded edge beside a straight hairline.
	column := chromeMaterial(c, ui.Column(c).Width(sidebarWidth).Shrink(0).
		Padding(0, 0, 0, 0).Gap(0))
	column.Children(func() {
		// The brand takes the title bar band, beside the traffic lights, so
		// the sidebar's first row starts on the same line as the content's.
		a.brand(c, bar)

		ui.Column(c).Padding(0, 10, 10, 10).Gap(0).Children(func() {
			a.sidebarRecent(c)
			a.sidebarSources(c)

			ui.Spacer(c)
			ui.Text(c, "仅抓取你有权访问的公开页面").
				FontSize(11).TextColor(textSidebar).Padding(0, 10).MaxLines(2).LineHeight(1.4)
		})
	})
}

// brand is the wordmark in the title bar band, large enough to read as the
// app's name rather than as a row label, and clear of the traffic lights.
func (a *app) brand(c *ui.Context, bar ui.TitleBar) {
	left := bar.Left
	if left < 12 {
		left = 12
	}
	ui.Row(c).Height(titleBarBand).Shrink(0).Padding(0, 12, 0, left+6).
		Gap(8).AlignItems(ui.Center).DragWindow().Children(func() {
		ui.Column(c).Size(22, 22).Radius(6).Background(seal).
			AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			ui.Text(c, "J").FontSize(12).FontWeight(700).TextColor(accentInk)
		})
		ui.Text(c, "justnovel").FontSize(15).FontWeight(700).TextColor(textMain)
	})
}

// sidebarSection is the small gray heading of a group of sidebar rows, and
// the hairline that closes the group above it, as a native source list.
func (a *app) sidebarSection(c *ui.Context, title string, count int) {
	ui.Row(c).Height(26).Padding(0, 10).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).FontSize(11).FontWeight(600).TextColor(textSidebar).Grow(1)
		if count > 0 {
			ui.Text(c, itoa(count)).FontSize(11).TextColor(textSidebar).FontFeatures("tnum")
		}
	})
	ui.Box(c).Height(1).Shrink(0).Margin(0, 10, 8, 10).Background(separator)
}

// sidebarRecent is the last few books, as a way back into earlier work.
func (a *app) sidebarRecent(c *ui.Context) {
	records := a.recentRecords(5)
	count := 0
	if a.history != nil {
		count = a.history.Count()
	}

	ui.Column(c).Gap(1).Children(func() {
		a.sidebarSection(c, "最近下载", count)

		if len(records) == 0 {
			// Line up with the title column used once a record exists, not
			// with the 16pt cover at the left of a real row.
			ui.Text(c, "暂无记录").FontSize(12).TextColor(textSidebar).Padding(4, 8, 4, 31)
			return
		}

		for _, record := range records {
			record := record
			row := clickableRow(ui.Row(c).Height(28).Padding(4, 8).Radius(6).Gap(7).AlignItems(ui.Center),
				"打开 "+record.Title, func() { a.openHistoryRecord(record.ID) })
			if row.Hovered() {
				row.Background(fill)
			}
			row.Children(func() {
				typeCover(c, record.Title, 16, 20, 9, separator, "")
				ui.Text(c, record.Title).FontSize(13).TextColor(textMain).Grow(1).MaxLines(1)
			})
		}

		row := clickableRow(ui.Row(c).Height(28).Padding(4, 8).Radius(6).Gap(7).AlignItems(ui.Center),
			"全部历史", a.openHistory)
		if row.Hovered() {
			row.Background(fill)
		}
		row.Children(func() {
			ui.Icon(c, iconHistory).Size(14, 14).TextColor(textSoft)
			ui.Text(c, "全部历史").FontSize(13).TextColor(textMain)
		})
	})
}

// sidebarSources is the site the next book comes from, as the chosen row of a
// source list: filled with the accent while the window is active, gray while
// it is not.
func (a *app) sidebarSources(c *ui.Context) {
	current := a.session.Source().Kind

	ui.Column(c).Gap(1).Children(func() {
		a.sidebarSection(c, "站点", 0)

		for _, source := range Sources {
			source := source
			selected := source.Kind == current
			row := clickableRow(ui.Row(c).Height(28).Padding(4, 8).Radius(6).Gap(7).AlignItems(ui.Center),
				"切换到 "+source.Name, func() { a.session.adopt(source) })

			iconColor, labelColor := textSoft, textMain
			switch {
			case selected:
				// A native source list lifts what is chosen off the
				// material as a raised white pill; the accent stays for
				// the one action in the toolbar.
				row.Background(contentBg)
				row.Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.10))
				iconColor, labelColor = accent, textMain
			case row.Hovered():
				row.Background(fill)
			}

			row.Children(func() {
				ui.Icon(c, iconGlobe).Size(14, 14).TextColor(iconColor)
				label := ui.Text(c, source.Name).FontSize(13).TextColor(labelColor).Grow(1).MaxLines(1)
				if selected && !c.WindowActive() {
					label.FontWeight(600)
				}
			})
		}
	})
}

// pane is the work: the unified toolbar across the top and the stage under it.
func (a *app) pane(c *ui.Context) {
	ui.Column(c).Grow(1).MinWidth(0).Background(canvas).Children(func() {
		a.toolbar(c)
		a.stage(c)
	})
}

// toolbar holds the identity of what is open, the one input, and the action
// that moves the work forward, as a native toolbar: identity at the leading
// edge, controls at the trailing one.
func (a *app) toolbar(c *ui.Context) {
	// Narrow windows give the space to the book's name: the search field
	// shrinks and the labelled controls drop to their icons before the title
	// starts losing characters.
	width, _ := c.Size()
	narrow := width < 1100

	// The toolbar is a plain row in the shared title band, not a floating
	// card: the sidebar's material runs across it, and the hairlines at its
	// foot separate it from the content, as in a native window.
	ui.Column(c).Shrink(0).Children(func() {
		band := ui.Row(c).Height(titleBarBand).Padding(0, 14).Gap(10).AlignItems(ui.Center).DragWindow()
		chromeMaterial(c, band).Children(func() {
			// The identity grows into every spare point; a spacer beside it
			// would split that space and cut the title early.
			a.toolbarIdentity(c)

			a.searchField(c, narrow)

			a.toolbarIconButton(c, iconHistory, "历史", textSidebar, narrow, false, a.openHistory)

			if a.panel != nil && a.panel.State().Loaded {
				label := "浏览器"
				if a.panelVisible() {
					label = "收起浏览器"
				}
				// A toggle, not an action: while the page is in front it
				// keeps the pressed face, so the toolbar says what is shown.
				a.toolbarIconButton(c, iconGlobe, label, textSidebar, narrow, a.panelVisible(),
					func() { a.showBrowser = !a.panelVisible() })
			}
			a.topActionButton(c)
		})
		// One hairline closes the chrome, and the content runs to the
		// window edges under it: no inset card leaves a gray frame around
		// the reading surface.
		ui.Box(c).Height(1).Shrink(0).Background(separator)
	})
}

// searchField is the one input. While a book or the site's page is in front it
// holds a fresh query rather than the address that opened the book, the way a
// document window keeps its search field empty until it is used.
func (a *app) searchField(c *ui.Context, narrow bool) {
	query := a.session.Input()
	if a.session.Catalog() != nil || a.panelVisible() {
		query = &a.searchDraft
	}

	// The field gives way to the book's name before the name starts losing
	// characters: a search box at rest is the least useful thing in a narrow
	// window, and the title is the only thing that says what is open.
	width := float32(240)
	if narrow {
		width = 150
	}

	field := ui.SearchField(c, query).
		Placeholder("搜索书名或地址").
		PlaceholderColor(textSoft).
		FontSize(13).Height(30).Width(width).Padding(0, 10).
		Background(fill).Border(1, separatorStrong).Radius(9)
	if a.emptyLibrary() && !a.sheetOpen() {
		// The first screen has one thing to do: type a book's name.
		field.AutoFocus()
	}
	if field.Submitted() {
		if query != a.session.Input() {
			*a.session.Input() = *query
			a.searchDraft = ""
		}
		a.session.Submit()
	}
}

// emptyLibrary reports whether the window is showing the first screen.
func (a *app) emptyLibrary() bool {
	return a.session.Catalog() == nil && len(a.session.Hits()) == 0 && !a.panelVisible()
}

// sheetOpen reports whether any modal sheet is up.
func (a *app) sheetOpen() bool {
	return a.showExport || a.showHistory || a.showChapters || a.pendingStop || a.pendingDelete
}

// toolbarIdentity is the book or screen in the toolbar: a small cover when a
// book is open, its name, and one line of context under it.
func (a *app) toolbarIdentity(c *ui.Context) {
	title, subtitle := a.screenTitle()

	ui.Row(c).Grow(1).MinWidth(0).Gap(10).AlignItems(ui.Center).Children(func() {
		if a.session.Catalog() != nil {
			catalog := a.session.Catalog()
			// The site's own cover, when it has one: the letter tile is the
			// fallback, not the design.
			if cover := a.catalogCover(); cover != nil {
				ui.Image(c, cover).Size(26, 34).Radius(4).Border(1, separator)
			} else {
				typeCover(c, catalog.Title, 26, 34, 14, separator, "")
			}
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			ui.Text(c, title).FontSize(15).FontWeight(600).TextColor(textMain).MaxLines(1).Tooltip(title)
			if subtitle != "" {
				ui.Text(c, subtitle).FontSize(11).TextColor(textSidebar).MaxLines(1)
			}
		})
	})
}

// screenTitle names what the window is showing: the book, the search, the
// site's page, or the empty library.
func (a *app) screenTitle() (title, subtitle string) {
	s := a.session
	switch {
	case a.panelVisible():
		return "浏览器", s.Source().Name
	case len(s.Hits()) > 0:
		query := trimParagraph(*s.Input())
		return "搜索结果", fmt.Sprintf("「%s」", query)
	case s.Catalog() != nil:
		catalog := s.Catalog()
		parts := make([]string, 0, 2)
		if namesAuthor(catalog.Author) {
			parts = append(parts, catalog.Author)
		}
		parts = append(parts, s.Source().Name)
		return catalog.Title, strings.Join(parts, " · ")
	default:
		return "书库", "把网络小说下载成 EPUB"
	}
}

// clickableRow keeps a row's drawing but makes it a real keyboard and
// assistive-technology button; OnClick alone only served the pointer.
func clickableRow(e ui.Element, label string, action func()) ui.Element {
	// The tooltip is left to text that is actually truncated: on a row it
	// pops over the row above as soon as keyboard focus arrives.
	return e.Focusable().Role(ui.RoleButton).Label(label).Cursor(ui.CursorPointer).
		OnClick(action).
		OnShortcut(0, ui.KeyEnter, action).
		OnShortcut(0, ui.KeySpace, action)
}

// toolbarButton is a borderless button for the toolbar and the status bar: it
// takes a face only while the pointer is on it.
func (a *app) toolbarButton(c *ui.Context, label string, color ui.Color, action func()) {
	b := ui.Button(c, label).FontSize(12).Height(28).Padding(0, 10).Radius(6).
		Background(ui.Transparent).Border(0, ui.Transparent).TextColor(color)
	if b.Hovered() {
		b.Background(fill)
	}
	if b.Clicked() {
		action()
	}
}

// toolbarIconButton is a toolbar control of a drawn icon and a short label,
// as the history and browser controls in the window's toolbar. It is a real
// button, so it takes the keyboard focus and assistive technology finds it.
func (a *app) toolbarIconButton(c *ui.Context, icon *ui.SVG, label string, color ui.Color, compact, active bool, action func()) {
	b := ui.Button(c, "").Label(label).FontSize(12).Height(28).Padding(0, 8).Radius(6).
		Background(ui.Transparent).Border(0, ui.Transparent)
	if compact {
		b.Width(28).Padding(0)
	}
	if active {
		b.Background(selection)
		color = accentText
		if b.Hovered() {
			b.Background(selectionStrong)
		}
	} else if b.Hovered() {
		b.Background(fill)
	}
	b.Children(func() {
		if compact {
			// The label stays as the button's accessible name; only the
			// drawing drops it.
			ui.Icon(c, icon).Size(14, 14).TextColor(color)
			return
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icon).Size(13, 13).TextColor(color)
			ui.Text(c, label).FontSize(12).TextColor(color)
		})
	})
	if b.Clicked() {
		action()
	}
}

// miniButton is the smaller borderless button of a list header.
func (a *app) miniButton(c *ui.Context, label string, color ui.Color, action func()) {
	b := ui.Button(c, label).FontSize(11).Height(24).Padding(0, 8).Radius(6).
		Background(ui.Transparent).Border(0, ui.Transparent).TextColor(color)
	if b.Hovered() {
		b.Background(fill)
	}
	if b.Clicked() {
		action()
	}
}

// topAction is the one primary action, named for the next step. The label
// follows the phase, so the button never offers to export a book that was
// already exported.
func (a *app) topAction() (string, bool, func()) {
	s := a.session
	switch {
	case s.CanPause():
		return "暂停下载", true, s.pauseDownload
	case s.CanResume():
		return "继续下载", true, s.resumeDownload
	case s.CanStart():
		return "开始下载", true, s.startDownload
	case s.phase == PhaseFinished && len(s.chapters) > 0:
		return "再导出一份", true, a.openExportDialog
	case s.Busy():
		return "处理中…", false, nil
	default:
		// Nothing to do from the bar: the middle of the window holds the
		// input, and the bar stays quiet until a run starts.
		return "", false, nil
	}
}

func (a *app) topActionButton(c *ui.Context) {
	label, enabled, action := a.topAction()
	if label == "" || a.sheetOpen() {
		// A sheet owns the next action; a second filled button behind it
		// makes the overlay look optional.
		return
	}
	if enabled {
		// The theme's primary button keeps the one accent and its own hover
		// and pressed steps; glass would lift the fill to a second blue.
		ui.PrimaryButton(c, label).FontSize(13).Height(30).Padding(0, 14).
			Radius(15).OnClick(action)
		return
	}
	// A disabled primary is a quiet neutral pill, not a faded blue one.
	ui.Button(c, label).FontSize(13).Height(30).Padding(0, 14).Radius(15).
		Background(fill).Border(0, ui.Transparent).TextColor(textFaint).Disabled(true)
}

// stage is the work in the middle: the results, the book, or the run. The
// browser panel is placed once, by panelSlot, whichever stage is up.
func (a *app) stage(c *ui.Context) {
	// The reading surface runs to the window edges: no inset card, no gray
	// frame, no rounded corners beside straight hairlines. What separates it
	// from the chrome is the material above and one 1px line between.
	ui.Column(c).Grow(1).MinHeight(0).Background(contentBg).Clip().Children(func() {
		// The library and the browser are siblings, stacked: keeping them in
		// separate containers gives the split a real layout box instead of
		// replacing the library with the browser in the same stage.
		ui.Column(c).Grow(1).MinHeight(0).Children(func() {
			switch {
			case len(a.session.Hits()) > 0:
				a.resultsStage(c)
			case a.session.Catalog() != nil:
				a.bookStage(c)
			default:
				a.emptyStage(c)
			}
		})
		if a.panelVisible() {
			ui.Box(c).Height(1).Shrink(0).Background(separator)
			ui.Column(c).Height(300).Shrink(0).MinHeight(180).Background(contentBg).Clip().Children(func() {
				a.browserStage(c)
			})
		} else if a.panel != nil && a.panel.WebView() != nil {
			// Keep the hidden web view mounted so it can finish loading.
			a.panelSlot(c)
		}
	})
}

// panelVisible reports whether the site's page is in front. The session says
// when a human is needed; the window's own toggle can only put it away, never
// bring it back on its own.
func (a *app) panelVisible() bool {
	if a.session.WantsPanel() {
		return true
	}
	return a.showBrowser && a.panel != nil && a.panel.State().Loaded
}

// browserStage is the site's own page, in front, while a human is needed.
func (a *app) browserStage(c *ui.Context) {
	var state PanelState
	if a.panel != nil {
		state = a.panel.State()
	}
	title := state.Title
	if title == "" {
		title = a.session.Source().Name
	}

	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Height(40).Padding(0, 14).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, iconGlobe).Size(13, 13).TextColor(textFaint)
			ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(textMain).MaxLines(1).Grow(1).MinWidth(0)
			// A settled page needs no status line: the title already says
			// which page it is. Only a load in flight or a site asking for a
			// human adds one.
			if status := panelStatus(state); status != "" {
				ui.Text(c, status).FontSize(11).TextColor(textSoft).MaxLines(1)
			}
			// One button, for the one thing the page is there for: the user
			// opened the book by hand, so this reads the page they reached.
			if state.Loaded && a.session.CanReadPanelPage() {
				a.readPageButton(c)
			}
		})
		ui.Divider(c).Background(separator).Margin(0, 20, 0, 20)
		a.panelSlot(c)
	})
}

// panelStatus is what the header says under the page's name: nothing while
// the page just sits there, the load in flight, or the site's demand.
func panelStatus(state PanelState) string {
	if state.LastError != "" {
		return firstLine(state.LastError)
	}
	if state.Manual {
		return "需要在页面里完成验证"
	}
	if state.Loading {
		return "加载中…"
	}
	return ""
}

// readPageButton is the panel's one action: read the page the user reached.
// It is a soft button — a tint of the action color, not a second filled blue,
// since the window's filled primary stays in the toolbar.
func (a *app) readPageButton(c *ui.Context) {
	b := ui.Button(c, "读取这个目录").FontSize(12).Height(26).Padding(0, 10).Radius(6).
		Background(selection).Border(0, ui.Transparent).TextColor(accentText)
	if b.Hovered() {
		b.Background(selectionStrong)
	}
	if b.Clicked() {
		a.session.ReadPanelPage()
	}
}

// panelSlot places the site's web view. It is the only place that does: the
// old view placed the same web view twice when a search was running with the
// panel hidden, and two placements of one web view is undefined.
func (a *app) panelSlot(c *ui.Context) {
	if a.panel == nil || a.panel.WebView() == nil {
		ui.Column(c).Grow(1).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			ui.Text(c, "浏览器会话不可用。").FontSize(13).TextColor(textSoft)
		})
		return
	}
	if a.panelVisible() {
		ui.WebView(c, a.panel.WebView()).Grow(1).MinHeight(0)
		return
	}
	// Hidden but placed: a web view that is not in the tree never loads
	// anything, and both searching and reading a catalog go through it.
	ui.Box(c).Absolute().Top(0).Left(0).Size(2, 2).Opacity(0.01).Children(func() {
		ui.WebView(c, a.panel.WebView()).Size(2, 2)
	})
}

// emptyStage is the first screen: one quiet invitation, since the search
// field is always in the toolbar.
func (a *app) emptyStage(c *ui.Context) {
	// The invitation sits in the middle of the reading surface: with the
	// search field focused above, the eye has one place to land, not a title
	// pinned under the toolbar with a dead half-window below it.
	ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Padding(24, 20, 24, 20).Children(func() {
		ui.Column(c).Width(420).AlignItems(ui.Center).Gap(0).Children(func() {
			ui.Icon(c, iconBookBig).Size(48, 48).TextColor(textFaint)
			ui.Box(c).Height(16).Shrink(0)
			ui.Text(c, "搜一本书").FontSize(17).FontWeight(600).TextColor(textMain)
			ui.Box(c).Height(6).Shrink(0)
			ui.Text(c, "输入书名，回车。也可以粘贴书籍页、目录页或章节页地址。").
				FontSize(13).TextColor(textSoft).TextAlign(ui.Center).LineHeight(1.5)

			if message := a.session.Message(); message != "" {
				ui.Box(c).Height(10).Shrink(0)
				ui.Text(c, message).FontSize(12).TextColor(a.messageColor()).
					TextAlign(ui.Center).MaxLines(3).LineHeight(1.5)
			}
		})
	})
}

// messageColor is the tone of the status message: an error reads as one.
func (a *app) messageColor() ui.Color {
	if a.session.phase == PhaseFailed {
		return dangerText
	}
	return textSoft
}

// listHeader is the small heading above a list, with an optional count and a
// quiet action at the trailing edge.
func (a *app) listHeader(c *ui.Context, title, trailing, actionLabel string, action func()) {
	ui.Row(c).Height(36).Padding(0, 14).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).FontSize(11).FontWeight(600).TextColor(textSoft)
		if trailing != "" {
			ui.Text(c, trailing).FontSize(11).TextColor(textSoft).FontFeatures("tnum")
		}
		ui.Spacer(c)
		if actionLabel != "" && action != nil {
			a.miniButton(c, actionLabel, textSoft, action)
		}
	})
}

// resultsStage is what the search found: pick one, and it opens.
func (a *app) resultsStage(c *ui.Context) {
	hits := a.session.Hits()

	ui.Column(c).Fill().Children(func() {
		a.listHeader(c, fmt.Sprintf("%d 个结果", len(hits)), "", "清除", a.session.cancelSearch)
		ui.Divider(c).Background(separator).Margin(0, 20, 0, 20)

		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Children(func() {
				for i, hit := range hits {
					hit := hit
					row := clickableRow(ui.Row(c).Height(44).Padding(0, 14).Gap(12).
						AlignItems(ui.Center), "打开 "+hit.Title, func() { a.session.pickHit(hit) })
					if row.Hovered() {
						row.Background(fill)
					}
					row.Children(func() {
						ui.Column(c).Gap(1).Grow(1).MinWidth(0).Children(func() {
							ui.Text(c, hit.Title).FontSize(13).FontWeight(500).
								TextColor(textMain).MaxLines(1)
							if hit.Author != "" {
								ui.Text(c, hit.Author).FontSize(11).TextColor(textSoft).MaxLines(1)
							}
						})
						ui.Icon(c, iconChevron).Size(11, 11).TextColor(textFaint)
					})
					if i < len(hits)-1 {
						ui.Divider(c).Background(separator).Margin(0, 20, 0, 20)
					}
				}
			})
		})
	})
}

// bookStage is the book once its catalog is read: its progress, its contents,
// and the run once it starts.
func (a *app) bookStage(c *ui.Context) {
	catalog := a.session.Catalog()

	ui.Column(c).Fill().Children(func() {
		if a.showProgress() {
			a.progressBand(c, a.session.Progress())
		}

		switch {
		case a.session.Phase() == PhaseCatalogReady || len(a.session.Log()) == 0:
			a.catalogPreview(c, catalog)
		default:
			log := a.session.Log()
			// The progress band already counts the chapters; the header gives
			// the column a name and nothing to repeat.
			a.listHeader(c, "下载记录", "", "", nil)
			ui.Divider(c).Background(separator).Margin(0, 20, 0, 20)
			ui.List(c, &a.logState, len(log), func(i int) {
				a.logRow(c, log[i])
				if i < len(log)-1 {
					ui.Divider(c).Background(separator).Margin(0, 20, 0, 20)
				}
			}).Grow(1).MinHeight(0)
		}

		if a.showRail() {
			ui.Divider(c).Background(separator).Margin(0, 20, 0, 20)
			a.rail(c)
		}
	})
}

// showProgress reports whether the run has progress worth a band.
func (a *app) showProgress() bool {
	if a.session.Progress() == nil {
		return false
	}
	switch a.session.Phase() {
	case PhaseDownloading, PhasePaused:
		return true
	case PhaseFailed:
		return len(a.session.Chapters()) > 0
	}
	return false
}

// progressBand is how far the run has got: the count, the percentage, the pace
// and the remaining time over one thin native progress bar.
func (a *app) progressBand(c *ui.Context, snap *Progress) {
	pct := int(snap.Fraction()*100 + 0.5)

	ui.Column(c).Padding(10, 20).Gap(6).Children(func() {
		ui.Row(c).AlignItems(ui.Baseline).Gap(6).Children(func() {
			ui.Text(c, itoa(snap.Completed)).FontSize(15).FontWeight(600).
				TextColor(textMain).FontFeatures("tnum")
			ui.Textf(c, "/ %d 章", snap.Total).FontSize(11).
				TextColor(textSoft).FontFeatures("tnum")
			ui.Textf(c, "%d%%", pct).FontSize(11).
				TextColor(textSoft).FontFeatures("tnum")
			ui.Spacer(c)
			switch a.session.Phase() {
			case PhaseDownloading:
				if left := a.session.WaitLeft(); left > 0 {
					ui.Textf(c, "限流，%d 秒后重试", left).FontSize(11).
						TextColor(warningText).FontFeatures("tnum")
					break
				}
				if pace := a.paceLabel(snap); pace != "" {
					ui.Text(c, pace).FontSize(11).TextColor(textSoft).FontFeatures("tnum")
				}
				if eta := a.etaLabel(snap); eta != "" {
					ui.Text(c, "剩余 "+eta).FontSize(11).TextColor(textSoft).FontFeatures("tnum")
				}
			case PhaseFailed:
				// The count stays visible on an interruption: it is the same
				// question resume answers, and the rail already carries the
				// reason. A rate limit says when it tries again by itself.
				if left := a.session.AutoResumeLeft(); left > 0 {
					ui.Textf(c, "限流，%d 秒后自动继续", left).FontSize(11).
						TextColor(warningText).FontFeatures("tnum")
				} else if snap.CurrentTitle != "" {
					ui.Text(c, snap.CurrentTitle+" 失败").FontSize(11).
						TextColor(dangerText).MaxLines(1)
				}
			}
		})
		barColor := accent
		if a.session.Phase() == PhaseFailed {
			barColor = dangerText
		}
		ui.Progress(c, snap.Fraction()).Height(3).Radius(1.5).
			Background(progressBg).TextColor(barColor)
	})
	ui.Divider(c).Background(separator)
}

// catalogPreview is the book's contents before a run.
func (a *app) catalogPreview(c *ui.Context, catalog *BookCatalog) {
	chapters := catalog.Chapters

	a.listHeader(c, "目录", fmt.Sprintf("共 %d 章", len(chapters)), "", nil)
	ui.Divider(c).Background(separator).Margin(0, 20, 0, 20)

	ui.List(c, nil, len(chapters), func(i int) {
		chapter := chapters[i]
		ui.Row(c).Height(32).Padding(0, 14).AlignItems(ui.Center).Children(func() {
			ui.Text(c, chapter.Title).FontSize(13).TextColor(textMain).Grow(1).MaxLines(1)
		})
		ui.Divider(c).Background(separator).Margin(0, 20, 0, 20)
	}).Grow(1).MinHeight(0)
}

// logIcon picks the mark for one line of the run: a drawn icon per kind,
// never a text glyph, so the column reads at a glance.
func logIcon(kind LogKind) (icon *ui.SVG, color ui.Color) {
	switch kind {
	case LogChapter:
		return iconCheck, textFaint
	case LogDone:
		return iconCheck, successText
	case LogRetry:
		return iconRetry, warningText
	case LogFallback:
		return iconSwap, warningText
	case LogWarn:
		return iconWarn, warningText
	case LogError:
		return iconError, dangerText
	}
	return iconInfo, textFaint
}

// logRow is one line of the run: when, what, and how long it took.
func (a *app) logRow(c *ui.Context, line LogLine) {
	icon, markColor := logIcon(line.Kind)
	textColor := textSoft
	switch line.Kind {
	case LogChapter, LogDone, LogFallback:
		textColor = textMain
	case LogError:
		textColor = dangerText
	case LogWarn, LogRetry:
		textColor = warningText
	}
	detailColor := textSoft
	switch line.Kind {
	case LogWarn, LogRetry, LogFallback:
		detailColor = warningText
	}

	text := line.Text
	if line.Kind == LogChapter {
		// The line leads with the chapter's order, and the title usually
		// carries it again; keep the title alone.
		if i := strings.Index(text, "  "); i > 0 {
			digits := true
			for _, r := range text[:i] {
				if r < '0' || r > '9' {
					digits = false
					break
				}
			}
			if digits {
				text = text[i+2:]
			}
		}
	}

	// 27pt of content plus the 1pt divider keeps the log's 28pt rhythm.
	ui.Row(c).Height(27).Padding(0, 14).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, line.At.Format("15:04:05")).FontSize(11).
			TextColor(textSoft).Width(52).FontFeatures("tnum")
		ui.Icon(c, icon).Size(12, 12).TextColor(markColor).Width(16)
		ui.Text(c, text).FontSize(12).TextColor(textColor).Grow(1).MaxLines(1)
		if line.Detail != "" {
			ui.Text(c, line.Detail).FontSize(11).TextColor(detailColor).MaxLines(1)
		}
		if line.Took > 0 {
			ui.Text(c, shortDuration(line.Took)).FontSize(11).
				TextColor(textSoft).Width(52).TextAlign(ui.End).FontFeatures("tnum")
		}
	})
}

// rail is the status bar at the bottom: what the run is doing now, or how it
// ended, and what can be done about it.
func (a *app) rail(c *ui.Context) {
	s := a.session

	glassChrome(ui.Row(c).Height(52).Padding(0, 14).Gap(10).AlignItems(ui.Center)).Children(func() {
		switch {
		case s.phase == PhaseDownloading:
			snap := s.Progress()
			ui.Spinner(c).Size(12, 12)
			ui.Text(c, "正在下载").FontSize(12).FontWeight(600).TextColor(textMain)
			if snap != nil {
				ui.Text(c, snap.CurrentTitle).FontSize(12).TextColor(textSidebar).
					Grow(1).MaxLines(1)
				if snap.Transport == TransportBrowser {
					ui.Text(c, "浏览器").FontSize(11).TextColor(warningText)
				}
			} else {
				ui.Spacer(c)
			}
			// A request the site told to wait says so, and for how long: the
			// spinner alone reads as stuck.
			if left := s.WaitLeft(); left > 0 {
				ui.Textf(c, "限流，%d 秒后重试", left).FontSize(11).
					TextColor(warningText).FontFeatures("tnum")
			}
		case s.phase.Outcome():
			ui.Box(c).Size(7, 7).Radius(3.5).Shrink(0).Background(railColor(s.phase))
			ui.Column(c).Gap(1).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, railTitle(s.phase)).FontSize(12).FontWeight(600).TextColor(railColor(s.phase))
				if message := a.railDetail(); message != "" {
					ui.Text(c, message).FontSize(11).
						TextColor(textSidebar).MaxLines(1)
				}
			})
		default:
			ui.Spacer(c)
		}

		if !a.sheetOpen() {
			if s.phase == PhaseFinished && s.LastSaved() != "" {
				// The export's next step is finding the file, so it stays on the
				// bar instead of hiding in the menu.
				a.toolbarIconButton(c, iconFolder, "在访达中显示", textSidebar, false, false, a.revealSaved)
			}
			if s.CanSkip() {
				a.toolbarButton(c, "跳过当前章", textSidebar, s.skipChapter)
			}
		}
		if !a.sheetOpen() && a.railHasMenu() {
			more := ui.Button(c, "").Label("更多").FontSize(12).Height(28).Width(28).
				Padding(0).Background(ui.Transparent).Border(0, ui.Transparent)
			if more.Hovered() {
				more.Background(fill)
			}
			more.Children(func() {
				ui.Icon(c, iconMore).Size(14, 14).TextColor(textSoft)
			})
			more.PopoverMenuButton(func(m *ui.Menu) {
				if s.phase == PhaseFinished && s.LastSaved() != "" {
					if m.Item("在访达中显示").Chosen() {
						a.revealSaved()
					}
				}
				if len(s.Chapters()) > 0 {
					if m.Item("查看已下载章节").Chosen() {
						a.editChapters = false
						a.showChapters = true
					}
				}
				if s.CanExport() && !s.CanStart() && s.phase != PhaseFinished {
					if m.Item("导出当前内容").Chosen() {
						a.openExportDialog()
					}
				}
				switch s.phase {
				case PhaseDownloading, PhasePaused, PhaseFailed:
					m.Separator()
					if m.Item("从头重下").Chosen() {
						s.startDownload()
					}
					if m.Item("停止并清空进度").Danger().Chosen() {
						a.pendingStop = true
					}
				}
			}, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
		}
	})
}

// railHasMenu reports whether the status bar has secondary actions to fold
// into its more menu.
func (a *app) railHasMenu() bool {
	s := a.session
	if len(s.Chapters()) > 0 {
		return true
	}
	if s.CanExport() && !s.CanStart() && s.phase != PhaseFinished {
		return true
	}
	switch s.phase {
	case PhaseDownloading, PhasePaused, PhaseFailed:
		return true
	}
	return false
}

func railColor(phase Phase) ui.Color {
	switch phase {
	case PhaseFailed:
		return dangerText
	case PhasePaused:
		return warningText
	case PhaseFinished:
		return successText
	default:
		return textSidebar
	}
}

// railTitle is the short state the status bar leads with, plainer than the
// phase's own name.
func railTitle(phase Phase) string {
	switch phase {
	case PhaseFinished:
		return "已导出"
	case PhaseFailed:
		return "下载中断"
	case PhasePaused:
		return "已暂停"
	case PhaseStopped:
		return "已停止"
	default:
		return phase.Title()
	}
}

// railDetail is the line under the state, without repeating it: the file name
// for a finished export, the chapter that failed, or nothing while paused,
// since the progress band already shows what was kept.
func (a *app) railDetail() string {
	s := a.session
	switch s.phase {
	case PhaseFinished:
		if saved := s.LastSaved(); saved != "" {
			return filepath.Base(saved)
		}
	case PhasePaused:
		return ""
	case PhaseFailed:
		if left := s.AutoResumeLeft(); left > 0 {
			return fmt.Sprintf("%d 秒后自动继续", left)
		}
		if progress := s.Progress(); progress != nil && progress.CurrentTitle != "" {
			return progress.CurrentTitle
		}
		return ""
	}
	detail := firstLine(s.statusDetail())
	detail = strings.TrimPrefix(detail, railTitle(s.phase))
	detail = strings.TrimPrefix(detail, "EPUB 已导出：")
	detail = strings.TrimPrefix(detail, "EPUB 已导出:")
	return strings.TrimLeft(detail, "，。:： ")
}

// firstLine is the headline of a multi-line message.
func firstLine(s string) string {
	if i := strings.IndexAny(s, "\n"); i >= 0 {
		return s[:i]
	}
	return s
}

func (a *app) paceLabel(snap *Progress) string {
	done := snap.Completed - a.session.startCount
	if a.session.startedAt.IsZero() || done < 2 {
		return ""
	}
	elapsed := time.Since(a.session.startedAt)
	if elapsed <= 0 {
		return ""
	}
	perMinute := float64(done) / elapsed.Minutes()
	if perMinute < 1 {
		return fmt.Sprintf("%.1f 章/分", perMinute)
	}
	return fmt.Sprintf("%.0f 章/分", perMinute)
}

func (a *app) etaLabel(snap *Progress) string {
	left := snap.Total - snap.Completed
	done := snap.Completed - a.session.startCount
	if left <= 0 || a.session.startedAt.IsZero() || done < 3 {
		return ""
	}
	elapsed := time.Since(a.session.startedAt)
	if elapsed <= 0 {
		return ""
	}
	per := elapsed / time.Duration(done)
	return shortDuration(per * time.Duration(left))
}

// showRail reports whether the run has an outcome worth a bar.
func (a *app) showRail() bool {
	switch a.session.Phase() {
	case PhaseDownloading, PhasePaused, PhaseFinished, PhaseFailed, PhaseStopped:
		return true
	}
	return len(a.session.Chapters()) > 0
}

// sheet lays a dialog out as a macOS sheet: attached to the toolbar's bottom
// edge, centred, over the window's own content with no dimming, rounded only
// at the bottom and shadowed only where it hangs free.
func (a *app) sheet(c *ui.Context, open *bool, fn func()) {
	ui.DialogBase(c, open, func(backdrop, sheet ui.Element) {
		// The sheet's flat top edge sits exactly on the chrome's hairline, so
		// it reads as sliding out from under the toolbar rather than as a
		// card floating in the middle of the window. The inset matches the
		// sidebar, so the sheet centres in the content instead of hanging
		// over the source list.
		backdrop.Background(ui.Transparent).
			Justify(ui.Start).AlignItems(ui.Center).
			Padding(titleBarBand+1, 16, 0, sidebarWidth+1)
		// A sheet covers lists and logs, so it is an opaque reading surface:
		// glass here would let the text behind ghost through the form. The
		// downward shadow alone lifts it off the content.
		sheet.Background(contentBg).Padding(24).Radius(0, 0, 16, 16).
			Shadow(0, 18, 44, -12, sheetShadow)
		fn()
	})
}

// sheetTitle is the one heading every sheet starts with.
func sheetTitle(c *ui.Context, title, subtitle string) {
	ui.Column(c).Gap(4).Children(func() {
		ui.Text(c, title).FontSize(15).FontWeight(600).TextColor(textMain)
		if subtitle != "" {
			ui.Text(c, subtitle).FontSize(11).TextColor(textSoft)
		}
	})
}

func fieldLabel(c *ui.Context, label string) ui.Element {
	return ui.Text(c, label).FontSize(11).FontWeight(500).TextColor(textSoft)
}

// typeCover is the cover a book gets when it has no image: the first
// character set in the paper's own gray, the same at every size, so the
// toolbar, the history and the export sheet identify the book alike.
func typeCover(c *ui.Context, title string, width, height, size float32, border ui.Color, caption string) {
	// A corner proportioned to the tile: 7 reads as a book at 80 wide but
	// would turn the 16pt row cover into a pill.
	radius := min(7, width/4)
	ui.Column(c).Size(width, height).Radius(radius).Background(fill).
		Border(1, border).
		AlignItems(ui.Center).Justify(ui.Center).Gap(6).Children(func() {
		ui.Text(c, firstRune(title)).FontSize(size).FontWeight(600).TextColor(textSoft)
		if caption != "" {
			ui.Text(c, caption).FontSize(11).TextColor(textSidebar)
		}
	})
}

// firstRune is the character a typographic cover shows.
func firstRune(title string) string {
	if runes := []rune(trimParagraph(title)); len(runes) > 0 {
		return string(runes[0])
	}
	return "书"
}

func (a *app) exportDialog(c *ui.Context) {
	a.sheet(c, &a.showExport, func() {
		ui.Column(c).Width(520).Gap(18).Children(func() {
			sheetTitle(c, "导出设置", "作者、首页说明和封面会写进 EPUB 的首页。")

			ui.Row(c).Gap(20).AlignItems(ui.Start).Children(func() {
				ui.Column(c).Grow(1).Gap(12).Children(func() {
					ui.Column(c).Gap(5).Children(func() {
						fieldLabel(c, "作者")
						ui.TextInput(c, &a.draft.Author).Placeholder("作者").PlaceholderColor(textSoft).
							FontSize(13).Height(30).Padding(0, 9).Radius(6).
							Background(contentBg).Border(1, separatorStrong)
					})

					ui.Column(c).Gap(5).Children(func() {
						fieldLabel(c, "正文字体")
						fonts := make([]string, len(FontPresets))
						for i, preset := range FontPresets {
							fonts[i] = preset.DisplayName()
						}
						if a.exportFont == "" {
							a.exportFont = a.draft.BodyFont.DisplayName()
						}
						// The same field treatment as the text inputs: a
						// bordered surface, not a borderless gray slab.
						ui.Select(c, &a.exportFont, fonts).FontSize(13).Height(30).Radius(6).
							Background(contentBg).Border(1, separatorStrong)
					})

					ui.Column(c).Gap(5).Children(func() {
						fieldLabel(c, "首页说明")
						ui.TextInput(c, &a.draft.FrontText).Placeholder(defaultFrontPageBodyText).
							PlaceholderColor(textSoft).
							Multiline(true).MinHeight(72).FontSize(13).Padding(8, 9).
							Radius(6).Background(contentBg).Border(1, separatorStrong)
						ui.Checkbox(c, &a.draft.ShowSource, "首页显示来源链接").FontSize(12)
					})
				})

				ui.Column(c).Width(120).Gap(8).Children(func() {
					fieldLabel(c, "封面")
					if a.coverPreview != nil {
						ui.Image(c, a.coverPreview).Size(120, 160).Radius(6).Border(1, separator)
					} else {
						typeCover(c, a.draft.Title, 120, 160, 44, separatorStrong, "未选择封面")
					}
					label := "选择封面"
					if len(a.draft.CoverImage) > 0 {
						label = "更换封面"
					}
					ui.Button(c, label).FontSize(11).Height(26).OnClick(a.importCover)
					if len(a.draft.CoverImage) > 0 {
						remove := ui.Button(c, "移除封面").FontSize(11).Height(26).
							Background(ui.Transparent).Border(0, ui.Transparent).TextColor(textSoft)
						if remove.Hovered() {
							remove.Background(fill)
						}
						remove.OnClick(a.removeCover)
					}
				})
			})

			ui.Divider(c).Background(separator)

			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				ui.Button(c, "取消").FontSize(12).Height(28).Padding(0, 12).
					OnClick(func() { a.showExport = false })
				ui.PrimaryButton(c, "导出 EPUB").FontSize(12).Height(28).Padding(0, 12).Radius(14).
					OnClick(a.confirmExport)
			})
		})
	})
}

func (a *app) historyDialog(c *ui.Context) {
	// The delete confirmation is a sheet of its own; drawing it over the
	// history sheet would stack two sheets at the same top edge.
	if a.pendingDelete {
		return
	}
	// One height for every history: a height that grew with the records
	// stretched the detail pane into a field of white beside a long list,
	// while a short list left one under itself.
	const height float32 = 300
	rows := len(a.historyList)

	a.sheet(c, &a.showHistory, func() {
		ui.Column(c).Width(640).Height(height).Gap(14).Children(func() {
			sheetTitle(c, "下载历史", "每次下载都会存一份快照，可以随时重新导出。")

			ui.Row(c).Grow(1).MinHeight(0).Gap(16).AlignItems(ui.Stretch).Children(func() {
				// The records are a source list on their own quiet surface: the
				// empty space under the last row reads as part of the list
				// instead of a hole cut off by a hairline floating above the
				// footer.
				ui.Column(c).Width(196).Padding(4).Gap(1).Background(fill).Radius(8).Clip().Children(func() {
					if rows == 0 {
						ui.Text(c, "还没有记录").FontSize(12).TextColor(textSoft).Padding(8, 8)
						return
					}
					if a.historyReveal {
						// Opening on a record from the sidebar should show
						// that row, not leave it half under the footer.
						for i, record := range a.historyList {
							if record.ID == a.selectedID {
								a.historyState.ScrollIntoView(i)
								break
							}
						}
						a.historyReveal = false
					}
					ui.List(c, &a.historyState, len(a.historyList), func(i int) {
						record := a.historyList[i]
						selected := record.ID == a.selectedID
						row := clickableRow(ui.Row(c).Height(44).Padding(5, 8).Radius(6).Gap(8).
							AlignItems(ui.Center), record.Title, func() { a.selectHistory(record.ID) })
						// A tint, not a solid blue block: these rows carry two
						// lines, and a filled row at this size shouts louder
						// than the book it names. On the list's own surface the
						// hover is a step darker instead of the same fill.
						switch {
						case selected:
							row.Background(selectionStrong)
						case row.Hovered():
							row.Background(fillStrong)
						}
						row.Children(func() {
							titleColor, metaColor := textMain, textSoft
							if selected {
								titleColor, metaColor = accentText, textSoft
							}
							ui.Column(c).Gap(1).Grow(1).MinWidth(0).Children(func() {
								ui.Text(c, record.Title).FontSize(12).
									TextColor(titleColor).MaxLines(1)
								ui.Textf(c, "%s · %s", record.ProgressLabel(), record.UpdatedAt.Format("01-02")).
									FontSize(11).TextColor(metaColor).FontFeatures("tnum")
							})
						})
					}).Grow(1).MinHeight(0)
				})

				ui.Column(c).Grow(1).MinWidth(0).Gap(10).Children(func() {
					summary, ok := a.selectedSummary()
					if !ok {
						ui.Spacer(c)
						ui.Text(c, "还没有下载历史").FontSize(12).TextColor(textSoft).TextAlign(ui.Center)
						ui.Spacer(c)
						return
					}

					ui.Row(c).Gap(14).AlignItems(ui.Start).Children(func() {
						if a.historyCover != nil {
							ui.Image(c, a.historyCover).Size(60, 80).Radius(6).Border(1, separator)
						} else {
							typeCover(c, summary.Title, 60, 80, 26, separator, "")
						}
						ui.Column(c).Gap(3).Grow(1).MinWidth(0).Children(func() {
							ui.Text(c, summary.Title).FontSize(15).FontWeight(600).
								TextColor(textMain).MaxLines(2)
							if namesAuthor(summary.Author) {
								ui.Text(c, summary.Author).FontSize(12).TextColor(textSoft).MaxLines(2)
							}
							ui.Textf(c, "%s · %s", completeLabelFor(summary.Downloaded, summary.TotalChapters),
								hostOf(summary.SourceURL)).FontSize(11).TextColor(textSoft).MaxLines(1)
						})
					})

					ui.Column(c).Gap(5).Children(func() {
						detailRow(c, "进度", summary.ProgressLabel())
						detailRow(c, "更新", summary.UpdatedAt.Format("2006-01-02 15:04"))
						detailRow(c, "创建", summary.CreatedAt.Format("2006-01-02 15:04"))
					})

					ui.Text(c, historyMessageFor(summary.Downloaded, summary.TotalChapters)).
						FontSize(11).LineHeight(1.6).TextColor(textSoft).MaxLines(2)
					if a.historyError != "" {
						ui.Text(c, a.historyError).FontSize(11).TextColor(dangerText)
					}
				})
			})

			ui.Divider(c).Background(separator)

			// One filled action on the sheet; closing and deleting are words
			// that take a face only while the pointer is on them.
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				closeButton := ui.Button(c, "关闭").FontSize(12).Height(28).Padding(0, 10).Radius(6).
					Background(ui.Transparent).Border(0, ui.Transparent).TextColor(textMain)
				if closeButton.Hovered() {
					closeButton.Background(fill)
				}
				closeButton.OnClick(func() { a.showHistory = false })

				remove := ui.Button(c, "删除记录").FontSize(12).Height(28).Padding(0, 10).Radius(6).
					Background(ui.Transparent).Border(0, ui.Transparent).TextColor(dangerText).
					Disabled(a.selectedID == "")
				if remove.Hovered() {
					remove.Background(fill)
				}
				if remove.Clicked() {
					a.pendingDelete = true
				}

				ui.Spacer(c)
				_, ok := a.selectedSummary()
				ui.PrimaryButton(c, "导出 EPUB").FontSize(12).Height(28).Padding(0, 12).Radius(14).
					Disabled(!ok).OnClick(a.exportHistory)
			})
		})
	})
}

func completeLabelFor(downloaded, total int) string {
	if total > 0 && downloaded >= total {
		return "完整 EPUB"
	}
	return "部分 EPUB"
}

func historyMessageFor(downloaded, total int) string {
	switch {
	case downloaded == 0:
		return "这条记录还没有保存任何章节内容，因此暂时不能导出文件。"
	case total > 0 && downloaded < total:
		return "此记录保存了当时已下载的内容，导出时只包含这些章节。"
	}
	return "此记录保存了完整下载内容，你可以直接再次导出文件。"
}

func detailRow(c *ui.Context, title, value string) {
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).FontSize(11).TextColor(textSoft).Width(30)
		ui.Text(c, value).FontSize(12).TextColor(textMain).Grow(1).FontFeatures("tnum")
	})
}

func (a *app) chaptersDialog(c *ui.Context) {
	chapters := a.session.Chapters()
	height := float32(210 + min(len(chapters), 6)*33)

	a.sheet(c, &a.showChapters, func() {
		ui.Column(c).Width(460).Height(height).Gap(14).Children(func() {
			sheetTitle(c, "已下载章节",
				fmt.Sprintf("共 %d 章 · 删除只影响导出，不回退下载进度", len(chapters)))

			ui.List(c, nil, len(chapters), func(i int) {
				chapter := chapters[i]
				ui.Row(c).Padding(0, 4).Height(32).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Text(c, chapter.Title).FontSize(13).TextColor(textMain).Grow(1).MaxLines(1).Tooltip(chapter.Title)
					if a.editChapters && !a.session.Busy() {
						// Quiet until the pointer is on it: a red word on
						// every row would read as nine dangers, not one.
						remove := ui.Button(c, "移除").FontSize(11).Height(24).Padding(0, 8).
							Background(ui.Transparent).Border(0, ui.Transparent).TextColor(textSidebar)
						if remove.Hovered() {
							remove.Background(fill).TextColor(dangerText)
						}
						if remove.Clicked() {
							a.session.removeChapter(chapter.Order)
						}
					}
				})
				ui.Divider(c).Background(separator)
			}).Grow(1)

			ui.Divider(c).Background(separator)

			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if len(chapters) > 0 && !a.session.Busy() {
					if a.editChapters {
						// Leaving the mode is the one thing to do now, so it
						// carries the accent; closing fades to a text action.
						ui.PrimaryButton(c, "完成").FontSize(12).Height(28).Padding(0, 14).
							Radius(14).OnClick(func() { a.editChapters = false })
					} else {
						ui.Button(c, "编辑").FontSize(12).Height(28).Padding(0, 12).
							OnClick(func() { a.editChapters = true })
					}
				}
				ui.Spacer(c)
				close := ui.Button(c, "关闭").FontSize(12).Height(28).Padding(0, 12).
					OnClick(func() { a.showChapters = false; a.editChapters = false })
				if a.editChapters {
					close.Background(ui.Transparent).Border(0, ui.Transparent).
						TextColor(textSidebar)
				}
			})
		})
	})
}

func (a *app) stopAlert(c *ui.Context) {
	a.sheet(c, &a.pendingStop, func() {
		ui.Column(c).Width(380).Gap(16).Children(func() {
			sheetTitle(c, "停止并清空进度？",
				"已下载的章节会保留在下载历史里，当前进度会清空。")
			ui.Divider(c).Background(separator)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				ui.Button(c, "取消").FontSize(12).Height(28).Padding(0, 12).
					OnClick(func() { a.pendingStop = false })
				ui.Button(c, "停止并清空进度").FontSize(12).Height(28).Padding(0, 12).
					TextColor(dangerText).OnClick(func() {
					a.session.stopDownload()
					a.pendingStop = false
				})
			})
		})
	})
}

func (a *app) deleteAlert(c *ui.Context) {
	a.sheet(c, &a.pendingDelete, func() {
		ui.Column(c).Width(420).Gap(16).Children(func() {
			sheetTitle(c, "删除这条历史记录？",
				"这会删除应用内保存的历史快照，不会删除你已经导出的本地 EPUB 文件。")
			ui.Divider(c).Background(separator)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				ui.Button(c, "取消").FontSize(12).Height(28).Padding(0, 12).
					OnClick(func() { a.pendingDelete = false })
				ui.Button(c, "删除").FontSize(12).Height(28).Padding(0, 12).
					TextColor(dangerText).OnClick(func() {
					a.deleteHistory()
					a.pendingDelete = false
				})
			})
		})
	})
}
