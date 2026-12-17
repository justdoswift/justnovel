package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"
)

// fakeDeepSeek stands in for the chat completions API: it checks what the
// app sends, and answers with one suggestion per batch, the way the real
// model does.
type fakeDeepSeek struct {
	mu       sync.Mutex
	batches  [][]map[string]any
	requests int
}

func (f *fakeDeepSeek) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		t.Helper()
		if got := r.Header.Get("Authorization"); got != "Bearer sk-test" {
			t.Errorf("Authorization = %q", got)
		}
		raw, _ := io.ReadAll(r.Body)
		var req struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
			ResponseFormat struct {
				Type string `json:"type"`
			} `json:"response_format"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			t.Errorf("request is not JSON: %v", err)
			http.Error(w, "bad request", 400)
			return
		}
		if req.Model != "deepseek-chat" {
			t.Errorf("model = %q", req.Model)
		}
		if req.ResponseFormat.Type != "json_object" {
			t.Errorf("response_format = %q, want json_object", req.ResponseFormat.Type)
		}
		var batch []map[string]any
		if err := json.Unmarshal([]byte(req.Messages[len(req.Messages)-1].Content), &batch); err != nil {
			t.Errorf("user message is not a JSON list: %v", err)
			http.Error(w, "bad batch", 400)
			return
		}
		// Only the order and the title travel: the text stays on this machine.
		for _, item := range batch {
			if len(item) != 2 || item["o"] == nil || item["t"] == nil {
				t.Errorf("a batch item carries more than order and title: %v", item)
			}
		}
		f.mu.Lock()
		f.requests++
		f.batches = append(f.batches, batch)
		first, _ := batch[0]["o"].(float64)
		f.mu.Unlock()

		// Each batch reports its first chapter as a duplicate, plus one
		// chapter that is not part of the story, one order that does not
		// exist and the same duplicate twice.
		suggest := map[string]any{"exclude": []map[string]any{
			{"o": first, "kind": "duplicate", "reason": "与前面一章是同一章"},
			{"o": first + 1, "kind": "non-chapter", "reason": "作者感言"},
			{"o": 999999, "kind": "duplicate", "reason": "没有这个序号"},
			{"o": first, "kind": "duplicate", "reason": "重复报告"},
		}}
		content, _ := json.Marshal(suggest)
		resp, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{"role": "assistant", "content": string(content)},
			}},
		})
		w.Header().Set("Content-Type", "application/json")
		w.Write(resp)
	}
}

// A long book goes out in batches of a couple of hundred titles, and the
// suggestions come back merged, in reading order, with nonsense dropped.
func TestScreenChaptersBatchesTitlesAndMergesSuggestions(t *testing.T) {
	deep := &fakeDeepSeek{}
	server := httptest.NewServer(deep.handler(t))
	defer server.Close()
	oldEndpoint := deepseekEndpoint
	deepseekEndpoint = server.URL
	t.Cleanup(func() { deepseekEndpoint = oldEndpoint })

	a := testApp(t)
	a.session.catalog = &BookCatalog{Title: "一本书", SourceURL: "https://www.69shuba.com/book/1/", Chapters: sampleRefs(450)}
	a.session.chapters = sampleChapters(450)

	var progress [][2]int
	var mu sync.Mutex
	suggestions, err := a.session.ScreenChapters("sk-test", func(done, total int) {
		mu.Lock()
		progress = append(progress, [2]int{done, total})
		mu.Unlock()
	})
	if err != nil {
		t.Fatal(err)
	}

	if got := len(deep.batches); got != 3 {
		t.Fatalf("batches = %d, want 3 for 450 chapters", got)
	}
	for i, batch := range deep.batches {
		if len(batch) == 0 || len(batch) > aiScreenBatch {
			t.Errorf("batch %d has %d items, want at most %d", i, len(batch), aiScreenBatch)
		}
	}
	if len(progress) == 0 || progress[len(progress)-1] != [2]int{3, 3} {
		t.Errorf("progress = %v, want it to end at 3/3", progress)
	}

	// 3 batches × 2 distinct suggestions each: the bogus order and the
	// repeated report are gone.
	if len(suggestions) != 6 {
		t.Fatalf("suggestions = %d (%+v), want 6", len(suggestions), suggestions)
	}
	for i := 1; i < len(suggestions); i++ {
		if suggestions[i-1].Order >= suggestions[i].Order {
			t.Errorf("suggestions are not in reading order: %+v", suggestions)
		}
	}
	if suggestions[0].Kind != "duplicate" || suggestions[1].Kind != "non-chapter" {
		t.Errorf("kinds = %q / %q, want duplicate then non-chapter", suggestions[0].Kind, suggestions[1].Kind)
	}
	if suggestions[0].Title != "第1章 乱世" {
		t.Errorf("title = %q, want the chapter's own title, not the model's copy of it", suggestions[0].Title)
	}
}

// The model does not always return bare JSON; a fence or a sentence around
// it must not lose the answer.
func TestParseAISuggestionsToleratesFencesAndProse(t *testing.T) {
	batch := []ChapterRef{{Order: 1, Title: "第1章 开始"}, {Order: 2, Title: "2.第1章 开始"}, {Order: 3, Title: "第3章 继续"}}
	content := "好的，这是结果：\n```json\n{\"exclude\":[{\"o\":2,\"kind\":\"duplicate\",\"reason\":\"与第1章重复\"}]}\n```\n希望有帮助。"
	got := parseAISuggestions(content, batch)
	if len(got) != 1 || got[0].Order != 2 || got[0].Kind != "duplicate" {
		t.Fatalf("parsed = %+v", got)
	}
	if got[0].Title != "2.第1章 开始" {
		t.Errorf("title = %q", got[0].Title)
	}

	// An answer that is not JSON at all is no suggestions, not a crash.
	if got := parseAISuggestions("模型没有返回 JSON", batch); len(got) != 0 {
		t.Errorf("garbage parsed as %+v", got)
	}
}

