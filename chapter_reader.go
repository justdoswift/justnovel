package main

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
)

// openChapter shows one downloaded chapter's text.
func (a *app) openChapter(order int) {
	a.readerOrder = order
	a.readerOpen = true
	if a.win != nil {
		a.win.Invalidate()
	}
}

// chapterByOrder finds a downloaded chapter in the current session.
func (a *app) chapterByOrder(order int) (Chapter, bool) {
	for _, chapter := range a.session.Chapters() {
		if chapter.Order == order {
			return chapter, true
		}
	}
	return Chapter{}, false
}

// chapterReaderDialog lays a chapter out as a centered reading card: its title
// and fetch time at the top, the prose in a scrollable page, and a quiet footer
// that says how long it is.
func (a *app) chapterReaderDialog(c *ui.Context) {
	if !a.readerOpen {
		return
	}
	chapter, ok := a.chapterByOrder(a.readerOrder)
	if !ok {
		a.readerOpen = false
		return
	}
	meta := fmt.Sprintf("第 %d 章", chapter.Order)
	if chapter.TookMs > 0 {
		meta += " · 耗时 " + shortDuration(chapter.Took())
	}
	height := float32(420)
	if _, windowHeight := c.Size(); windowHeight > 0 {
		height = max(180, min(height, windowHeight-260))
	}

	a.card(c, &a.readerOpen, 640, func() {
		ui.Column(c).Gap(14).Children(func() {
			sheetTitle(c, chapter.Title, meta)
			ui.Divider(c).Background(separator)
			ui.Scroll(c).Height(height).Shrink(0).Children(func() {
				ui.Column(c).Padding(0, 8, 0, 0).Children(func() {
					ui.Text(c, chapter.PlainText).FontSize(14).TextColor(textMain).
						LineHeight(1.85).Selectable()
				})
			})
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Textf(c, "%d 字 · 正文可选中复制", len([]rune(chapter.PlainText))).
					FontSize(12).TextColor(textFaint).FontFeatures("tnum")
				ui.Spacer(c)
				close := ui.Button(c, "关闭").FontSize(12).Height(30).Padding(0, 12).Radius(10).
					Background(ui.Transparent).Border(0, ui.Transparent).TextColor(textMain)
				if close.Hovered() {
					close.Background(fill)
				}
				close.Transition(hoverTransition)
				close.OnClick(func() { a.readerOpen = false })
			})
		})
	})
}

// chapterDuration is the fetch time shown in the list, or a dash for a record
// from before the app kept it.
func chapterDuration(chapter Chapter) string {
	if chapter.TookMs <= 0 {
		return "—"
	}
	return shortDuration(time.Duration(chapter.TookMs) * time.Millisecond)
}
