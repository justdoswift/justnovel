package main

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// A page that could not be made is an error the window can speak, not a blank
// white field: the person who opens it has to be able to do something.
func TestAFailedPageIsReported(t *testing.T) {
	b := &browserWindow{}
	if err := b.PageError(); err != nil {
		t.Fatalf("a fresh window reports %v, want no error", err)
	}

	// What draw reads after start failed, without a native window to fail in.
	b.mu.Lock()
	b.err = errors.New("web view engine is not ready")
	b.mu.Unlock()

	tt := ui.NewTester(b.draw, 900, 600)
	tt.Frame()
	if !tt.HasText("浏览器会话没能建立：web view engine is not ready") {
		t.Fatalf("the window does not say why it has no page; texts: %q", tt.Texts())
	}
	tt2 := ui.NewTester(b.draw, 900, 600)
	if _, ok := tt2.Find("重试"); !ok {
		t.Error("the failed window offers no way to try again")
	}
}

// A window whose page exists says nothing about errors.
func TestAPageThatExistsReportsNoError(t *testing.T) {
	b := &browserWindow{view: &mygo.WebView{}}
	if err := b.PageError(); err != nil {
		t.Errorf("a window with a page reports %v, want no error", err)
	}
}

// Two callers that need the page at once get one page, and both of them are
// answered: the second waits for the first's attempt instead of starting a
// second, which is what used to freeze the app with the engine waiting on the
// main thread that was itself waiting for the page.
func TestOnlyOnePageIsMadeAtATime(t *testing.T) {
	b := &browserWindow{}
	done := make(chan struct{})
	b.mu.Lock()
	b.making = done
	b.mu.Unlock()

	answered := make(chan bool, 1)
	go func() { answered <- b.ensureView() }()

	select {
	case <-answered:
		t.Fatal("a second caller did not wait for the page being made")
	case <-time.After(50 * time.Millisecond):
	}

	// The maker finishes: the waiter is answered with the page.
	b.mu.Lock()
	b.view = &mygo.WebView{}
	b.making = nil
	b.mu.Unlock()
	close(done)

	select {
	case ok := <-answered:
		if !ok {
			t.Error("the waiter was told there is no page, though there is one")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the waiter never heard back")
	}
}

// A catalog the person opened by hand in the browser window can be read even
// when no operation is waiting for its load event.
func TestAManuallyOpenedCatalogCanBeRead(t *testing.T) {
	source := SourceFor(SourceShuba69)
	panel := newBrowserPanel(source)
	panel.notePage("https://www.69shuba.com/book/90028/")
	if got := panel.Address(); got != "https://www.69shuba.com/book/90028/" {
		t.Fatalf("Address() = %q, want the page the person opened", got)
	}
	session := NewSession(nil, panel, nil, source)
	if !session.CanReadPanelPage() {
		t.Error("a catalog opened by hand offers no read action")
	}
}

// A page that failed to be made leaves nothing claimed: a retry starts a new
// attempt instead of waiting forever on the one that failed.
func TestAFailedPageCanBeTriedAgain(t *testing.T) {
	b := &browserWindow{panel: newBrowserPanel(SourceFor(SourceShuba69))}
	// No native window in a test, so the attempt fails at once.
	b.ensureView()
	if err := b.PageError(); err == nil {
		t.Fatal("a window with no native window reports no reason")
	}
	b.mu.Lock()
	making := b.making
	b.mu.Unlock()
	if making != nil {
		t.Error("the failed attempt is still claimed, so a retry would wait on it")
	}
}
