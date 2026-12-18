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
// contrast. The J seal and Tone UI's pure-ink accent remain the only accents.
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
	// groundHex is the paper the whole app is drawn on. It is written once
	// because the native windows set their own background from it before any
	// view draws, and a second literal there drifted out of step with this one.
	// The palette is Tone UI's Radix Sand light surface ladder.
	groundHex = "#f7f7f5"
	// ground is the window's paper: a light neutral with a touch of warmth, so
	// the white field of the work column reads as a sheet laid on it.
	ground      = ui.Hex(groundHex)
	contentBg   = ui.Hex("#ffffff")
	fill        = ui.RGBA(26, 26, 23, 0.045)
	fillStrong  = ui.RGBA(26, 26, 23, 0.09)
	textMain    = ui.Hex("#1a1a17")
	textSoft    = ui.Hex("#504f4a")
	textFaint   = ui.Hex("#63625d")
	textSidebar = ui.Hex("#383733")

	separator       = ui.RGBA(26, 26, 23, 0.055)
	separatorStrong = ui.Hex("#d2d1cb")
	// fieldBorder is the edge of the one input, and selectionStroke its edge
	// while the pointer or the keyboard is on it: a field on white needs an
	// edge that is drawn, not implied.
	fieldBorder     = ui.Hex("#8f8d86")
	selectionStroke = ui.RGBA(26, 26, 23, 0.35)
	// warningStrong is the bar's amber while a run waits or was interrupted: a
	// bar in the action ink would say "running" when nothing is.
	warningStrong = ui.Hex("#b87700")

	accent    = ui.Hex("#1a1a17")
	accentInk = ui.Hex("#fdfdfc")
	// accentText is the ink used for action words, matching Tone's monochrome
	// accent-ink pair on the light canvas.
	accentText = ui.Hex("#1a1a17")
	// seal is the app's own mark: one warm red, used by the wordmark and the
	// empty screen's tile so the app has one identity rather than two.
	seal    = ui.Hex("#c2412a")
	danger  = ui.Hex("#ce2d32")
	warning = ui.Hex("#b87700")
	success = ui.Hex("#1a7e64")

	dangerText  = ui.Hex("#bf2328")
	warningText = ui.Hex("#8a4f00")
	successText = ui.Hex("#156f57")

	selection       = ui.RGBA(26, 26, 23, 0.06)
	selectionStrong = ui.RGBA(26, 26, 23, 0.10)
	progressBg      = ui.RGBA(26, 26, 23, 0.06)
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
	t.AccentHover = ui.Hex("#2e2d2a")
	t.AccentPressed = ui.Hex("#111110")
	t.AccentText = accentInk
	t.InactiveAccent = ui.Hex("#d2d1cb")
	t.Danger = danger
	t.Warning = warning
	t.Success = success
	t.Selection = selection
	t.Focus = ui.RGBA(26, 26, 23, 0.28)
	t.FocusRingWidth = 3
	t.FocusRingOffset = 2
	t.Inverse = textMain
	t.InverseText = contentBg
	t.Radius = 10
	t.Spacing = 4
	t.FontSize = 13
	t.Scrollbar = ui.RGBA(26, 26, 23, 0.20)
	return t
}()

// One stroke weight, round caps, drawn on a 16 grid — the whole icon set.
var (
	iconCheck   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M3.2 8.6 6.6 12 12.8 4.6"/></svg>`))
	iconTick    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M3.5 8.4 6.7 11.5 12.5 4.9"/></svg>`))
	iconRetry   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M13 8a5 5 0 1 1-1.5-3.6"/><path d="M13 2.8v3.4h-3.4"/></svg>`))
	iconSwap    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M2.5 5.5h9M9 2.8l2.7 2.7L9 8.2"/><path d="M13.5 10.5h-9M7 7.8l-2.7 2.7L7 13.2"/></svg>`))
	iconWarn    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M8 2.4 14.6 13H1.4L8 2.4z"/><path d="M8 6.6v3.2"/><path d="M8 11.4h.01"/></svg>`))
	iconError   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="8" r="5.6"/><path d="M8 5.4v3.4"/><path d="M8 11h.01"/></svg>`))
	iconInfo    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="8" r="5.6"/><path d="M8 7.4v3.2"/><path d="M8 5h.01"/></svg>`))
	iconBack    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M10 3 4.8 8 10 13"/></svg>`))
	iconHistory = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="8" r="5.6"/><path d="M8 4.8V8l2.2 1.4"/></svg>`))
	iconGlobe   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="8" r="5.6"/><path d="M2.6 8h10.8"/><path d="M8 2.4c1.7 1.6 2.6 3.5 2.6 5.6S9.7 12 8 13.6C6.3 12 5.4 10.1 5.4 8S6.3 4 8 2.4z"/></svg>`))
	iconChevron = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M4.4 6.4 8 10l3.6-3.6"/></svg>`))
	iconMore    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="currentColor"><circle cx="3.2" cy="8" r="1.2"/><circle cx="8" cy="8" r="1.2"/><circle cx="12.8" cy="8" r="1.2"/></svg>`))
	iconPause   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="currentColor"><rect x="4.4" y="3.4" width="2.6" height="9.2" rx="0.8"/><rect x="9" y="3.4" width="2.6" height="9.2" rx="0.8"/></svg>`))
	iconStop    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="currentColor"><rect x="4.2" y="4.2" width="7.6" height="7.6" rx="1.4"/></svg>`))
	iconPlay    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="currentColor"><path d="M5.4 3.6v8.8a0.6 0.6 0 0 0 0.9 0.5l7-4.4a0.6 0.6 0 0 0 0-1L6.3 3.1a0.6 0.6 0 0 0-0.9 0.5z"/></svg>`))
	iconSkip    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M3.4 3.8 8.6 8l-5.2 4.2V3.8z"/><path d="M12 3.6v8.8"/></svg>`))
	iconFolder  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M1.9 12.2V4.4c0-.5.4-.9.9-.9h3.1l1.4 1.7h5.8c.5 0 .9.4.9.9v6.1c0 .5-.4.9-.9.9H2.8a.9.9 0 0 1-.9-.9z"/></svg>`))
	iconExport  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M8 2.6v7.2"/><path d="M5.2 7.2 8 10l2.8-2.8"/><path d="M2.8 11.4v1.2c0 .5.4.9.9.9h8.6c.5 0 .9-.4.9-.9v-1.2"/></svg>`))
	iconSparkle = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M8 2.2 9.5 6.5 13.8 8 9.5 9.5 8 13.8 6.5 9.5 2.2 8 6.5 6.5 8 2.2z"/></svg>`))
	iconCatalog = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M3.4 4.2h9.2"/><path d="M3.4 8h9.2"/><path d="M3.4 11.8h5.6"/></svg>`))
	iconTrash   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M3 5h10"/><path d="M6.2 5V3.6c0-.4.3-.7.7-.7h2.2c.4 0 .7.3.7.7V5"/><path d="M4.4 5l.6 7.1c0 .5.4.9.9.9h4.2c.5 0 .9-.4.9-.9L11.6 5"/><path d="M6.7 7.2v3.6M9.3 7.2v3.6"/></svg>`))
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
	a.stopAlert(c)
	a.deleteAlert(c)
	a.settingsDialog(c)
	a.chapterReaderDialog(c)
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
			// The title takes the bar's whole width and draws its two lines in
			// the middle, so it is centred on the window whatever the controls
			// at either end are, and the drag area covers the rest of the bar.
			// The left column is the width the right one needs, holding nothing:
			// the window is named by its centre, not by a mark in the corner.
			ui.Row(c).Grow(1).MinWidth(0).Gap(2).AlignItems(ui.Center).Children(func() {
				ui.Spacer(c)
			})

			a.toolbarTitle(c, narrow)

			ui.Row(c).Grow(1).MinWidth(0).Gap(2).Justify(ui.End).AlignItems(ui.Center).Children(func() {
				// The site's page is a second way into the same work, so its
				// control sits beside the title rather than in the menu: the
				// browser window a search left behind must be reachable again.
				//
				// The shelf has no such control: nothing is open there, and a
				// button that opens the site's front page before the person has
				// asked for a book is a second way to start that the page below
				// already offers.
				if a.panel != nil && a.screenName() != "shelf" {
					label := "浏览器"
					open := a.browserOpen()
					if open {
						label = "收起浏览器"
					}
					a.toolbarIconButton(c, iconGlobe, label, textSoft, open,
						func() {
							if open {
								a.panel.HideBrowser()
								return
							}
							a.panel.ShowBrowser()
						})
				}
				a.toolbarIconButton(c, iconHistory, "历史", textSoft, false, a.openHistory)
				if a.footerHasMenu() && !a.sheetOpen() {
					a.moreMenu(c)
				}
			})
		})
	})
}

