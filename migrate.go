package main

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// legacyAppName is the name this app had before "Just Novel".
//
// The user's data directory is named after the app, so a rename makes a new,
// empty one and leaves the histories and downloaded books behind in the old.
// The app read the new one and showed an empty shelf, as if everything the
// person had downloaded were gone.
const legacyAppName = "JustNovel"

// adoptLegacyData moves the data of the app's former name into its own
// directory, once.
//
// It runs only when there is nothing to lose: the new directory has no history
// and the old one has. A copy is made before the old directory is removed, so a
// failure half way leaves the user's data where it was rather than nowhere. An
// error is returned for the caller to log; a missing old directory is not one.
func adoptLegacyData(current string) error {
	if current == "" {
		return nil
	}
	if _, err := os.Stat(filepath.Join(current, "history")); err == nil {
		return nil // this install already has its own data
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	legacy := filepath.Join(home, "Library", "Application Support", legacyAppName)
	if info, err := os.Stat(legacy); err != nil || !info.IsDir() {
		return nil // nothing of the old name to take
	}
	if _, err := os.Stat(filepath.Join(legacy, "history")); err != nil {
		return nil // the old directory holds no history to keep
	}
	if err := copyTree(legacy, current); err != nil {
		return err
	}
	// The data is in its new place now; the old copy is what a second launch
	// would take again, and it would then be the older of the two.
	return os.RemoveAll(legacy)
}

// copyTree copies a directory's contents into dst, creating it as needed.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		return copyFile(path, target)
	})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return nil
}
