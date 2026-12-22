package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
)

// Session owns the work: the site, the book, the run, and the phase they are
// in. It is the only place that decides what the app is doing.
//
// Phase is the single source of truth. "Is it busy", "can it pause", "does the
// browser have to be in front" are all derived from it. The old app kept a
// Phase plus five independent booleans that each meant something similar, and
// the catalog load deadlocked because two of them disagreed about whether the
// app was busy.
//
// Concurrency: mu guards every field below. The public methods lock; the
// *Locked helpers assume the lock is already held, so a method can call
// another without deadlocking. Goroutines reach the state through update,
// which is the one funnel that takes the lock and then redraws.
type Session struct {
	mu sync.Mutex

	win     *mygo.Window
	panel   Panel
	history *History

	source Source
	phase  Phase

	// message and detail explain the phase to the user.
	message string
	detail  string

	// input is what the user typed: a title to search, or an address to open.
	// The text field writes it directly on the UI thread, which is why it is
	// exposed as a pointer rather than through a setter.
	input string

	hits    []SearchHit
	catalog *BookCatalog

	chapters []Chapter
	next     int
	recordID string

	// navSeq numbers the page load the app is waiting for. A load event that
	// belongs to an older navigation is ignored, so a slow page from a
	// previous attempt cannot read a catalog the user no longer wants.
	navSeq int

	// Each operation owns its cancellation. Sharing one cancel function let a
	// completed search clear the download's cancellation, so Pause looked like
	// it worked but could not stop the run.
	searchCancel   context.CancelFunc
	catalogCancel  context.CancelFunc
	downloadCancel context.CancelFunc
	exportCancel   context.CancelFunc
	searchDeadline *time.Timer
	// opSeq invalidates every outstanding asynchronous result when the user
	// starts a different operation or switches sites.
	opSeq uint64
	// panelSearch says the search in flight runs in the site's page rather
	// than over plain HTTP, so the page has to be in front while it does.
	// A plain search never brings the page forward.
	panelSearch bool
	// searchQueries holds the keywords for the browser search in flight, in
	// order: the typed query first, then any shorter fallbacks the source
	// offers. searchIndex is the keyword the panel is showing now.
	searchQueries []string
	searchIndex   int
	// stopping tells the download goroutine that the run was stopped on
	// purpose, rather than paused. It is atomic because the goroutine reads it
	// while the UI thread writes it, without taking the lock.
	stopping atomic.Bool
	// downloadDone is closed when the run's goroutine has left, so a stop can
	// wait for the traveller to be gone before it reports the run ended.
	downloadDone chan struct{}

	// progress is the run's snapshot. It is written with the phase, never on
	// its own, so a stale snapshot cannot outlive the run it describes.
	progress *Progress

	// log is the run's execution log, newest last: what the crawler did, in
	// the order it did it.
	log    []LogLine
	logSeq int

	// startedAt and startCount time the run, so the sheet can estimate what
	// is left from the pace it has actually kept.
	startedAt  time.Time
	startCount int

	lastSaved string
	lastErr   error

	// redownloadPending is set while a catalog is being read again for a
	// book already in the window: once the fresh catalog is in, the run
	// starts by itself instead of waiting for another click.
	redownloadPending bool

	// autoResumeAt is when a rate-limited run tries again by itself. The
	// countdown shows it, and the manual resume button stays available: the
	// wait is a convenience, not a lock. autoResumeGen invalidates a
	// countdown whose run the user has moved past.
	autoResumeAt  time.Time
	autoResumeGen int

	// waitUntil is when a rate-limited request in flight may start again, so
	// a run that is waiting reads as waiting rather than stuck. waitGen
	// invalidates a redraw loop whose wait is over.
	waitUntil time.Time
	waitGen   int
}

// autoResumeWait is how long a rate-limited run waits before it tries the
// same chapter again.
const autoResumeWait = 30 * time.Second

// AutoResumeLeft is how many seconds a rate-limited run has left before it
// continues by itself; 0 when none is scheduled.
func (s *Session) AutoResumeLeft() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.autoResumeLeftLocked()
}

