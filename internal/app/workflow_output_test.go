package app

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/spacebackup"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPublishingPreviewAndNewImageOutput(t *testing.T) {
	a, tt := newTestApp(t)
	a.publishing.show(a.doc, "publish")
	a.publishing.build()
	if a.publishing.err != "" || a.publishing.html == "" {
		t.Fatal(a.publishing.err)
	}
	tt.Frame()
	a.publishing.show(a.doc, "image")
	a.publishing.template = "quote"
	a.publishing.body = "Short quote"
	a.publishing.build()
	if a.publishing.err != "" || a.publishing.preview == nil {
		t.Fatal(a.publishing.err)
	}
	a.publishing.save("png")
	if _, err := os.Stat(a.publishing.result); err != nil {
		t.Fatal(err)
	}
}
func TestShareCardRejectsOverflow(t *testing.T) {
	if _, err := renderShareCard("quote", "Title", "", strings.Repeat("long ", 10000), 480, 24, false); err == nil {
		t.Fatal("truncated card accepted")
	}
}

func TestPublishingUploadsOnlyExplicitCopyAndKeepsFailureVisible(t *testing.T) {
	a, _ := newTestApp(t)
	a.publishing.show(a.doc, "publish")
	const original = `<img src="data:image/png;base64,YWJj">`
	a.publishing.html = original
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var input struct {
			List []string `json:"list"`
		}
		json.NewDecoder(r.Body).Decode(&input)
		if len(input.List) != 1 {
			t.Error(input)
		} else if b, err := os.ReadFile(input.List[0]); err != nil || string(b) != "abc" {
			t.Error("upload source mismatch", err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"success":true,"result":["https://images.example.org/photo.png"]}`))
	}))
	defer server.Close()
	a.publishing.endpoint = server.URL
	a.trashFile = func(name string) error { return os.Remove(name) }
	if calls != 0 {
		t.Fatal("uploaded without user action")
	}
	a.publishing.publishImages()
	if calls != 1 || a.publishing.err != "" || !strings.Contains(a.publishing.html, "https://images.example.org/photo.png") {
		t.Fatal(calls, a.publishing.err, a.publishing.html)
	}
	if a.doc.ed.Text() == original {
		t.Fatal("source was replaced by output")
	}
	a.publishing.html = original
	a.publishing.endpoint = "https://remote.example.org/upload"
	a.publishing.publishImages()
	if a.publishing.err == "" || a.publishing.html != original {
		t.Fatal("invalid destination altered output")
	}
}
func TestBackupPanelRoundTrip(t *testing.T) {
	a, _ := newTestApp(t)
	a.backups.show()
	a.backups.directory = t.TempDir()
	a.backups.create(false)
	if a.backups.err != "" {
		t.Fatal(a.backups.err)
	}
	plan, err := spacebackup.Inspect(context.Background(), a.backups.result, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Files) == 0 {
		t.Fatal("empty backup")
	}
	a.backups.source = a.backups.result
	a.backups.inspect()
	a.backups.parent = t.TempDir()
	a.backups.restore()
	if a.backups.err != "" {
		t.Fatal(a.backups.err)
	}
	if _, err := os.Stat(filepath.Join(a.backups.result, "Welcome.md")); err != nil {
		t.Fatal(err)
	}
}
func TestEdgeEverWorkflowSnapshots(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT for workflow review")
	for _, size := range []struct{ w, h int }{{1600, 900}, {900, 700}} {
		for _, dark := range []bool{false, true} {
			for _, view := range []string{"navigation", "collapsed", "backup", "publish", "poster", "font"} {
				a, tt := newTestApp(t)
				tt.SetSize(size.w, size.h)
				tt.SetDark(dark)
				switch view {
				case "collapsed":
					a.sidebarHidden = true
				case "backup":
					a.backups.show()
				case "publish":
					a.publishing.show(a.doc, "publish")
					a.publishing.build()
				case "poster":
					a.publishing.show(a.doc, "poster")
					a.publishing.body = "Readable content\n中文内容预览"
					a.publishing.build()
				case "font":
					a.openSettings(tabAppearance)
					a.fonts.openFontPicker(false)
				}
				settle(tt)
				savePNG(t, filepath.Join(dir, view+fmt.Sprint(size.w, dark)+".png"), tt)
			}
		}
	}
}
