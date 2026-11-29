package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// The sidebar is drawn as rows, but it still has to behave like a list of
// buttons: Tab reaches each site and Enter activates the focused one.
func TestSidebarRowsAreKeyboardButtons(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.view, 1280, 820)
	tt.Frame()

	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("the empty library should focus its search field")
	}
	tt.Key(0, ui.KeyTab)
	if !tt.Focused("历史") {
		t.Fatal("Tab from the search field should reach History")
	}
	tt.Key(0, ui.KeyTab)
	if !tt.Focused("69 书吧") {
		t.Fatal("Tab should reach the first site row")
	}
	tt.Key(0, ui.KeyTab)
	if !tt.Focused("飘天文学") {
		t.Fatal("Tab should reach the second site row")
	}
	tt.Key(0, ui.KeyEnter)
	if got := a.session.Source().Name; got != "飘天文学" {
		t.Fatalf("Enter on the focused row switched to %q, want 飘天文学", got)
	}
}
