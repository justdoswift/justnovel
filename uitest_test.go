package main

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestShootStates renders the window in each state it can be in and writes
// the frames to .oil-ui/shots, so a redesign can be looked at without
// launching the app.
func TestShootStates(t *testing.T) {
	if os.Getenv("SHOOT") == "" {
		t.Skip("set SHOOT=1 to render the frames")
	}
	out := filepath.Join(".oil-ui", "shots")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	for _, state := range shootStates {
		state := state
		t.Run(state.name, func(t *testing.T) {
			a := testApp(t)
			state.build(a)
			tt := ui.NewTester(a.view, 1280, 820)
			// The real window has a material behind the chrome; without one
			// the frame shows the flat fallback and the sidebar looks heavier
			// than it does in the app.
			tt.SetVibrancy(true)
			tt.Frame()
			img := tt.Image()
			file, err := os.Create(filepath.Join(out, state.name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			if err := png.Encode(file, img); err != nil {
				t.Fatal(err)
			}
		})
	}
}

type shootState struct {
	name  string
	build func(*app)
}

// TestShootMoreMenu renders the status bar's more menu open, which the
// per-state shots cannot show without an interaction.
func TestShootMoreMenu(t *testing.T) {
	if os.Getenv("SHOOT") == "" {
		t.Skip("set SHOOT=1 to render the frames")
	}
	out := filepath.Join(".oil-ui", "shots")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	a := testApp(t)
	for _, state := range shootStates {
		if state.name == "04-finished" {
			state.build(a)
			break
		}
	}
	tt := ui.NewTester(a.view, 1280, 820)
	tt.Frame()
	// The more button ends the status bar: the card's 8pt inset, then the
	// stage's own 14, then half of its 28pt width. The status bar is 40 tall
	// and ends at the card's bottom edge.
	tt.ClickAt(1280-8-14-14, 820-8-20)
	tt.Frame()

	// The headless renderer cannot paint a native popover, so the items are
	// checked where they are built.
	menu := tt.Menu()
	want := []string{"在访达中显示", "查看已下载章节"}
	for _, item := range want {
		found := false
		for _, got := range menu {
			if got == item {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("status bar menu %v does not contain %q", menu, item)
		}
	}

	file, err := os.Create(filepath.Join(out, "13-more-menu.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

// TestShootButtonStates renders the primary button hovered and pressed, so
// its feedback can be judged from the same evidence as the rest.
func TestShootButtonStates(t *testing.T) {
	if os.Getenv("SHOOT") == "" {
		t.Skip("set SHOOT=1 to render the frames")
	}
	out := filepath.Join(".oil-ui", "shots")

	a := testApp(t)
	for _, state := range shootStates {
		if state.name == "05-paused" {
			state.build(a)
			break
		}
	}
	tt := ui.NewTester(a.view, 1280, 820)
	tt.Frame()
	rect, ok := tt.Find("继续下载")
	if !ok {
		t.Fatal("primary button not found")
	}
	cx, cy := rect.X+rect.W/2, rect.Y+rect.H/2
	shoot := func(name string) {
		file, err := os.Create(filepath.Join(out, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if err := png.Encode(file, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	tt.Move(cx, cy)
	tt.Frame()
	shoot("16-primary-hover")
	tt.Press(cx, cy)
	tt.Frame()
	shoot("17-primary-pressed")
	tt.Release(cx, cy)
	tt.Frame()
}

var shootStates = []shootState{
	{"23-browser-panel", func(a *app) {
		*a.session.Input() = "https://www.69shuba.com/book/90028/"
		a.session.catalog = &BookCatalog{
			Title:     "苟在武道世界成圣",
			Author:    "南山南",
			SourceURL: "https://www.69shuba.com/book/90028/",
			Chapters:  sampleRefs(120),
		}
		a.session.setPhase(PhaseCatalogReady, "目录已就绪，共 120 章。", "")
		a.showBrowser = true
		if panel, ok := a.panel.(*fakePanel); ok {
			panel.mu.Lock()
			panel.loaded = true
			panel.loading = false
			panel.title = "苟在武道世界成圣最新章节列表"
			panel.status = "已加载"
			panel.mu.Unlock()
			panel.page.setURL("https://www.69shuba.com/book/90028/")
		}
	}},
	{"24-rate-limited", func(a *app) {
		*a.session.Input() = "https://www.69shuba.com/book/90028/"
		a.session.catalog = &BookCatalog{
			Title:     "苟在武道世界成圣",
			Author:    "南山南",
			SourceURL: "https://www.69shuba.com/book/90028/",
			Chapters:  sampleRefs(120),
		}
		a.session.chapters = sampleChapters(47)
		a.session.next = 47
		seedLog(a, 47)
		a.session.setPhase(PhaseFailed, "下载中断。", "站点持续限流（HTTP 429），已等待 45 秒。")
		a.session.autoResumeAt = time.Now().Add(27 * time.Second)
		a.session.progress = &Progress{
			Completed: 47, Total: 120,
			CurrentTitle: "第48章 断剑", CurrentIndex: 48,
			LastTitle: "第47章 夜行", LastIndex: 47, HasLast: true,
		}
	}},

	{"01-empty", func(a *app) {}},
	{"02-results", func(a *app) {
		*a.session.Input() = "武道"
		a.session.hits = []SearchHit{
			{Title: "苟在武道世界成圣", Author: "南山南", URL: "https://www.69shuba.com/book/90028/"},
			{Title: "武道宗师", Author: "爱潜水的乌贼", URL: "https://www.69shuba.com/book/1/"},
			{Title: "武道独尊", Author: "纯情犀利哥", URL: "https://www.69shuba.com/book/2/"},
		}
	}},
	{"03-catalog", func(a *app) {
		*a.session.Input() = "https://www.69shuba.com/book/90028/"
		a.session.catalog = &BookCatalog{
			Title:     "苟在武道世界成圣",
			Author:    "南山南",
			SourceURL: "https://www.69shuba.com/book/90028/",
			Chapters:  sampleRefs(120),
		}
		a.session.setPhase(PhaseCatalogReady, "目录已就绪，共 120 章。", "")
	}},
	{"03-downloading", func(a *app) {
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
	}},
	{"04-finished", func(a *app) {
		*a.session.Input() = "https://www.69shuba.com/book/90028/"
		a.session.catalog = &BookCatalog{
			Title:     "苟在武道世界成圣",
			Author:    "南山南",
			SourceURL: "https://www.69shuba.com/book/90028/",
			Chapters:  sampleRefs(120),
		}
		a.session.chapters = sampleChapters(120)
		a.session.next = 120
		a.session.lastSaved = "/Users/gepeng/Downloads/苟在武道世界成圣.epub"
		seedLog(a, 120)
		a.session.setPhase(PhaseFinished, "EPUB 已导出：苟在武道世界成圣.epub", "")
	}},
	{"05-paused", func(a *app) {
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
		seedLog(a, 47)
		a.session.logf(LogWarn, "已暂停", "保留 47 / 120 章")
		a.session.setPhase(PhasePaused, "已暂停，保留 47 / 120 章。", "")
		a.session.progress = &Progress{
			Completed: 47, Total: 120,
			CurrentTitle: "第48章 断剑", CurrentIndex: 48,
			LastTitle: "第47章 夜行", LastIndex: 47, HasLast: true,
		}
	}},
	{"07-export-dialog", func(a *app) {
		a.session.catalog = &BookCatalog{
			Title:     "苟在武道世界成圣",
			Author:    "南山南",
			SourceURL: "https://www.69shuba.com/book/90028/",
			Chapters:  sampleRefs(120),
		}
		a.session.chapters = sampleChapters(120)
		a.session.next = 120
		a.draft = ExportSettings{
			Title:      "苟在武道世界成圣",
			Author:     "南山南",
			BodyFont:   FontSongti,
			FrontText:  "献给每一位读到这里的人。",
			ShowSource: true,
		}
		a.exportFont = FontSongti.DisplayName()
		a.session.setPhase(PhaseFinished, "EPUB 已导出：苟在武道世界成圣.epub", "")
		a.showExport = true
	}},
	{"08-history-dialog", func(a *app) {
		a.session.catalog = &BookCatalog{
			Title:     "苟在武道世界成圣",
			Author:    "南山南",
			SourceURL: "https://www.69shuba.com/book/90028/",
			Chapters:  sampleRefs(120),
		}
		full := HistoryRecord{
			ID:            "r1",
			Title:         "苟在武道世界成圣",
			Author:        "南山南",
			SourceURL:     "https://www.69shuba.com/book/90028/",
			TotalChapters: 120,
			Chapters:      sampleChapters(120),
			CreatedAt:     time.Date(2026, 11, 2, 21, 0, 0, 0, time.Local),
			UpdatedAt:     time.Date(2026, 11, 20, 22, 30, 0, 0, time.Local),
			Settings:      ExportSettings{Title: "苟在武道世界成圣", BodyFont: FontSongti},
		}
		partial := HistoryRecord{
			ID:            "r2",
			Title:         "武道宗师",
			Author:        "爱潜水的乌贼",
			SourceURL:     "https://www.69shuba.com/book/1/",
			TotalChapters: 800,
			Chapters:      sampleChapters(213),
			CreatedAt:     time.Date(2026, 10, 18, 9, 0, 0, 0, time.Local),
			UpdatedAt:     time.Date(2026, 11, 8, 23, 15, 0, 0, time.Local),
			Settings:      ExportSettings{Title: "武道宗师", BodyFont: FontSystem},
		}
		for _, record := range []HistoryRecord{full, partial} {
			if _, err := a.history.Save(record); err != nil {
				panic(err)
			}
		}
		a.openHistoryRecord("r1")
	}},
	{"09-chapters-dialog", func(a *app) {
		a.session.catalog = &BookCatalog{
			Title:     "苟在武道世界成圣",
			Author:    "南山南",
			SourceURL: "https://www.69shuba.com/book/90028/",
			Chapters:  sampleRefs(120),
		}
		a.session.chapters = sampleChapters(47)
		a.session.next = 47
		a.session.startedAt = time.Now().Add(-4 * time.Minute)
		seedLog(a, 47)
		a.session.setPhase(PhasePaused, "已暂停，保留 47 / 120 章。", "")
		a.session.progress = &Progress{
			Completed: 47, Total: 120,
			CurrentTitle: "第48章 断剑", CurrentIndex: 48,
			LastTitle: "第47章 夜行", LastIndex: 47, HasLast: true,
		}
		a.showChapters = true
	}},
	{"10-chapters-editing", func(a *app) {
		a.session.catalog = &BookCatalog{
			Title:     "苟在武道世界成圣",
			Author:    "南山南",
			SourceURL: "https://www.69shuba.com/book/90028/",
			Chapters:  sampleRefs(120),
		}
		a.session.chapters = sampleChapters(47)
		a.session.next = 47
		a.session.startedAt = time.Now().Add(-4 * time.Minute)
		seedLog(a, 47)
		a.session.setPhase(PhasePaused, "已暂停，保留 47 / 120 章。", "")
		a.session.progress = &Progress{
			Completed: 47, Total: 120,
			CurrentTitle: "第48章 断剑", CurrentIndex: 48,
			LastTitle: "第47章 夜行", LastIndex: 47, HasLast: true,
		}
		a.showChapters = true
		a.editChapters = true
	}},
	{"19-long-history", func(a *app) {
		a.session.catalog = &BookCatalog{
			Title:     "苟在武道世界成圣",
			Author:    "南山南",
			SourceURL: "https://www.69shuba.com/book/90028/",
			Chapters:  sampleRefs(120),
		}
		rec := HistoryRecord{
			ID:            "r-long",
			Title:         "苟在武道世界成圣之一本名字特别长的书用来检查详情换行",
			Author:        "一个名字特别长的作者用来检查换行并且看看两行之后会不会把下面的信息挤出去",
			SourceURL:     "https://www.example.com/very/long/path/to/the/book/page/that/should/not/overflow/the/sheet",
			TotalChapters: 1214,
			Chapters:      sampleChapters(155),
			CreatedAt:     time.Date(2026, 11, 2, 21, 0, 0, 0, time.Local),
			UpdatedAt:     time.Date(2026, 11, 23, 18, 51, 0, 0, time.Local),
			Settings:      ExportSettings{Title: "苟在武道世界成圣之一本名字特别长的书用来检查详情换行", BodyFont: FontSongti},
		}
		if _, err := a.history.Save(rec); err != nil {
			panic(err)
		}
		a.openHistoryRecord(rec.ID)
	}},
	{"20-long-results", func(a *app) {
		*a.session.Input() = "武道世界成圣之特别长的搜索词"
		a.session.hits = []SearchHit{
			{Title: "苟在武道世界成圣之一本名字特别长的书用来检查搜索结果行的截断", Author: "一个名字特别长的作者", URL: "https://www.69shuba.com/book/90028/"},
			{Title: "武道宗师", Author: "爱潜水的乌贼", URL: "https://www.69shuba.com/book/1/"},
			{Title: "武道独尊", Author: "纯情犀利哥", URL: "https://www.69shuba.com/book/2/"},
		}
	}},
	{"21-long-catalog", func(a *app) {
		refs := sampleRefs(3)
		refs[0].Title = "第1章 这是一个特别长的章节标题用来检查目录行的截断和行高是否稳定"
		a.session.catalog = &BookCatalog{
			Title:     "苟在武道世界成圣",
			Author:    "南山南",
			SourceURL: "https://www.69shuba.com/book/90028/",
			Chapters:  refs,
		}
		a.session.setPhase(PhaseCatalogReady, "目录已就绪。", "")
	}},
	{"22-many-history", func(a *app) {
		for i := 0; i < 8; i++ {
			rec := HistoryRecord{
				ID:            "m" + itoa(i),
				Title:         "第" + itoa(i+1) + "本下载记录",
				Author:        "作者" + itoa(i+1),
				SourceURL:     "https://www.69shuba.com/book/" + itoa(100+i) + "/",
				TotalChapters: 100 + i*17,
				Chapters:      sampleChapters(20 + i*9),
				CreatedAt:     time.Date(2026, 11, 2, 21, 0, 0, 0, time.Local),
				UpdatedAt:     time.Date(2026, 11, 20, 22, 30, 0, 0, time.Local),
				Settings:      ExportSettings{Title: "第" + itoa(i+1) + "本下载记录", BodyFont: FontSongti},
			}
			if _, err := a.history.Save(rec); err != nil {
				panic(err)
			}
		}
		// The newest record is what the sheet opens on, and its row is the
		// last one: revealing it scrolls the list to its end.
		a.openHistory()
	}},
	{"11-stop-alert", func(a *app) {
		pausedBook(a)
		a.pendingStop = true
	}},
	{"12-delete-alert", func(a *app) {
		pausedBook(a)
		a.showHistory = true
		a.pendingDelete = true
	}},
	{"06-failed", func(a *app) {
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
		seedLog(a, 47)
		a.session.logf(LogError, "下载中断", "第 48 章请求被站点拦截，重试 3 次后仍失败。")
		a.session.progress = &Progress{
			Completed: 47, Total: 120,
			CurrentTitle: "第48章 断剑", CurrentIndex: 48,
			LastTitle: "第47章 夜行", LastIndex: 47, HasLast: true,
		}
		a.session.setPhase(PhaseFailed, "下载中断。", "第 48 章请求被站点拦截，重试 3 次后仍失败。")
	}},
}

// pausedBook is the state a confirmation is normally raised from: a book
// halfway through, paused, with its log behind it.
func pausedBook(a *app) {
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
	seedLog(a, 47)
	a.session.setPhase(PhasePaused, "已暂停，保留 47 / 120 章。", "")
	a.session.progress = &Progress{
		Completed: 47, Total: 120,
		CurrentTitle: "第48章 断剑", CurrentIndex: 48,
		LastTitle: "第47章 夜行", LastIndex: 47, HasLast: true,
	}
}

// seedLog fills the log with the kind of lines a real run leaves behind, so
// the screenshots show the surface as it actually reads.
func seedLog(a *app, chapters int) {
	a.session.logReset()
	base := time.Date(2026, 11, 20, 13, 40, 0, 0, time.Local)
	add := func(offset int, kind LogKind, text, detail string) {
		a.session.logSeq++
		a.session.log = append(a.session.log, LogLine{Seq: a.session.logSeq, At: base.Add(time.Duration(offset) * time.Second), Kind: kind, Text: text, Detail: detail})
	}
	addTook := func(offset int, kind LogKind, text, detail string, took time.Duration) {
		a.session.logSeq++
		a.session.log = append(a.session.log, LogLine{Seq: a.session.logSeq, At: base.Add(time.Duration(offset) * time.Second), Kind: kind, Text: text, Detail: detail, Took: took})
	}
	add(0, LogInfo, "开始下载", "苟在武道世界成圣 · 共 120 章")
	refs := sampleRefs(chapters)
	for i, ref := range refs {
		addTook(2+i*3, LogChapter, fmt.Sprintf("%03d  %s", ref.Order, ref.Title), "", 4*time.Second+time.Duration(i%3)*time.Second)
		if i == 12 {
			add(2+i*3+1, LogFallback, "切换到浏览器抓取", "013  第13章 相聚")
		}
	}
}

func sampleRefs(n int) []ChapterRef {
	titles := []string{"乱世", "老宅", "表姐", "相聚", "拜师", "麻烦", "袭杀", "断剑", "夜行", "归途"}
	refs := make([]ChapterRef, n)
	for i := range refs {
		refs[i] = ChapterRef{
			Title: "第" + itoa(i+1) + "章 " + titles[i%len(titles)],
			Order: i + 1,
		}
	}
	return refs
}

func sampleChapters(n int) []Chapter {
	refs := sampleRefs(n)
	out := make([]Chapter, n)
	for i, ref := range refs {
		out[i] = Chapter{Title: ref.Title, Order: ref.Order, PlainText: "正文"}
	}
	return out
}

// TestShootResponsiveStates renders the smallest supported window and a long
// book identity, so a material change cannot hide a squeezed control.
func TestShootResponsiveStates(t *testing.T) {
	if os.Getenv("SHOOT") == "" {
		t.Skip("set SHOOT=1 to render the frames")
	}
	out := filepath.Join(".oil-ui", "shots")
	a := testApp(t)
	a.session.catalog = &BookCatalog{
		Title:  "苟在武道世界成圣之一个特别长的书名用来检查工具栏收缩",
		Author: "南山南", SourceURL: "https://www.69shuba.com/book/90028/",
		Chapters: sampleRefs(120),
	}
	a.session.chapters = sampleChapters(47)
	a.session.next = 47
	a.session.setPhase(PhasePaused, "已暂停，保留 47 / 120 章。", "")
	a.session.progress = &Progress{Completed: 47, Total: 120}
	for _, size := range []struct {
		name string
		w, h int
	}{{"14-min-window", 980, 620}, {"15-normal-window", 1180, 760}} {
		tt := ui.NewTester(a.view, size.w, size.h)
		tt.SetVibrancy(true)
		tt.Frame()
		file, err := os.Create(filepath.Join(out, size.name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(file, tt.Image()); err != nil {
			file.Close()
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	}

	// The widest sheet at the smallest window: it must center under the
	// toolbar, not hang over the sidebar.
	h := testApp(t)
	for _, state := range shootStates {
		if state.name == "08-history-dialog" {
			state.build(h)
			break
		}
	}
	tt := ui.NewTester(h.view, 980, 620)
	tt.Frame()
	file, err := os.Create(filepath.Join(out, "18-history-min-window.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, tt.Image()); err != nil {
		t.Fatal(err)
	}
}
