package app

import (
	"fmt"
	"path/filepath"
	"testing"
)

func TestAdoptionSnapshots(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to review adopted workflows")
	for _, size := range []struct{ w, h int }{{1200, 820}, {800, 640}} {
		for _, dark := range []bool{false, true} {
			for _, panel := range []string{"tasks", "daily", "assets", "archive", "audio", "workflows", "writing", "sync"} {
				t.Run(fmt.Sprintf("%s-%d-%t", panel, size.w, dark), func(t *testing.T) {
					a, tt := newTestApp(t)
					tt.SetSize(size.w, size.h)
					tt.SetDark(dark)
					switch panel {
					case "tasks":
						a.tasks.show(false)
					case "daily":
						a.tasks.show(true)
					case "assets":
						a.assetBrowser.show()
					case "archive":
						a.chatArchive.show()
					case "audio":
						a.transcription.open = true
					case "workflows":
						a.workflows.open = true
					case "writing":
						a.openSettings(tabWriting)
					case "sync":
						a.docSync.open = true
					}
					settle(tt)
					savePNG(t, filepath.Join(dir, fmt.Sprintf("adoption-%s-%d-%t.png", panel, size.w, dark)), tt)
				})
			}
		}
	}
}