// backAvailable reports whether there is a screen behind this one.
func (a *app) backAvailable() bool {
	s := a.session
	return s.Catalog() != nil || len(s.Hits()) > 0 || a.session.WantsPanel()
}

// goBack returns to the empty library, leaving the run alone: a download that
// is in flight keeps going, and its outcome is on the shelf when it is done.
func (a *app) goBack() {
	a.session.Back()
	a.resetBookView()
}

// resetBookView clears the window state that belongs to one book's screen:
// its edit mode, its scroll position and any AI review marks.
func (a *app) resetBookView() {
	a.chapterEditing = false
	a.chapterScope = chapterListAll
	a.readerOpen = false
	a.readerOrder = 0
	a.chapterState = ui.ListState{}
	a.aiSuggestions = nil
	a.aiNoticed = false
	a.aiError = ""
}

// toolbarTitle is the window's subject: the book's name and the line that says
// where it came from.
//
// The name and its line sit side by side, in the bar's middle: they are one
// statement about one book, and stacking them made the bar two lines tall for
// two short facts that fit together. The middle of the bar is what holds them
// centred, whatever the controls at either end are.
func (a *app) toolbarTitle(c *ui.Context, narrow bool) {
	title, subtitle := a.screenTitle()
	if narrow {
		subtitle = ""
	}
	if title == "" && subtitle == "" {
		// Nothing to name: the bar is the drag area and the controls at its
		// right, and an empty column would only push the title off centre.
		ui.Spacer(c).Grow(1)
		return
	}

	ui.Row(c).Grow(1).MinWidth(0).Gap(10).AlignItems(ui.Center).
		Justify(ui.Center).Children(func() {
		if title != "" {
			ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(textMain).
				MaxLines(1).Tooltip(title)
		}
		if subtitle != "" {
			ui.Text(c, subtitle).FontSize(12).TextColor(textSoft).MaxLines(1)
		}
	})
}

// seal is the app's mark: one vermilion tile with the J, at the size the place
// calls for.
func (a *app) seal(c *ui.Context, size float32) {
	ui.Column(c).Size(size, size).Radius(size / 4).Shrink(0).Background(seal).
		AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		ui.Text(c, "J").FontSize(size * 0.54).FontWeight(600).TextColor(accentInk)
	})
}

// sheetOpen reports whether any modal sheet is up.
func (a *app) sheetOpen() bool {
	return a.showExport || a.showHistory || a.pendingStop || a.pendingDelete ||
		a.showSettings || a.readerOpen
}

// screenTitle names what the window is showing: the book, the search, or the
// empty library.
//
// It never names the site's page, even while the browser window is up: that
// window has its own title bar, and this window's subject stays the work it
// shows beside it.
func (a *app) screenTitle() (title, subtitle string) {
	s := a.session
	switch {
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
		// The library has no subject in its own bar at all: the page below is
		// the app, and a bar that named it again made the window announce the
		// same thing twice. Only a book's name and a search's subject belong
		// here.
		return "", ""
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

// toolbarControl is the look of a control in the window's toolbar: one drawn
// icon on a tint while it is active or under the pointer, with its name
// following the pointer rather than sitting on the bar. Three controls of two
// widths, one of them carrying a word, read as three unrelated things; one
// square of icon each reads as the one set they are.
//
// The label is still the control's accessible name, so the drawing is the only
// thing that is gone.
func (a *app) toolbarControl(c *ui.Context, icon *ui.SVG, label string, color ui.Color, active bool) ui.Element {
	b := ui.Button(c, "").Label(label).FontSize(12).Height(28).Width(28).Padding(0).Radius(6).
		Background(ui.Transparent).Border(0, ui.Transparent).Tooltip(label)
	if active {
		b.Background(selection)
		color = accentText
		if b.Hovered() {
			b.Background(selectionStrong)
		}
	} else if b.Hovered() {
		b.Background(fill)
	}
	b.Transition(hoverTransition)
	b.Children(func() {
		ui.Icon(c, icon).Size(14, 14).TextColor(color)
	})
	return b
}

// toolbarIconButton is a toolbar control that does one thing when pressed. It
// is a real button, so it takes the keyboard focus and assistive technology
// finds it.
func (a *app) toolbarIconButton(c *ui.Context, icon *ui.SVG, label string, color ui.Color, active bool, action func()) {
	if a.toolbarControl(c, icon, label, color, active).Clicked() {
		action()
	}
}

// screenTransition is how one screen gives way to the next: it comes up a
// little and fades in, and the one it replaces fades away without moving, so
// two screens never slide past each other in opposite directions and read as a
// carousel the app does not have.
var screenTransition = ui.ElementTransition{
	Animation: &ui.Snappy,
	Enter:     &ui.Motion{Y: 10},
	Exit:      &ui.Motion{Y: -6, Opacity: 0},
	// The screen going leaves in a tenth of a second, not over a spring's
	// whole settle: with AfterExits, the incoming screen waits for it, and a
	// slow exit is a pause with nothing on screen rather than a handover.
	ExitDuration: 110 * time.Millisecond,
	// One at a time: a screen that stayed while the next came in over it read
	// as two states of the app at once, which is exactly what a workbench
	// must not show.
	AfterExits: true,
}

// hoverTransition warms a control's tint under the pointer over a frame or
// two. A fill that switched on read as a hard cut next to a page that moves,
// and the pointer crossing a table of rows flashed as a strobe.
var hoverTransition = ui.ElementTransition{Colors: true, Duration: 140 * time.Millisecond}

// sourceMenuTransition lets the source picker settle down from its trigger
// instead of snapping into place, and fades away a touch faster on close.
var sourceMenuTransition = ui.ElementTransition{
	Animation:    &ui.Snappy,
	Enter:        &ui.Motion{Opacity: 0, Y: -6, Scale: 0.96, Flip: true},
	Exit:         &ui.Motion{Opacity: 0, Scale: 0.98},
	ExitDuration: 110 * time.Millisecond,
}

// editControlTransition shows and hides the controls edit mode adds without
// moving the row: the slots they sit in stay in place, so the title and the
// time never jump when the pencil is pressed.
var editControlTransition = ui.ElementTransition{
	Duration:     160 * time.Millisecond,
	ExitDuration: 120 * time.Millisecond,
	Colors:       true,
	Enter:        &ui.Motion{Opacity: 0, Scale: 0.8},
	Exit:         &ui.Motion{Opacity: 0, Scale: 0.8},
}

// bookRowTransition is how one row of a list of books arrives, and how it
// answers the pointer: a short step up as it lands, each row a moment after
// the one above it, and then its tint warming rather than switching on.
//
// The stagger is capped at eight rows so that a list of twenty is readable
// within a fifth of a second, and the rows leave at once (ExitDelay), because
// a new search replaces the page rather than stacking a second one on it.
func bookRowTransition(i int) ui.ElementTransition {
	land := ui.Snappy
	land.Delay = time.Duration(min(i, 8)) * 18 * time.Millisecond
	return ui.ElementTransition{
		Animation: &land,
		Colors:    true,
		Enter:     &ui.Motion{Y: 6, Opacity: 1},
		ExitDelay: -1,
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
				// Keyed by which screen it is, so the window can tell one from
				// the next and move between them instead of cutting.
				ui.Column(c).Key(a.screenName()).Fill().Transition(screenTransition).
					Children(func() {
						switch {
						case a.session.Catalog() != nil:
							a.bookScreen(c)
						case a.session.Phase() == PhaseParsing || a.session.Phase() == PhaseSearching:
							a.waitScreen(c)
						case a.session.WantsPanel() && !a.browserOpen():
							a.browserScreen(c)
						case len(a.session.Hits()) > 0:
							a.resultsScreen(c)
						default:
							a.shelfScreen(c)
						}
					})
			})
		})
		// The footer carries the run's state and the actions that move it,
		// so the screen above never has to explain itself twice.
		a.footer(c)
	})
}

// screenName is which screen the window shows, as a key the transition can
// tell apart: two books are two screens, so opening another book moves rather
// than redrawing the same one in place.
func (a *app) screenName() string {
	s := a.session
	switch {
	case s.Catalog() != nil:
		return "book:" + s.Catalog().SourceURL
	case s.Phase() == PhaseParsing:
		return "wait:parsing"
	case s.Phase() == PhaseSearching:
		return "wait:searching"
	case s.WantsPanel() && !a.browserOpen():
		return "browser"
	case len(s.Hits()) > 0:
		return "results"
	}
	return "shelf"
}

// kicker is the small label over a screen, naming what the screen is.
func kicker(c *ui.Context, text string) {
	ui.Text(c, text).FontSize(12).FontWeight(500).TextColor(textSoft)
}

