package main

import (
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestSiteShots renders the windows the site shows, at the app's own minimum
// width, where the content column fills the frame instead of floating in the
// middle of a 1280pt window with two empty margins.
//
// It writes into docs/assets, so it runs only when asked, as the other shot
// tests do: SHOOT=1 go test -run TestSiteShots.
func TestSiteShots(t *testing.T) {
	if os.Getenv("SHOOT") == "" {
		t.Skip("set SHOOT=1 to render the site's screenshots")
	}
	const w, h = 1000, 700

	shots := map[string]func(*app){
		"app-window.png": func(a *app) {
			*a.session.Input() = "https://www.69shuba.com/book/90028/"
			a.session.catalog = &BookCatalog{
				Title:     "苟在武道世界成圣",
				Author:    "南山南",
				SourceURL: "https://www.69shuba.com/book/90028/",
				Chapters:  sampleRefs(120),
			}
			a.session.chapters = sampleChapters(47)
			a.session.next = 47
			a.session.startedAt = time.Now().Add(-4 * time.Minute)
			a.session.startCount = 0
			seedLog(a, 47)
			a.session.setPhase(PhaseDownloading, "", "")
			a.session.progress = &Progress{
				Completed: 47, Total: 120,
				CurrentTitle: "第48章 断剑", CurrentIndex: 48,
				LastTitle: "第47章 夜行", LastIndex: 47, HasLast: true,
			}
		},
		"app-shelf.png": func(a *app) {
			// One run still going, three books already exported: what a
			// shelf looks like after a month of use.
			books := []struct {
				title, author, url string
				read, total        int
			}{
				{"修真四万年（《星域四万年》）", "卧牛真人", "https://www.69shuba.com/book/45336/", 2013, 3529},
				{"我的功法无限提升", "任我笑", "https://www.69shuba.com/book/90028/", 320, 320},
				{"神农道君", "神威校尉", "https://www.69shuba.com/book/90029/", 611, 611},
				{"仙人消失之后", "飞行mao", "https://www.69shuba.com/book/90030/", 188, 188},
			}
			for i, book := range books {
				catalog := BookCatalog{
					Title:     book.title,
					Author:    book.author,
					SourceURL: book.url,
					Chapters:  sampleRefs(book.total),
				}
				chapters := sampleChapters(book.read)
				id := a.session.saveHistoryLocked(catalog, chapters, book.read, "")
				if i == 0 {
					a.session.catalog = &catalog
					a.session.chapters = chapters
					a.session.next = book.read
					a.session.recordID = id
					a.session.setPhase(PhaseDownloading, "", "")
					a.session.pauseDownload()
				}
			}
			a.session.Back()
		},
	}

	for name, build := range shots {
		a := testApp(t)
		build(a)
		tt := ui.NewTester(a.view, w, h)
		tt.SetVibrancy(true)
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
		file, err := os.Create("docs/assets/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(file, tt.Image()); err != nil {
			file.Close()
			t.Fatal(err)
		}
		file.Close()
	}
}
