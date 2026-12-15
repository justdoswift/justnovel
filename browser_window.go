package main

import (
	"errors"
	"log"
	"sync"
	"time"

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
	// err is why the window has no page, kept so it can be shown instead of a
	// blank sheet.
	err error
	// quitting says the app is on its way out, so this window's close is the
	// quit's, not the person clicking it away.
	quitting bool
	// making, when set, is the page being created right now: its channel is
	// closed once the attempt is over, and every other caller waits on it
	// instead of making a second page. One maker is what keeps the engine
	// from being asked twice at once, which froze the app.
	making chan struct{}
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
		BackgroundColor: groundHex,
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
//
// It may run on the main thread (the person pressing the browser button before
// the first page exists) and from the startup goroutine at the same time. Only
// one of them makes the view: a second one would make a second web view for
// the same window, and the first press of the button then waited on the engine
// with the main thread holding it, which froze the app.
func (b *browserWindow) start() {
	if b == nil || b.win == nil {
		return
	}
	b.ensureView()
}

// ensureView makes the page if there is none, and answers once it exists or
// the engine has said why it cannot.
//
// Every caller comes through here, and only one goroutine ever makes a page:
// a request is handed to that one, and a caller that needs the page waits for
// it. Before this, each caller tried to make the page itself and guarded the
// attempt with a flag, so a call from the main thread could find the flag set
// by a call from another thread and return as if a page were on its way,
// while the other call was itself waiting on the main thread. That is the
// shape of every freeze the browser has had, and no ordering of a flag can
// remove it; one maker can.
func (b *browserWindow) ensureView() bool {
	b.mu.Lock()
	if b.view != nil {
		b.mu.Unlock()
		return true
	}
	if b.making != nil {
		// Someone is already making it: wait for that one rather than
		// starting a second. Never wait on the UI thread: making the page
		// itself waits for the UI thread, so that would wait on itself.
		done := b.making
		b.mu.Unlock()
		if mygo.IsMainThread() {
			log.Printf("[browser] refusing to wait for view creation on the UI thread")
			return false
		}
		log.Printf("[browser] waiting for view creation already in progress")
		<-done
		b.mu.Lock()
		ok := b.view != nil
		b.mu.Unlock()
		return ok
	}
	done := make(chan struct{})
	b.making = done
	b.mu.Unlock()

	log.Printf("[browser] creating web view (main=%v)", mygo.IsMainThread())
	start := time.Now()
	view, err := b.makeView()
	log.Printf("[browser] web view created in %s (err=%v)", time.Since(start).Round(time.Millisecond), err)

	b.mu.Lock()
	b.view = view
	b.err = err
	b.making = nil
	notify := b.onShow
	b.mu.Unlock()
	close(done)

	if err != nil {
		// Nothing here can show a page, and the app still reads the sites
		// that answer plain HTTP. The window says why rather than drawing a
		// blank sheet: a page that silently never existed left the person
		// with a white window and nothing to do about it.
		log.Printf("browser window: cannot make the page: %v", err)
		if notify != nil {
			notify()
		}
		return false
	}
	if view != nil {
		b.panel.attach(b, view)
	}
	return view != nil
}

// makeView asks the engine for the page. It is the one call that needs the
// native window, and it is kept apart from the bookkeeping around it so the
// bookkeeping can be checked without one.
func (b *browserWindow) makeView() (*mygo.WebView, error) {
	if b.win == nil {
		// No native window to put a page in, as in a test.
		return nil, errNoBrowserWindow
	}
	// The browser does the app's reading, so its page must keep running while
	// the window is hidden: without this the web view slows a hidden page's
	// timers to once a second and may suspend it, which would stall a download
	// the person put the browser away during.
	return b.win.NewWebView(mygo.WebViewOptions{
		BackgroundColor: groundHex,
		Page:            mygo.PageOptions{BackgroundThrottling: mygo.ThrottlingOff},
	})
}

// errNoBrowserWindow is why a window with no native window has no page.
var errNoBrowserWindow = errors.New("浏览器窗口没有创建")

// PageError is why the window has no page, or nil when it has one.
func (b *browserWindow) PageError() error {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.err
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
//
// The window comes up first, and the page is made after it when it does not
// exist yet: making a web view is a request to the engine that the main thread
// runs, and asking for one from inside the click itself left the window
// waiting on the engine with nothing drawing it. The page arrives a turn later
// and the window says it is coming.
func (b *browserWindow) Show() {
	if b == nil || b.win == nil {
		return
	}
	b.mu.Lock()
	missing := b.view == nil
	b.mu.Unlock()
	b.mu.Lock()
	b.shown = true
	notify := b.onShow
	b.mu.Unlock()
	log.Printf("[browser] showing browser window (missing view=%v, main=%v)", missing, mygo.IsMainThread())
	b.win.Show()
	b.win.Invalidate()
	if notify != nil {
		notify()
	}
	// A window with no page in it is a blank field, so a page that was never
	// made is asked for here, when the person is looking at the window that
	// needs it, but off the click that asked for the window.
	if missing {
		go b.start()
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
	log.Printf("[browser] hiding browser window")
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
	c.Root().Background(ground)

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
			if panelLoading(state) {
				ui.Spinner(c).Size(11, 11).Shrink(0)
			}
			if status := panelStatus(state); status != "" {
				ui.Text(c, status).FontSize(12).TextColor(textFaint).MaxLines(1)
			}
			if canRead {
				iconButton(c, iconCatalog, "读取这个目录", textSoft, b.read)
			}
		})
		ui.Box(c).Height(1).Shrink(0).Background(separator)
		ui.Column(c).Grow(1).MinHeight(0).Children(func() {
			if view == nil {
				b.mu.Lock()
				pageErr := b.err
				b.mu.Unlock()
				message := "浏览器会话不可用。"
				if pageErr != nil {
					message = "浏览器会话没能建立：" + pageErr.Error()
				}
				ui.Column(c).Grow(1).AlignItems(ui.Center).Justify(ui.Center).Gap(12).Children(func() {
					ui.Text(c, message).FontSize(13).TextColor(textSoft).
						TextAlign(ui.Center).MaxLines(4)
					// A page that failed to exist is worth another try: the
					// engine is not always ready the turn the window shows,
					// and the person has no way to ask for it any other way.
					iconButton(c, iconRetry, "重试", textSoft, func() {
						log.Printf("[browser] retry view creation requested")
						go b.start()
					})
				})
				return
			}
			ui.WebView(c, view).Grow(1).MinHeight(0)
		})
	})
}
