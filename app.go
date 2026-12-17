package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// app is the window: the session it shows, and the view state that belongs to
// the window alone (which dialog is open, what is selected in a list).
//
// It holds no download state. Everything about the work lives in Session, so
// there is one place that knows what the app is doing.
type app struct {
	win     *mygo.Window
	session *Session
	panel   Panel
	history *History

	// showBrowser brings the site's page forward. It is a view preference: the
	// page stays in the tree either way, because a web view that is not placed
	// never loads.
	showBrowser bool

	// searchDraft is the search field's text while a book or the site's page
	// is open: the field stays empty instead of showing the address that
	// opened the book, and a submit copies the draft into the session.
	searchDraft string

	// Draft of the export settings, edited in its dialog.
	showExport        bool
	draft             ExportSettings
	exportFont        string
	exportFormat      string
	exportFormatIndex int
	coverPreview      ui.ImageSource

	// The catalog's cover, decoded once per book for the toolbar.
	bookCover    ui.ImageSource
	bookCoverKey string

	showHistory    bool
	historyList    []HistorySummary
	historyState   ui.ListState
	historyReveal  bool
	selectedID     string
	historyCover   ui.ImageSource
	historyCoverID string
	historyError   string
	pendingDelete  bool
	// pendingDeleteCurrent marks the confirmation as removing the record the
	// open book belongs to, rather than the row selected in the history sheet.
	pendingDeleteCurrent bool

	// chapterEditing reveals each row's delete action; chapterScope narrows
	// the chapter list to the chapters left out of the export; chapterState
	// is the list's scroll position.
	chapterEditing bool
	chapterScope   int
	chapterState   ui.ListState
	pendingStop    bool
	// readerOpen shows one downloaded chapter's text in a card, and
	// readerOrder is the chapter it shows.
	readerOpen  bool
	readerOrder int

	// The AI chapter review. aiSettingsPath is empty when the app has no data
	// directory (tests), and then nothing is read from or written to disk.
	aiSettingsPath  string
	aiSettings      AISettings
	showSettings    bool
	aiKeyInput      string
	aiKeyError      string
	aiBusy          bool
	aiDone, aiTotal int
	aiError         string
	aiSuggestions   []aiSuggestion
	// aiNoticed says the last review has answered, even when it found
	// nothing: the chapter list still has to say so.
	aiNoticed bool

	logState ui.ListState
}

// newApp builds the window state around a session.
func newApp(session *Session, panel Panel, history *History) *app {
	a := &app{session: session, panel: panel, history: history}
	// The log reads newest first, and a list rests at its top: the chapter
	// that lands next arrives in view without the list having to follow
	// anything, and following its end would keep the oldest rows instead.
	return a
}

// openExportDialog opens the export settings of the current session.
// openInFinder runs the system's open command. It is a variable so a test can
// watch what the reveal button asks for without putting a Finder window on
// someone's screen.
var openInFinder = func(args ...string) error {
	return exec.Command("open", args...).Run()
}

// revealSaved shows the last exported book in Finder, selected in its folder:
// the step after an export is opening the file, not reading a path.
func (a *app) revealSaved() {
	path := a.session.LastSaved()
	target, isDir, ok := revealTarget(path)
	if !ok {
		// Saying so is the point: a button that silently does nothing reads
		// as broken. The file was moved or deleted, and re-exporting is the
		// way back to it.
		detail := "这本书还没有导出过文件。"
		if path != "" {
			detail = filepath.Base(path) + " 不在原来的位置了，可能已被移动或删除，可以再导出一份。"
		}
		a.session.logf(LogWarn, "找不到导出文件", detail)
		return
	}
	// The app is macOS only; if Finder itself fails there is nothing the
	// window can usefully say about it.
	if isDir {
		_ = openInFinder(target)
		return
	}
	_ = openInFinder("-R", target)
}

// revealTarget is the path Finder should show for a saved book.
//
// A history record keeps the file's name, not where it was written, so a bare
// name is resolved against the Downloads folder the app saves to. A file that
// has since been moved or deleted falls back to the folder it was written in:
// showing that folder is still an answer, where doing nothing looked like the
// button was broken.
func revealTarget(path string) (target string, isDir bool, ok bool) {
	if path == "" {
		return "", false, false
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(downloadsDir(), path)
	}
	if info, err := os.Stat(path); err == nil {
		return path, info.IsDir(), true
	}
	dir := filepath.Dir(path)
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		return dir, true, true
	}
	return "", false, false
}

func (a *app) openExportDialog() {
	if a.session.Catalog() == nil || len(a.session.Chapters()) == 0 {
		return
	}
	a.draft = a.session.Catalog().Settings()
	if trimParagraph(a.draft.FrontText) == "" {
		a.draft.FrontText = defaultFrontPageBodyText
	}
	a.exportFont = a.draft.BodyFont.DisplayName()
	a.exportFormat = ParseExportFormat(string(a.draft.Format)).Name()
	a.exportFormatIndex = 0
	for i, name := range []string{FormatEPUB.Name(), FormatTXT.Name(), FormatAZW3.Name()} {
		if name == a.exportFormat {
			a.exportFormatIndex = i
		}
	}
	a.showExport = true
	a.refreshCoverPreview()
}