func (s *Session) autoResumeLeftLocked() int {
	if s.autoResumeAt.IsZero() {
		return 0
	}
	left := int(time.Until(s.autoResumeAt).Seconds() + 0.999)
	if left < 0 {
		return 0
	}
	return left
}

// WaitLeft is how many seconds a rate-limited request has left before it
// tries again; 0 when nothing is waiting.
func (s *Session) WaitLeft() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.waitUntil.IsZero() {
		return 0
	}
	left := int(time.Until(s.waitUntil).Seconds() + 0.999)
	if left < 0 {
		return 0
	}
	return left
}

// noteWait records a rate-limit wait the crawler started, or cleared (zero).
func (s *Session) noteWait(delay time.Duration) {
	s.update(func() {
		s.waitGen++
		if delay <= 0 {
			s.waitUntil = time.Time{}
			return
		}
		s.waitUntil = time.Now().Add(delay)
		gen := s.waitGen
		go s.redrawWhileWaiting(gen)
	})
}

// redrawWhileWaiting keeps the countdown moving without changing state.
func (s *Session) redrawWhileWaiting(gen int) {
	for {
		time.Sleep(500 * time.Millisecond)
		s.mu.Lock()
		if gen != s.waitGen || s.waitUntil.IsZero() || s.phase != PhaseDownloading {
			s.mu.Unlock()
			return
		}
		if time.Now().After(s.waitUntil) {
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
		s.invalidate()
	}
}

// NewSession starts a session on a site, with nothing open.
func NewSession(win *mygo.Window, panel Panel, history *History, source Source) *Session {
	return &Session{win: win, panel: panel, history: history, source: source, phase: PhaseIdle}
}

// Source is the site the session reads.
func (s *Session) Source() Source {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.source
}

// Phase is what the session is doing right now.
func (s *Session) Phase() Phase {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.phase
}

// Busy reports whether the session blocks a new piece of work. It asks the
// phase, so there is exactly one answer.
func (s *Session) Busy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.phase.Busy()
}

// Message is the phase's headline detail, when it has one.
func (s *Session) Message() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.message
}

// Detail is the longer explanation under the headline.
func (s *Session) Detail() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.detail
}

// Input is the text field's binding: a title, or an address.
func (s *Session) Input() *string { return &s.input }

// Hits are the books the last search found.
func (s *Session) Hits() []SearchHit {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hits
}

// Catalog is the book the session read, if any.
func (s *Session) Catalog() *BookCatalog {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.catalog
}

// Chapters are the chapters downloaded so far.
func (s *Session) Chapters() []Chapter {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.chapters
}

// Next is the index of the chapter the run is on.
func (s *Session) Next() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.next
}

// RecordID is the history record the open book is saved under, empty before
// the first chapter is kept.
func (s *Session) RecordID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.recordID
}

// LastSaved is the path of the last EPUB written.
func (s *Session) LastSaved() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastSaved
}

// LastErr is the error that put the session in its failed phase.
func (s *Session) LastErr() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastErr
}

// Progress is the run's snapshot, or nil before a run starts.
func (s *Session) Progress() *Progress {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.progress
}

// Log is the run's execution log, oldest first.
func (s *Session) Log() []LogLine {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.log
}

// Panel is the site's browser.
func (s *Session) Panel() Panel { return s.panel }

// WantsPanel reports whether the site's page has to be in front of the user:
// a search that has to run in the browser, or a site that asked for a human.
//
// It is derived from the phase and from where the search is running, not set
// by a callback, so the window can ask it on every frame and get the same
// answer. A plain search counts as searching too, and must not bring the page
// forward: the answer arrives over HTTP in about a second, and a page that
// appeared and vanished in that time read as the window bouncing.
func (s *Session) WantsPanel() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch s.phase {
	case PhaseSearching:
		return s.panelSearch
	case PhaseFailed:
		return s.lastErr != nil && needsManualVerification(s.lastErr)
	}
	return false
}

// CanPause reports whether the running download can be paused.
func (s *Session) CanPause() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.phase == PhaseDownloading
}

// CanResume reports whether a paused or failed download can continue.
func (s *Session) CanResume() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.canResumeLocked()
}