// screenTitleText is a screen's subject, set large enough to lead the page.
func screenTitleText(c *ui.Context, text string) {
	ui.Text(c, text).FontSize(30).FontWeight(600).TextColor(textMain).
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
		})

		ui.Box(c).Height(24).Shrink(0)
		a.startField(c, true)
		ui.Box(c).Height(10).Shrink(0)
		a.sourcePicker(c)

		// A run's failure belongs to the screen of that run: the shelf offers
		// the next book, and a red line about a download it does not show
		// reads as the empty page being at fault. A search's own answer is
		// another matter, and the field is where it was asked.
		if message := a.session.Message(); message != "" && a.session.Phase() != PhaseFailed {
			ui.Box(c).Height(14).Shrink(0)
			ui.Text(c, message).FontSize(12).TextColor(textSoft).
				TextAlign(ui.Center).MaxLines(3).LineHeight(1.5)
		}

		if len(records) == 0 {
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
	// The edge deepens under the pointer rather than snapping on, as the
	// field is the one control a person aims at.
	field.Transition(hoverTransition)
}

// startPlaceholder says what the field takes on this screen: no address while
// a book is open, because Enter would only reopen it.
func (a *app) startPlaceholder() string {
	if a.session.Catalog() != nil {
		return "粘贴目录页地址，或输入书名"
	}
	return "粘贴目录页地址，或输入书名"
}

// sourcePicker names the site the field searches on, and switches it. It sits
// under the field because it answers a question about the field: the same
// title means different books on different sites.
//
// A site without a search of its own is marked, so choosing it and finding
// that typing a title does nothing is not a surprise.
func (a *app) sourcePicker(c *ui.Context) {
	current := a.session.Source()
	ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
		ui.Text(c, "搜索源").FontSize(12).TextColor(textFaint)
		b := ui.Button(c, current.MenuName()).FontSize(12).Height(24).Padding(0, 8).Radius(12).
			Background(ui.Transparent).Border(0, ui.Transparent).TextColor(textSoft).
			Tooltip("换一个站点搜索")
		if b.Hovered() {
			b.Background(fill)
		}
		b.Transition(hoverTransition)
		// A caret says the name opens a menu; without it the line reads as
		// a statement of fact rather than a control.
		b.Children(func() {
			ui.Icon(c, iconChevron).Size(10, 10).TextColor(textFaint)
		})
		b.PopoverMenuButton(func(m *ui.Menu) {
			for _, source := range Sources {
				source := source
				item := m.Item(source.MenuName())
				item.Content(func(x ui.MenuItemContent) {
					ui.Row(x.Context).AlignItems(ui.Center).Gap(10).Grow(1).Children(func() {
						ui.Text(x.Context, source.MenuName()).FontSize(13).TextColor(x.Text).Grow(1)
						if source.SearchURL == nil {
							ui.Text(x.Context, "粘贴地址").FontSize(12).TextColor(x.Muted)
						}
						if source.Kind == current.Kind {
							ui.Icon(x.Context, iconCheck).Size(13, 13).TextColor(x.Text)
						}
					})
				})
				if item.Chosen() {
					a.session.ChooseSource(source.Kind)
				}
			}
		}, ui.PopoverMenuButtonOptions{
			At:   ui.AnchorBottomEnd,
			Self: ui.AnchorTopEnd,
			Panel: func(panel ui.Element) {
				panel.Background(contentBg).Border(1, separatorStrong).
					Radius(14).Padding(6).MinWidth(176).
					Shadow(0, 12, 32, -10, ui.RGBA(0, 0, 0, 0.20)).
					Transition(sourceMenuTransition)
			},
			Item: func(item ui.Element) {
				item.Padding(6, 10).Radius(8).Transition(hoverTransition)
			},
		})
	})
}