// catalogCover is the open book's cover, decoded once per book. The site
// serves it with the catalog, so the window can show the real thing instead
// of a letter tile.
func (a *app) catalogCover() ui.ImageSource {
	catalog := a.session.Catalog()
	if catalog == nil || len(catalog.CoverImage) == 0 {
		return nil
	}
	key := catalog.SourceURL + "|" + itoa(len(catalog.CoverImage))
	if key == a.bookCoverKey {
		return a.bookCover
	}
	a.bookCoverKey = key
	a.bookCover = nil
	if bitmap, err := ui.DecodeBitmap(catalog.CoverImage); err == nil {
		a.bookCover = bitmap
	}
	return a.bookCover
}

// refreshCoverPreview decodes the draft's cover once, for the dialog.
func (a *app) refreshCoverPreview() {
	a.coverPreview = nil
	if len(a.draft.CoverImage) == 0 {
		return
	}
	if bitmap, err := ui.DecodeBitmap(a.draft.CoverImage); err == nil {
		a.coverPreview = bitmap
	}
}

// confirmExport applies the edited settings and writes the book.
func (a *app) confirmExport() {
	if a.session.Catalog() == nil {
		return
	}
	for _, preset := range FontPresets {
		if preset.DisplayName() == a.exportFont {
			a.draft.BodyFont = preset
		}
	}
	if author := trimParagraph(a.draft.Author); author != "" {
		a.draft.Author = author
	} else {
		a.draft.Author = unnamedAuthor
	}
	if a.draft.BodyFont == "" {
		a.draft.BodyFont = FontSystem
	}
	a.draft.Format = FormatEPUB
	switch a.exportFormat {
	case FormatTXT.Name():
		a.draft.Format = FormatTXT
	case FormatAZW3.Name():
		a.draft.Format = FormatAZW3
	}
	// The chapters left unchecked are the book's own: the choice is kept with
	// it, so the next export of the same book leaves them out again. The
	// chapter list is the one place that edits it.
	excluded := []int{}
	for order, off := range a.session.Excluded() {
		if off {
			excluded = append(excluded, order)
		}
	}
	slices.Sort(excluded)
	a.draft.Excluded = excluded

	catalog := *a.session.Catalog()
	catalog.ApplySettings(a.draft)
	a.session.catalog = &catalog
	a.showExport = false

	a.session.beginExport(catalog.Settings(), slices.Clone(a.session.Chapters()), a.session.recordID, true)
}

// importCover asks for an image and makes it the book's cover.
func (a *app) importCover() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:   "选择封面",
		Filters: []mygo.FileFilter{{Name: "图片", Extensions: []string{"png", "jpg", "jpeg", "webp"}, MIMETypes: []string{"image/*"}}},
	})
	if err != nil || len(paths) == 0 {
		return
	}
	data, err := os.ReadFile(paths[0])
	if err != nil || len(data) == 0 {
		return
	}
	mediaType, ext := coverTypeFor(paths[0])
	a.draft.CoverImage = data
	a.draft.CoverType = mediaType
	a.draft.CoverExt = ext
	a.refreshCoverPreview()
}

// removeCover clears the draft's cover.
func (a *app) removeCover() {
	a.draft.CoverImage = nil
	a.draft.CoverType = ""
	a.draft.CoverExt = ""
	a.coverPreview = nil
}

// openHistory loads the saved downloads into the dialog.
func (a *app) openHistory() {
	a.historyList = a.history.List()
	a.showHistory = true
	a.historyError = ""
	if a.selectedID == "" || !a.hasRecord(a.selectedID) {
		a.selectedID = ""
		if len(a.historyList) > 0 {
			a.selectedID = a.historyList[0].ID
		}
	}
	a.selectHistory(a.selectedID)
	a.historyReveal = true
}

// openHistoryRecord opens the history dialog on one record, for a row of the
// sidebar's recent list.
func (a *app) openHistoryRecord(id string) {
	a.selectedID = id
	a.openHistory()
}

// selectHistory switches the sheet to a record: its title, its cover and its
// details change, and opening it is the separate step the footer's button
// takes. Nothing is loaded from disk beyond the summary, so moving through a
// long history stays quick.
//
// The cover decodes off the UI thread: a record's jacket is often more than a
// thousand pixels wide, and decoding one took about 13 ms, enough for clicking
// a row to feel like it stuck. The result comes back only if the same record
// is still the chosen one.
func (a *app) selectHistory(id string) {
	a.selectedID = id
	a.historyError = ""
	if id == a.historyCoverID {
		return
	}
	a.historyCoverID = id
	a.historyCover = nil
	meta, ok := a.history.Meta(id)
	if !ok || len(meta.Settings.CoverImage) == 0 {
		return
	}
	data := meta.Settings.CoverImage
	show := func(cover ui.ImageSource) {
		if a.historyCoverID != id {
			return // another record was chosen meanwhile
		}
		a.historyCover = cover
	}
	decode := func() {
		cover, err := ui.DecodeBitmapScaled(data, 240)
		if err != nil {
			return
		}
		show(cover)
	}
	if a.win == nil {
		// No window: a test reads the cover straight after the click.
		decode()
		return
	}
	go func() {
		cover, err := ui.DecodeBitmapScaled(data, 240)
		if err != nil {
			return
		}
		a.win.Update(func() { show(cover) })
	}()
}

