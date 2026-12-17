package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

// openSettings opens the app's settings, where the DeepSeek key lives.
func (a *app) openSettings() {
	a.aiKeyInput = a.aiSettings.DeepSeekKey
	a.aiKeyError = ""
	a.showSettings = true
	if a.win != nil {
		a.win.Invalidate()
	}
}

// saveAIKey stores the key in the app's settings file.
func (a *app) saveAIKey() {
	key := strings.TrimSpace(a.aiKeyInput)
	a.aiSettings.DeepSeekKey = key
	if err := saveAISettings(a.aiSettingsPath, a.aiSettings); err != nil {
		a.aiKeyError = err.Error()
		return
	}
	a.aiKeyError = ""
	a.showSettings = false
}

// aiActionLabel is the footer's AI button: its name, or how far the review
// has got while it runs.
func (a *app) aiActionLabel() string {
	if a.aiBusy {
		return fmt.Sprintf("AI 整理中 %d/%d", a.aiDone, a.aiTotal)
	}
	return "AI 整理章节"
}

// startAIScreen asks DeepSeek to review the downloaded chapters. The review
// runs off the UI thread; the footer shows how many batches are done, and the
// result lands in the chapter list itself: suggested chapters are left out of
// the export and marked there, where they can be ticked back in or dismissed.
func (a *app) startAIScreen() {
	if a.aiBusy || a.session.Catalog() == nil || a.session.Busy() {
		return
	}
	if strings.TrimSpace(a.aiSettings.DeepSeekKey) == "" {
		a.openSettings()
		return
	}
	a.aiBusy = true
	a.aiDone, a.aiTotal = 0, 0
	a.aiError = ""
	a.aiNoticed = false
	key := a.aiSettings.DeepSeekKey
	source := a.session.Catalog().SourceURL
	post := func(fn func()) {
		if a.win != nil {
			a.win.Update(fn)
			return
		}
		fn()
	}
	go func() {
		suggestions, err := a.session.ScreenChapters(key, func(done, total int) {
			post(func() { a.aiDone, a.aiTotal = done, total })
		})
		post(func() {
			a.aiBusy = false
			if err != nil {
				a.aiError = err.Error()
				return
			}
			catalog := a.session.Catalog()
			if catalog == nil || catalog.SourceURL != source {
				return // the window moved to another book while the review ran
			}
			a.chapterEditing = false
			a.aiSuggestions = suggestions
			a.aiNoticed = true
			orders := make([]int, 0, len(suggestions))
			wanted := make(map[int]bool, len(suggestions))
			for _, s := range suggestions {
				orders = append(orders, s.Order)
				wanted[s.Order] = true
			}
			a.session.ExcludeOrders(orders)
			list := a.chapterListModel()
			for i, chapter := range list.visible {
				if wanted[chapter.Order] {
					a.chapterState.ScrollIntoView(i)
					break
				}
			}
		})
	}()
}

// restoreAISuggestions puts back every chapter the AI review left out, and
// clears the review's marks.
func (a *app) restoreAISuggestions() {
	excluded := a.session.Excluded()
	for _, s := range a.aiSuggestions {
		if excluded[s.Order] {
			a.session.toggleChapter(s.Order)
		}
	}
	if a.chapterScope == chapterListExcluded {
		a.chapterState = ui.ListState{}
	}
	a.aiSuggestions = nil
	a.aiNoticed = false
}

// dismissAISuggestions clears the review's marks and leaves the chapter list
// as the person has it.
func (a *app) dismissAISuggestions() {
	a.aiSuggestions = nil
	a.aiNoticed = false
}

func aiKindLabel(kind string) string {
	if kind == "duplicate" {
		return "重复"
	}
	return "非正文"
}

// settingsDialog is the app's settings card: the DeepSeek key the AI review
// uses, kept in the app's own data directory.
func (a *app) settingsDialog(c *ui.Context) {
	a.card(c, &a.showSettings, 440, func() {
		ui.Column(c).Gap(12).Children(func() {
			sheetTitle(c, "设置", "章节整理用 DeepSeek：只发章节标题，不发正文；密钥只保存在这台电脑上。")
			ui.Column(c).Gap(5).Children(func() {
				fieldLabel(c, "DeepSeek API 密钥")
				ui.TextInput(c, &a.aiKeyInput).Password().Placeholder("sk-…").PlaceholderColor(textSoft).
					FontSize(13).Height(32).Padding(0, 9).Radius(6).
					Background(contentBg).Border(1, separatorStrong)
			})
			if a.aiKeyError != "" {
				ui.Text(c, a.aiKeyError).FontSize(12).TextColor(dangerText).MaxLines(2)
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				ui.Button(c, "取消").FontSize(12).Height(28).Padding(0, 12).
					OnClick(func() { a.showSettings = false })
				ui.PrimaryButton(c, "保存").FontSize(12).Height(28).Padding(0, 14).Radius(14).
					OnClick(a.saveAIKey)
			})
		})
	})
}