// shelfList is the downloaded books, as rows of the same table the run's log
// uses: the library and the work are one table, drawn the same way.
func (a *app) shelfList(c *ui.Context, records []HistorySummary) {
	ui.Column(c).Grow(1).MinHeight(0).Gap(0).Children(func() {
		ui.Row(c).Height(28).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "最近下载").FontSize(12).FontWeight(600).
				LetterSpacing(1.2).TextColor(textFaint).Grow(1)
			ui.Textf(c, "%d 本", len(records)).FontSize(12).TextColor(textFaint).
				FontFeatures("tnum")
		})
		ui.Box(c).Height(1).Shrink(0).Background(separator)

		ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).Children(func() {
				for i, record := range records {
					record := record
					// A record the run did not finish opens where it stopped:
					// the person's next step on it is to carry on, and the
					// history sheet is where they go for anything else.
					row := clickableRow(ui.Row(c).Height(44).Padding(0, 10).Gap(10).
						AlignItems(ui.Center), record.Title, func() { a.openRecord(record) })
					if row.Hovered() {
						row.Background(fill)
					}
					row.Transition(bookRowTransition(i))
					row.Children(func() {
						ui.Text(c, record.Title).FontSize(13).TextColor(textMain).
							Grow(1).MaxLines(1)
						if record.CanResume() {
							ui.Textf(c, "%d / %d", record.ReadChapters, record.TotalChapters).
								FontSize(12).TextColor(accentText).FontFeatures("tnum")
							ui.Text(c, "继续").FontSize(12).TextColor(accentText)
						} else {
							ui.Text(c, completeLabelFor(record.Downloaded, record.TotalChapters, record.Format)).
								FontSize(12).TextColor(textFaint).FontFeatures("tnum")
						}
						ui.Text(c, record.UpdatedAt.Format("01-02")).
							FontSize(12).TextColor(textFaint).FontFeatures("tnum")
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
			kicker(c, a.phaseKicker())
			ui.Box(c).Height(12).Shrink(0)
			ui.Text(c, a.session.Message()).FontSize(14).TextColor(textSoft).
				TextAlign(ui.Center).MaxLines(3).LineHeight(1.6)
			if a.session.WantsPanel() {
				ui.Box(c).Height(10).Shrink(0)
				ui.Text(c, "站点要验证时，在浏览器窗口里完成。").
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
		return "搜索中"
	case PhaseParsing:
		return "读取目录"
	case PhaseBuilding:
		return "生成 EPUB"
	}
	return "处理中"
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
		ui.Box(c).Height(10).Shrink(0)
		a.sourcePicker(c)
		ui.Box(c).Height(12).Shrink(0)

		ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).Children(func() {
				for i, hit := range hits {
					hit := hit
					row := clickableRow(ui.Row(c).Height(48).Padding(0, 10).Gap(10).
						AlignItems(ui.Center), "打开 "+hit.Title, func() { a.session.pickHit(hit) })
					if row.Hovered() {
						row.Background(fill)
					}
					row.Transition(bookRowTransition(i))
					row.Children(func() {
						ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
							ui.Text(c, hit.Title).FontSize(13).TextColor(textMain).MaxLines(1)
							if namesAuthor(hit.Author) {
								ui.Text(c, hit.Author).FontSize(12).TextColor(textFaint).MaxLines(1)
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

		// One hairline separates the instrument from what lies under it: the
		// chapter list once there are chapters to edit, otherwise the log.
		ui.Box(c).Height(1).Shrink(0).Background(separator)

		if len(a.session.Chapters()) > 0 {
			a.bookBody(c)
		} else {
			a.logTable(c)
		}
	})
}

// bookBody is the book's working area once chapters have landed: the one
// chapter list, where chapters are kept or left out, opened to read, and AI
// marks are read. It stays the same screen while a run is downloading or
// continuing, so resuming never swaps the page out from under the person.
func (a *app) bookBody(c *ui.Context) {
	list := a.chapterListModel()
	busy := a.session.Busy()

	ui.Row(c).Height(40).Shrink(0).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, "章节").FontSize(13).FontWeight(600).TextColor(textMain).Shrink(0)
		// The filter is only a different way to read the same list: both
		// choices share one quiet track, and it stays out of the way while
		// every chapter is in the export.
		if list.excludedCount > 0 || a.chapterScope == chapterListExcluded {
			scope := chapterScopeSwitch(c, &a.chapterScope, list.excludedCount)
			if scope.Changed() {
				a.chapterState = ui.ListState{}
				list = a.chapterListModel()
			}
		}
		ui.Spacer(c)
		ui.Textf(c, "导出 %d / %d 章", list.included, len(list.chapters)).FontSize(12).
			TextColor(textSoft).FontFeatures("tnum").Shrink(0)
		label, color := "编辑", textSoft
		if a.chapterEditing {
			label, color = "完成", accentText
		}
		edit := ui.Button(c, label).FontSize(12).Height(24).Padding(0, 9).Radius(6).
			Background(ui.Transparent).Border(0, ui.Transparent).TextColor(color).Disabled(busy)
		if edit.Hovered() {
			edit.Background(fill)
		}
		edit.Transition(hoverTransition)
		edit.OnClick(func() { a.chapterEditing = !a.chapterEditing })
	})

	a.chapterList(c, list)
}

// chapterScopeSwitch is the chapter list's filter: every chapter, or only
// the ones left out of the export. Both choices sit on one soft track so
// they read as a single control; the chosen one is a small white tab with
// the darker label. No border or shadow: it stays the weight of a quiet
// action beside the heading. Track.Changed reports a new choice.
func chapterScopeSwitch(c *ui.Context, scope *int, excludedCount int) ui.Element {
	parts := ui.SegmentedBase(c, scope, 2)
	parts.Track.AlignItems(ui.Center).Gap(2).Padding(2).Radius(8).
		Background(fill).Label("章节范围")
	parts.Track.Children(func() {
		labels := []string{"全部", fmt.Sprintf("已排除 %d", excludedCount)}
		for i, label := range labels {
			seg := parts.Segment(i)
			active := *scope == i
			seg.Height(22).Padding(0, 8).Radius(6).
				Background(ui.Transparent).Border(0, ui.Transparent).
				Transition(hoverTransition)
			color, weight := textSoft, 400
			switch {
			case active:
				seg.Background(contentBg)
				color, weight = textMain, 500
			case seg.Hovered():
				seg.Background(fill)
				color = textMain
			}
			seg.FontSize(12).TextColor(color)
			seg.Children(func() {
				ui.Text(c, label).FontSize(12).FontWeight(weight).TextColor(color).
					FontFeatures("tnum").MaxLines(1)
			})
		}
	})
	return parts.Track
}

// Which chapters the chapter list shows. Excluded means left out of the
// export, whether AI suggested it or the person unticked it.
const (
	chapterListAll = iota
	chapterListExcluded
)

// chapterListModel is one frame's view of the chapter list. The counts and
// the visible rows come from the same snapshot, so the header, the AI notice
// and the list cannot disagree about what is excluded.
type chapterListModel struct {
	chapters      []Chapter
	visible       []Chapter
	excluded      map[int]bool
	included      int
	excludedCount int
	// aiExcluded counts the AI suggestions that still point at an excluded
	// chapter in the list. Restoring one lowers the count.
	aiExcluded int
	suggested  map[int]aiSuggestion
	scope      int
}

// chapterListModel reads the chapter list for the current scope in one go.
func (a *app) chapterListModel() chapterListModel {
	chapters := a.session.Chapters()
	excluded := a.session.Excluded()
	suggested := make(map[int]aiSuggestion, len(a.aiSuggestions))
	for _, s := range a.aiSuggestions {
		suggested[s.Order] = s
	}
	model := chapterListModel{
		chapters:  chapters,
		excluded:  excluded,
		suggested: suggested,
		scope:     a.chapterScope,
	}
	present := make(map[int]bool, len(chapters))
	for _, chapter := range chapters {
		present[chapter.Order] = true
		leftOut := excluded[chapter.Order]
		if leftOut {
			model.excludedCount++
		} else {
			model.included++
		}
		if model.scope == chapterListAll || leftOut {
			model.visible = append(model.visible, chapter)
		}
	}
	for _, s := range a.aiSuggestions {
		if present[s.Order] && excluded[s.Order] {
			model.aiExcluded++
		}
	}
	return model
}

// chapterList is the book's chapters, in reading order: each row can be
// ticked in or out of the export, deleted while editing, and shows what the
// AI review said about it. It fills whatever height the header above leaves.
func (a *app) chapterList(c *ui.Context, list chapterListModel) {
	busy := a.session.Busy()

	if len(a.aiSuggestions) > 0 || a.aiNoticed {
		a.aiNoticeBar(c, list)
	}

	if list.scope == chapterListExcluded {
		if len(list.visible) == 0 {
			a.excludedChaptersEmpty(c)
			return
		}
		ui.Text(c, "这些章节不会写进导出文件，点开仍可阅读。").FontSize(12).TextColor(textSoft).Shrink(0)
		ui.Box(c).Height(6).Shrink(0)
	}

	ui.List(c, &a.chapterState, len(list.visible), func(i int) {
		chapter := list.visible[i]
		on := !list.excluded[chapter.Order]
		row := clickableRow(ui.Row(c).Padding(7, 0).Gap(10).AlignItems(ui.Center),
			"查看 "+chapter.Title, func() { a.openChapter(chapter.Order) })
		if row.Hovered() {
			row.Background(fill)
		}
		row.Transition(hoverTransition)
		row.Children(func() {
			// The tick lives in the gutter outside the chapter column: the
			// title starts on the same line as the 章节 heading, and the slot
			// stays in place so edit mode never shifts the row.
			ui.Box(c).Width(18).Height(18).Shrink(0).
				AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				if !a.chapterEditing {
					return
				}
				toggle := ui.Button(c, "").Label("导出 "+chapter.Title).
					Width(18).Height(18).Padding(0).Shrink(0).
					AlignItems(ui.Center).Justify(ui.Center).
					Background(ui.Transparent).Border(0, ui.Transparent).
					Role(ui.RoleCheckBox).Checked(on).Cursor(ui.CursorPointer).Disabled(busy).
					Transition(editControlTransition)
				if toggle.Clicked() {
					a.session.toggleChapter(chapter.Order)
				}
				toggle.Children(func() {
					box := ui.Box(c).Size(15, 15).Radius(4).Border(1.5, separatorStrong)
					if toggle.Hovered() && !busy {
						box.Border(1.5, accent)
					}
					if on {
						box.Background(accent).Border(1.5, accent)
						box.Children(func() {
							ui.Icon(c, iconTick).Size(11, 11).TextColor(accentInk)
						})
					}
				})
			})
			titleColor := textMain
			if !on {
				titleColor = textFaint
			}
			if s, ok := list.suggested[chapter.Order]; ok {
				detail := "AI 建议排除 · " + aiKindLabel(s.Kind)
				if s.Reason != "" {
					detail += " · " + s.Reason
				}
				ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
					ui.Text(c, chapter.Title).FontSize(12).TextColor(titleColor).
						MaxLines(1).Tooltip(chapter.Title)
					ui.Text(c, detail).FontSize(12).TextColor(warningText).
						MaxLines(1).Tooltip(detail)
				})
			} else {
				ui.Text(c, chapter.Title).FontSize(12).TextColor(titleColor).Grow(1).
					MaxLines(1).Tooltip(chapter.Title)
			}
			// Time sits at the content's right edge, and the delete action
			// lives in the right gutter after it, fading in with edit mode.
			ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
				took := chapterDuration(chapter)
				ui.Text(c, took).FontSize(12).TextColor(textFaint).Width(58).
					TextAlign(ui.End).FontFeatures("tnum").Shrink(0).
					Tooltip("下载耗时 " + took)
				ui.Box(c).Width(24).Height(24).Shrink(0).
					AlignItems(ui.Center).Justify(ui.Center).Children(func() {
					if !a.chapterEditing {
						return
					}
					remove := ui.Button(c, "").Label("删掉 "+chapter.Title).
						Width(24).Height(24).Padding(0).Radius(12).
						AlignItems(ui.Center).Justify(ui.Center).
						Background(fill).Border(0, ui.Transparent).
						Tooltip("删掉").Cursor(ui.CursorPointer).Disabled(busy).
						Transition(editControlTransition)
					color := textSoft
					if remove.Hovered() {
						remove.Background(ui.RGBA(206, 45, 50, 0.10))
						color = dangerText
					}
					remove.Children(func() {
						ui.Icon(c, iconTrash).Size(14, 14).TextColor(color)
					})
					if remove.Clicked() {
						a.session.removeChapter(chapter.Order)
					}
				})
			})
		})
	}).Margin(0, -28, 0, -28).Grow(1).MinHeight(0)
}

// excludedChaptersEmpty is what the excluded view says when every chapter is
// back in the export. The way back to the whole list is right there.
func (a *app) excludedChaptersEmpty(c *ui.Context) {
	ui.Column(c).Grow(1).MinHeight(0).AlignItems(ui.Center).Justify(ui.Center).Gap(6).Children(func() {
		ui.Text(c, "没有已排除的章节").FontSize(13).FontWeight(500).TextColor(textMain)
		ui.Text(c, "当前所有章节都会导出。").FontSize(12).TextColor(textSoft)
		all := ui.Button(c, "查看全部").FontSize(12).Height(26).Padding(0, 12).Radius(6).
			Background(ui.Transparent).Border(1, separatorStrong).TextColor(accentText)
		if all.Hovered() {
			all.Background(fill)
		}
		all.Transition(hoverTransition)
		all.OnClick(func() {
			a.chapterScope = chapterListAll
			a.chapterState = ui.ListState{}
		})
	})
}