func (s *Session) canResumeLocked() bool {
	if s.catalog == nil || s.downloadCancel != nil {
		return false
	}
	if s.phase != PhasePaused && s.phase != PhaseFailed {
		return false
	}
	return s.next < len(s.catalog.Chapters)
}

// CanSkip reports whether the failed chapter can be dropped and the run
// continued.
func (s *Session) CanSkip() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.canSkipLocked()
}

func (s *Session) canSkipLocked() bool {
	return s.phase == PhaseFailed && s.catalog != nil && s.next < len(s.catalog.Chapters)
}

// CanStart reports whether the catalog is ready and the run has not begun.
func (s *Session) CanStart() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.canStartLocked()
}

func (s *Session) canStartLocked() bool {
	return s.catalog != nil && s.phase == PhaseCatalogReady
}

// CanExport reports whether what is downloaded can be written as an EPUB.
func (s *Session) CanExport() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.canExportLocked()
}

func (s *Session) canExportLocked() bool {
	return len(s.chapters) > 0 && !s.phase.Busy()
}

// HasResults reports whether a search found books to show.
func (s *Session) HasResults() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.phase == PhaseIdle && len(s.hits) > 0
}

// setPhaseLocked moves the session to a phase and records what it means. Every
// transition goes through here, so no field can disagree with the phase.
func (s *Session) setPhaseLocked(phase Phase, message, detail string) {
	s.phase = phase
	s.message = message
	s.detail = detail
	// Leaving the searching phase ends the browser's turn: the flag is set
	// per search and must not outlive the one it belonged to.
	if phase != PhaseSearching {
		s.panelSearch = false
	}
}

// failLocked records an error and the phase it leaves the session in.
func (s *Session) failLocked(err error) {
	s.lastErr = err
	s.setPhaseLocked(PhaseFailed, err.Error(), "")
}

// resetLocked forgets the book and its chapters, and stops whatever was
// running.
func (s *Session) resetLocked() {
	s.invalidateOperationsLocked()
	s.stopping.Store(false)
	s.catalog = nil
	s.chapters = nil
	s.next = 0
	s.recordID = ""
	s.lastSaved = ""
	s.lastErr = nil
	s.redownloadPending = false
	s.progress = nil
	s.startedAt = time.Time{}
	s.startCount = 0
	s.setPhaseLocked(PhaseIdle, "", "")
}

// invalidateOperationsLocked cancels work that belongs to the previous book or
// operation. It is deliberately separate from reset: pausing must not cancel a
// search or export, and finishing one operation must not cancel another.
func (s *Session) invalidateOperationsLocked() {
	s.opSeq++
	if s.searchCancel != nil {
		s.searchCancel()
		s.searchCancel = nil
	}
	if s.catalogCancel != nil {
		s.catalogCancel()
		s.catalogCancel = nil
	}
	if s.downloadCancel != nil {
		s.downloadCancel()
		s.downloadCancel = nil
	}
	if s.exportCancel != nil {
		s.exportCancel()
		s.exportCancel = nil
	}
	if s.searchDeadline != nil {
		s.searchDeadline.Stop()
		s.searchDeadline = nil
	}
}

// operationCurrentLocked reports whether a result still belongs to the active
// operation. The phase check alone is not enough: a later search can be in the
// same phase as the one whose result just arrived.
func (s *Session) operationCurrentLocked(seq uint64) bool {
	return seq == s.opSeq
}

// ChooseSource switches the site the window searches on, and searches again
// when the field holds a title rather than an address: someone who typed a
// book's name and got the wrong site's answer is switching so that the same
// name is looked for somewhere else.
//
// A run in flight or an open book keeps its site. Switching under them would
// throw away the chapters already read, so the menu refuses instead.
func (s *Session) ChooseSource(kind SourceKind) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	if s.phase.Busy() || s.catalog != nil || s.source.Kind == kind {
		s.mu.Unlock()
		return false
	}
	query := trimParagraph(s.input)
	isTitle := query != "" && !s.looksLikeAddress(query)
	s.adoptLocked(SourceFor(kind))
	if isTitle {
		// adoptLocked clears the field when the text is not one of the new
		// site's addresses; the title is what is being looked for.
		s.input = query
	}
	s.mu.Unlock()
	if isTitle {
		s.search()
	}
	return true
}