// openRecord is what the history sheet does with a record: it puts the
// window back on that download. The book comes back exactly as it was left,
// its progress, its log and its chapters in place, paused if the run did not
// finish; from there it can be carried on, edited or exported. A run in
// flight keeps the window, and the sheet stays up instead of throwing its
// work away.
func (a *app) openRecord(summary HistorySummary) {
	if summary.ID == "" {
		return
	}
	a.selectedID = summary.ID
	if a.session.Busy() {
		a.historyError = "正在下载别的书，先停下来再打开这条记录。"
		return
	}
	saved, ok := a.history.Get(summary.ID)
	if !ok {
		a.historyError = "这条记录的文件找不到了。"
		return
	}
	a.showHistory = false
	a.historyError = ""
	a.resetBookView()
	a.session.ResumeRecord(saved)
}

// selectedSummary is the row the dialog shows, from the index it already
// read: the sheet draws from this, never from the record's chapters.
func (a *app) selectedSummary() (HistorySummary, bool) {
	for _, summary := range a.historyList {
		if summary.ID == a.selectedID {
			return summary, true
		}
	}
	return HistorySummary{}, false
}

// hasRecord reports whether the list holds a record.
func (a *app) hasRecord(id string) bool {
	for _, record := range a.historyList {
		if record.ID == id {
			return true
		}
	}
	return false
}

// selectedRecord is the record the dialog shows, with its chapters.
func (a *app) selectedRecord() (HistoryRecord, bool) {
	if a.selectedID == "" {
		return HistoryRecord{}, false
	}
	return a.history.Get(a.selectedID)
}

// deleteHistory removes the selected record.
func (a *app) deleteHistory() {
	if a.selectedID == "" {
		return
	}
	if err := a.history.Delete(a.selectedID); err != nil {
		a.historyError = "删除历史记录失败：" + err.Error()
		return
	}
	a.historyList = a.history.List()
	a.selectedID = ""
	if len(a.historyList) > 0 {
		a.selectedID = a.historyList[0].ID
	}
	a.selectHistory(a.selectedID)
	a.pendingDelete = false
	a.pendingDeleteCurrent = false
}

// deleteCurrentHistory removes the record the open book belongs to. Any run
// still writing that record is stopped first, and the window returns to the
// shelf because the book it was showing no longer has a record to reopen.
func (a *app) deleteCurrentHistory() {
	id := a.session.RecordID()
	if id == "" {
		a.pendingDeleteCurrent = false
		return
	}
	if a.session.Phase() == PhaseDownloading {
		a.session.stopDownload()
	}
	if err := a.history.Delete(id); err != nil {
		a.historyError = "删除历史记录失败：" + err.Error()
		a.pendingDeleteCurrent = false
		return
	}
	a.session.Back()
	a.resetBookView()
	a.historyList = a.history.List()
	a.selectedID = ""
	if len(a.historyList) > 0 {
		a.selectedID = a.historyList[0].ID
	}
	a.selectHistory(a.selectedID)
	a.pendingDelete = false
	a.pendingDeleteCurrent = false
}

// recentRecords is the short list the empty screen shows.
func (a *app) recentRecords(limit int) []HistorySummary {
	if a.history == nil {
		return nil
	}
	records := a.history.List()
	if len(records) > limit {
		records = records[:limit]
	}
	return records
}

// humanBytes formats a byte count the way Finder does.
func humanBytes(n int64) string {
	units := []string{"B", "KB", "MB", "GB"}
	value := float64(n)
	unit := 0
	for value >= 1024 && unit < len(units)-1 {
		value /= 1024
		unit++
	}
	if unit == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", value, units[unit])
}

// downloadsDir is where a finished book is saved. It is a variable so a test
// can point an export at a temporary directory instead of writing into the
// user's real Downloads folder.
var downloadsDir = func() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return filepath.Join(home, "Downloads")
}

// uniqueDownloadPath picks a Downloads path that does not overwrite an
// earlier export.
func uniqueDownloadPath(name string) string {
	dir := downloadsDir()
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	path := filepath.Join(dir, name)
	for i := 2; ; i++ {
		if _, err := os.Stat(path); err != nil {
			return path
		}
		path = filepath.Join(dir, fmt.Sprintf("%s-%d%s", base, i, ext))
	}
}