// aiNoticeBar is the review's answer, in the chapter list itself: what it
// suggested, and the ways to inspect or undo it without leaving the page.
func (a *app) aiNoticeBar(c *ui.Context, list chapterListModel) {
	count := list.aiExcluded
	text := ""
	switch {
	case len(a.aiSuggestions) == 0:
		text = "AI 没有发现重复或非正文的章节。"
	case count == 0:
		text = "AI 建议排除的章节已全部恢复。"
	default:
		text = fmt.Sprintf("AI 建议排除 %d 章，已自动取消勾选，可直接改回。", count)
	}
	ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(8).Padding(7, 10).Radius(10).
		Background(fill).Children(func() {
		ui.Icon(c, iconSparkle).Size(13, 13).TextColor(accent).Shrink(0)
		ui.Text(c, text).FontSize(12).TextColor(textMain).Grow(1).MaxLines(2)
		quiet := func(label string, action func()) {
			b := ui.Button(c, label).FontSize(12).Height(24).Padding(0, 8).Radius(6).
				Background(ui.Transparent).Border(0, ui.Transparent).TextColor(textSoft)
			if b.Hovered() {
				b.Background(contentBg)
			}
			b.Transition(hoverTransition)
			b.OnClick(action)
		}
		if count > 0 {
			if list.scope != chapterListExcluded {
				quiet("查看已排除", func() {
					a.chapterScope = chapterListExcluded
					a.chapterState = ui.ListState{}
				})
			}
			quiet("全部恢复", a.restoreAISuggestions)
		}
		quiet("关闭", a.dismissAISuggestions)
	})
	ui.Box(c).Height(8).Shrink(0)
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
			// The count rolls up as chapters land, digit by digit, so a run
			// that is working reads as working even between two frames of the
			// log.
			ui.Text(c, itoa(snap.Completed)).FontSize(42).FontWeight(600).
				TextColor(textMain).FontFeatures("tnum").LetterSpacing(-1).
				ContentTransition(ui.ContentTransition{Numeric: true})
			ui.Textf(c, "/ %d 章", snap.Total).FontSize(15).TextColor(textSoft).
				FontFeatures("tnum")
		}
		percent := func() {
			ui.Textf(c, "%.2f%%", pct).FontSize(38).FontWeight(600).
				TextColor(accent).FontFeatures("tnum").LetterSpacing(-1).
				ContentTransition(ui.ContentTransition{Numeric: true})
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
		// The bar glides to the new fraction instead of snapping: a chapter
		// that lands every few seconds would otherwise show as a step, and a
		// step reads as a stall followed by a jump.
		a.progressBar(c, snap.Fraction(), barColor)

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
				ui.Text(c, "当前："+current).FontSize(12).TextColor(textSoft).
					Grow(1).MaxLines(1)
				if pace := a.paceLabel(snap); pace != "" {
					ui.Text(c, "速度："+pace).FontSize(12).TextColor(textSoft).
						FontFeatures("tnum").Shrink(0)
				}
				if eta := a.etaLabel(snap); eta != "" {
					ui.Text(c, "剩余："+eta).FontSize(12).TextColor(textSoft).
						FontFeatures("tnum").Shrink(0)
				}
			default:
				ui.Text(c, a.session.Message()).FontSize(12).TextColor(textSoft).
					Grow(1).MaxLines(1)
			}
		})
	})
}

// progressBar is the run's one bar: its track on the paper, its fill in the
// run's own colour, and its width on a spring so that a chapter landing reads
// as the bar moving rather than as the bar being redrawn somewhere else.
func (a *app) progressBar(c *ui.Context, fraction float64, color ui.Color) {
	bar := ui.Box(c).Height(6).Radius(3).Background(progressBg).Clip()
	width := bar.AnimateTo("fill", float32(fraction), ui.Animation{
		Spring: ui.SpringOptions{Duration: 380 * time.Millisecond, Bounce: 0},
	})
	bar.Transition(ui.ElementTransition{Colors: true, Duration: 220 * time.Millisecond})
	bar.Children(func() {
		// Grow(1) on a width that the spring sets: the fill keeps its own
		// box, and only its width is animated, so the rounded ends stay right
		// at every point on the way.
		ui.Box(c).WidthPercent(width * 100).Height(6).Background(color).Radius(3)
	})
	// Assistive technology reads the bar as the progress it is, whatever the
	// spring is doing on the way.
	bar.Role(ui.RoleProgress).Label("下载进度").
		Range(0, 1, fraction)
}

// runKicker names the run in the machine's own voice, in the same small caps
// as the screens around it.
func (a *app) runKicker() string {
	switch a.session.Phase() {
	case PhaseDownloading:
		return "正在下载 EPUB"
	case PhasePaused:
		return "已暂停"
	case PhaseFailed:
		return "下载中断"
	case PhaseFinished:
		return "已导出"
	case PhaseStopped:
		return "已停止"
	case PhaseBuilding:
		return "正在生成 EPUB"
	}
	return "准备就绪"
}

// catalogHead is the book before the first chapter: its name, its author and
// what it holds, in the same measure the metric uses.
func (a *app) catalogHead(c *ui.Context, catalog *BookCatalog) {
	ui.Column(c).Shrink(0).Padding(24, 0, 18, 0).Gap(0).Children(func() {
		kicker(c, "目录已就绪")
		ui.Box(c).Height(12).Shrink(0)
		ui.Row(c).AlignItems(ui.Baseline).Gap(8).Children(func() {
			ui.Text(c, itoa(len(catalog.Chapters))).FontSize(42).FontWeight(600).
				TextColor(textMain).FontFeatures("tnum").LetterSpacing(-1).
				ContentTransition(ui.ContentTransition{Numeric: true})
			ui.Text(c, "章待下载").FontSize(15).TextColor(textSoft)
			ui.Spacer(c)
			if has := len(a.session.Chapters()); has > 0 {
				ui.Textf(c, "已保存 %d 章", has).FontSize(13).TextColor(textSoft).
					FontFeatures("tnum")
			}
		})
		ui.Box(c).Height(12).Shrink(0)
		if latest := latestChapterTitle(catalog.Chapters); latest != "" {
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, "最新一章").FontSize(12).TextColor(textSoft).Shrink(0)
				ui.Text(c, latest).FontSize(12).TextColor(textMain).Grow(1).
					MaxLines(1).Tooltip(latest)
			})
		} else {
			ui.Text(c, a.session.Message()).FontSize(12).TextColor(textSoft).
				MaxLines(2).LineHeight(1.5)
		}
	})
}

// latestChapterTitle is the title of the book's newest chapter: the last one
// in its table of contents.
func latestChapterTitle(chapters []ChapterRef) string {
	if len(chapters) == 0 {
		return ""
	}
	latest := chapters[0]
	for _, chapter := range chapters[1:] {
		if chapter.Order >= latest.Order {
			latest = chapter
		}
	}
	return latest.Title
}

// browserOpen reports whether the site's page is on screen in its own window.
//
// The page is not part of this window any more: it is a separate browser the
// person opens, moves beside the app or puts away, and the app's screen stays
// the work while it does. What this window keeps is the way back to it.
func (a *app) browserOpen() bool {
	if p, ok := a.panel.(interface{ BrowserVisible() bool }); ok {
		return p.BrowserVisible()
	}
	return false
}

// browserState is the page's state, or an empty one when the app has no
// browser at all.
func (a *app) browserState() PanelState {
	if a.panel == nil {
		return PanelState{}
	}
	return a.panel.State()
}

// browserScreen is what the app's window says while the site's page is open in
// another window: which page, whether it needs the person, how to put it away
// and how to read it.
//
// It is a status, not a copy of the browser: two pages of the same site, one in
// each window, would be two browsers holding two sets of cookies, and the check
// the person passed in one would not count in the other.
func (a *app) browserScreen(c *ui.Context) {
	state := a.browserState()

	ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Padding(40, 32, 40, 32).Children(func() {
		ui.Column(c).AlignItems(ui.Center).Gap(0).Children(func() {
			ui.Column(c).Size(44, 44).Radius(12).Background(fill).Shrink(0).
				AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Icon(c, iconGlobe).Size(20, 20).TextColor(textSoft)
			})
			ui.Box(c).Height(20).Shrink(0)
			kicker(c, "浏览器")
			ui.Box(c).Height(12).Shrink(0)
			title := state.Title
			if title == "" {
				title = "站点页面在浏览器窗口里"
			}
			ui.Text(c, title).FontSize(17).FontWeight(600).TextColor(textMain).
				TextAlign(ui.Center).MaxLines(2).Tooltip(title)
			ui.Box(c).Height(10).Shrink(0)
			ui.Text(c, "在浏览器窗口里找到这本书并打开完整目录，然后回来读取它。").
				FontSize(13).TextColor(textSoft).TextAlign(ui.Center).
				MaxLines(3).LineHeight(1.6)

			if status := a.pageNotice(state); status != "" {
				ui.Box(c).Height(14).Shrink(0)
				ui.Text(c, status).FontSize(12).TextColor(a.pageNoticeColor(state)).
					TextAlign(ui.Center).MaxLines(2)
			}

			ui.Box(c).Height(24).Shrink(0)
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				// The actions of this screen are drawings like the footer's:
				// this page and the one under the window are one app, and a
				// row of words here made it look like another.
				iconButton(c, iconGlobe, "显示浏览器", accent, a.panel.ShowBrowser)
				if state.Loaded && a.session.CanReadPanelPage() {
					iconButton(c, iconCatalog, "读取当前页面", textSoft, a.session.ReadPanelPage)
				}
			})
		})
	})
}

