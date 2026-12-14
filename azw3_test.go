package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// AZW3 is written by Calibre from the EPUB this app makes, so a machine
// without Calibre says so instead of writing a file a Kindle cannot open.
func TestAZW3NeedsCalibre(t *testing.T) {
	original := calibreConvert
	t.Cleanup(func() { calibreConvert = original })
	calibreConvert = func() (string, error) { return "", errNoCalibre }

	_, err := buildAZW3(ExportSettings{Title: "一本书"}, sampleChapters(1))
	if !errors.Is(err, errNoCalibre) {
		t.Fatalf("err = %v, want the Calibre message", err)
	}
	if !strings.Contains(err.Error(), "Calibre") {
		t.Errorf("the message does not say what to install: %q", err)
	}
}

// The conversion hands Calibre an EPUB and reads back what it wrote, so a
// stand-in converter proves the wiring without Calibre.
func TestAZW3IsConvertedFromTheEPUB(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "ebook-convert")
	// The stand-in writes a marker so the test can see it was asked for the
	// EPUB, the target and the Kindle profile.
	body := "#!/bin/sh\n" +
		"echo \"$@\" > " + filepath.Join(dir, "args") + "\n" +
		"printf 'azw3-bytes' > \"$2\"\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}

	original := calibreConvert
	t.Cleanup(func() { calibreConvert = original })
	calibreConvert = func() (string, error) { return script, nil }

	settings := ExportSettings{Title: "一本书", Author: "某人", Format: FormatAZW3}
	data, err := buildAZW3(settings, sampleChapters(2))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "azw3-bytes" {
		t.Errorf("the export holds %q, want what the converter wrote", data)
	}

	args, err := os.ReadFile(filepath.Join(dir, "args"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(args), "--output-profile kindle") {
		t.Errorf("Calibre was not asked for the Kindle profile: %q", args)
	}
	fields := strings.Fields(string(args))
	if len(fields) < 2 || !strings.HasSuffix(fields[0], ".epub") || !strings.HasSuffix(fields[1], ".azw3") {
		t.Errorf("Calibre was not handed an EPUB and an AZW3 target: %q", args)
	}
}
