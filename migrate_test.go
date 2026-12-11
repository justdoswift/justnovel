package main

import (
	"os"
	"path/filepath"
	"testing"
)

// A rename makes a new, empty data directory; the app has to bring the old
// one over rather than come up with an empty shelf.
func TestTheOldDataDirectoryIsAdopted(t *testing.T) {
	root := t.TempDir()
	// adoptLegacyData looks under the home directory's Library/Application
	// Support, so the test builds that shape inside a temporary home.
	t.Setenv("HOME", root)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(home, "Library", "Application Support", legacyAppName)
	current := filepath.Join(home, "Library", "Application Support", "Just Novel")
	if err := os.MkdirAll(filepath.Join(legacy, "history", "books"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "history", "index.json"), []byte(`[{"id":"a"}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "history", "books", "a.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(current, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := adoptLegacyData(current); err != nil {
		t.Fatalf("adopt: %v", err)
	}

	for _, rel := range []string{"history/index.json", "history/books/a.json"} {
		if _, err := os.Stat(filepath.Join(current, rel)); err != nil {
			t.Errorf("%s did not come over: %v", rel, err)
		}
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Error("the old directory is still there, so a later launch would take it again")
	}
}

// An install that already has its own history keeps it: adopting must never
// overwrite work done after the rename.
func TestAdoptingKeepsWhatTheNewDirectoryHas(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	home, _ := os.UserHomeDir()
	legacy := filepath.Join(home, "Library", "Application Support", legacyAppName)
	current := filepath.Join(home, "Library", "Application Support", "Just Novel")
	if err := os.MkdirAll(filepath.Join(legacy, "history"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(current, "history"), 0o755); err != nil {
		t.Fatal(err)
	}
	own := filepath.Join(current, "history", "index.json")
	if err := os.WriteFile(own, []byte("own"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := adoptLegacyData(current); err != nil {
		t.Fatalf("adopt: %v", err)
	}

	got, err := os.ReadFile(own)
	if err != nil || string(got) != "own" {
		t.Errorf("the new directory's own history = %q, %v, want it untouched", got, err)
	}
}