// The key is the one thing that has to be stored; a fresh process reading the
// file back gets it, and a missing file is simply no key yet.
func TestAISettingsStoreAndLoadTheKey(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ai.json")

	if got := loadAISettings(path); got.DeepSeekKey != "" {
		t.Errorf("settings before any save = %+v", got)
	}
	if err := saveAISettings(path, AISettings{DeepSeekKey: "sk-secret"}); err != nil {
		t.Fatal(err)
	}
	if got := loadAISettings(path); got.DeepSeekKey != "sk-secret" {
		t.Errorf("loaded = %+v", got)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("settings file mode = %o, want 600 so only its owner reads the key", perm)
	}

	// No path, as in a test that never set one: nothing is written.
	if err := saveAISettings("", AISettings{DeepSeekKey: "x"}); err == nil {
		t.Error("saving without a path should refuse, not write somewhere")
	}
}

// The review's undo puts back every chapter it left out, keeps the text,
// and clears its marks from the list.
func TestRestoringAISuggestionsPutsTheChaptersBack(t *testing.T) {
	a := testApp(t)
	a.session.catalog = &BookCatalog{Title: "一本书", SourceURL: "https://www.69shuba.com/book/1/", Chapters: sampleRefs(5)}
	a.session.chapters = sampleChapters(5)
	a.aiSuggestions = []aiSuggestion{
		{Order: 2, Kind: "duplicate", Reason: "与第1章重复"},
		{Order: 4, Kind: "non-chapter", Reason: "请假条"},
	}
	a.aiNoticed = true
	a.session.ExcludeOrders([]int{2, 4})

	a.restoreAISuggestions()
	if len(a.aiSuggestions) != 0 || a.aiNoticed {
		t.Error("the review marks stayed after restoring")
	}
	if excluded := a.session.Excluded(); len(excluded) != 0 {
		t.Errorf("excluded = %v, want every chapter back in the export", excluded)
	}
	if len(a.session.Chapters()) != 5 {
		t.Errorf("chapters = %d, want the text kept", len(a.session.Chapters()))
	}
}

