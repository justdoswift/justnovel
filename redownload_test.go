package main

import (
	"path/filepath"
	"testing"
)

// A finished book can be fetched again from scratch: the catalog is read
// again from the site (so a fixed or deduplicated catalog is picked up), and
// the download starts by itself once the fresh catalog is in.
func TestRedownloadReadsTheCatalogAgainAndStartsByItself(t *testing.T) {
	server := newFakeSite(t, 3)
	defer server.Close()
	useTempDownloads(t)

	source := fakeSource(server)
	history := NewHistory(filepath.Join(t.TempDir(), "history"))
	page := &fakePage{}
	panel := newFakePanel(page, source)
	session := NewSession(nil, panel, history, source)

	*session.Input() = server.URL + "/book/90028/"
	session.openSource()
	page.finishLoad()
	waitFor(t, func() bool { return session.Phase() == PhaseCatalogReady })

	session.startDownload()
	waitFor(t, func() bool { return session.Phase() == PhaseFinished })

	session.Redownload()
	if got := session.Phase(); got != PhaseParsing {
		t.Fatalf("phase after 重新下载 = %v, want parsing a fresh catalog", got)
	}
	if session.Catalog() != nil {
		t.Fatal("the old catalog was kept; the site is not being read again")
	}
	if got := *session.Input(); got != server.URL+"/book/90028/" {
		t.Errorf("the field lost the book's address: %q", got)
	}

	page.finishLoad()
	waitFor(t, func() bool {
		p := session.Phase()
		return p == PhaseFinished || p == PhaseFailed || p == PhaseCatalogReady
	})
	if got := session.Phase(); got != PhaseFinished {
		t.Fatalf("after the fresh catalog the run should have gone through by itself: phase = %v, err = %v", got, session.LastErr())
	}
	if n := len(session.Chapters()); n != 3 {
		t.Errorf("chapters = %d, want the book downloaded again", n)
	}
}
