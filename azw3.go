package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// errNoCalibre is why an AZW3 export cannot run on a machine without Calibre.
var errNoCalibre = errors.New("导出 AZW3 需要先安装 Calibre（calibre-ebook.com），装好后再导出")

// calibreConvert is the Calibre command that turns one book into another. It
// is a variable so a test can stand in for Calibre.
var calibreConvert = func() (string, error) {
	if path, err := exec.LookPath("ebook-convert"); err == nil {
		return path, nil
	}
	// Calibre's app bundle keeps its commands here, and a person who installed
	// it the usual way never adds them to the PATH.
	for _, candidate := range []string{
		"/Applications/calibre.app/Contents/MacOS/ebook-convert",
		filepath.Join(homeDir(), "Applications/calibre.app/Contents/MacOS/ebook-convert"),
	} {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", errNoCalibre
}

// buildAZW3 writes the book as AZW3 by handing the EPUB to Calibre.
//
// AZW3 is Kindle's container: a Palm database of a dozen records, with an
// index of every position in the text. Writing one from scratch would mean
// writing that index, and a file that misses it opens on a Kindle as an empty
// book. Calibre already writes it, and it reads the EPUB this app writes, so
// the export converts instead of reimplementing.
func buildAZW3(settings ExportSettings, chapters []Chapter) ([]byte, error) {
	convert, err := calibreConvert()
	if err != nil {
		return nil, err
	}
	epub, err := BuildEPUB(settings, chapters)
	if err != nil {
		return nil, err
	}

	dir, err := os.MkdirTemp("", "justnovel-azw3-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)

	source := filepath.Join(dir, "book.epub")
	target := filepath.Join(dir, "book.azw3")
	if err := os.WriteFile(source, epub, 0o644); err != nil {
		return nil, err
	}

	// The conversion of a long book takes a while; a book of a few thousand
	// chapters is a few seconds, and this is a backstop against a hung
	// process rather than a budget.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, convert, source, target, "--output-profile", "kindle")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		message := strings.TrimSpace(stderr.String())
		if message == "" {
			message = err.Error()
		}
		return nil, fmt.Errorf("Calibre 转换失败：%s", firstLine(message))
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, errors.New("Calibre 没有写出文件")
	}
	return data, nil
}

// homeDir is the user's home, or "" when it cannot be known.
func homeDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}