// adopt switches the site, keeping the address when it already belongs to the
// new one.
func (s *Session) adopt(source Source) {
	s.mu.Lock()
	s.adoptLocked(source)
	s.mu.Unlock()
}

func (s *Session) adoptLocked(source Source) {
	if source.Kind == s.source.Kind {
		return
	}
	s.source = source
	if s.source.CatalogURL(s.input) == nil {
		s.input = ""
	}
	s.resetLocked()
	if s.panel != nil {
		s.panel.Configure(source)
	}
}

// statusDetail is the explanation under the status headline.
func (s *Session) statusDetail() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.statusDetailLocked()
}

func (s *Session) statusDetailLocked() string {
	switch s.phase {
	case PhaseIdle:
		return s.source.IdleDetail
	case PhaseSearching:
		return fmt.Sprintf("正在 %s 搜索「%s」。站点要验证时，在浏览器面板里完成。", s.source.Name, trimParagraph(s.input))
	case PhaseParsing:
		return "正在读取目录和章节信息。"
	case PhaseCatalogReady, PhasePaused, PhaseFinished, PhaseStopped, PhaseFailed:
		if s.detail != "" {
			return s.detail
		}
		return s.message
	case PhaseDownloading:
		if s.progress == nil {
			return "正在下载章节。"
		}
		p := s.progress
		text := fmt.Sprintf("已完成 %d / %d 章。\n正在处理：第 %d 章《%s》\n当前方式：%s",
			p.Completed, p.Total, p.CurrentIndex, p.CurrentTitle, p.Transport.Title())
		if p.HasLast {
			text += fmt.Sprintf("\n最近完成：第 %d 章《%s》", p.LastIndex, p.LastTitle)
		}
		return text + "\n" + p.Transport.Detail()
	case PhaseBuilding:
		return "正在写入目录、章节 XHTML 和 OPF 文件。"
	}
	return ""
}

// reset is the test-facing reset.
func (s *Session) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resetLocked()
}

// setPhase is the test-facing phase setter: it takes the lock and records the
// phase the way every transition does.
func (s *Session) setPhase(phase Phase, message, detail string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.setPhaseLocked(phase, message, detail)
}

// logf is the test-facing log append.
func (s *Session) logf(kind LogKind, text, detail string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logfLocked(kind, text, detail)
}

// logReset is the test-facing log reset.
func (s *Session) logReset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logResetLocked()
}

// needsManualVerification reports whether the error means the user has to
// solve the site's challenge in the browser panel.
func needsManualVerification(err error) bool {
	var sessionErr SessionError
	if errors.As(err, &sessionErr) {
		return true
	}
	message := err.Error()
	for _, token := range []string{"Cloudflare", "挑战页", "站点拦截", "完成验证", "站点 Cookie"} {
		if strings.Contains(message, token) {
			return true
		}
	}
	return false
}

// lastTitle is the title of the newest downloaded chapter.
func lastTitle(chapters []Chapter) string {
	if len(chapters) == 0 {
		return ""
	}
	return chapters[len(chapters)-1].Title
}

// lastOrder is the order of the newest downloaded chapter.
func lastOrder(chapters []Chapter) int {
	if len(chapters) == 0 {
		return 0
	}
	return chapters[len(chapters)-1].Order
}

// nextTitle is the title of the chapter at an index.
func nextTitle(catalog BookCatalog, next int) string {
	if next >= 0 && next < len(catalog.Chapters) {
		return catalog.Chapters[next].Title
	}
	if len(catalog.Chapters) > 0 {
		return catalog.Chapters[len(catalog.Chapters)-1].Title
	}
	return "未命名章节"
}

// nextOrder is the order of the chapter at an index.
func nextOrder(catalog BookCatalog, next int) int {
	if next >= 0 && next < len(catalog.Chapters) {
		return catalog.Chapters[next].Order
	}
	return max(len(catalog.Chapters), 1)
}
