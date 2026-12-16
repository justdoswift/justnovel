// Just Novel reads Chinese web novels from the sites you can open in a
// browser, and writes them as EPUB files for offline reading.
//
// The window pairs a status sidebar with a browser panel: open a catalog
// page there, solve the site's verification once, and Just Novel keeps the
// session's cookies to read the catalog and every chapter.
package main

import (
	"log"
	"path/filepath"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/plugins/updater/native"
	"github.com/egoist/mygo/ui"
)

func main() {
	defer closeAppLog()
	// The app's own UI is written in Chinese; tell MyGo so its menus, about
	// panel, dialogs and updater speak the same language on any system.
	mygo.App.SetLanguages("zh-Hans")
	// The window is drawn in a light native appearance, so the sidebar's
	// material, the traffic lights and the white content agree even when the
	// desktop itself is in dark mode.
	mygo.Theme.SetSource(mygo.ThemeLight)

	// Checks for a newer release in the background and, from the app menu, on
	// demand. The window is native UI, so the native updater draws it too.
	mygo.Use(native.New(updater.Options{Language: "zh-Hans"}))

	mygo.App.WhenReady(func() {
		var history *History
		var aiSettingsPath string
		if data, err := mygo.App.Path(mygo.PathUserData); err == nil {
			setupAppLog(filepath.Join(data, "app.log"))
			startMainThreadWatchdog()
			log.Printf("[app] starting Just Novel %s", mygo.App.Version())
			// The app was called JustNovel until a rename: the histories and
			// books of that name are brought over before anything reads the
			// directory, or the shelf comes up empty as if they were gone.
			if err := adoptLegacyData(data); err != nil {
				log.Printf("adopt the data of the app's former name: %v", err)
			}
			history = NewHistory(filepath.Join(data, "history"))
			aiSettingsPath = filepath.Join(data, "ai.json")
		}

		// The window is built before the session, because the session needs
		// the window to post its updates through. The view is not called until
		// the window draws, by which point both are set.
		window := &app{history: history, aiSettingsPath: aiSettingsPath}
		window.aiSettings = loadAISettings(aiSettingsPath)
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:     "Just Novel",
			Width:     1180,
			Height:    760,
			MinWidth:  980,
			MinHeight: 620,
			// The view draws its own title bar under the traffic lights. The
			// window shows the sidebar material, the one a native source
			// list sits on; the glass plugin paints the same material across
			// the title bar band so the sidebar and the toolbar read as one
			// surface.
			TitleBarStyle:   mygo.TitleBarHiddenInset,
			Vibrancy:        mygo.VibrancySidebar,
			VibrancyTint:    "rgba(255, 255, 255, 0.10)",
			BackgroundColor: groundHex,
			Hidden:          true,
			Content:         ui.View(window.view),
		})
		window.win = win
		mygo.App.SetMenu(mainMenu(window))

		source := SourceFor(SourceShuba69)
		panel := newBrowserPanel(source)
		// The site's page has its own window, made now so the page exists
		// before the first search: every read goes through it, whether or not
		// the person has opened it.
		browser := newBrowserWindow(panel)
		session := NewSession(win, panel, history, source)
		window.session = session
		window.panel = panel

		// Quitting in the middle of a download keeps it: the record written
		// here carries the catalog and the position, so the next launch can
		// carry the run on instead of starting over. This runs before the
		// windows close, and it is the last chance to write, so it does the
		// save synchronously.
		mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
			// The site's window intercepts its own close to put the page away,
			// and a quit closes every window: told first, it lets the quit
			// through instead of cancelling it.
			browser.noteQuit()
			session.saveOnQuit()
		})

		// Closing the app's window quits the app. The site's window is made
		// once and kept, hidden, for the whole session, so it counts as a
		// window that is still open: without this, closing the only window a
		// person can see left the process running with nothing on screen and
		// no way to close it.
		win.OnClose(func(e *mygo.CloseEvent) {
			mygo.App.Quit()
		})

		browser.setRead(
			func() { session.ReadPanelPage() },
			func() (PanelState, bool) { return panel.State(), session.CanReadPanelPage() },
			func() {
				// The app's window says what the browser is doing, so it
				// redraws as the browser comes forward or goes away.
				win.Invalidate()
			},
		)

		// A site that demands a human is the one moment the browser has to be
		// in front of the person: bring its window up rather than drawing the
		// page in the app's own.
		panel.OnManual(func() {
			session.update(func() {
				panel.ShowBrowser()
				session.logfLocked(LogWarn, "需要人工验证", "在浏览器窗口完成验证后会自动继续")
			})
		})

		win.Show()
		// The page starts a turn later: its engine comes up with the first
		// window that shows one, and making it while the app is still setting
		// up kept the app's own window from appearing at all. Make the page
		// off the UI thread so a call waiting on the UI thread can never hold
		// the window it is waiting for.
		win.Update(func() {
			log.Printf("[browser] startup: scheduling page creation")
			go browser.start()
		})
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// mainMenu is the app menu: settings, about, check for updates, hide, quit.
// The update item opens the same window the background check does.
func mainMenu(window *app) *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: "Just Novel", Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleAbout},
			{Label: "设置…", Accelerator: "CmdOrCtrl+,", Click: func(*mygo.MenuItem, *mygo.Window) {
				window.win.Update(window.openSettings)
			}},
			mygo.Separator(),
			updater.MenuItem(),
			mygo.Separator(),
			{Role: mygo.RoleHide},
			{Role: mygo.RoleHideOthers},
			{Role: mygo.RoleUnhide},
			mygo.Separator(),
			{Role: mygo.RoleQuit},
		}},
		{Label: "编辑", Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleUndo},
			{Role: mygo.RoleRedo},
			mygo.Separator(),
			{Role: mygo.RoleCut},
			{Role: mygo.RoleCopy},
			{Role: mygo.RolePaste},
			{Role: mygo.RoleSelectAll},
		}},
		{Label: "窗口", Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleMinimize},
			{Role: mygo.RoleZoom},
		}},
	})
}
