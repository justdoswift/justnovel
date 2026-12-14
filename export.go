package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
)

// saveDialog asks where to put the export. It is a variable so a test can run
// the export path without a real dialog.
var saveDialog = func(defaultPath string, format ExportFormat) (string, error) {
	return mygo.Dialog.Save(mygo.SaveDialogOptions{
		Title:       "导出 " + format.Name(),
		DefaultPath: defaultPath,
		Filters:     []mygo.FileFilter{{Name: format.Name(), Extensions: []string{format.Ext()}}},
	})
}

// beginExport builds the EPUB and writes it. A finished download saves
// straight to Downloads; a manual export asks where to put the file.
func (s *Session) beginExport(settings ExportSettings, chapters []Chapter, recordID string, askPath bool) {
	if len(selectedChapters(chapters, settings.Excluded)) == 0 {
		message := "当前还没有可导出的章节。"
		if len(chapters) > 0 {
			message = "一章都没有勾选，没有可导出的内容。"
		}
		s.update(func() { s.failLocked(errors.New(message)) })
		return
	}
	format := settings.Format
	if format == "" {
		format = FormatEPUB
	}
	// The chapters left out of the book are decided here, once, so what is
	// logged and what is written are the same list.
	chapters = selectedChapters(chapters, settings.Excluded)
	var op uint64
	s.update(func() {
		s.opSeq++
		op = s.opSeq
		s.setPhaseLocked(PhaseBuilding, "正在生成 "+format.Name()+"…", "")
		s.logfLocked(LogInfo, "开始生成 "+format.Name(), fmt.Sprintf("%d 章", len(chapters)))
	})
	name := ExportFileName(settings.Title, len(chapters), settings.Total, format)

	finish := func(fn func()) {
		s.update(func() {
			if !s.operationCurrentLocked(op) || s.phase != PhaseBuilding {
				return
			}
			fn()
		})
	}

	go func() {
		data, err := buildExport(settings, chapters)
		if err != nil {
			finish(func() { s.failLocked(fmt.Errorf("%s 生成失败：%w", format.Name(), err)) })
			return
		}

		path := uniqueDownloadPath(name)
		if askPath {
			chosen, err := saveDialog(path, format)
			if err != nil {
				finish(func() { s.failLocked(fmt.Errorf("保存失败：%w", err)) })
				return
			}
			if chosen == "" {
				finish(func() { s.setPhaseLocked(PhaseFinished, "已取消导出。", "") })
				return
			}
			path = chosen
		}
		if suffix := "." + format.Ext(); !strings.HasSuffix(strings.ToLower(path), suffix) {
			path += suffix
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			finish(func() { s.failLocked(fmt.Errorf("保存失败：%w", err)) })
			return
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			finish(func() { s.failLocked(fmt.Errorf("保存失败：%w", err)) })
			return
		}
		if recordID != "" && s.history != nil {
			s.history.MarkExported(recordID, filepath.Base(path))
		}

		finish(func() {
			s.lastSaved = path
			s.logfLocked(LogDone, format.Name()+" 已导出", filepath.Base(path))
			s.setPhaseLocked(PhaseFinished, format.Name()+" 已导出："+filepath.Base(path), "")
		})
	}()
}

// buildExport writes the book in the format the settings name.
func buildExport(settings ExportSettings, chapters []Chapter) ([]byte, error) {
	switch settings.Format {
	case FormatTXT:
		return BuildTXT(settings, chapters)
	case FormatAZW3:
		return buildAZW3(settings, chapters)
	}
	return BuildEPUB(settings, chapters)
}

// selectedChapters drops the chapters an export leaves out, keeping the
// catalog's order.
func selectedChapters(chapters []Chapter, excluded []int) []Chapter {
	if len(excluded) == 0 {
		return chapters
	}
	skip := make(map[int]bool, len(excluded))
	for _, order := range excluded {
		skip[order] = true
	}
	out := make([]Chapter, 0, len(chapters))
	for _, chapter := range chapters {
		if !skip[chapter.Order] {
			out = append(out, chapter)
		}
	}
	return out
}
