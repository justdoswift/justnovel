package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// The visual system: a quiet reading surface with a few floating controls.
// Glass belongs to the window furniture; the catalog, the log, the sheets
// and the primary action stay opaque so long reading sessions keep their
// contrast. The J seal and system blue remain the only brand accents.
const (
	// toolbarHeight is the one row of furniture at the top of the window.
	toolbarHeight float32 = 52
	// measure is the width of the work column. One measure for every screen is
	// what makes the window read as one instrument: the metric, the log and the
	// shelf all start and end on the same lines.
	measure float32 = 720
	// logRowH is one line of the record, and footerHeight the status bar.
	logRowH      float32 = 26
	footerHeight float32 = 52
)

var (
	// ground is the window's paper: a light neutral with a touch of warmth, so
	// the white field of the work column reads as a sheet laid on it.
	ground      = ui.Hex("#f4f3f1")
	contentBg   = ui.Hex("#ffffff")
	fill        = ui.Hex("#f2f2f7")
	fillStrong  = ui.Hex("#e8e8ed")
	textMain    = ui.Hex("#1d1d1f")
	textSoft    = ui.Hex("#6e6e73")
	textFaint   = ui.Hex("#86868b")
	textSidebar = ui.Hex("#56565b")

	separator       = ui.RGBA(0, 0, 0, 0.08)
	separatorStrong = ui.RGBA(0, 0, 0, 0.16)
	// fieldBorder is the edge of the one input, and selectionStroke its edge
	// while the pointer or the keyboard is on it: a field on white needs an
	// edge that is drawn, not implied.
	fieldBorder     = ui.RGBA(0, 0, 0, 0.12)
	selectionStroke = ui.RGBA(0, 122, 255, 0.55)
	// warningStrong is the bar's amber while a run waits or was interrupted: a
	// bar in the action blue would say "running" when nothing is.
	warningStrong = ui.Hex("#e8a33d")

	accent    = ui.Hex("#007aff")
	accentInk = ui.Hex("#ffffff")
	// accentText is the darker blue for blue words: #007aff on white is
	// 3.9:1, under what an 11–12pt label needs to be read.
	accentText = ui.Hex("#0057b8")
	// seal is the app's own mark: one warm red, used by the wordmark and the
	// empty screen's tile so the app has one identity rather than two.
	seal    = ui.Hex("#c2412a")
	danger  = ui.Hex("#ff3b30")
	warning = ui.Hex("#ff9500")
	success = ui.Hex("#34c759")

	dangerText  = ui.Hex("#d70015")
	warningText = ui.Hex("#8a4b00")
	successText = ui.Hex("#1e7a34")

	selection       = ui.RGBA(0, 122, 255, 0.12)
	selectionStrong = ui.RGBA(0, 122, 255, 0.18)
	progressBg      = ui.RGBA(0, 0, 0, 0.08)
	sheetShadow     = ui.RGBA(30, 41, 59, 0.18)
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

// One stroke weight, round caps, drawn on a 16 grid — the whole icon set.
var (
	iconCheck   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M3.2 8.6 6.6 12 12.8 4.6"/></svg>`))
	iconRetry   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M13 8a5 5 0 1 1-1.5-3.6"/><path d="M13 2.8v3.4h-3.4"/></svg>`))
	iconSwap    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M2.5 5.5h9M9 2.8l2.7 2.7L9 8.2"/><path d="M13.5 10.5h-9M7 7.8l-2.7 2.7L7 13.2"/></svg>`))
	iconWarn    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M8 2.4 14.6 13H1.4L8 2.4z"/><path d="M8 6.6v3.2"/><path d="M8 11.4h.01"/></svg>`))
	iconError   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="8" r="5.6"/><path d="M8 5.4v3.4"/><path d="M8 11h.01"/></svg>`))
	iconInfo    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="8" r="5.6"/><path d="M8 7.4v3.2"/><path d="M8 5h.01"/></svg>`))
	iconBack    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M10 3 4.8 8 10 13"/></svg>`))
	iconHistory = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="8" r="5.6"/><path d="M8 4.8V8l2.2 1.4"/></svg>`))
	iconGlobe   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="8" r="5.6"/><path d="M2.6 8h10.8"/><path d="M8 2.4c1.7 1.6 2.6 3.5 2.6 5.6S9.7 12 8 13.6C6.3 12 5.4 10.1 5.4 8S6.3 4 8 2.4z"/></svg>`))
	iconMore    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="currentColor"><circle cx="3.2" cy="8" r="1.2"/><circle cx="8" cy="8" r="1.2"/><circle cx="12.8" cy="8" r="1.2"/></svg>`))
)

// view draws the window: the library on the left, the work on the right, as
// two cards on one surface.
//
// Neither pane is a slab running to the window's edges: both float on the
// window's material with the same inset and corners, so the gap between them
// is the surface showing through. That is what makes them read as panes rather
// than as two columns split by a rule.
func (a *app) view(c *ui.Context) {
	c.SetTheme(theme)
	// One surface, no material: this window is a workbench, and a flat paper
	// ground is what makes a metric read as a metric instead of as a label on
	// a blur.
	c.Root().Background(ground)

	ui.Column(c).Fill().Children(func() {
		a.toolbar(c)
		a.work(c)
	})

	a.exportDialog(c)
	a.historyDialog(c)
	a.chaptersDialog(c)
	a.stopAlert(c)
	a.deleteAlert(c)
}

// toolbar is the window's one row of furniture: the back arrow while a book or
// a site's page is open, the wordmark when nothing is, the metric's title in
// the middle, and the way to start another download at the trailing edge.
//
// The title lives here rather than over the metric because it is the window's
// subject: "which book is this" is answered once, and the metric below it is
// free to be only numbers.
func (a *app) toolbar(c *ui.Context) {
	bar := c.TitleBar()
	width, _ := c.Size()
	// Narrow windows give the space to the book's name: the controls drop
	// to their icons and the title's second line goes before the title does.
	narrow := width < 1100

	// Clear of the traffic lights, in every state.
	left := bar.Left
	if left < 12 {
		left = 12
	}

	ui.Column(c).Shrink(0).Children(func() {
		ui.Row(c).Height(toolbarHeight).Padding(0, 20, 0, left+8).
			Gap(10).AlignItems(ui.Center).DragWindow().Children(func() {
			if a.backAvailable() {
				a.toolbarIconButton(c, iconBack, "返回", textSoft, true, false, a.goBack)
			} else {
				a.seal(c, 20)
			}

			a.toolbarTitle(c, narrow)

			ui.Row(c).Shrink(0).Gap(2).AlignItems(ui.Center).Children(func() {
				// The site's page is a second way into the same work, so its
				// toggle sits beside the title rather than in the menu: a
				// page a search left behind must be reachable again.
				if a.panel != nil && a.panel.State().Loaded {
					label := "浏览器"
					if a.panelVisible() {
						label = "收起浏览器"
					}
					a.toolbarIconButton(c, iconGlobe, label, textSoft, narrow, a.panelVisible(),
						func() { a.showBrowser = !a.panelVisible() })
				}
				if a.footerHasMenu() && !a.sheetOpen() {
					a.moreMenu(c)
				}
				a.toolbarIconButton(c, iconHistory, "历史", textSoft, narrow, false, a.openHistory)
			})
		})
		ui.Box(c).Height(1).Shrink(0).Background(separator)
	})
}

// backAvailable reports whether there is a screen behind this one.
func (a *app) backAvailable() bool {
	s := a.session
	return s.Catalog() != nil || len(s.Hits()) > 0 || a.panelVisible()
}

// goBack returns to the empty library, leaving the run alone: a download that
// is in flight keeps going, and its outcome is on the shelf when it is done.
func (a *app) goBack() {
	if a.panelVisible() {
		a.showBrowser = false
		return
	}
	a.session.Back()
}

// toolbarTitle is the window's subject: the book's name and the one line under
// it that says where it came from, or the app's own name when nothing is open.
func (a *app) toolbarTitle(c *ui.Context, narrow bool) {
	title, subtitle := a.screenTitle()

	ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
		ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(textMain).
			MaxLines(1).Tooltip(title)
		if subtitle != "" && !narrow {
			ui.Text(c, subtitle).FontSize(11).TextColor(textSoft).MaxLines(1)
		}
	})
}

// seal is the app's mark: one vermilion tile with the J, at the size the place
// calls for.
func (a *app) seal(c *ui.Context, size float32) {
	ui.Column(c).Size(size, size).Radius(size / 4).Shrink(0).Background(seal).
		AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		ui.Text(c, "J").FontSize(size * 0.54).FontWeight(700).TextColor(accentInk)
	})
}

// sheetOpen reports whether any modal sheet is up.
func (a *app) sheetOpen() bool {
	return a.showExport || a.showHistory || a.showChapters || a.pendingStop || a.pendingDelete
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

// work is the window's one screen, whichever state it is in. The screen is a
// column at a fixed measure, centred, so the metric, the log and the footer
// all start and end on the same lines from one state to the next.
func (a *app) work(c *ui.Context) {
	ui.Column(c).Grow(1).MinHeight(0).Children(func() {
		// Stretch, not the row's default alignment: the screen column takes
		// the full height so its own Grow(1) below has a bound to fill. Left
		// to its content, a screen whose log asks for more height than the
		// window has collapsed to nothing.
		ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Justify(ui.Center).Children(func() {
			// Width, not Grow: a growing column takes the whole row and the
			// measure stops meaning anything. Its default shrink keeps a
			// narrow window from clipping the column.
			ui.Column(c).Width(measure).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
				switch {
				case a.panelVisible():
					a.pageScreen(c)
				case a.session.Catalog() != nil:
					a.bookScreen(c)
				case a.session.Phase() == PhaseParsing || a.session.Phase() == PhaseSearching:
					a.waitScreen(c)
				case len(a.session.Hits()) > 0:
					a.resultsScreen(c)
				default:
					a.shelfScreen(c)
				}
			})
		})
		// The footer carries the run's state and the actions that move it,
		// so the screen above never has to explain itself twice.
		a.footer(c)
	})
}

// kicker is the small letter-spaced label over a screen, naming what the
// screen is. It is the only place the app speaks in small caps.
func kicker(c *ui.Context, text string) {
	ui.Text(c, text).FontSize(10).FontWeight(600).
		LetterSpacing(1.6).TextColor(textFaint)
}

// screenTitleText is a screen's subject, set large enough to lead the page.
func screenTitleText(c *ui.Context, text string) {
	ui.Text(c, text).FontSize(30).FontWeight(700).TextColor(textMain).
		MaxLines(2).LineHeight(1.2)
}

// shelfScreen is the library when nothing is open: the way to start a
// download, and the books that were already downloaded.
//
// With no records the screen is one centred composition, because there is
// nothing else to read. With records the same block moves to the top and the
// list takes the rest of the window, because a list is read downward.
func (a *app) shelfScreen(c *ui.Context) {
	records := a.recentRecords(24)

	ui.Column(c).Fill().Clip().Padding(0, 32, 24, 32).Gap(0).Children(func() {
		if len(records) == 0 {
			ui.Spacer(c)
		} else {
			ui.Box(c).Height(56).Shrink(0)
		}

		ui.Column(c).AlignItems(ui.Center).Gap(0).Children(func() {
			screenTitleText(c, "下载一本新书")
			ui.Box(c).Height(12).Shrink(0)
			ui.Text(c, "粘贴 69 书吧、飘天文学或思兔的书籍页、目录页地址。").
				FontSize(13).TextColor(textSoft).TextAlign(ui.Center).LineHeight(1.6)
		})

		ui.Box(c).Height(24).Shrink(0)
		a.startField(c, true)

		if message := a.session.Message(); message != "" {
			ui.Box(c).Height(14).Shrink(0)
			ui.Text(c, message).FontSize(12).TextColor(a.messageColor()).
				TextAlign(ui.Center).MaxLines(3).LineHeight(1.5)
		}

		if len(records) == 0 {
			ui.Box(c).Height(22).Shrink(0)
			ui.Text(c, "还没有下载记录。第一本书出现在这里，之后可以随时重新导出。").
				FontSize(12).TextColor(textFaint).TextAlign(ui.Center)
			ui.Spacer(c)
			return
		}

		ui.Box(c).Height(30).Shrink(0)
		a.shelfList(c, records)
	})
}

// startField is the one input of the app: an address to download, or a title
// to search. It sits on the page rather than in the toolbar because the
// window's subject is the next book, not the current one.
//
// The same field appears on every screen where another book can start, so a
// run that finished never strands the window: type the next title where the
// last one ended.
func (a *app) startField(c *ui.Context, focus bool) {
	// The field is as wide as the work column, so its edges are the same
	// lines the record list below it uses: a centred box narrower than the
	// table reads as a sticker laid on the page.
	field := ui.SearchField(c, a.session.Input()).
		Label("下载地址或书名").
		Placeholder(a.startPlaceholder()).
		PlaceholderColor(textFaint).
		FontSize(13).Height(40).Width(measure-64).Padding(0, 14).
		Background(contentBg).Border(1, fieldBorder).Radius(20)
	if focus && !a.sheetOpen() {
		field.AutoFocus()
	}
	if field.Submitted() {
		a.session.Submit()
	}
	if field.Hovered() || field.Focused() {
		field.Border(1, selectionStroke)
	}
}

// startPlaceholder says what the field takes on this screen: no address while
// a book is open, because Enter would only reopen it.
func (a *app) startPlaceholder() string {
	if a.session.Catalog() != nil {
		return "粘贴下一本书的目录页地址，或输入书名搜索"
	}
	return "粘贴目录页地址，或输入书名搜索"
}

// shelfList is the downloaded books, as rows of the same table the run's log
// uses: the library and the work are one table, drawn the same way.
func (a *app) shelfList(c *ui.Context, records []HistorySummary) {
	ui.Column(c).Gap(0).Children(func() {
		ui.Row(c).Height(28).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "最近下载").FontSize(10).FontWeight(600).
				LetterSpacing(1.2).TextColor(textFaint).Grow(1)
			ui.Textf(c, "%d 本", len(records)).FontSize(10).TextColor(textFaint).
				FontFeatures("tnum")
		})
		ui.Box(c).Height(1).Shrink(0).Background(separator)

		ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).Children(func() {
				for _, record := range records {
					record := record
					row := clickableRow(ui.Row(c).Height(44).Gap(10).
						AlignItems(ui.Center), record.Title, func() { a.openHistoryRecord(record.ID) })
					if row.Hovered() {
						row.Background(fill)
					}
					row.Children(func() {
						ui.Text(c, record.Title).FontSize(13).TextColor(textMain).
							Grow(1).MaxLines(1)
						ui.Text(c, completeLabelFor(record.Downloaded, record.TotalChapters)).
							FontSize(11).TextColor(textFaint).FontFeatures("tnum")
						ui.Text(c, record.UpdatedAt.Format("01-02")).
							FontSize(11).TextColor(textFaint).FontFeatures("tnum")
					})
					ui.Box(c).Height(1).Shrink(0).Background(separator)
				}
			})
		})
	})
}

// waitScreen is the window while a search or a catalog read is running: one
// line, because there is nothing to count yet.
func (a *app) waitScreen(c *ui.Context) {
	ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Padding(40, 32, 40, 32).Children(func() {
		ui.Column(c).AlignItems(ui.Center).Gap(0).Children(func() {
			ui.Spinner(c).Size(18, 18)
			ui.Box(c).Height(22).Shrink(0)
			kicker(c, strings.ToUpper(a.phaseKicker()))
			ui.Box(c).Height(12).Shrink(0)
			ui.Text(c, a.session.Message()).FontSize(14).TextColor(textSoft).
				TextAlign(ui.Center).MaxLines(3).LineHeight(1.6)
			if a.session.WantsPanel() {
				ui.Box(c).Height(10).Shrink(0)
				ui.Text(c, "站点要验证时，在下面的页面里完成。").
					FontSize(12).TextColor(textFaint).TextAlign(ui.Center)
			}
		})
	})
}

// phaseKicker is the small label over a wait: the machine's name for what it
// is doing.
func (a *app) phaseKicker() string {
	switch a.session.Phase() {
	case PhaseSearching:
		return "searching"
	case PhaseParsing:
		return "reading catalog"
	case PhaseBuilding:
		return "building epub"
	}
	return "working"
}

// resultsScreen is what a search found, as the same rows as the shelf: a hit
// and a downloaded book are both "a book, pick it".
func (a *app) resultsScreen(c *ui.Context) {
	hits := a.session.Hits()

	ui.Column(c).Fill().Clip().Padding(40, 32, 24, 32).Children(func() {
		screenTitleText(c, fmt.Sprintf("「%s」的搜索结果", trimParagraph(*a.session.Input())))
		ui.Box(c).Height(6).Shrink(0)
		ui.Textf(c, "%d 本，选一本读取目录。", len(hits)).
			FontSize(13).TextColor(textSoft).MaxLines(1)
		ui.Box(c).Height(16).Shrink(0)
		a.startField(c, false)
		ui.Box(c).Height(16).Shrink(0)

		ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).Children(func() {
				for _, hit := range hits {
					hit := hit
					row := clickableRow(ui.Row(c).Height(48).Gap(10).
						AlignItems(ui.Center), "打开 "+hit.Title, func() { a.session.pickHit(hit) })
					if row.Hovered() {
						row.Background(fill)
					}
					row.Children(func() {
						ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
							ui.Text(c, hit.Title).FontSize(13).TextColor(textMain).MaxLines(1)
							if namesAuthor(hit.Author) {
								ui.Text(c, hit.Author).FontSize(11).TextColor(textFaint).MaxLines(1)
							}
						})
						ui.Text(c, "下载").FontSize(12).TextColor(accentText)
					})
					ui.Box(c).Height(1).Shrink(0).Background(separator)
				}
			})
		})
	})
}

// bookScreen is the run: the metric while there is something to count, and the
// catalog before the first chapter lands.
func (a *app) bookScreen(c *ui.Context) {
	catalog := a.session.Catalog()
	hasProgress := a.session.Progress() != nil

	ui.Column(c).Fill().Clip().Padding(40, 32, 0, 32).AlignItems(ui.Stretch).Children(func() {
		// The metric is the page's headline: the count, the fraction, the
		// percentage, one bar, and the three facts that answer "how is it
		// going". Before the first chapter it is replaced by what the book
		// is about to contain.
		if hasProgress {
			a.metric(c)
		} else {
			a.catalogHead(c, catalog)
		}

		// One hairline separates the instrument from its record, as the log
		// is a record of what the numbers above it count.
		ui.Box(c).Height(1).Shrink(0).Background(separator)

		a.logTable(c)
	})
}

// metric is the run's instrument: a huge tabular count beside a huge
// percentage, over one bar, over the three facts that say where it is.
//
// The size is the point. A download that takes twenty minutes is read at a
// glance or not at all, and one 40pt number answers "how far" faster than any
// row of labels.
func (a *app) metric(c *ui.Context) {
	snap := a.session.Progress()
	pct := snap.Fraction() * 100

	barColor := accent
	switch a.session.Phase() {
	case PhaseFailed:
		barColor = warningStrong
	case PhasePaused:
		barColor = warningStrong
	case PhaseFinished:
		barColor = success
	}

	ui.Column(c).Shrink(0).Padding(24, 0, 18, 0).Gap(0).Children(func() {
		kicker(c, a.runKicker())
		ui.Box(c).Height(14).Shrink(0)

		// The count leads and the percentage closes the same line while there
		// is room for both. In a narrow window they would meet in the middle,
		// so the percentage takes its own line, aligned right.
		width, _ := c.Size()
		wide := width >= 900
		count := func() {
			ui.Text(c, itoa(snap.Completed)).FontSize(42).FontWeight(700).
				TextColor(textMain).FontFeatures("tnum").LetterSpacing(-1)
			ui.Textf(c, "/ %d 章", snap.Total).FontSize(15).TextColor(textSoft).
				FontFeatures("tnum")
		}
		percent := func() {
			ui.Textf(c, "%.2f%%", pct).FontSize(38).FontWeight(700).
				TextColor(accent).FontFeatures("tnum").LetterSpacing(-1)
		}
		if wide {
			ui.Row(c).AlignItems(ui.Baseline).Gap(8).Children(func() {
				count()
				ui.Spacer(c)
				percent()
			})
		} else {
			ui.Column(c).Gap(0).Children(func() {
				ui.Row(c).AlignItems(ui.Baseline).Gap(8).Children(count)
				ui.Row(c).Justify(ui.End).Children(percent)
			})
		}

		ui.Box(c).Height(14).Shrink(0)
		ui.Progress(c, snap.Fraction()).Height(6).Radius(3).
			Background(progressBg).TextColor(barColor)

		ui.Box(c).Height(12).Shrink(0)
		// The three facts answer "where is it": the chapter in hand, how
		// fast, and how much longer. Nothing there once a run has ended:
		// "当前" with no chapter is a sentence about nothing.
		ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
			switch a.session.Phase() {
			case PhaseDownloading, PhasePaused:
				current := snap.CurrentTitle
				if current == "" {
					current = a.session.Message()
				}
				ui.Text(c, "当前："+current).FontSize(11).TextColor(textSoft).
					Grow(1).MaxLines(1)
				if pace := a.paceLabel(snap); pace != "" {
					ui.Text(c, "速度："+pace).FontSize(11).TextColor(textSoft).
						FontFeatures("tnum").Shrink(0)
				}
				if eta := a.etaLabel(snap); eta != "" {
					ui.Text(c, "剩余："+eta).FontSize(11).TextColor(textSoft).
						FontFeatures("tnum").Shrink(0)
				}
			default:
				ui.Text(c, a.session.Message()).FontSize(11).TextColor(textSoft).
					Grow(1).MaxLines(1)
			}
		})
	})
}

// runKicker names the run in the machine's own voice, in the same small caps
// as the screens around it.
func (a *app) runKicker() string {
	switch a.session.Phase() {
	case PhaseDownloading:
		return "DOWNLOADING EPUB"
	case PhasePaused:
		return "PAUSED"
	case PhaseFailed:
		return "INTERRUPTED"
	case PhaseFinished:
		return "EXPORTED"
	case PhaseStopped:
		return "STOPPED"
	case PhaseBuilding:
		return "BUILDING EPUB"
	}
	return "READY"
}

// catalogHead is the book before the first chapter: its name, its author and
// what it holds, in the same measure the metric uses.
func (a *app) catalogHead(c *ui.Context, catalog *BookCatalog) {
	ui.Column(c).Shrink(0).Padding(24, 0, 18, 0).Gap(0).Children(func() {
		kicker(c, "CATALOG READY")
		ui.Box(c).Height(12).Shrink(0)
		ui.Row(c).AlignItems(ui.Baseline).Gap(8).Children(func() {
			ui.Text(c, itoa(len(catalog.Chapters))).FontSize(42).FontWeight(700).
				TextColor(textMain).FontFeatures("tnum").LetterSpacing(-1)
			ui.Text(c, "章待下载").FontSize(15).TextColor(textSoft)
			ui.Spacer(c)
			if has := len(a.session.Chapters()); has > 0 {
				ui.Textf(c, "已保存 %d 章", has).FontSize(13).TextColor(textSoft).
					FontFeatures("tnum")
			}
		})
		ui.Box(c).Height(12).Shrink(0)
		ui.Text(c, a.session.Message()).FontSize(12).TextColor(textSoft).
			MaxLines(2).LineHeight(1.5)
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

// pageScreen is the site's own page: the one screen where a person works in
// the site instead of in the app, so the page gets the window's body and the
// toolbar carries the one action that turns what they found into a catalog.
func (a *app) pageScreen(c *ui.Context) {
	var state PanelState
	if a.panel != nil {
		state = a.panel.State()
	}

	ui.Column(c).Fill().Children(func() {
		// The page's own header is a quiet line on the paper, not a second
		// toolbar: the window's toolbar already says "浏览器 / 69 书吧", so
		// this row carries only what that line cannot — the page's title and
		// the one thing to do with it.
		ui.Row(c).Height(38).Padding(0, 16).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, iconGlobe).Size(12, 12).TextColor(textFaint).Shrink(0)
			// The window's toolbar already names the site; this line names the
			// page inside it, and stays empty until there is a page to name
			// rather than echoing the site name twice.
			if title := state.Title; title != "" {
				ui.Text(c, title).FontSize(12).TextColor(textSoft).
					Grow(1).MinWidth(0).MaxLines(1).Tooltip(title)
			} else {
				ui.Box(c).Grow(1)
			}
			if status := panelStatus(state); status != "" {
				ui.Text(c, status).FontSize(11).TextColor(textFaint).MaxLines(1)
			}
			if state.Loaded && a.session.CanReadPanelPage() {
				a.tintedPill(c, "读取这个目录", a.session.ReadPanelPage)
			}
		})
		// The page is a card inset on the paper, the same corner and edge as
		// the sheets: a web view drawn flush to the window edges reads as a
		// screenshot pasted over the app rather than as the app's page.
		ui.Column(c).Grow(1).MinHeight(0).Padding(0, 12, 12, 12).Children(func() {
			ui.Column(c).Grow(1).MinHeight(0).Clip().Radius(8).Border(1, separator).
				Children(func() {
					a.panelSlot(c)
				})
		})
	})
}

// panelStatus is what the page's header says beside its name: nothing while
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

// logTable is the run's record: the same rows the shelf uses, with a status
// dot, the time, what happened, and how long it took. It fills whatever height
// the instrument above it leaves.
func (a *app) logTable(c *ui.Context) {
	lines := a.session.Log()

	if len(lines) == 0 {
		ui.Column(c).Grow(1).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "下载开始后，这里会逐章记录。").
				FontSize(12).TextColor(textFaint).TextAlign(ui.Center)
		})
		return
	}

	// The record's own header names its columns once, so forty identical
	// rows do not have to be decoded column by column.
	ui.Row(c).Height(22).Shrink(0).Gap(9).AlignItems(ui.Center).
		Children(func() {
			ui.Box(c).Size(12, 12).Shrink(0)
			ui.Text(c, "时间").FontSize(10).TextColor(textFaint).Width(56).Shrink(0)
			ui.Text(c, "章节").FontSize(10).TextColor(textFaint).Grow(1)
			ui.Text(c, "耗时").FontSize(10).TextColor(textFaint).Width(56).
				TextAlign(ui.End).Shrink(0)
		})

	// The list is a tape running under the rule above it: its top and bottom
	// fade instead of cutting a row in half at the edge, which is what a
	// scrolled log otherwise shows.
	black := ui.RGB(0, 0, 0)
	fade := []ui.GradientStop{
		{Color: ui.Transparent, At: 0},
		{Color: black, At: 0.02},
		{Color: black, At: 0.98},
		{Color: ui.Transparent, At: 1},
	}
	ui.List(c, &a.logState, len(lines), func(i int) {
		a.logRow(c, lines[i])
	}).Grow(1).MinHeight(0).
		MaskLinearGradient(ui.LinearGradient{Angle: 180, Stops: fade})
}

// logRow is one line of the record: a status dot, the time, what happened, and
// how long it took, in the one grid the whole window uses.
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

	ui.Row(c).Height(logRowH).Gap(9).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, icon).Size(12, 12).TextColor(markColor).Shrink(0)
		ui.Text(c, line.At.Format("15:04:05")).FontSize(11).
			TextColor(textFaint).Width(56).FontFeatures("tnum").Shrink(0)
		ui.Text(c, text).FontSize(12).TextColor(textColor).Grow(1).MaxLines(1)
		if line.Detail != "" {
			ui.Text(c, line.Detail).FontSize(11).TextColor(textFaint).MaxLines(1).Shrink(0)
		}
		if line.Took > 0 {
			ui.Text(c, shortDuration(line.Took)).FontSize(11).
				TextColor(textFaint).Width(56).TextAlign(ui.End).
				FontFeatures("tnum").Shrink(0)
		}
	})
}

// logIcon picks the mark for one line of the run: a drawn icon per kind,
// never a text glyph, so the column reads at a glance.
func logIcon(kind LogKind) (icon *ui.SVG, color ui.Color) {
	switch kind {
	case LogChapter, LogDone:
		return iconCheck, success
	case LogRetry:
		return iconRetry, warning
	case LogFallback:
		return iconSwap, warning
	case LogWarn:
		return iconWarn, warning
	case LogError:
		return iconError, danger
	}
	return iconInfo, textFaint
}

// railTitle is the short state the footer leads with, plainer than the phase's
// own name.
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

// moreMenu is the fold of secondary actions, shared by the toolbar and the
// footer: the window has one menu, so a command is always in the same place.
func (a *app) moreMenu(c *ui.Context) {
	s := a.session
	b := ui.Button(c, "").Label("更多").FontSize(12).Height(28).Width(28).
		Padding(0).Radius(7).Background(ui.Transparent).Border(0, ui.Transparent)
	if b.Hovered() {
		b.Background(fill)
	}
	b.Children(func() {
		ui.Icon(c, iconMore).Size(14, 14).TextColor(textSoft)
	})
	b.PopoverMenuButton(func(m *ui.Menu) {
		if s.phase == PhaseFinished && s.LastSaved() != "" {
			if m.Item("在访达中显示").Chosen() {
				a.revealSaved()
			}
		}
		if s.CanStart() {
			if m.Item("开始下载").Chosen() {
				s.startDownload()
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

// footer is the window's status bar: what the run needs from a person, and the
// two actions that move it. A rate limit is the one thing that gets a full
// sentence, because it is the one thing that makes a download look stuck.
func (a *app) footer(c *ui.Context) {
	s := a.session
	if a.sheetOpen() {
		// A sheet owns the next action; a second filled button behind it
		// makes the overlay look optional.
		return
	}

	ui.Column(c).Shrink(0).Children(func() {
		ui.Box(c).Height(1).Shrink(0).Background(fieldBorder)
		ui.Row(c).Height(footerHeight).Padding(0, 20).Gap(12).AlignItems(ui.Center).
			Children(func() {
				a.footerStatus(c)

				ui.Spacer(c)

				if s.CanSkip() {
					a.textButton(c, "跳过当前章", s.skipChapter)
				}
				switch {
				case s.CanPause():
					a.textButton(c, "暂停", s.pauseDownload)
					a.textButton(c, "停止下载", a.askStop)
				case s.CanResume():
					a.textButton(c, "停止", a.askStop)
					a.primaryPill(c, "继续下载", s.resumeDownload)
				case s.CanStart():
					a.primaryPill(c, "开始下载", s.startDownload)
				case s.phase == PhaseFinished && len(s.Chapters()) > 0:
					a.textButton(c, "打开文件夹", a.revealSaved)
					a.primaryPill(c, "再导出一份", a.openExportDialog)
				case s.CanExport():
					a.textButton(c, "导出已下载", a.openExportDialog)
					if s.CanStart() {
						a.primaryPill(c, "开始下载", s.startDownload)
					}
				}
			})
	})
}

// footerStatus is the sentence at the leading edge: the run's warning, or how
// it ended, or what the window is waiting for.
func (a *app) footerStatus(c *ui.Context) {
	s := a.session

	if left := s.WaitLeft(); left > 0 {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, iconWarn).Size(13, 13).TextColor(warning).Shrink(0)
			ui.Textf(c, "站点限流，%d 秒后自动重试。", left).FontSize(12).
				TextColor(warningText).FontFeatures("tnum")
		})
		return
	}
	if left := s.AutoResumeLeft(); left > 0 {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, iconWarn).Size(13, 13).TextColor(warning).Shrink(0)
			ui.Textf(c, "被限流中断，%d 秒后自动继续。", left).FontSize(12).
				TextColor(warningText).FontFeatures("tnum")
		})
		return
	}

	switch s.phase {
	case PhaseIdle:
		ui.Text(c, "仅抓取你有权访问的公开页面").FontSize(11).
			TextColor(textFaint).MaxLines(1)
	case PhaseCatalogReady:
		// The catalog head above the log already says the count and the
		// message; the footer is the second half of a sentence the screen
		// has spoken, so it says nothing here.
		return
	case PhaseFinished:
		if saved := s.LastSaved(); saved != "" {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconCheck).Size(13, 13).TextColor(success).Shrink(0)
				ui.Text(c, "已导出 "+filepath.Base(saved)).FontSize(12).
					TextColor(textSoft).MaxLines(1)
			})
			return
		}
		ui.Text(c, "已导出").FontSize(12).TextColor(textSoft)
	default:
		ui.Text(c, a.railDetail()).FontSize(12).TextColor(textSoft).
			MaxLines(1).Grow(1).MinWidth(0)
	}
}

// footerHasMenu reports whether there are secondary actions to fold away.
func (a *app) footerHasMenu() bool {
	s := a.session
	if len(s.Chapters()) > 0 {
		return true
	}
	if s.CanExport() && !s.CanStart() && s.phase != PhaseFinished {
		return true
	}
	switch s.phase {
	case PhaseDownloading, PhasePaused, PhaseFailed, PhaseFinished, PhaseStopped:
		return true
	}
	return false
}

// textButton is a secondary action: a word that takes a face only while the
// pointer is on it, so the footer keeps one filled button.
func (a *app) textButton(c *ui.Context, label string, action func()) {
	b := ui.Button(c, label).FontSize(12).Height(30).Padding(0, 12).Radius(8).
		Shrink(0).Background(ui.Transparent).Border(0, ui.Transparent).TextColor(textSoft)
	if b.Hovered() {
		b.Background(fill)
	}
	if b.Clicked() {
		action()
	}
}

// primaryPill is the footer's one filled action.
func (a *app) primaryPill(c *ui.Context, label string, action func()) {
	ui.PrimaryButton(c, label).FontSize(13).Height(32).Padding(0, 18).Radius(16).
		Shrink(0).OnClick(action)
}

// tintedPill is a page-level action that must stay subordinate to the
// footer's filled button: blue words on a tint, the same face as an active
// toolbar control rather than a second primary.
func (a *app) tintedPill(c *ui.Context, label string, action func()) {
	b := ui.Button(c, label).FontSize(12).Height(26).Padding(0, 12).Radius(13).
		Shrink(0).Background(selection).Border(0, ui.Transparent).TextColor(accentText)
	if b.Hovered() {
		b.Background(selectionStrong)
	}
	b.OnClick(action)
}

// askStop raises the stop confirmation, which says what stopping keeps.
func (a *app) askStop() {
	a.pendingStop = true
}

// messageColor is the tone of the status message: an error reads as one.
func (a *app) messageColor() ui.Color {
	if a.session.phase == PhaseFailed {
		return dangerText
	}
	return textSoft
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
			Padding(toolbarHeight+1, 16, 0, 16)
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
				ui.Column(c).Width(196).Shrink(0).AlignSelf(ui.Start).
					Padding(4).Gap(1).Background(fill).Radius(8).Clip().Children(func() {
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