// After the review the excluded chapters can be read together, without
// scanning past every chapter that stays in the export. Closing the notice
// leaves both the filter and the book's exclusions alone.
func TestAISuggestionsCanBeViewedAsTheExcludedList(t *testing.T) {
	a := testApp(t)
	a.session.catalog = &BookCatalog{Title: "一本书", SourceURL: "https://www.69shuba.com/book/1/", Chapters: sampleRefs(5)}
	a.session.chapters = sampleChapters(5)
	a.aiSuggestions = []aiSuggestion{
		{Order: 2, Kind: "duplicate", Reason: "与第1章重复"},
		{Order: 4, Kind: "non-chapter", Reason: "请假条"},
	}
	a.aiNoticed = true
	a.session.ExcludeOrders([]int{2, 4})

	tt := ui.NewTester(a.view, 1280, 820)
	tt.Frame()
	if !tt.HasText("查看 第1章 乱世") || !tt.HasText("查看 第2章 老宅") {
		t.Fatalf("the full list is not the default; texts: %q", tt.Texts())
	}
	if err := tt.Click("查看已排除"); err != nil {
		t.Fatalf("no view action on the review bar: %v; texts: %q", err, tt.Texts())
	}
	tt.Frame()
	if a.chapterScope != chapterListExcluded {
		t.Errorf("scope = %v, want the excluded chapters only", a.chapterScope)
	}
	if !tt.HasText("查看 第2章 老宅") || !tt.HasText("查看 第4章 相聚") {
		t.Errorf("excluded chapters are missing from the filtered list; texts: %q", tt.Texts())
	}
	if tt.HasText("查看 第1章 乱世") || tt.HasText("查看 第3章 表姐") || tt.HasText("查看 第5章 拜师") {
		t.Errorf("included chapters stayed in the filtered list; texts: %q", tt.Texts())
	}
	for _, want := range []string{"已排除 2", "这些章节不会写进导出文件，点开仍可阅读。", "AI 建议排除 · 重复", "AI 建议排除 · 非正文"} {
		if !tt.HasText(want) {
			t.Errorf("the excluded list does not show %q; texts: %q", want, tt.Texts())
		}
	}

	// A row in the excluded list still opens the chapter's text.
	if err := tt.Click("查看 第2章 老宅"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.readerOpen || a.readerOrder != 2 {
		t.Fatalf("reading an excluded chapter opened reader=%v order=%d", a.readerOpen, a.readerOrder)
	}
	if err := tt.Click("关闭"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.readerOpen {
		t.Error("the reader stayed open")
	}

	// Closing the AI notice dismisses its marks, not the filter or the
	// exclusions. The filter is still one click from the full list.
	tt = ui.NewTester(a.view, 1280, 820)
	tt.Frame()
	if err := tt.Click("关闭"); err != nil {
		t.Fatalf("no close action on the review bar: %v", err)
	}
	tt.Frame()
	if a.chapterScope != chapterListExcluded {
		t.Errorf("closing the review notice changed the scope to %v", a.chapterScope)
	}
	if excluded := a.session.Excluded(); !excluded[2] || !excluded[4] {
		t.Errorf("closing the review notice changed exclusions: %v", excluded)
	}
	if !tt.HasText("查看 第2章 老宅") || tt.HasText("AI 建议排除") {
		t.Errorf("the list after closing the notice is wrong; texts: %q", tt.Texts())
	}

	if err := tt.Click("全部"); err != nil {
		t.Fatalf("no full-list segment: %v", err)
	}
	tt.Frame()
	if a.chapterScope != chapterListAll {
		t.Errorf("scope after choosing 全部 = %v", a.chapterScope)
	}
	if !tt.HasText("查看 第1章 乱世") || !tt.HasText("查看 第5章 拜师") || !tt.HasText("查看 第2章 老宅") {
		t.Errorf("full chapter list did not return; texts: %q", tt.Texts())
	}
}

// Excluded is a fact about the export, not an AI mark: chapters unticked by
// hand, or saved from an earlier session, are just as visible. The filter
// also survives edits and resets only with the book's screen.
func TestTheExcludedListCountsAndRestoresChapters(t *testing.T) {
	a := testApp(t)
	a.session.catalog = &BookCatalog{Title: "一本书", SourceURL: "https://www.69shuba.com/book/1/", Chapters: sampleRefs(5)}
	a.session.chapters = sampleChapters(5)
	a.aiSuggestions = []aiSuggestion{
		{Order: 2, Kind: "duplicate", Reason: "与第1章重复"},
		{Order: 4, Kind: "non-chapter", Reason: "请假条"},
	}
	a.aiNoticed = true
	// Order 5 is excluded by hand: there is no AI suggestion for it.
	a.session.ExcludeOrders([]int{2, 4, 5})

	tt := ui.NewTester(a.view, 1280, 820)
	tt.Frame()
	if err := tt.Click("已排除 3"); err != nil {
		t.Fatalf("no excluded segment: %v; texts: %q", err, tt.Texts())
	}
	tt.Frame()
	wantExcluded := map[int]bool{2: true, 4: true, 5: true}
	for i, chapter := range a.session.Chapters() {
		want := wantExcluded[i+1]
		if got := tt.HasText("查看 " + chapter.Title); got != want {
			t.Errorf("row %d (%s) shown = %v, want %v; texts: %q", i+1, chapter.Title, got, want, tt.Texts())
		}
	}
	if !tt.HasText("查看 第5章 拜师") {
		t.Errorf("a chapter excluded by hand is missing; texts: %q", tt.Texts())
	}
	if !tt.HasText("AI 建议排除 · 重复") || !tt.HasText("AI 建议排除 · 非正文") {
		t.Errorf("the AI reasons are missing from the excluded list; texts: %q", tt.Texts())
	}

	// Editing is still the way back into the export. Restoring one chapter
	// removes its row and moves every count at once.
	if err := tt.Click("编辑"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("导出 第2章 老宅"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("查看 第2章 老宅") {
		t.Errorf("a restored chapter stayed in the excluded list; texts: %q", tt.Texts())
	}
	for _, want := range []string{"已排除 2", "导出 3 / 5 章", "AI 建议排除 1 章"} {
		if !tt.HasText(want) {
			t.Errorf("after restoring one chapter the list does not show %q; texts: %q", want, tt.Texts())
		}
	}

	// Restoring the last excluded chapter leaves the view on its own empty
	// state, with a way back to the whole list.
	if err := tt.Click("导出 第4章 相聚"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("导出 第5章 拜师"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.chapterScope != chapterListExcluded {
		t.Errorf("restoring every chapter changed the scope to %v", a.chapterScope)
	}
	for _, want := range []string{"已排除 0", "导出 5 / 5 章", "没有已排除的章节", "当前所有章节都会导出。", "查看全部", "AI 建议排除的章节已全部恢复。"} {
		if !tt.HasText(want) {
			t.Errorf("the empty excluded view does not show %q; texts: %q", want, tt.Texts())
		}
	}
	if tt.HasText("查看 第1章 乱世") {
		t.Errorf("the empty excluded view still lists chapters; texts: %q", tt.Texts())
	}
	if err := tt.Click("查看全部"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.chapterScope != chapterListAll || !tt.HasText("查看 第1章 乱世") {
		t.Errorf("查看全部 did not return to the full list; scope=%v texts=%q", a.chapterScope, tt.Texts())
	}

	// Leaving the book's screen forgets the filter; a new book starts on
	// all its chapters.
	a.chapterScope = chapterListExcluded
	a.resetBookView()
	if a.chapterScope != chapterListAll {
		t.Errorf("resetBookView left scope = %v, want all", a.chapterScope)
	}
}

// A review finishing while the excluded list is open leaves that filter
// alone, and brings the first new suggestion into view by its row in the
// visible list, not its position among all the chapters.
func TestAIReviewKeepsTheExcludedViewAndRevealsItsFirstSuggestion(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		content, _ := json.Marshal(map[string]any{"exclude": []map[string]any{{
			"o": 5, "kind": "duplicate", "reason": "与第1章重复",
		}}})
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": string(content)}}},
		})
	}))
	defer server.Close()
	oldEndpoint := deepseekEndpoint
	deepseekEndpoint = server.URL
	t.Cleanup(func() { deepseekEndpoint = oldEndpoint })

	a := testApp(t)
	a.aiSettings.DeepSeekKey = "sk-test"
	a.session.catalog = &BookCatalog{Title: "一本书", SourceURL: "https://www.69shuba.com/book/1/", Chapters: sampleRefs(40)}
	a.session.chapters = sampleChapters(40)
	manual := make([]int, 0, 31)
	for order := 10; order <= 40; order++ {
		manual = append(manual, order)
	}
	a.session.ExcludeOrders(manual)
	a.chapterScope = chapterListExcluded

	tt := ui.NewTester(a.view, 1280, 820)
	tt.Frame()
	if tt.HasText("查看 第5章 拜师") || !tt.HasText("查看 第10章 归途") {
		t.Fatalf("the pre-review excluded view is wrong; texts: %q", tt.Texts())
	}

	a.startAIScreen()
	waitFor(t, func() bool { return !a.aiBusy && (a.aiNoticed || a.aiError != "") })
	if a.aiError != "" {
		t.Fatalf("review error: %s", a.aiError)
	}
	if a.chapterScope != chapterListExcluded {
		t.Errorf("the finished review switched the view to %v", a.chapterScope)
	}
	tt.Frame()
	for _, want := range []string{"查看 第5章 拜师", "查看 第10章 归途", "已排除 32", "AI 建议排除 1 章"} {
		if !tt.HasText(want) {
			t.Errorf("the finished review does not show %q in the excluded list; texts: %q", want, tt.Texts())
		}
	}
	if tt.HasText("查看 第1章 乱世") || tt.HasText("查看 第6章 麻烦") {
		t.Errorf("the view left the excluded list; texts: %q", tt.Texts())
	}
}

// Deleting a chapter drops its words for good; the excluded count and view
// follow the chapters that remain rather than the orders the catalog kept.
func TestDeletingAnExcludedChapterLeavesNoGhostInTheList(t *testing.T) {
	a := testApp(t)
	a.session.catalog = &BookCatalog{Title: "一本书", SourceURL: "https://www.69shuba.com/book/1/", Chapters: sampleRefs(4)}
	a.session.chapters = sampleChapters(4)
	a.session.ExcludeOrders([]int{2, 4})
	a.chapterScope = chapterListExcluded

	tt := ui.NewTester(a.view, 1280, 820)
	tt.Frame()
	if !tt.HasText("已排除 2") || !tt.HasText("查看 第2章 老宅") || !tt.HasText("查看 第4章 相聚") {
		t.Fatalf("the excluded view does not start with both chapters; texts: %q", tt.Texts())
	}
	if err := tt.Click("编辑"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("删掉 第2章 老宅"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if kept := len(a.session.Chapters()); kept != 3 {
		t.Fatalf("chapters after deleting = %d, want 3", kept)
	}
	if tt.HasText("查看 第2章 老宅") {
		t.Errorf("the deleted chapter stayed in the view; texts: %q", tt.Texts())
	}
	if !tt.HasText("已排除 1") || tt.HasText("已排除 2") {
		t.Errorf("the excluded count still includes the deleted chapter; texts: %q", tt.Texts())
	}

	if err := tt.Click("删掉 第4章 相聚"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("已排除 0") || !tt.HasText("导出 2 / 2 章") || !tt.HasText("没有已排除的章节") {
		t.Errorf("deleting every excluded chapter did not empty the view; texts: %q", tt.Texts())
	}
}

// AI 整理 is a button of its own in the footer, immediately left of the
// export button. With no key yet the app's settings card opens for the key;
// once saved, the same button runs the review and the result lands in the
// chapter list itself, where the chapters can be ticked back in.
func TestAIReviewFromTheFooter(t *testing.T) {
	deep := &fakeDeepSeek{}
	server := httptest.NewServer(deep.handler(t))
	defer server.Close()
	oldEndpoint := deepseekEndpoint
	deepseekEndpoint = server.URL
	t.Cleanup(func() { deepseekEndpoint = oldEndpoint })

	a := testApp(t)
	a.aiSettingsPath = filepath.Join(t.TempDir(), "ai.json")
	a.session.catalog = &BookCatalog{Title: "一本书", SourceURL: "https://www.69shuba.com/book/1/", Chapters: sampleRefs(3)}
	a.session.chapters = sampleChapters(3)
	a.session.setPhase(PhaseFinished, "完成", "")

	tt := ui.NewTester(a.view, 1280, 820)
	tt.Frame()
	aiRect, ok := tt.Find("AI 整理章节")
	if !ok {
		t.Fatalf("the footer has no AI button; texts: %q", tt.Texts())
	}
	exportRect, ok := tt.Find("再导出一份")
	if !ok {
		t.Fatalf("the footer has no export button; texts: %q", tt.Texts())
	}
	if aiRect.X >= exportRect.X {
		t.Errorf("the AI button is not left of the export button: %+v vs %+v", aiRect, exportRect)
	}

	if err := tt.Click("AI 整理章节"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.showSettings {
		t.Fatal("without a key, AI 整理 opened no settings card")
	}
	if a.aiBusy {
		t.Error("the review started without a key")
	}
	if !tt.HasText("设置") || tt.HasText("AI 设置") {
		t.Errorf("the settings card is not the app's settings; texts: %q", tt.Texts())
	}

	a.aiKeyInput = "sk-test"
	tt.Frame()
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.showSettings {
		t.Error("the settings card stayed open after saving")
	}
	if a.aiSettings.DeepSeekKey != "sk-test" {
		t.Errorf("key = %q", a.aiSettings.DeepSeekKey)
	}
	if got := loadAISettings(a.aiSettingsPath); got.DeepSeekKey != "sk-test" {
		t.Errorf("saved settings = %+v", got)
	}

	tt = ui.NewTester(a.view, 1280, 820)
	tt.Frame()
	if err := tt.Click("AI 整理章节"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return !a.aiBusy && (a.aiNoticed || a.aiError != "") })
	if a.aiError != "" {
		t.Fatalf("review error: %s", a.aiError)
	}
	if !a.aiNoticed || len(a.aiSuggestions) != 2 {
		t.Fatalf("review did not land in the list: noticed=%v suggestions=%+v", a.aiNoticed, a.aiSuggestions)
	}
	excluded := a.session.Excluded()
	if len(excluded) != 2 || !excluded[1] || !excluded[2] {
		t.Errorf("excluded = %v, want chapters 1 and 2", excluded)
	}
	if len(a.session.Chapters()) != 3 {
		t.Errorf("chapters = %d, want the text kept", len(a.session.Chapters()))
	}
	tt.Frame()
	for _, want := range []string{"AI 建议排除 2 章", "AI 建议排除 · 重复", "AI 建议排除 · 非正文", "导出 1 / 3 章"} {
		if !tt.HasText(want) {
			t.Errorf("the chapter list does not show %q; texts: %q", want, tt.Texts())
		}
	}
	if a.sheetOpen() {
		t.Error("the review opened a dialog instead of staying in the list")
	}

	// Restoring puts the two chapters back and clears the marks.
	if err := tt.Click("全部恢复"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if excluded := a.session.Excluded(); len(excluded) != 0 {
		t.Errorf("excluded after restoring = %v, want none", excluded)
	}
	if tt.HasText("AI 建议排除 2 章") {
		t.Errorf("the review notice stayed after restoring; texts: %q", tt.Texts())
	}
}

// A wrong key is reported in the footer, not swallowed.
func TestAIReviewShowsAWrongKey(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":{"message":"Authentication Fails"}}`)
	}))
	defer server.Close()
	oldEndpoint := deepseekEndpoint
	deepseekEndpoint = server.URL
	t.Cleanup(func() { deepseekEndpoint = oldEndpoint })

	a := testApp(t)
	a.aiSettings.DeepSeekKey = "sk-wrong"
	a.session.catalog = &BookCatalog{Title: "一本书", SourceURL: "https://www.69shuba.com/book/1/", Chapters: sampleRefs(3)}
	a.session.chapters = sampleChapters(3)

	a.startAIScreen()
	waitFor(t, func() bool { return !a.aiBusy && a.aiError != "" })
	if !strings.Contains(a.aiError, "API Key") {
		t.Errorf("error = %q, want it to name the key", a.aiError)
	}
	if a.aiNoticed {
		t.Error("a failed review left marks in the chapter list")
	}
	tt := ui.NewTester(a.view, 1280, 820)
	tt.Frame()
	if !tt.HasText(a.aiError) {
		t.Errorf("the footer does not show the AI error; texts: %q", tt.Texts())
	}
}
