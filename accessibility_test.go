package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// The empty window has one input, and the keyboard reaches it without a click:
// a person opens the app and types, as in any other downloader.
func TestKeyboardReachesTheStartField(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.view, 1280, 820)
	tt.Frame()

	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("the empty library should focus its start field")
	}
	tt.Type("https://www.69shuba.com/book/90028/")
	tt.Key(0, ui.KeyEnter)
	if got := *a.session.Input(); got != "https://www.69shuba.com/book/90028/" {
		t.Fatalf("input = %q, want the typed address", got)
	}
	if a.session.Phase() != PhaseParsing {
		t.Fatalf("phase = %v, want parsing after Enter", a.session.Phase())
	}

	// The toolbar stays reachable from the field: Tab leaves it for the
	// window's own controls rather than trapping the keyboard in the page.
	tt = ui.NewTester(a.view, 1280, 820)
	tt.Frame()
	found := false
	for i := 0; i < 6; i++ {
		tt.Key(0, ui.KeyTab)
		if tt.Focused("历史") {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("Tab should reach History from the start field")
	}
}