// pageNotice is what the screen says under the page's name: the site's demand
// while it is waiting for a person, and nothing while it is fine.
func (a *app) pageNotice(state PanelState) string {
	if state.Manual {
		return "站点需要验证：在浏览器窗口里完成验证后，回来读取目录。"
	}
	if state.LastError != "" {
		return firstLine(state.LastError)
	}
	if state.Loading {
		return "页面正在加载。"
	}
	return ""
}

func (a *app) pageNoticeColor(state PanelState) ui.Color {
	if state.LastError != "" {
		return dangerText
	}
	if state.Manual {
		return warningText
	}
	return textSoft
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
	// A page on its way says so with a spinner beside the title, not a word:
	// see panelLoading.
	return ""
}

// panelLoading reports whether the page is on its way, which the browser
// window shows as a spinner: a word that says "loading" beside a page that is
// visibly blank adds nothing, and a turning mark reads at a glance.
func panelLoading(state PanelState) bool {
	return state.LastError == "" && !state.Manual && state.Loading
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
			ui.Text(c, "时间").FontSize(12).TextColor(textFaint).Width(56).Shrink(0)
			ui.Text(c, "章节").FontSize(12).TextColor(textFaint).Grow(1)
			ui.Text(c, "耗时").FontSize(12).TextColor(textFaint).Width(56).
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
	// Newest first: the chapter that just landed is what a person looks at,
	// and it is read from the top of the tape rather than hunted for at its
	// foot, below three hundred rows that are already history.
	ui.List(c, &a.logState, len(lines), func(i int) {
		a.logRow(c, lines[len(lines)-1-i])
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

	ui.Row(c).Height(logRowH).Gap(9).AlignItems(ui.Center).
		// A row arrives as it is written, from just below its place, so the
		// tape reads as growing rather than as a line appearing in it.
		Transition(logRowTransition).Children(func() {
		ui.Icon(c, icon).Size(12, 12).TextColor(markColor).Shrink(0)
		ui.Text(c, line.At.Format("15:04:05")).FontSize(12).
			TextColor(textFaint).Width(56).FontFeatures("tnum").Shrink(0)
		ui.Text(c, text).FontSize(12).TextColor(textColor).Grow(1).MaxLines(1)
		if line.Detail != "" {
			ui.Text(c, line.Detail).FontSize(12).TextColor(textFaint).MaxLines(1).Shrink(0)
		}
		if line.Took > 0 {
			ui.Text(c, shortDuration(line.Took)).FontSize(12).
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
	b := a.toolbarControl(c, iconMore, "更多", textSoft, false)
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
		if s.phase == PhaseFinished && s.Catalog() != nil {
			if m.Item("重新下载").Chosen() {
				s.Redownload()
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
		if s.RecordID() != "" && s.phase != PhaseBuilding {
			m.Separator()
			if m.Item("删除下载记录").Danger().Chosen() {
				a.pendingDeleteCurrent = true
				a.pendingDelete = true
			}
		}
	}, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
}

// footer is the window's status bar: what the run needs from a person, and the
// two actions that move it. A rate limit is the one thing that gets a full
// sentence, because it is the one thing that makes a download look stuck.
//
// It exists only when it has something to say or do. A bar holding one legal
// notice, with a rule above it and nothing else, read as a stray strip under
// the page.
func (a *app) footer(c *ui.Context) {
	s := a.session
	if a.sheetOpen() {
		// A sheet owns the next action; a second filled button behind it
		// makes the overlay look optional.
		return
	}
	if !a.footerNeeded() {
		return
	}

	ui.Column(c).Shrink(0).Children(func() {
		ui.Box(c).Height(1).Shrink(0).Background(fieldBorder)
		ui.Row(c).Height(footerHeight).Padding(0, 20).Gap(12).AlignItems(ui.Center).
			Children(func() {
				// The way back sits at the window's own corner, under the
				// content it goes back from: beside the title it was a control
				// in the middle of the bar, and the bar's one job is to say
				// which book this is.
				if a.backAvailable() {
					iconButton(c, iconBack, "返回", textSoft, a.goBack)
				}
				a.footerStatus(c)

				ui.Spacer(c)

				// Every secondary action here is the same 28pt icon with its
				// name only while the pointer is on it: a footer of words
				// beside a footer of icons read as two toolbars, and the words
				// then competed with the one filled button for attention.
				// A run that stopped on a chapter offers both ways past it:
				// read it again, or leave it and go on. The retry comes first
				// because the chapter is usually there on the second try, and
				// skipping it is the choice that loses something.
				if s.CanSkip() {
					iconButton(c, iconRetry, "重试当前章", textSoft, s.resumeDownload)
					iconButton(c, iconSkip, "跳过当前章", textSoft, s.skipChapter)
				}
				switch {
				case s.CanPause():
					iconButton(c, iconPause, "暂停", textSoft, s.pauseDownload)
					iconButton(c, iconStop, "停止下载", textSoft, a.askStop)
				case s.CanResume():
					iconButton(c, iconStop, "停止下载", textSoft, a.askStop)
					iconButton(c, iconPlay, "继续下载", accent, s.resumeDownload)
				case s.CanStart():
					iconButton(c, iconPlay, "开始下载", accent, s.startDownload)
				case s.phase == PhaseFinished && len(s.Chapters()) > 0:
					aiColor := textSoft
					if a.aiBusy {
						aiColor = accent
					}
					iconButton(c, iconSparkle, a.aiActionLabel(), aiColor, a.startAIScreen)
					iconButton(c, iconRetry, "重新下载", textSoft, s.Redownload)
					iconButton(c, iconFolder, "打开文件夹", textSoft, a.revealSaved)
					iconButton(c, iconExport, "再导出一份", accent, a.openExportDialog)
				case s.CanExport():
					aiColor := textSoft
					if a.aiBusy {
						aiColor = accent
					}
					iconButton(c, iconSparkle, a.aiActionLabel(), aiColor, a.startAIScreen)
					iconButton(c, iconExport, "导出已下载", textSoft, a.openExportDialog)
					if s.CanStart() {
						iconButton(c, iconPlay, "开始下载", accent, s.startDownload)
					}
				}
			})
	})
}

// footerNeeded reports whether the footer has anything to say or do. The
// library is the one screen with nothing of its own to say: its page already
// offers the way to start, so a bar under it would only carry a rule.
func (a *app) footerNeeded() bool {
	s := a.session
	if a.screenName() == "shelf" {
		return false
	}
	if a.backAvailable() {
		return true
	}
	if len(s.Chapters()) > 0 || s.CanSkip() {
		return true
	}
	if s.WaitLeft() > 0 || s.AutoResumeLeft() > 0 {
		return true
	}
	switch s.phase {
	case PhaseIdle:
		return false
	case PhaseCatalogReady:
		// The head above the log says the count; the footer's action is what
		// matters here, and it is drawn below when there is one.
		return s.CanStart() || s.CanExport()
	}
	return true
}

// footerStatus is the sentence at the leading edge: the run's warning, or how
// it ended, or what the window is waiting for.
//
// A run in progress says nothing here: the instrument above it already counts
// the chapters in the one place a number belongs, and repeating the count in
// the corner made the footer read as a second, smaller report of the same run.
func (a *app) footerStatus(c *ui.Context) {
	s := a.session

	if a.aiBusy {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, iconSparkle).Size(13, 13).TextColor(accent).Shrink(0)
			ui.Textf(c, "AI 整理中 %d/%d。", a.aiDone, a.aiTotal).FontSize(12).
				TextColor(textSoft).FontFeatures("tnum")
		})
		return
	}
	if a.aiError != "" {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, iconError).Size(13, 13).TextColor(dangerText).Shrink(0)
			ui.Text(c, a.aiError).FontSize(12).TextColor(dangerText).MaxLines(1)
		})
		return
	}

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
		// The library has no footer at all (see footerNeeded), so there is
		// nothing to say here.
		return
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
	case PhaseDownloading, PhaseBuilding:
		// The instrument above is the report: its own count, its own pace and
		// its own chapter. Nothing in the corner repeats it.
		return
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

// iconButton is the footer's icon-only action: the same 16pt drawing on the
// same tint, with its name following the pointer. A footer of words next to a
// toolbar of icons read as two different windows.
func iconButton(c *ui.Context, icon *ui.SVG, label string, color ui.Color, action func()) {
	b := ui.Button(c, "").Label(label).Height(28).Width(28).Padding(0).Radius(7).
		Shrink(0).Background(ui.Transparent).Border(0, ui.Transparent).Tooltip(label)
	if b.Hovered() {
		b.Background(fill)
	}
	b.Transition(hoverTransition)
	b.Children(func() {
		ui.Icon(c, icon).Size(14, 14).TextColor(color)
	})
	if b.Clicked() {
		action()
	}
}

// askStop raises the stop confirmation, which says what stopping keeps.
func (a *app) askStop() {
	a.pendingStop = true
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
	for _, prefix := range []string{"EPUB 已导出：", "EPUB 已导出:", "TXT 已导出：", "TXT 已导出:"} {
		detail = strings.TrimPrefix(detail, prefix)
	}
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

// card lays a dialog out as a card in the middle of the window over a dimmed
// backdrop, which is what a window of this app's kind does with a panel of
// reading: a sheet hanging under the toolbar reads as part of the chrome until
// it is long, and a long one then hangs over the page like a dropped blind.
//
// The shadow falls all round, because a card is attached to nothing.
//
// The card is the window's own paper, not a white sheet laid over it: a white
// panel under a neutral scrim turned the ground behind it cold, and the card
// then belonged to no surface in the window. Standing the card on `ground` and
// dimming with a warm brown keeps the whole window on one paper while the
// border and the deeper shadow still lift the panel off it.
func (a *app) card(c *ui.Context, open *bool, width float32, fn func()) {
	ui.DialogBase(c, open, func(backdrop, card ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.12)).
			Justify(ui.Center).AlignItems(ui.Center).Padding(32).
			Transition(backdropTransition)
		card.Transition(cardTransition)
		card.Background(ground).Padding(22, 22, 18, 22).Radius(16).
			Border(1, separatorStrong).
			Shadow(0, 20, 46, -14, ui.RGBA(0, 0, 0, 0.18))
		ui.Column(c).Width(width).Children(fn)
	})
}

