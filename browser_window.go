package main

import (
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// browserWindow is the site's page in a window of its own: the one place a
// person works in the site instead of in the app.
//
// The page used to sit in the app's own window, where it took the whole body
// and turned the app into a browser whenever a site asked for a check. A
// separate window keeps the app's window as the work: the page is a tool the
// person opens, moves beside the app, or puts away, and a download keeps using
// it in the background.
//
// The window is made once, hidden, and reused: the site's cookies, the passed
// check and the fetched pages all belong to this one page, and a browser that
// was rebuilt for every check would lose them. Closing it hides it instead of
// destroying it, so the page survives until the app quits.
type browserWindow struct {
	win   *mygo.Window
	view  *mygo.WebView
	panel *browserPanel

	shown bool
	// quitting says the app is on its way out, so this window's close is the
	// quit's, not the person clicking it away.
	quitting bool
	// mu guards the callbacks and shown, which the app's goroutines reach
	// while the window draws on the main thread.
	mu sync.Mutex

	// onRead runs when the person asks to read the page they are looking at.
	onRead func()
	// onShow runs as the window comes forward or goes away, so the app's own
	// window can redraw what it says about the browser.
	onShow func()
	// state is read when the window draws: the page's title and status, and
	// whether reading it is possible now.
	state func() (PanelState, bool)
}

// newBrowserWindow builds the window around a panel's page, hidden.
//
// It is created hidden and only draws when the person opens it: the page has
// to exist from the start, because every search, catalog and chapter read goes
// through it, and a page that is not placed in a window loads nothing.
func newBrowserWindow(panel *browserPanel) *browserWindow {
	b := &browserWindow{panel: panel}
	// The window's own view draws its header and shows the page. It is a
	// closure over b, because the window has to exist before the page does and
	// before b.win is set.
	b.win = mygo.NewWindow(mygo.WindowOptions{
		Title:           "浏览器",
		Width:           1100,
		Height:          820,
		MinWidth:        720,
		MinHeight:       520,
		Hidden:          true,
		TitleBarStyle:   mygo.TitleBarHiddenInset,
		BackgroundColor: "#ffffff",
		Content:         ui.View(b.draw),
	})
	// Closing the browser puts it away rather than throwing the page, its
	// cookies and the site's passed check away with the window.
	b.win.OnClose(func(e *mygo.CloseEvent) {
		if b.letsCloseGo() {
			return
		}
		e.PreventDefault()
		b.Hide()
	})
	return b
}

// letsCloseGo reports whether this close is one the window must not intercept.
//
// A quit closes every window to get through them, and this one's close is how
// the page goes away when the person is done with it. Kept shut then, it
// cancelled the whole quit: the app's window was already gone, and the process
// stayed with no window to close and nothing on screen to say why.
//
// It reads the app's own note, because CloseEvent says nothing about the quit
// that caused it. OnBeforeQuit runs for both a quit the person asks for and one
// the system ends the session with, so both are covered.
func (b *browserWindow) letsCloseGo() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.quitting
}

// noteQuit tells the window that the app is quitting, so its close goes through.
func (b *browserWindow) noteQuit() {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.quitting = true
	b.mu.Unlock()
}

// start makes the page, once the app's own window has shown.
//
// The web view cannot be made while the app is still setting up: its engine
// starts with the first window that shows a page, and making it then kept the
// app's own window from ever appearing. Called a turn after Show, it costs the
// page nothing, since nothing has asked it for a page yet.
func (b *browserWindow) start() {
	if b == nil || b.win == nil || b.view != nil {
		return
	}
	// The browser does the app's reading, so its page must keep running while
	// the window is hidden: without this the web view slows a hidden page's
	// timers to once a second and may suspend it, which would stall a download
	// the person put the browser away during.
	view, err := b.win.NewWebView(mygo.WebViewOptions{
		BackgroundColor: "#ffffff",
		Page:            mygo.PageOptions{BackgroundThrottling: mygo.ThrottlingOff},
	})
	if err != nil {
		// Without a page there is nothing to show; the app still reads the
		// sites that answer plain HTTP.
		return
	}
	b.mu.Lock()
	b.view = view
	b.mu.Unlock()
	b.panel.attach(b, view)
}

// WebView is the native view the panel drives.
func (b *browserWindow) WebView() *mygo.WebView {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.view
}

// Show brings the page forward.
func (b *browserWindow) Show() {
	if b == nil || b.win == nil {
		return
	}
	b.mu.Lock()
	b.shown = true
	notify := b.onShow
	b.mu.Unlock()
	b.win.Show()
	b.win.Invalidate()
	if notify != nil {
		notify()
	}
}

// Hide puts the page away without losing it.
func (b *browserWindow) Hide() {
	if b == nil || b.win == nil {
		return
	}
	b.mu.Lock()
	b.shown = false
	notify := b.onShow
	b.mu.Unlock()
	b.win.Hide()
	if notify != nil {
		notify()
	}
}

// Visible reports whether the page is on screen.
func (b *browserWindow) Visible() bool {
	if b == nil || b.win == nil {
		return false
	}
	b.mu.Lock()
	shown := b.shown
	b.mu.Unlock()
	return shown && b.win.IsVisible()
}

// Invalidate asks the window to draw the page's new state.
func (b *browserWindow) Invalidate() {
	if b == nil || b.win == nil {
		return
	}
	b.win.Invalidate()
}

// read asks the app to read the page the person is looking at, and is what the
// window's one button does.
func (b *browserWindow) read() {
	b.mu.Lock()
	read := b.onRead
	b.mu.Unlock()
	if read != nil {
		read()
	}
}

// setRead installs what the window's read button does, what the window reads
// its page's state from, and what runs as it comes or goes.
func (b *browserWindow) setRead(read func(), state func() (PanelState, bool), onShow func()) {
	b.mu.Lock()
	b.onRead, b.state, b.onShow = read, state, onShow
	b.mu.Unlock()
}

// draw is the browser window's own view: a quiet header naming the page and
// the one action that turns it into a catalog, over the page itself.
func (b *browserWindow) draw(c *ui.Context) {
	c.SetTheme(theme)
	c.Root().Background(contentBg)

	var state PanelState
	canRead := false
	b.mu.Lock()
	stateOf := b.state
	view := b.view
	b.mu.Unlock()
	if stateOf != nil {
		state, canRead = stateOf()
	}

	bar := c.TitleBar()
	left := bar.Left
	if left < 12 {
		left = 12
	}

	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Height(toolbarHeight).Padding(0, 14, 0, left+8).Gap(8).
			AlignItems(ui.Center).DragWindow().Children(func() {
			ui.Icon(c, iconGlobe).Size(13, 13).TextColor(textFaint).Shrink(0)
			title := state.Title
			if title == "" {
				title = "浏览器"
			}
			ui.Text(c, title).FontSize(12).TextColor(textSoft).
				Grow(1).MinWidth(0).MaxLines(1).Tooltip(title)
			if status := panelStatus(state); status != "" {
				ui.Text(c, status).FontSize(11).TextColor(textFaint).MaxLines(1)
			}
			if canRead {
				tintedPill(c, "读取这个目录", b.read)
			}
		})
		ui.Box(c).Height(1).Shrink(0).Background(separator)
		ui.Column(c).Grow(1).MinHeight(0).Children(func() {
			if view == nil {
				ui.Column(c).Grow(1).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
					ui.Text(c, "浏览器会话不可用。").FontSize(13).TextColor(textSoft)
				})
				return
			}
			ui.WebView(c, view).Grow(1).MinHeight(0)
		})
	})
}
