package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
)

var (
	appLogMu   sync.Mutex
	appLogFile *os.File
)

// setupAppLog writes the app's diagnostics to a file beside its data, as well
// as stderr. These logs are what make a browser freeze visible afterwards: the
// window itself is gone, so only what was happening when it stopped remains.
func setupAppLog(path string) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		log.Printf("[app] cannot create log directory: %v", err)
		return
	}
	if info, err := os.Stat(path); err == nil && info.Size() > 4<<20 {
		_ = os.Rename(path, path+".old")
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		log.Printf("[app] cannot open log file %s: %v", path, err)
		return
	}
	appLogMu.Lock()
	appLogFile = file
	appLogMu.Unlock()
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	log.SetPrefix(fmt.Sprintf("[pid %d] ", os.Getpid()))
	log.SetOutput(io.MultiWriter(os.Stderr, file))
	log.Printf("[app] log file: %s", path)
}

func closeAppLog() {
	appLogMu.Lock()
	file := appLogFile
	appLogFile = nil
	appLogMu.Unlock()
	if file != nil {
		_ = file.Sync()
		_ = file.Close()
	}
	log.SetOutput(os.Stderr)
}

// startMainThreadWatchdog logs when the UI thread stops responding, with a
// stack trace of every goroutine. A freeze then leaves evidence even when the
// process is killed before anyone can inspect it.
func startMainThreadWatchdog() {
	var lastBeat atomic.Int64
	lastBeat.Store(time.Now().UnixNano())
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		var unresponsiveSince time.Time
		var lastDump time.Time
		for range ticker.C {
			if !mygo.PostMain(func() { lastBeat.Store(time.Now().UnixNano()) }) {
				return
			}
			last := time.Unix(0, lastBeat.Load())
			blocked := time.Since(last)
			if blocked >= 5*time.Second {
				if unresponsiveSince.IsZero() {
					unresponsiveSince = last
					log.Printf("[hang] UI thread has not responded for %s", blocked.Round(time.Second))
				}
				if lastDump.IsZero() || time.Since(lastDump) >= 15*time.Second {
					lastDump = time.Now()
					buf := make([]byte, 1<<20)
					n := runtime.Stack(buf, true)
					log.Printf("[hang] stack dump after %s unresponsive:\n%s",
						time.Since(unresponsiveSince).Round(time.Second), buf[:n])
				}
			} else if !unresponsiveSince.IsZero() {
				log.Printf("[hang] UI thread responded after %s", time.Since(unresponsiveSince).Round(time.Second))
				unresponsiveSince = time.Time{}
				lastDump = time.Time{}
			}
		}
	}()
}