// alert lays a confirmation out as macOS asks one: a small rounded card in the
// middle of the window over a dimmed backdrop, with the title, what happens,
// and the buttons in the order Cancel then the action.
//
// It is not a sheet: a sheet is attached to the toolbar and is for work with
// several fields, while this is one question with one answer, and drawing it as
// a slab under the toolbar made a question look like a panel.
//
// It shares the card's paper and scrim, because a question and a panel are the
// same kind of thing floating over the window, and one of each in two
// materials read as two different apps.
func (a *app) alert(c *ui.Context, open *bool, title, message string, buttons func()) {
	ui.DialogBase(c, open, func(backdrop, card ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.12)).
			Justify(ui.Center).AlignItems(ui.Center).Padding(40).
			Transition(backdropTransition)
		// A question comes forward from just behind the window's surface, as a
		// system alert does, and the dimming under it comes with it.
		card.Transition(cardTransition)
		card.Background(ground).Padding(22, 24, 20, 24).Radius(16).
			Border(1, separatorStrong).
			Shadow(0, 20, 46, -14, ui.RGBA(0, 0, 0, 0.18))
		ui.Column(c).Width(360).Gap(0).Children(func() {
			ui.Text(c, title).FontSize(14).FontWeight(600).TextColor(textMain).MaxLines(2)
			if message != "" {
				ui.Box(c).Height(6).Shrink(0)
				ui.Text(c, message).FontSize(12).TextColor(textSoft).LineHeight(1.5).MaxLines(4)
			}
			ui.Box(c).Height(18).Shrink(0)
			ui.Row(c).Gap(4).Justify(ui.End).AlignItems(ui.Center).Children(buttons)
		})
	})
}

// alertButton is one answer to an alert: a word, taking the accent when it is
// the one the question is asking for, and the danger tone when it destroys
// something.
func alertButton(c *ui.Context, label string, tone ui.Color, filled bool, action func()) {
	if filled {
		ui.PrimaryButton(c, label).FontSize(12).Height(30).Padding(0, 16).Radius(15).
			Shrink(0).OnClick(action)
		return
	}
	b := ui.Button(c, label).FontSize(12).Height(30).Padding(0, 14).Radius(8).
		Shrink(0).Background(ui.Transparent).Border(0, ui.Transparent).TextColor(tone)
	if b.Hovered() {
		b.Background(fill)
	}
	b.Transition(hoverTransition)
	b.OnClick(action)
}

// logRowTransition is how a line of the run's record arrives and goes: it
// drops in from just above its place, since the newest line is the top of the
// tape, so a run reads as one line joining it rather than a row appearing
// under the rows above.
var logRowTransition = ui.ElementTransition{
	Animation: &ui.Snappy,
	Enter:     &ui.Motion{Y: -6, Opacity: 0},
	Exit:      &ui.Motion{Opacity: 0},
}

// cardTransition and backdropTransition are how a dialog comes and goes: a
// question by a small scale and a fade from the middle, and the dimming under
// it by a fade alone.
var (
	cardTransition = ui.ElementTransition{
		Animation: &ui.Snappy,
		Enter:     &ui.Motion{Opacity: 0, Scale: 0.94},
		Exit:      &ui.Motion{Opacity: 0, Scale: 0.96},
	}
	backdropTransition = ui.ElementTransition{
		Duration: 180 * time.Millisecond,
		Enter:    &ui.Motion{Opacity: 0},
		Exit:     &ui.Motion{Opacity: 0},
	}
)

// sheetTitle is the one heading every dialog starts with.
func sheetTitle(c *ui.Context, title, subtitle string) {
	ui.Column(c).Gap(4).Children(func() {
		ui.Text(c, title).FontSize(15).FontWeight(600).TextColor(textMain)
		if subtitle != "" {
			ui.Text(c, subtitle).FontSize(12).TextColor(textSoft)
		}
	})
}

