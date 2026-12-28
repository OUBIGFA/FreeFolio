package app

import (
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// sectionOf is where rel's row is: "pinned", "today" or "".
func sectionOf(a *App, rel string) string {
	for _, r := range a.rows {
		if r.rel == rel {
			if a.pinnedSection(rel) {
				return "pinned"
			}
			return "today"
		}
	}
	return ""
}

func settle(tt interface {
	Frame()
	Advance(time.Duration)
}) {
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
}

// Pinning is the space's: a pinned document shows above the line in its
// space only, and the menu unpins it.
func TestPinFromMenu(t *testing.T) {
	a, tt := switchApp(t)
	a.state.Favorites = nil
	settle(tt)
	if err := tt.RightClick("Ideas.md"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("置顶"); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	settle(tt)
	sp := a.state.ActiveSpace()
	if !sp.IsPinned("Journal/Ideas.md") || sectionOf(a, "Journal/Ideas.md") != "pinned" {
		t.Fatalf("pins %v, section %q", sp.Pins, sectionOf(a, "Journal/Ideas.md"))
	}
	if a.dividerY == 0 {
		t.Error("no line")
	}
	st, _ := a.store.Load()
	if !slices.Equal(st.Spaces[0].Pins, []string{"Journal/Ideas.md"}) {
		t.Fatalf("saved pins %v", st.Spaces[0].Pins)
	}
	if err := tt.RightClick("Ideas.md"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("取消置顶"); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	settle(tt)
	if sp.IsPinned("Journal/Ideas.md") || sectionOf(a, "Journal/Ideas.md") != "today" {
		t.Fatal("still pinned")
	}
}

// A row dragged above the line is pinned there, with the empty section's
// placeholder taking it; dragged back below, it is unpinned where it lands.
func TestPinByDrag(t *testing.T) {
	a, tt := newTestApp(t)
	a.state.Favorites = nil
	sp := a.state.ActiveSpace()
	os.WriteFile(filepath.Join(sp.Root, "Alpha.md"), []byte("# A\n"), 0o644)
	a.refreshTree()
	settle(tt)
	dragToPlaceholder := func() {
		var s = a.rows[0].r
		for _, r := range a.rows {
			if r.rel == "Alpha.md" {
				s = r.r
			}
		}
		x0, y0 := s.X+20, s.Y+s.H/2
		tt.Press(x0, y0)
		tt.Move(x0, y0+6)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		tt.Frame()
		var ph *rowFrame
		for i := range a.rows {
			if a.rows[i].placeholder {
				ph = &a.rows[i]
			}
		}
		if ph == nil {
			t.Fatal("no placeholder while dragging")
		}
		x1, y1 := ph.r.X+20, ph.r.Y+ph.r.H/2
		for i := 1; i <= 6; i++ {
			k := float32(i) / 6
			tt.Move(x0+(x1-x0)*k, y0+(y1-y0)*k)
			tt.Frame()
		}
		if d := a.listDrop; d == nil || d.parent != pinRoot {
			t.Fatalf("drop = %+v", a.listDrop)
		}
		if a.dropSection(a.listDrop) != sectionPinned {
			t.Error("the pinned section does not light up")
		}
		tt.Release(x1, y1)
		tt.Frame()
	}
	dragToPlaceholder()
	if !slices.Equal(sp.Pins, []string{"Alpha.md"}) {
		t.Fatalf("pins %v", sp.Pins)
	}
	settle(tt)
	// Back below the line, after Welcome.
	dragTo(a, tt, "Alpha.md", "Welcome.md", 0.8, nil)
	if len(sp.Pins) != 0 {
		t.Fatalf("still pinned: %v", sp.Pins)
	}
	if got := rootNames(a); !slices.Equal(got, []string{"Journal", "Welcome.md", "Alpha.md"}) {
		t.Fatalf("today %v", got)
	}
}

// A pinned folder shows above the line with what it holds.
func TestPinFolder(t *testing.T) {
	a, tt := newTestApp(t)
	a.state.Favorites = nil
	sp := a.state.ActiveSpace()
	a.togglePin(sp, "Journal")
	settle(tt)
	if sectionOf(a, "Journal") != "pinned" || sectionOf(a, "Journal/Ideas.md") != "pinned" {
		t.Fatalf("Journal %q, Ideas %q", sectionOf(a, "Journal"), sectionOf(a, "Journal/Ideas.md"))
	}
	if sectionOf(a, "Welcome.md") != "today" {
		t.Fatal("Welcome left the rest")
	}
}

// One item is pinned or a favorite, never both.
func TestPinOrFavorite(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	settle(tt)
	if !a.state.IsFavorite(sp.ID, "Welcome.md") {
		t.Fatal("Welcome is not a favorite on the first run")
	}
	a.togglePin(sp, "Welcome.md")
	if a.state.IsFavorite(sp.ID, "Welcome.md") || !sp.IsPinned("Welcome.md") {
		t.Fatalf("pin: favorites %v pins %v", a.state.Favorites, sp.Pins)
	}
	a.toggleFavorite(sp, "Welcome.md")
	if !a.state.IsFavorite(sp.ID, "Welcome.md") || sp.IsPinned("Welcome.md") {
		t.Fatalf("favorite: favorites %v pins %v", a.state.Favorites, sp.Pins)
	}
}

// The list's empty space makes folders and documents.
func TestListMenu(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	settle(tt)
	tt.RightClickAt(1100, 480)
	if !slices.Contains(tt.Menu(), "新建文件夹") || !slices.Contains(tt.Menu(), "更改空间图标") {
		t.Fatalf("menu %q", tt.Menu())
	}
	if err := tt.ChooseMenuItem("新建文件夹"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, err := os.Stat(filepath.Join(sp.Root, "新建文件夹")); err != nil || a.renaming != "新建文件夹" {
		t.Fatalf("folder: %v, renaming %q", err, a.renaming)
	}
}

// "新建包含此文档的文件夹" puts the document in a new folder to name.
func TestNewFolderWithDoc(t *testing.T) {
	a, tt := newTestApp(t)
	a.state.Favorites = nil
	sp := a.state.ActiveSpace()
	settle(tt)
	a.newFolderWith("Welcome.md")
	tt.Frame()
	if _, err := os.Stat(filepath.Join(sp.Root, "新建文件夹", "Welcome.md")); err != nil || a.renaming != "新建文件夹" {
		t.Fatalf("moved: %v, renaming %q", err, a.renaming)
	}
}

// TestPinsSnapshot renders a space with pinned documents and a folder over
// the line, in light and dark, and the placeholder of an empty pinned
// section under a drag, for review.
func TestPinsSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to render the pinned section")
	for _, dark := range []bool{false, true} {
		name := "pins"
		if dark {
			name += "-dark"
		}
		t.Run(name, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.SetSize(900, 600)
			tt.SetDark(dark)
			sp := a.state.ActiveSpace()
			for _, n := range []string{"Roadmap.md", "周报.md", "Notes/Draft.md"} {
				p := filepath.Join(sp.Root, n)
				os.MkdirAll(filepath.Dir(p), 0o755)
				os.WriteFile(p, []byte("# x\n"), 0o644)
			}
			a.refreshTree()
			a.togglePin(sp, "Roadmap.md")
			a.togglePin(sp, "Journal")
			settle(tt)
			writePNG(t, filepath.Join(dir, name+".png"), tt.Image())
		})
	}
	t.Run("pins-placeholder", func(t *testing.T) {
		a, tt := newTestApp(t)
		tt.SetSize(900, 600)
		settle(tt)
		var s = a.rows[0].r
		tt.Press(s.X+20, s.Y+s.H/2)
		tt.Move(s.X+20, s.Y+s.H/2+8)
		settle(tt)
		writePNG(t, filepath.Join(dir, "pins-placeholder.png"), tt.Image())
		tt.Release(s.X+20, s.Y+s.H/2+8)
	})
}

// A click on the space header's icon folds the pinned section away but for the
// pin holding the open document, and unfolds it.
func TestHeaderFoldsPins(t *testing.T) {
	a, tt := newTestApp(t)
	a.state.Favorites = nil
	sp := a.state.ActiveSpace()
	os.WriteFile(filepath.Join(sp.Root, "Alpha.md"), []byte("# A\n"), 0o644)
	a.refreshTree()
	a.togglePin(sp, "Welcome.md")
	a.togglePin(sp, "Alpha.md")
	settle(tt)
	if err := tt.Click("折叠或展开置顶"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !sp.PinsCollapsed {
		t.Fatal("the click did not fold the pinned section")
	}
	if sectionOf(a, "Alpha.md") != "" || sectionOf(a, "Welcome.md") != "pinned" {
		t.Fatalf("folded: Alpha %q, Welcome %q", sectionOf(a, "Alpha.md"), sectionOf(a, "Welcome.md"))
	}
	if err := tt.Click("折叠或展开置顶"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if sp.PinsCollapsed || sectionOf(a, "Alpha.md") != "pinned" {
		t.Fatal("the second click did not unfold it")
	}
}

// A folded pinned folder keeps only the open document in sight, not its
// whole body; the rows a shift-click ranges over are the rows shown.
func TestFoldedPinnedFolderKeepsOpenDocument(t *testing.T) {
	a, tt := newTestApp(t)
	a.state.Favorites = nil
	sp := a.state.ActiveSpace()
	os.WriteFile(filepath.Join(sp.Root, "Alpha.md"), []byte("# A\n"), 0o644)
	os.WriteFile(filepath.Join(sp.Root, "Journal", "Beta.md"), []byte("# B\n"), 0o644)
	a.refreshTree()
	a.togglePin(sp, "Journal")
	a.togglePin(sp, "Alpha.md")
	sp.SetExpanded("Journal", true)
	a.open("Journal/Ideas.md")
	settle(tt)
	if err := tt.Click("折叠或展开置顶"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !sp.PinsCollapsed {
		t.Fatal("the click did not fold the pinned section")
	}
	if sectionOf(a, "Alpha.md") != "" || sectionOf(a, "Journal/Beta.md") != "" {
		t.Fatalf("folded: Alpha %q, Beta %q should be hidden", sectionOf(a, "Alpha.md"), sectionOf(a, "Journal/Beta.md"))
	}
	if sectionOf(a, "Journal") != "pinned" || sectionOf(a, "Journal/Ideas.md") != "pinned" {
		t.Fatal("folded: the pinned folder and its open document must stay in sight")
	}
	if got := a.listedPaths(sp); !slices.Equal(got[:2], []string{"Journal", "Journal/Ideas.md"}) || slices.Contains(got, "Journal/Beta.md") {
		t.Fatalf("listed rows %v differ from the rows shown", got)
	}
	sp.PinsCollapsed = false
	sp.SetExpanded("Journal", false)
	settle(tt)
	if slices.Contains(a.listedPaths(sp), "Journal/Ideas.md") {
		t.Fatal("a closed folder's open document is not shown, so it must not be listed")
	}
}

// Collapsing a folder hides every descendant while its document stays open.
func TestFolderDisclosure(t *testing.T) {
	a, tt := newTestApp(t)
	a.open("Journal/Ideas.md")
	settle(tt)
	if err := tt.Click("Journal"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if sectionOf(a, "Journal/Ideas.md") != "" || a.doc.rel != "Journal/Ideas.md" {
		t.Fatal("collapse must only hide descendants")
	}
	if !tt.Focused("Journal") {
		t.Fatal("collapsed folder lost keyboard focus")
	}
	tt.Key(0, ui.KeyRight)
	settle(tt)
	if sectionOf(a, "Journal/Ideas.md") == "" {
		t.Fatal("Right did not expand the focused folder")
	}
	tt.Key(0, ui.KeyLeft)
	settle(tt)
	if sectionOf(a, "Journal/Ideas.md") != "" {
		t.Fatal("Left did not collapse the focused folder")
	}
}

// The folder glyph turns open over a quarter second.
func TestFolderGlyphTurns(t *testing.T) {
	x0, y0 := panelPoint(16, 0, 12, -30, 0)
	x1, y1 := panelPoint(16, 0, 12, -30, 1)
	if x0 != 16 || y0 != 0 {
		t.Fatalf("closed corner at %v,%v", x0, y0)
	}
	if !(y1 > 0.5 && x1 > 16) {
		t.Fatalf("the open front's top corner at %v,%v: it should fall forward, to the right", x1, y1)
	}
}

// TestHeaderSnapshot renders the header under the pointer and the pinned
// section folded, with a closed folder keeping its open document in sight.
func TestHeaderSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to render the header")
	a, tt := newTestApp(t)
	tt.SetSize(900, 520)
	sp := a.state.ActiveSpace()
	a.state.Favorites = nil
	os.WriteFile(filepath.Join(sp.Root, "Roadmap.md"), []byte("# R\n"), 0o644)
	a.refreshTree()
	a.togglePin(sp, "Roadmap.md")
	a.open("Journal/Ideas.md")
	sp.SetExpanded("Journal", false)
	settle(tt)
	h, _ := tt.Find("Personal")
	tt.Move(h.X+h.W/2, h.Y+h.H/2)
	settle(tt)
	writePNG(t, filepath.Join(dir, "header-hover.png"), tt.Image())
	tt.Click("折叠或展开置顶")
	settle(tt)
	writePNG(t, filepath.Join(dir, "header-folded.png"), tt.Image())
}

// Folding the pinned section, the rows under it slide up over a few frames,
// as Cra's list moves them, rather than jumping.
func TestFoldSlides(t *testing.T) {
	a, tt := newTestApp(t)
	a.state.Favorites = nil
	sp := a.state.ActiveSpace()
	os.WriteFile(filepath.Join(sp.Root, "Alpha.md"), []byte("# A\n"), 0o644)
	a.refreshTree()
	a.togglePin(sp, "Alpha.md")
	settle(tt)
	before, _ := tt.Find("Welcome.md")
	if err := tt.Click("折叠或展开置顶"); err != nil {
		t.Fatal(err)
	}
	ys := []float32{before.Y}
	for range 12 {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
		w, _ := tt.Find("Welcome.md")
		ys = append(ys, w.Y)
	}
	var most float32
	for i := 1; i < len(ys); i++ {
		most = max(most, ys[i-1]-ys[i])
	}
	if moved := ys[0] - ys[len(ys)-1]; moved < 30 || most > moved*0.8 {
		t.Fatalf("the rows jumped instead of sliding: %v", ys)
	}
}

// Hovering the space header only reveals the pin-collapse control when the space
// has at least one pinned document.
func TestHeaderCollapseHiddenWithoutPins(t *testing.T) {
	a, tt := newTestApp(t)
	a.state.Favorites = nil
	sp := a.state.ActiveSpace()
	sp.Pins = nil
	settle(tt)

	h, _ := tt.Find("Personal")
	tt.Move(h.X+h.W/2, h.Y+h.H/2)
	settle(tt)
	if _, ok := tt.Find("折叠或展开置顶"); ok {
		t.Fatal("collapse icon should stay hidden when no documents are pinned")
	}

	a.togglePin(sp, "Welcome.md")
	settle(tt)
	h, _ = tt.Find("Personal")
	tt.Move(h.X+h.W/2, h.Y+h.H/2)
	settle(tt)
	if _, ok := tt.Find("折叠或展开置顶"); !ok {
		t.Fatal("collapse icon should appear on hover when documents are pinned")
	}
}
