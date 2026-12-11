package main

import (
	"errors"
	"testing"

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