func fieldLabel(c *ui.Context, label string) ui.Element {
	return ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(textSoft)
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
			ui.Text(c, caption).FontSize(12).TextColor(textSidebar)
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
	formats := []string{FormatEPUB.Name(), FormatTXT.Name(), FormatAZW3.Name()}
	if a.exportFormatIndex < 0 || a.exportFormatIndex >= len(formats) {
		a.exportFormatIndex = 0
		for i, name := range formats {
			if name == a.exportFormat {
				a.exportFormatIndex = i
			}
		}
	}
	a.exportFormat = formats[a.exportFormatIndex]
	isTXT := a.exportFormat == FormatTXT.Name()
	note := "作者、首页说明和封面会写进 EPUB 的首页。"
	switch a.exportFormat {
	case FormatTXT.Name():
		note = "TXT 是一个纯文本文件：书名、作者在前，之后一章一章排下去。"
	case FormatAZW3.Name():
		note = "AZW3 给 Kindle：会用 Calibre 从 EPUB 转换，需要本机装有 Calibre。"
	}
	chapters := a.session.Chapters()
	excluded := a.session.Excluded()
	included := 0
	for _, chapter := range chapters {
		if !excluded[chapter.Order] {
			included++
		}
	}

	a.card(c, &a.showExport, 560, func() {
		ui.Column(c).Gap(16).Children(func() {
			sheetTitle(c, "导出设置", note)

			ui.Column(c).Gap(5).Children(func() {
				fieldLabel(c, "格式")
				ui.Segmented(c, &a.exportFormatIndex, formats...).Label("格式")
			})

			ui.Row(c).Gap(20).AlignItems(ui.Start).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(12).Children(func() {
					ui.Column(c).Gap(5).Children(func() {
						fieldLabel(c, "作者")
						ui.TextInput(c, &a.draft.Author).Placeholder("作者").PlaceholderColor(textSoft).
							FontSize(13).Height(32).Padding(0, 9).Radius(6).
							Background(contentBg).Border(1, separatorStrong)
					})

					// What follows describes the EPUB's title page: a text
					// file has no font to set and no cover to draw.
					if !isTXT {
						ui.Column(c).Gap(5).Children(func() {
							fieldLabel(c, "正文字体")
							fonts := make([]string, len(FontPresets))
							for i, preset := range FontPresets {
								fonts[i] = preset.DisplayName()
							}
							if a.exportFont == "" {
								a.exportFont = a.draft.BodyFont.DisplayName()
							}
							ui.Select(c, &a.exportFont, fonts).FontSize(13).Height(32).Radius(6).
								Background(contentBg).Border(1, separatorStrong)
						})

						ui.Column(c).Gap(5).Children(func() {
							fieldLabel(c, "首页说明")
							ui.TextInput(c, &a.draft.FrontText).Placeholder(defaultFrontPageBodyText).
								PlaceholderColor(textSoft).
								Multiline(true).MinHeight(76).FontSize(13).Padding(8, 9).
								Radius(6).Background(contentBg).Border(1, separatorStrong)
						})
					}

					ui.Checkbox(c, &a.draft.ShowSource, "在开头写明来源链接").FontSize(12)
				})

				if !isTXT {
					ui.Column(c).Width(120).Gap(8).Children(func() {
						fieldLabel(c, "封面")
						if a.coverPreview != nil {
							ui.Image(c, a.coverPreview).Size(120, 160).Radius(8).Border(1, separatorStrong)
						} else {
							typeCover(c, a.draft.Title, 120, 160, 44, separatorStrong, "未选择封面")
						}
						label := "选择封面"
						if len(a.draft.CoverImage) > 0 {
							label = "更换封面"
						}
						ui.Button(c, label).FontSize(12).Height(26).Radius(6).OnClick(a.importCover)
						if len(a.draft.CoverImage) > 0 {
							remove := ui.Button(c, "移除封面").FontSize(12).Height(26).Radius(6).
								Background(ui.Transparent).Border(0, ui.Transparent).TextColor(textSoft)
							if remove.Hovered() {
								remove.Background(fill)
							}
							remove.Transition(hoverTransition)
							remove.OnClick(a.removeCover)
						}
					})
				}
			})

			ui.Divider(c).Background(separator)

			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Textf(c, "将导出 %d 章", included).FontSize(12).
					TextColor(textSoft).FontFeatures("tnum")
				ui.Spacer(c)
				cancel := ui.Button(c, "取消").FontSize(12).Height(30).Padding(0, 12).Radius(8).
					Background(ui.Transparent).Border(0, ui.Transparent).TextColor(textMain)
				if cancel.Hovered() {
					cancel.Background(fill)
				}
				cancel.Transition(hoverTransition)
				cancel.OnClick(func() { a.showExport = false })
				ui.PrimaryButton(c, "导出 "+a.exportFormat).FontSize(12).Height(30).
					Padding(0, 14).Radius(15).OnClick(a.confirmExport)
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
	const width float32 = 680
	// The detail column is what the card is sized to: the list has a ceiling so
	// a long history scrolls instead of stretching the card down the window.
	// The ceiling leaves room for the title above and the footer below; a
	// taller list ran past the card's bottom edge and was cut there.
	const listMax float32 = 250
	rows := len(a.historyList)

	a.card(c, &a.showHistory, width, func() {
		ui.Column(c).Fill().Gap(14).Children(func() {
			sheetTitle(c, "下载历史", "选中一条记录，点「打开记录」回到那次下载。")

			ui.Row(c).Grow(1).MinHeight(0).Gap(16).AlignItems(ui.Stretch).Children(func() {
				// The records are a source list on their own quiet surface: the
				// empty space under the last row reads as part of the list
				// instead of a hole cut off by a hairline floating above the
				// footer.
				// The list has a ceiling of its own: a history long enough to
				// need one scrolls inside it, and the card stays the height of
				// the record it is showing.
				ui.Column(c).Width(196).MaxHeight(listMax).Shrink(0).AlignSelf(ui.Start).
					Padding(4).Gap(1).Background(fill).Radius(10).Clip().Children(func() {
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
						// A click switches the sheet to this record; opening
						// it is the footer's step, so moving through the
						// history never closes the sheet by accident.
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
						row.Transition(hoverTransition)
						row.Children(func() {
							titleColor, metaColor := textMain, textSoft
							if selected {
								titleColor, metaColor = accentText, textSoft
							}
							ui.Column(c).Gap(1).Grow(1).MinWidth(0).Children(func() {
								ui.Text(c, record.Title).FontSize(12).
									TextColor(titleColor).MaxLines(1)
								ui.Textf(c, "%s · %s", record.ProgressLabel(), record.UpdatedAt.Format("01-02")).
									FontSize(12).TextColor(metaColor).FontFeatures("tnum")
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
							ui.Textf(c, "%s · %s", completeLabelFor(summary.Downloaded, summary.TotalChapters, summary.Format),
								hostOf(summary.SourceURL)).FontSize(12).TextColor(textSoft).MaxLines(1)
						})
					})

					ui.Column(c).Gap(5).Children(func() {
						detailRow(c, "进度", summary.ProgressLabel())
						detailRow(c, "更新", summary.UpdatedAt.Format("2006-01-02 15:04"))
						detailRow(c, "创建", summary.CreatedAt.Format("2006-01-02 15:04"))
					})

					ui.Text(c, historyMessageFor(summary.Downloaded, summary.TotalChapters)).
						FontSize(12).LineHeight(1.6).TextColor(textSoft).MaxLines(2)
					if a.historyError != "" {
						ui.Text(c, a.historyError).FontSize(12).TextColor(dangerText)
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
				closeButton.Transition(hoverTransition)
				closeButton.OnClick(func() { a.showHistory = false })

				remove := ui.Button(c, "删除记录").FontSize(12).Height(28).Padding(0, 10).Radius(6).
					Background(ui.Transparent).Border(0, ui.Transparent).TextColor(dangerText).
					Disabled(a.selectedID == "")
				if remove.Hovered() {
					remove.Background(fill)
				}
				remove.Transition(hoverTransition)
				if remove.Clicked() {
					a.pendingDeleteCurrent = false
					a.pendingDelete = true
				}

				ui.Spacer(c)
				summary, ok := a.selectedSummary()
				// The record opens as the download it was: its progress, its
				// log and its chapters, ready to carry on or export. Exporting
				// is a step inside that screen, not the only thing a record is
				// good for.
				label := "打开记录"
				if ok && summary.CanResume() {
					label = "继续下载"
				}
				ui.PrimaryButton(c, label).FontSize(12).Height(28).Padding(0, 12).Radius(14).
					Disabled(!ok).OnClick(func() { a.openRecord(summary) })
			})
		})
	})
}

// completeLabelFor says how much of a book a record holds, and which file it
// becomes: a book exported as text says TXT, not EPUB.
func completeLabelFor(downloaded, total int, format ExportFormat) string {
	name := ParseExportFormat(string(format)).Name()
	if total > 0 && downloaded >= total {
		return "完整 " + name
	}
	return "部分 " + name
}

func historyMessageFor(downloaded, total int) string {
	switch {
	case downloaded == 0:
		return "这条记录还没有保存任何章节内容，因此暂时不能导出文件。"
	case total > 0 && downloaded < total:
		return "打开后可以接着下载、挑章节或导出，导出只包含已下载的章节。"
	}
	return "打开后可以挑章节或再次导出，也可以在原位置重新读一遍。"
}

func detailRow(c *ui.Context, title, value string) {
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).FontSize(12).TextColor(textSoft).Width(30)
		ui.Text(c, value).FontSize(12).TextColor(textMain).Grow(1).FontFeatures("tnum")
	})
}

func (a *app) stopAlert(c *ui.Context) {
	a.alert(c, &a.pendingStop,
		"停止并清空进度？",
		"已下载的章节会保留在下载历史里，当前进度会清空。",
		func() {
			alertButton(c, "取消", textMain, false, func() { a.pendingStop = false })
			alertButton(c, "停止并清空进度", dangerText, false, func() {
				a.session.stopDownload()
				a.pendingStop = false
			})
		})
}

func (a *app) deleteAlert(c *ui.Context) {
	message := "这会删除应用内保存的历史快照，不会删除你已经导出的本地 EPUB 文件。"
	if a.pendingDeleteCurrent {
		message = "当前下载会先停止，应用内保存的章节快照和下载记录会被删除；不会删除你已经导出的本地 EPUB 文件。"
	}
	a.alert(c, &a.pendingDelete,
		"删除这条下载记录？",
		message,
		func() {
			alertButton(c, "取消", textMain, false, func() {
				a.pendingDelete = false
				a.pendingDeleteCurrent = false
			})
			alertButton(c, "删除", dangerText, true, func() {
				if a.pendingDeleteCurrent {
					a.deleteCurrentHistory()
				} else {
					a.deleteHistory()
				}
				a.pendingDelete = false
				a.pendingDeleteCurrent = false
			})
		})
}
