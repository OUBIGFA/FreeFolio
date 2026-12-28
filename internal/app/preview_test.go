package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/space"
)

func rowRect(a *App, rel string) ui.Rect {
	for _, r := range a.rows {
		if r.rel == rel {
			return r.r
		}
	}
	return ui.Rect{}
}

// Resting on a closed folder for 0.45 s previews its documents, newest
// first; typing filters, ↩ opens the one picked, and leaving closes it.
func TestFolderPreview(t *testing.T) {
	a, tt := newTestApp(t)
	a.state.Favorites = nil
	sp := a.state.ActiveSpace()
	os.WriteFile(filepath.Join(sp.Root, "Journal", "Plans.md"), []byte("# Plans\n"), 0o644)
	a.refreshTree()
	sp.SetExpanded("Journal", false)
	settle(tt)
	r := rowRect(a, "Journal")
	tt.Move(r.X+40, r.Y+r.H/2)
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if a.preview.shown != nil {
		t.Fatal("opened before 0.45 s")
	}
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if s := a.preview.shown; s == nil || s.kind != previewFolder || s.rel != "Journal" {
		t.Fatalf("no folder preview: %+v", s)
	}
	if len(a.preview.items) != 2 || a.preview.items[0].rel != "Journal/Plans.md" {
		t.Fatalf("items %+v", a.preview.items)
	}
	if !tt.HasText("Plans") || tt.Focused("搜索文件夹") {
		t.Fatalf("card: %q", tt.Texts())
	}
	if err := tt.Click("搜索文件夹"); err != nil {
		t.Fatal(err)
	}
	tt.Type("idea")
	tt.Frame()
	if !a.preview.extended || tt.HasText("Plans") {
		t.Fatalf("filter: extended %v, %q", a.preview.extended, tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.doc == nil || a.doc.rel != "Journal/Ideas.md" || !a.preview.closing {
		t.Fatalf("pick: doc %+v closing %v", a.doc, a.preview.closing)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if a.preview.shown != nil {
		t.Fatal("the card did not go")
	}
}

// Leaving the folder and the card closes it after a moment.
func TestPreviewCloses(t *testing.T) {
	a, tt := newTestApp(t)
	a.state.Favorites = nil
	a.state.ActiveSpace().SetExpanded("Journal", false)
	settle(tt)
	r := rowRect(a, "Journal")
	tt.Move(r.X+40, r.Y+r.H/2)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if a.preview.shown == nil {
		t.Fatal("no preview")
	}
	tt.Move(r.X+40, r.Y+300)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if a.preview.shown != nil {
		t.Fatal("still open after leaving")
	}
}

// Resting on a document shows its thumbnail.
func TestDocPreview(t *testing.T) {
	a, tt := newTestApp(t)
	a.state.Favorites = nil
	settle(tt)
	r := rowRect(a, "Journal/Ideas.md")
	tt.Move(r.X+40, r.Y+r.H/2)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if s := a.preview.shown; s == nil || s.kind != previewDoc || s.rel != "Journal/Ideas.md" {
		t.Fatalf("no document preview: %+v", s)
	}
	// The editor paints its text itself: the thumbnail is a second
	// document surface beside the open one.
	surfaces := 0
	for _, s := range tt.Texts() {
		if s == "文档" {
			surfaces++
		}
	}
	if surfaces < 2 {
		t.Fatalf("no thumbnail: %q", tt.Texts())
	}
}

// Hovering a closed folder with many documents lets both wheel and scrollbar
// drag scroll the preview list without snapping back to the first row.
func TestFolderPreviewScrollsWithWheelAndScrollbar(t *testing.T) {
	a, tt := newTestApp(t)
	a.state.Favorites = nil
	sp := a.state.ActiveSpace()
	for i := range 20 {
		name := filepath.Join(sp.Root, "Journal", fmt.Sprintf("Note %02d.md", i))
		if err := os.WriteFile(name, []byte("# Note\n\nBody\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a.refreshTree()
	sp.SetExpanded("Journal", false)
	settle(tt)

	r := rowRect(a, "Journal")
	tt.Move(r.X+40, r.Y+r.H/2)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if a.preview.shown == nil || a.preview.shown.kind != previewFolder {
		t.Fatalf("expected folder preview, got %+v", a.preview.shown)
	}

	// Move into the folder preview list and scroll down with wheel.
	card := a.preview.cardRect
	cx, cy := card.X+card.W/2, card.Y+previewSearchH+60
	tt.Move(cx, cy)
	tt.Frame()
	tt.Scroll(cx, cy, 0, 260)
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	tt.Frame()
	afterWheel := a.preview.listScroll.Y
	if afterWheel <= 0 {
		t.Fatalf("folder preview did not scroll with wheel: scrollY=%v", afterWheel)
	}

	// Drag the scrollbar thumb further down and slightly past the card edge.
	barX := card.X + card.W - 5
	startY := card.Y + previewSearchH + 80
	tt.Move(barX, startY)
	tt.Frame()
	tt.Press(barX, startY)
	tt.Move(barX+24, card.Y+card.H-20)
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	tt.Release(barX+24, card.Y+card.H-20)
	tt.Frame()
	if a.preview.shown == nil || a.preview.closing {
		t.Fatalf("folder preview closed while dragging scrollbar: shown=%+v closing=%v", a.preview.shown, a.preview.closing)
	}
	if a.preview.listScroll.Y <= afterWheel {
		t.Fatalf("folder preview scrollbar drag did not advance scroll: before=%v after=%v", afterWheel, a.preview.listScroll.Y)
	}
}

// Hovering a long document lets both wheel and scrollbar drag scroll the
// preview thumbnail without stealing focus from the main editor.
func TestDocPreviewScrollsWithWheelAndScrollbar(t *testing.T) {
	a, tt := newTestApp(t)
	a.state.Favorites = nil
	sp := a.state.ActiveSpace()
	var b strings.Builder
	b.WriteString("# Long Preview\n\n")
	for i := range 22 {
		fmt.Fprintf(&b, "## Section %02d\n\nParagraph text for scrolling preview thumbnail cleanly across multiple lines.\n\n", i)
	}
	if err := os.WriteFile(filepath.Join(sp.Root, "Journal", "Long.md"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	sp.SetExpanded("Journal", true)
	settle(tt)

	r := rowRect(a, "Journal/Long.md")
	tt.Move(r.X+40, r.Y+r.H/2)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if a.preview.shown == nil || a.preview.shown.kind != previewDoc || a.preview.thumbDoc == nil {
		t.Fatalf("expected doc preview, got shown=%+v thumb=%v", a.preview.shown, a.preview.thumbDoc)
	}

	card := a.preview.cardRect
	cx, cy := card.X+card.W/2, card.Y+12+previewThumbH/2
	tt.Move(cx, cy)
	tt.Frame()
	tt.Scroll(cx, cy, 0, 120)
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	tt.Frame()
	afterWheel := a.preview.thumbDoc.ed.Scroll.Y
	if afterWheel <= 0 {
		t.Fatalf("doc preview did not scroll with wheel: scrollY=%v maxY=%v", afterWheel, a.preview.thumbDoc.ed.Scroll.MaxY)
	}
	if a.preview.thumbDoc.ed.Focused() {
		t.Fatal("doc preview editor must not steal focus")
	}

	// Drag the scrollbar thumb inside the thumbnail paper further down.
	barX := card.X + card.W - 12 - 5
	startY := card.Y + 42
	tt.Move(barX, startY)
	tt.Frame()
	tt.Press(barX, startY)
	tt.Move(barX+20, card.Y+12+previewThumbH-10)
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	tt.Release(barX+20, card.Y+12+previewThumbH-10)
	tt.Frame()
	if a.preview.shown == nil || a.preview.closing {
		t.Fatalf("doc preview closed while dragging scrollbar: shown=%+v closing=%v", a.preview.shown, a.preview.closing)
	}
	if a.preview.thumbDoc.ed.Scroll.Y <= afterWheel {
		t.Fatalf("doc preview scrollbar drag did not advance scroll: before=%v after=%v", afterWheel, a.preview.thumbDoc.ed.Scroll.Y)
	}
}

// TestPreviewSnapshot renders both cards in a light, a dark and a pink
// space, for review.
func TestPreviewSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to render the previews")
	for _, look := range []string{"light", "dark", "pink"} {
		for _, kind := range []string{"folder", "doc"} {
			t.Run(look+"-"+kind, func(t *testing.T) {
				a, tt := newTestApp(t)
				tt.SetSize(1000, 620)
				tt.SetDark(look == "dark")
				a.state.Favorites = nil
				sp := a.state.ActiveSpace()
				if look == "pink" {
					sp.SetTheme(space.NewTheme(1))
				}
				for _, n := range []string{"Journal/周报.md", "Journal/Roadmap.md", "Journal/读书笔记.md"} {
					os.WriteFile(filepath.Join(sp.Root, n), []byte("# "+filepath.Base(n)+"\n\n今天写一点东西，记录想法。\n\n- 一\n- 二\n"), 0o644)
				}
				a.refreshTree()
				rel := "Journal/Ideas.md"
				if kind == "folder" {
					sp.SetExpanded("Journal", false)
					rel = "Journal"
				}
				settle(tt)
				r := rowRect(a, rel)
				tt.Move(r.X+40, r.Y+r.H/2)
				tt.Frame()
				tt.Advance(time.Second)
				tt.Frame()
				tt.Advance(time.Second)
				tt.Frame()
				if target := a.preview.shown; target == nil || target.rel != rel {
					t.Fatalf("preview is missing for %s", rel)
				}
				writePNG(t, filepath.Join(dir, "preview-"+look+"-"+kind+".png"), tt.Image())
			})
		}
	}
}
