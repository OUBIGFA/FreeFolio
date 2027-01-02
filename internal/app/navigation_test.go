package app

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/search"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

func TestNavigationColumnsFollowAvailableRoom(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1600, 850)
	settle(tt)
	if !tt.HasText("笔记列表") {
		t.Fatal("wide workspace has no third column")
	}
	a.navigation.query = "Ideas"
	settle(tt)
	selected := a.doc
	tt.SetSize(900, 700)
	settle(tt)
	if a.navigation.three {
		t.Fatal("narrow workspace kept third column")
	}
	if a.navigation.query != "Ideas" || a.doc != selected {
		t.Fatal("resize lost navigation state")
	}
	a.sidebarHidden = true
	settle(tt)
	if _, ok := tt.Find("展开导航栏"); !ok {
		t.Fatal("collapsed navigation has no visible entry")
	}
}

func TestNavigationRailOwnsSidebarExpansion(t *testing.T) {
	for _, left := range []bool{false, true} {
		for _, split := range []bool{false, true} {
			for _, width := range []int{640, 1240} {
				t.Run(fmt.Sprintf("left=%t/split=%t/width=%d", left, split, width), func(t *testing.T) {
					a, tt := titleBarTestApp(t, "folded", width, windowsTitleBar)
					a.prefs.SidebarLeft = left
					if split {
						a.openSplit(a.state.ActiveSpace(), "Journal/Ideas.md", false, false)
					}
					settle(tt)
					selected, panes := a.doc, a.split
					if _, ok := tt.Find("展开侧边栏"); ok {
						t.Error("title bar still has a duplicate sidebar expansion button")
					}
					if err := tt.Click("展开导航栏"); err != nil {
						t.Fatal(err)
					}
					settle(tt)
					if a.folded() || a.peek || a.doc != selected || a.split != panes {
						t.Fatal("rail did not restore the docked sidebar and current document")
					}
					if _, ok := tt.Find("收起侧边栏"); !ok {
						t.Fatal("expanded sidebar has no collapse button")
					}
					tt.Key(ui.Cmd, ui.KeyBackslash)
					settle(tt)
					if !a.folded() {
						t.Fatal("sidebar shortcut no longer collapses the sidebar")
					}
				})
			}
		}
	}
}

func TestNavigationListExpandButtonKeepsInset(t *testing.T) {
	t.Cleanup(func() { i18n.SetLanguage("zh-Hans") })
	for _, language := range []string{"zh-Hans", "en"} {
		for _, left := range []bool{false, true} {
			for _, width := range []float32{sidebarMin, sidebarWidth, 320, 400} {
				t.Run(fmt.Sprintf("%s/left=%t/width=%g", language, left, width), func(t *testing.T) {
					a, tt := newTestApp(t)
					tt.SetSize(1800, 850)
					a.prefs.SidebarWidth, a.prefs.SidebarLeft = width, left
					a.prefs.NoteListHidden = true
					a.prefs.Language = language
					a.applyLanguage()
					settle(tt)
					start := float32(1800) - width
					if left {
						start = 0
					}
					last := start + 20
					for _, label := range []string{"笔记列表", "标签", "常用入口", "展开笔记列表"} {
						r, ok := tt.Find(i18n.T(label))
						if !ok || r.W < 28 || r.X < last-0.5 || r.X+r.W > start+width-19.5 {
							t.Errorf("%s is clipped or loses the toolbar inset: %+v, previous right=%g, sidebar=[%g,%g]", label, r, last, start, start+width)
						}
						last = r.X + r.W
					}
					if err := tt.Click(i18n.T("展开笔记列表")); err != nil {
						t.Fatal(err)
					}
					settle(tt)
					if !a.navigation.three || a.prefs.NoteListHidden {
						t.Fatal("expand button did not restore the note list")
					}
				})
			}
		}
	}
}

func TestNavigationListSearchAndOpen(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1600, 850)
	a.refreshSearch()
	settle(tt)
	a.navigation.query = "Ideas"
	settle(tt)
	if len(a.navigation.items) != 1 || a.navigation.items[0].Path != "Journal/Ideas.md" {
		t.Fatalf("results %+v", a.navigation.items)
	}
	if _, ok := tt.Find("打开笔记 Ideas.md"); !ok {
		t.Fatal("missing list row")
	}
	tt.Click("打开笔记 Ideas.md")
	tt.Frame()
	if a.doc == nil || a.doc.rel != "Journal/Ideas.md" {
		t.Fatal("list did not open selected note")
	}
	tt.Key(ui.Cmd, ui.KeyF)
}

func TestNavigationKeyboardKeepsListFocus(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1600, 850)
	a.refreshSearch()
	settle(tt)
	first := a.navigation.items[0]
	title := sidebarFileTitle(first.Path, vault.Title(first.Path), false)
	if err := tt.Click("打开笔记 " + title); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if len(a.navigation.items) < 2 || a.doc.rel != a.navigation.items[1].Path {
		t.Fatalf("arrow did not navigate list: %s", a.doc.rel)
	}
}

// Selected rows keep a visible, non-clickable gutter between their backgrounds.
func TestNavigationListSelectionKeepsRowGap(t *testing.T) {
	for _, compact := range []bool{false, true} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("compact=%t/dark=%t", compact, dark), func(t *testing.T) {
				a, tt := newTestApp(t)
				tt.SetSize(1600, 850)
				tt.SetDark(dark)
				a.prefs.NoteListCompact = compact
				settle(tt)
				if err := tt.ClickWith(ui.Ctrl, "打开笔记 Ideas.md"); err != nil {
					t.Fatal(err)
				}
				settle(tt)
				first, firstOK := tt.Find("打开笔记 Ideas.md")
				second, secondOK := tt.Find("打开笔记 Welcome.md")
				if !firstOK || !secondOK || !a.navigation.picked["Journal/Ideas.md"] || !a.navigation.picked["Welcome.md"] {
					t.Fatal("both adjacent rows must be selected")
				}
				if first.Y > second.Y {
					first, second = second, first
				}
				gap := second.Y - first.Y - first.H
				if gap < 8 {
					t.Fatalf("selected row backgrounds are only %g DIP apart", gap)
				}
				x, y := first.X+4, first.Y+first.H+gap/2
				img := tt.Image()
				if img.At(int(x), int(y)) == img.At(int(x), int(first.Y+first.H/2)) {
					t.Fatal("selection background fills the gap")
				}
				tt.ClickAt(x, y)
				settle(tt)
				if len(a.navigation.picked) != 2 {
					t.Fatal("clicking the gap changed the selection")
				}
			})
		}
	}
}

func TestNavigationNoteListSupportsWideWidth(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1800, 900)
	a.prefs.NoteListWidth = 800
	settle(tt)
	if a.navigation.width != 800 {
		t.Fatalf("wide note list width = %g, want 800", a.navigation.width)
	}
	a.prefs.NoteListWidth = 1200
	settle(tt)
	if a.navigation.width != noteListMaxWidth {
		t.Fatalf("clamped note list max = %g, want %d", a.navigation.width, noteListMaxWidth)
	}
	tt.SetSize(1300, 900)
	settle(tt)
	if got := a.navigation.width; got > 1300-a.sidebarW()-noteListMinDocumentWidth {
		t.Fatalf("note list width %g left less than 400 DIP for document", got)
	}
	if a.prefs.NoteListWidth != 1200 {
		t.Fatalf("temporary window clamp overwrote preferred width: %g", a.prefs.NoteListWidth)
	}
}

func TestNavigationNoteListCollapseByIconAndExpand(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1600, 850)
	settle(tt)
	if !a.navigation.three {
		t.Fatal("expected 3-column mode on wide window")
	}
	if err := tt.Click("收起笔记列表"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.navigation.three || !a.prefs.NoteListHidden || a.navigation.listMode {
		t.Fatalf("did not collapse to 2 columns: three=%v hidden=%v listMode=%v", a.navigation.three, a.prefs.NoteListHidden, a.navigation.listMode)
	}
	if !tt.HasText("Welcome") {
		t.Fatal("collapsed 2-column sidebar did not restore full file tree")
	}
	saved, err := a.prefStore.Load()
	if err != nil || !saved.NoteListHidden {
		t.Fatalf("NoteListHidden not persisted: %+v, %v", saved, err)
	}
	if err := tt.Click("展开笔记列表"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !a.navigation.three || a.prefs.NoteListHidden {
		t.Fatalf("did not expand back to 3 columns: three=%v hidden=%v", a.navigation.three, a.prefs.NoteListHidden)
	}
}

func TestNavigationNoteListCollapseByDrag(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1600, 850)
	a.prefs.NoteListWidth = 360
	settle(tt)
	edge, ok := tt.Find("调整笔记列表宽度")
	if !ok {
		t.Fatal("missing note list resizer")
	}
	x, y := edge.X+edge.W/2, edge.Y+edge.H/2
	tt.Press(x, y)
	tt.Move(x+120, y)
	tt.Frame()
	tt.Move(x+250, y)
	tt.Frame()
	tt.Release(x+250, y)
	settle(tt)
	if a.navigation.three || !a.prefs.NoteListHidden {
		t.Fatalf("dragging past threshold did not collapse note list: three=%v hidden=%v", a.navigation.three, a.prefs.NoteListHidden)
	}
	if a.prefs.NoteListWidth != 360 {
		t.Fatalf("collapse by drag lost pre-drag width: %g", a.prefs.NoteListWidth)
	}
}

func TestNavigationNoteListDoubleClick(t *testing.T) {
	for _, width := range []float32{0, 384} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.SetSize(1600, 850)
			a.prefs.NoteListWidth = width
			settle(tt)
			edge, ok := tt.Find("调整笔记列表宽度")
			if !ok {
				t.Fatal("missing note list divider")
			}
			x, y := edge.X+edge.W/2, edge.Y+edge.H/2
			tt.Move(x, y)
			tt.Advance(resizeGripFade)
			tt.Frame()
			before := tt.Image()
			check := func() {
				t.Helper()
				if a.navigation.dragging || a.splitResizing {
					t.Fatal("stationary press started a resize")
				}
				if width != 0 {
					return
				}
				after := tt.Image()
				for row := int(edge.Y); row < int(edge.Y+edge.H); row++ {
					start := before.PixOffset(int(edge.X), row)
					end := before.PixOffset(int(edge.X)+noteListWidth, row)
					if !slices.Equal(before.Pix[start:end], after.Pix[start:end]) {
						t.Fatalf("stationary click changed the default list at row %d", row)
					}
				}
			}
			for click := 1; click <= 2; click++ {
				tt.Press(x, y)
				for range 2 {
					tt.Frame()
					check()
					tt.Advance(16 * time.Millisecond)
				}
				tt.Release(x, y)
				tt.Frame()
				check()
				if click == 1 && a.prefs.NoteListWidth != width {
					t.Fatalf("single click changed preference from %g to %g", width, a.prefs.NoteListWidth)
				}
			}
			settle(tt)
			check()
			if a.navigation.width != noteListWidth || width == 0 && a.prefs.NoteListWidth != 0 {
				t.Fatalf("double click left width %g, preference %g", a.navigation.width, a.prefs.NoteListWidth)
			}
			if saved, err := a.prefStore.Load(); err != nil || saved.NoteListWidth != a.prefs.NoteListWidth {
				t.Fatalf("saved width %g, expected %g: %v", saved.NoteListWidth, a.prefs.NoteListWidth, err)
			}
		})
	}
}

func TestNavigationResizerFeedback(t *testing.T) {
	for _, left := range []bool{true, false} {
		for _, dark := range []bool{true, false} {
			app, tester := newTestApp(t)
			tester.SetSize(1600, 850)
			tester.SetDark(dark)
			tester.SetPreferences(ui.Preferences{ReduceMotion: dark})
			app.prefs.SidebarLeft = left
			check := func(label string, width func() float32) {
				t.Helper()
				tester.Move(10, 10)
				settle(tester)
				bounds, found := tester.Find(label)
				if !found {
					t.Fatalf("missing %s", label)
				}
				position, middle := bounds.X, bounds.Y+bounds.H/2
				inside := position + workspaceGutter
				delta := float32(-32)
				if left {
					position, delta = bounds.X+bounds.W-1, 32
					inside = position - workspaceGutter
				}
				before := width()
				img := tester.Image()
				rest := img.At(int(position), int(middle))
				surface := img.At(int(inside), int(middle))
				tester.Move(position, middle)
				tester.Frame()
				if !dark {
					tester.Advance(resizeGripFade)
					tester.Frame()
				}
				img = tester.Image()
				hover := img.At(int(position), int(middle))
				if img.At(int(inside), int(middle)) != surface {
					t.Fatalf("%s hover widened the divider", label)
				}
				if hover == rest || width() != before {
					t.Fatalf("%s hover did not highlight in place, left=%t dark=%t", label, left, dark)
				}
				tester.Press(position, middle)
				tester.Frame()
				pressed := tester.Image().At(int(position), int(middle))
				if pressed != hover {
					t.Fatalf("%s press changed feedback before a drag", label)
				}
				tester.Move(position+delta, middle)
				tester.Frame()
				tester.Frame()
				dragged := tester.Image().At(int(position+delta), int(middle))
				if width() != before+32 || dragged == hover || dragged == rest {
					t.Fatalf("%s drag lost feedback, left=%t width %g to %g", label, left, before, width())
				}
				if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
					savePNG(t, filepath.Join(snapshotDir(t, ""), fmt.Sprintf("resize-%s-%t-%t-%t.png", label, left, dark, app.navigation.three)), tester)
				}
				tester.Release(position+delta, middle)
				tester.Move(10, 10)
				settle(tester)
				if tester.Image().At(int(position+delta), int(middle)) != rest {
					t.Fatalf("%s feedback persisted after release", label)
				}
			}
			check("调整侧边栏宽度", app.sidebarW)
			check("调整笔记列表宽度", func() float32 { return app.navigation.width })
			app.prefs.NoteListHidden = true
			check("调整侧边栏宽度", app.sidebarW)
		}
	}
}

// Opening notes changes no searchable text: the live search index keeps its
// identity, so the note list does not list its notes again.
func TestNavigationListStaysWhenNotesOpen(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1600, 850)
	a.refreshSearch()
	settle(tt)
	ix, rev := a.navigation.index, a.search.liveRevision
	for _, rel := range []string{"Journal/Ideas.md", "Welcome.md", "Journal/Ideas.md"} {
		a.navigationOpen(rel)
		settle(tt)
		if a.navigation.index != ix || a.search.liveRevision != rev {
			t.Fatalf("opening %s refreshed the note list (live revision %d → %d)", rel, rev, a.search.liveRevision)
		}
	}
}

// Typing refreshes the note list's snippets only once typing pauses, and a
// refresh under way keeps the rows where they are, with no loading row.
func TestNavigationListRefreshesQuietlyWhileTyping(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1600, 850)
	a.refreshSearch()
	settle(tt)
	row, ok := tt.Find("打开笔记 Ideas.md")
	if !ok {
		t.Fatal("missing list row")
	}
	ix := a.navigation.index
	d := a.doc
	d.ed.SetSelection(0, 0)
	d.ed.RequestFocus = true
	tt.Frame()
	for _, s := range []string{"Q", "u", "i", "e", "t"} {
		tt.Type(s)
		tt.Advance(100 * time.Millisecond)
		if a.navigation.index != ix {
			t.Fatal("the note list refreshed while typing went on")
		}
	}
	tt.Advance(noteListContentDelay)
	tt.Frame()
	if a.navigation.index == ix {
		t.Fatal("the note list did not refresh after typing paused")
	}
	if i := slices.IndexFunc(a.navigation.items, func(s search.Summary) bool { return s.Path == d.rel }); i < 0 || !strings.Contains(a.navigation.items[i].Snippet, "Quiet") {
		t.Fatalf("snippet missed the typed text: %+v", a.navigation.items)
	}
	// While a refresh runs on its goroutine, the rows stay put.
	a.navigation.busy = true
	tt.Frame()
	if now, ok := tt.Find("打开笔记 Ideas.md"); !ok || now != row {
		t.Fatalf("a running refresh moved the rows: %v → %v", row, now)
	}
	a.navigation.busy = false
}

// Before the first listing the note list says it is loading, not that
// nothing matches.
func TestNavigationListLoadsBeforeSayingEmpty(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1600, 850)
	settle(tt)
	a.navigation.loaded, a.navigation.items, a.navigation.busy = false, nil, true
	tt.Frame()
	if tt.HasText("没有符合搜索的项目") {
		t.Fatal("loading list claimed nothing matches")
	}
	a.navigation.busy = false
}

// A warm start shows complete cached rows immediately. A cold start waits for
// search metadata; an available index does not need to wait for the file tree.
func TestNavigationListStartupKeepsCompleteRows(t *testing.T) {
	for _, treeFirst := range []bool{false, true} {
		for _, cached := range []bool{false, true} {
			for _, compact := range []bool{false, true} {
				t.Run(fmt.Sprintf("treeFirst=%t/cached=%t/compact=%t", treeFirst, cached, compact), func(t *testing.T) {
					seed, _ := newTestApp(t)
					if err := writeNative(root(seed), "Startup.md", "---\ntags: [work]\n---\n\nStartup summary\n"); err != nil {
						t.Fatal(err)
					}
					seed.refreshTree()
					seed.saveState()
					if cached {
						seed.refreshSearch()
					}
					cfg := seed.cfg
					cfg.DeferStartup = true
					a, err := New(cfg)
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(a.waitNavigationSave)
					a.prefs.NoteListCompact = compact
					a.navigation.listMode = true
					width := 1600
					if !treeFirst {
						width = 900
					}
					tt := ui.NewTester(a.View, width, 850)
					tt.SetDark(cached)
					shot := func(stage string) {
						if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
							dir = snapshotDir(t, "")
							savePNG(t, filepath.Join(dir, fmt.Sprintf("startup-%d-dark=%t-compact=%t-%s.png", width, cached, compact, stage)), tt)
						}
					}
					var cachedRows *search.Summary
					loading := func(stage string) {
						t.Helper()
						settle(tt)
						shot(stage)
						if cached || a.search.index != nil {
							if !a.navigation.loaded || len(a.navigation.items) != 3 {
								t.Fatalf("%s waited for scanning despite cached rows: %+v", stage, a.navigation.items)
							}
							if cachedRows != nil && cachedRows != &a.navigation.items[0] {
								t.Fatalf("%s rebuilt an unchanged cached list", stage)
							}
							cachedRows = &a.navigation.items[0]
							return
						}
						if a.navigation.loaded || len(a.navigation.items) != 0 || tt.HasText("没有符合搜索的项目") {
							t.Fatalf("%s published an incomplete note list: loaded=%v items=%+v", stage, a.navigation.loaded, a.navigation.items)
						}
					}
					loading("first-frame")
					if cached {
						if err := tt.Click("打开笔记 Startup.md"); err != nil {
							t.Fatal(err)
						}
						tt.Frame()
						if a.doc.rel != "Startup.md" || !a.treeLoading {
							t.Fatal("cached note cannot open before background tree loading finishes")
						}
					}
					// Hold the real background results at the window callback boundary.
					trees, indexes := make(chan func(), 1), make(chan func(), 1)
					a.readTreesAsync, a.launch.deferTree = true, false
					a.runAsync = func(fn func()) { trees <- fn }
					a.syncTree()
					a.search.async, a.launch.deferSearch = true, false
					a.runAsync = func(fn func()) { indexes <- fn }
					if treeFirst && !cached && a.search.pending == nil {
						// A cache miss may arrive after the first frame's deadline.
						miss := make(chan *search.Index, 1)
						miss <- nil
						a.search.pending = miss
					}
					a.refreshSearch()
					await := func(results <-chan func()) func() {
						t.Helper()
						select {
						case fn := <-results:
							return fn
						case <-time.After(10 * time.Second):
							t.Fatal("startup background task did not finish")
							return nil
						}
					}
					first, second := await(trees), await(indexes)
					if !treeFirst {
						first, second = second, first
					}
					loading("pending")
					first()
					loading("one-result")
					second()
					settle(tt)
					shot("ready")
					if cached && cachedRows != &a.navigation.items[0] {
						t.Fatal("startup verification rebuilt an unchanged cached list")
					}
					row, ok := tt.Find("打开笔记 Startup.md")
					i := slices.IndexFunc(a.navigation.items, func(s search.Summary) bool { return s.Path == "Startup.md" })
					if !ok || i < 0 || !strings.Contains(a.navigation.items[i].Snippet, "Startup summary") || !slices.Contains(a.navigation.items[i].Tags, "work") {
						t.Fatalf("first displayed list is missing note metadata: %+v", a.navigation.items)
					}
					// Later refreshes retain the existing rows while their data is read.
					a.refreshSearch()
					apply := await(indexes)
					settle(tt)
					if current, ok := tt.Find("打开笔记 Startup.md"); !ok || current != row || !a.navigation.loaded {
						t.Fatal("background refresh replaced or moved the existing row")
					}
					apply()
					settle(tt)
					shot("refreshed")
					if cached && cachedRows != &a.navigation.items[0] {
						t.Fatal("unchanged refresh discarded cached list data")
					}
					if current, ok := tt.Find("打开笔记 Startup.md"); !ok || current != row {
						t.Fatal("completed refresh moved the existing row")
					}
				})
			}
		}
	}
}

func TestNoteListShowsFullFileDate(t *testing.T) {
	a, tt := newTestApp(t)
	at := time.Date(2011, 3, 7, 12, 0, 0, 0, time.Local)
	if err := os.Chtimes(filepath.Join(root(a), "Welcome.md"), at, at); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.refreshSearch()
	tt.SetSize(1600, 850)
	settle(tt)
	if !tt.HasText("2011-03-07") {
		t.Fatal("missing year on the note row")
	}
}

func TestNavigationCachedListVerifiesChangesWithoutBlanking(t *testing.T) {
	seed, _ := newTestApp(t)
	if err := writeNative(root(seed), "Cached.md", "---\ntags: [before]\n---\n\nCached body"); err != nil {
		t.Fatal(err)
	}
	seed.refreshSearch()
	seed.saveState()
	// Changes made while the application is closed must not delay the cached
	// first frame, and must still arrive after background verification.
	if err := writeNative(root(seed), "Cached.md", "---\ntags: [after]\n---\n\nChanged body with new length"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root(seed), "Journal", "Ideas.md")); err != nil {
		t.Fatal(err)
	}
	if err := writeNative(root(seed), "Added.md", "New note"); err != nil {
		t.Fatal(err)
	}
	cfg := seed.cfg
	cfg.DeferStartup = true
	a, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.waitNavigationSave)
	tt := ui.NewTester(a.View, 1600, 850)
	tt.Frame()
	if !a.navigation.loaded || !a.treeLoading || !tt.HasText("Cached body #before") {
		t.Fatalf("first frame did not use the existing cache: %+v", a.navigation.items)
	}
	if _, ok := tt.Find("打开笔记 Ideas.md"); !ok {
		t.Fatal("cache was replaced before file verification")
	}
	rows := &a.navigation.items[0]
	results := make(chan func(), 1)
	a.search.async = true
	a.runAsync = func(fn func()) { results <- fn }
	a.launch.deferSearch = false
	a.refreshSearch()
	settle(tt)
	if !a.navigation.loaded || &a.navigation.items[0] != rows {
		t.Fatal("pending verification discarded cached rows")
	}
	select {
	case apply := <-results:
		apply()
	case <-time.After(10 * time.Second):
		t.Fatal("background verification did not finish")
	}
	a.launch.deferTree = false
	a.syncTree()
	settle(tt)
	if _, ok := tt.Find("打开笔记 Ideas.md"); ok {
		t.Fatal("deleted note remained after verification")
	}
	if _, ok := tt.Find("打开笔记 Added.md"); !ok {
		t.Fatal("new note was not added after verification")
	}
	i := slices.IndexFunc(a.navigation.items, func(s search.Summary) bool { return s.Path == "Cached.md" })
	if i < 0 || !strings.Contains(a.navigation.items[i].Snippet, "Changed body") || !slices.Equal(a.navigation.items[i].Tags, []string{"after"}) {
		t.Fatalf("modified note kept stale cached metadata: %+v", a.navigation.items)
	}
}

// A note opened from search is located in the note list as in the sidebar:
// scrolled into view, the list's filters cleared if they hid it.
func TestNavigationListLocatesSearchResult(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1600, 850)
	sp := a.state.ActiveSpace()
	for i := range 40 {
		if err := writeNative(sp.Root, fmt.Sprintf("Bulk/Note %02d.md", i), fmt.Sprintf("# Note %02d\n\nfiller", i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writeNative(sp.Root, "Deep/Target.md", "# Target\n\nneedle words"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.refreshSearch()
	settle(tt)
	a.navigation.sort = "name"
	a.navigation.selectFolder("Bulk")
	settle(tt)
	if _, ok := tt.Find("打开笔记 Target.md"); ok {
		t.Fatal("the folder filter should hide the target")
	}
	typeQuery(a, tt, "needle")
	res := a.results()
	at := slices.IndexFunc(res, func(r action) bool { return r.doc.rel == "Deep/Target.md" })
	if at < 0 {
		t.Fatalf("search did not find the target: %v", kinds(res))
	}
	a.runPaletteAction(res[at])
	for range 3 {
		settle(tt)
	}
	if a.doc == nil || a.doc.rel != "Deep/Target.md" || a.navigation.folder != "" || a.navigation.reveal != "" {
		t.Fatalf("not located: doc %v, folder %q, reveal %q", a.doc != nil && a.doc.rel == "Deep/Target.md", a.navigation.folder, a.navigation.reveal)
	}
	r, ok := tt.Find("打开笔记 Target.md")
	if !ok || r.H == 0 {
		t.Fatal("the located note is not in view")
	}
}

// The note list's collapse and expand point toward where it goes.
func TestNavigationToggleIconsFollowSide(t *testing.T) {
	a, _ := newTestApp(t)
	a.prefs.SidebarLeft = true
	if a.navigation.toggleIcon(false) != iconChevronFirst || a.navigation.toggleIcon(true) != iconChevronLast {
		t.Fatal("left note list icons")
	}
	a.prefs.SidebarLeft = false
	if a.navigation.toggleIcon(false) != iconChevronLast || a.navigation.toggleIcon(true) != iconChevronFirst {
		t.Fatal("right note list icons")
	}
}

// Right-click renaming a note from the note list edits the title inline in the
// note list row rather than the sidebar, and commits the rename cleanly.
func TestNavigationListInlineRename(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1600, 850)
	a.refreshSearch()
	settle(tt)
	sp := a.state.ActiveSpace()
	a.renameIn(sp, "Journal/Ideas.md")
	a.renameInList = true
	settle(tt)
	if !a.navigationRenaming("Journal/Ideas.md") {
		t.Fatal("expected note list inline rename to be active")
	}
	if _, ok := tt.Find("名称"); !ok {
		t.Fatal("missing inline rename field in note list")
	}
	a.newName = "RenamedIdeas"
	a.commitRename()
	settle(tt)
	if a.renameInList || a.renaming != "" {
		t.Fatalf("rename state not cleared: renaming=%q inList=%v", a.renaming, a.renameInList)
	}
	if a.treeNodes["Journal/RenamedIdeas.md"] == nil {
		t.Fatal("expected renamed file in tree")
	}
}

// The note list displays only the folder chosen in the sidebar and shows all
// files again when switching the top folder selector back to "全部文件夹".
func TestNavigationListFollowsSidebarFolderAndAllFolders(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1600, 850)
	sp := a.state.ActiveSpace()
	if err := writeNative(sp.Root, "Work/Plan.md", "# Plan\n\nWork note."); err != nil {
		t.Fatal(err)
	}
	if err := writeNative(sp.Root, "RootNote.md", "# Root Note\n\nTop-level note."); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.refreshSearch()
	settle(tt)

	if err := tt.Click("Journal"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.navigation.folder != "Journal" {
		t.Fatalf("expected folder filter Journal, got %q", a.navigation.folder)
	}
	for _, it := range a.navigation.items {
		if !strings.HasPrefix(it.Path, "Journal/") {
			t.Fatalf("note list leaked note outside Journal: %s", it.Path)
		}
	}

	if err := tt.Click("Work"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.navigation.folder != "Work" {
		t.Fatalf("expected folder filter Work, got %q", a.navigation.folder)
	}
	for _, it := range a.navigation.items {
		if !strings.HasPrefix(it.Path, "Work/") {
			t.Fatalf("note list leaked note outside Work: %s", it.Path)
		}
	}

	// The space's name in the sidebar lists the root folder.
	if err := tt.Click(sp.Name); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.navigation.folder != "." || sp.NoteListFolder != "." {
		t.Fatalf("space name click: folder %q, saved %q, want root", a.navigation.folder, sp.NoteListFolder)
	}
	if len(a.navigation.items) == 0 {
		t.Fatal("expected root notes under root filter")
	}
	for _, it := range a.navigation.items {
		if strings.Contains(it.Path, "/") {
			t.Fatalf("root filter leaked nested note: %s", it.Path)
		}
	}

	a.navigation.selectFolder("")
	settle(tt)
	if len(a.navigation.items) < 3 {
		t.Fatalf("all folders should list root + Journal + Work notes, got %d", len(a.navigation.items))
	}
}

// Rapidly switching back and forth between notes does not trigger full search
// rescans when the index is already populated and coalesces navigation saves.
func TestRapidNoteListSwitchingDoesNotRescanOrBlock(t *testing.T) {
	a, tt := newTestApp(t)
	drain := setupAsyncHarness(a)
	tt.SetSize(1600, 850)
	sp := a.state.ActiveSpace()
	for i := range 6 {
		if err := writeNative(sp.Root, fmt.Sprintf("Switch%d.md", i), fmt.Sprintf("# Switch %d\n\nBody %d.", i, i)); err != nil {
			t.Fatal(err)
		}
	}
	a.refreshTree()
	a.refreshSearch()
	drain()
	settle(tt)

	ixBefore := a.search.index
	if ixBefore == nil {
		t.Fatal("expected initial search index")
	}
	updates := make(chan func(), 24)
	a.runAsync = func(fn func()) { updates <- fn }
	for i := range 24 {
		rel := fmt.Sprintf("Switch%d.md", i%6)
		a.navigationOpen(rel)
		if a.search.busy {
			t.Fatalf("step %d: note switch unexpectedly triggered search rescan", i)
		}
	}
	for a.navigation.opening != nil {
		awaitTreeUpdate(t, updates)()
		if a.search.busy {
			t.Fatal("completing a note switch triggered a search rescan")
		}
	}
	if a.doc == nil || a.doc.rel != "Switch5.md" {
		t.Fatal("rapid switches did not display the last requested note")
	}
	if a.search.index != ixBefore {
		t.Fatal("rapid note switches replaced search index")
	}
	a.waitNavigationSave()
	saved, err := a.store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := saved.ActiveSpace().LastOpen; got != "Switch5.md" {
		t.Fatalf("coalesced navigation save lost final LastOpen: got %q, want Switch5.md", got)
	}
}

// Collapsing the sidebar to the icon rail keeps a vertical space switcher and
// new-space button directly accessible.
func TestCollapsedSidebarShowsVerticalSpaceSwitcher(t *testing.T) {
	a, tt := newTestApp(t)
	second := a.state.Add("Second", t.TempDir())
	a.sidebarHidden = true
	tt.SetSize(1280, 760)
	settle(tt)
	if _, ok := tt.Find("切换到 Second"); !ok {
		t.Fatal("collapsed sidebar rail missing vertical space switch button")
	}
	if _, ok := tt.Find("新建空间"); !ok {
		t.Fatal("collapsed sidebar rail missing new space button")
	}
	if err := tt.Click("切换到 Second"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.state.ActiveSpace().ID != second.ID {
		t.Fatalf("vertical rail space button did not switch space: got %s, want %s", a.state.ActiveSpace().ID, second.ID)
	}
}

func TestPropertiesCollapsedPerFileAcrossRestart(t *testing.T) {
	const note = "---\nauthor: Alice\n---\n\nBody\n"
	for _, mode := range []string{"space", "files", "mdz"} {
		t.Run(mode, func(t *testing.T) {
			a, tt := newTestApp(t)
			first, second := "One.md", "Two.md"
			switch mode {
			case "files":
				first = externalFile(t, "Same.md", note)
				second = externalFile(t, "Same.md", note)
			case "mdz":
				data := makeCustomZIPForTest(t, map[string][]byte{first: []byte(note), second: []byte(note)}, false)
				if err := os.WriteFile(filepath.Join(root(a), "Notes.mdz"), data, 0o600); err != nil {
					t.Fatal(err)
				}
				a.refreshTree()
			default:
				for _, rel := range []string{first, second} {
					if err := vault.Write(root(a), rel, note); err != nil {
						t.Fatal(err)
					}
				}
				a.refreshTree()
			}
			check := func(path string, expanded bool) {
				t.Helper()
				switch mode {
				case "files":
					if !a.openSystemFile(path) {
						t.Fatalf("could not open %s", path)
					}
				case "mdz":
					if a.doc == nil || !a.doc.isMDZ() {
						a.open("Notes.mdz")
						t.Cleanup(a.doc.mdz.close)
					}
					if !a.doc.mdz.openPage(path, true, "") {
						t.Fatalf("could not open page %s", path)
					}
				default:
					a.open(path)
				}
				settle(tt)
				if _, ok := tt.Find("笔记属性"); !ok || tt.HasText("author") != expanded {
					t.Fatalf("%s: expected properties expanded=%v, got %v", path, expanded, tt.Texts())
				}
			}
			toggle := func() {
				t.Helper()
				if err := tt.Click("笔记属性"); err != nil {
					t.Fatal(err)
				}
				settle(tt)
				if a.doc.dirty() {
					t.Fatal("toggling properties marked the note as edited")
				}
			}
			check(first, true)
			toggle()
			check(second, true)
			toggle()
			check(first, false)
			toggle()
			check(second, false)
			check(first, true)
			a.waitPrefsSave()
			restarted, err := New(a.cfg)
			if err != nil {
				t.Fatal(err)
			}
			a = restarted
			tt = ui.NewTester(a.View, 1200, 760)
			// Reverse the opening order so same-named tabs get different aliases.
			check(second, false)
			check(first, true)
		})
	}
}

func TestPropertiesCollapsedOnlyInOwningPane(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1700, 850)
	for _, name := range []string{"left", "right"} {
		if err := vault.Write(root(a), name+".md", "---\n"+name+"Field: value\n---\n\nBody\n"); err != nil {
			t.Fatal(err)
		}
	}
	a.refreshTree()
	a.open("left.md")
	a.openSplit(a.state.ActiveSpace(), "right.md", false, false)
	settle(tt)
	if !tt.HasText("leftField") || !tt.HasText("rightField") {
		t.Fatalf("expected both panes to show properties: %q", tt.Texts())
	}
	if err := tt.Click("笔记属性"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if tt.HasText("leftField") || !tt.HasText("rightField") {
		t.Fatalf("folding the left pane affected the wrong note: %q", tt.Texts())
	}
}

// With the note list showing documents, the folder tree lists folders only.
// A folder holding just documents has nothing to unfold, so it shows no
// chevron; in the two-column tree the same folder keeps it.
func TestFolderTreeHidesChevronWithoutSubfolders(t *testing.T) {
	a, tt := newTestApp(t)
	inkLeftOf := func() int {
		r, ok := tt.Find("Journal")
		if !ok {
			t.Fatal("Journal folder not shown")
		}
		img := tt.Image()
		bg := img.RGBAAt(int(r.X)+1, int(r.Y)+1)
		ink := 0
		// The row's rect starts at its fill; the chevron sits before the
		// folder icon, within the first 26 DIP.
		for x := r.X + 2; x < r.X+26; x++ {
			for y := r.Y + 2; y < r.Y+r.H-2; y++ {
				p := img.RGBAAt(int(x), int(y))
				if max(int(p.R)-int(bg.R), int(bg.R)-int(p.R)) > 40 {
					ink++
				}
			}
		}
		return ink
	}
	tt.SetSize(1600, 850)
	settle(tt)
	if !a.navigation.three {
		t.Fatal("wide window lacks the note list")
	}
	if n := inkLeftOf(); n != 0 {
		t.Fatalf("folder without subfolders shows a chevron (%d ink pixels)", n)
	}
	a.prefs.NoteListHidden = true
	settle(tt)
	if a.navigation.three {
		t.Fatal("note list still shown")
	}
	if n := inkLeftOf(); n == 0 {
		t.Fatal("two-column tree lost the folder chevron")
	}
}

func TestNavigationNoteListNoRowTooltip(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1600, 850)
	settle(tt)
	if !a.navigation.three {
		t.Fatal("expected three-column note list")
	}
	r, ok := tt.Find("打开笔记 Ideas.md")
	if !ok {
		t.Fatal("Ideas.md note list row not found")
	}
	beforeTexts := slices.Clone(tt.Texts())
	tt.Move(r.X+24, r.Y+r.H/2)
	tt.Frame()
	tt.Advance(2 * time.Second)
	tt.Frame()
	if !slices.Equal(tt.Texts(), beforeTexts) {
		t.Fatalf("unexpected row tooltip shown for note list item: before=%q after=%q", beforeTexts, tt.Texts())
	}
}

// When the note list overflows, its vertical scrollbar must sit in the right
// margin without overlapping row content or selection and hover fills.
func TestNavigationNoteListScrollbarClearsRowsAndFills(t *testing.T) {
	snapDir := os.Getenv("FREEFOLIO_SNAPSHOT")
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%t", dark), func(t *testing.T) {
			a, tt := newTestApp(t)
			sp := a.state.ActiveSpace()
			for i := 1; i <= 24; i++ {
				rel := fmt.Sprintf("Note%02d.md", i)
				if err := writeNative(sp.Root, rel, fmt.Sprintf("# Note %02d\n\nSummary text for item %02d.", i, i)); err != nil {
					t.Fatal(err)
				}
			}
			sp.Pin("Note01.md", 0)
			sp.Pin("Note02.md", 1)
			a.refreshTree()
			a.refreshSearch()
			tt.SetSize(1600, 760)
			tt.SetDark(dark)
			a.open("Note01.md")
			settle(tt)

			searchRect, ok := tt.Find("搜索当前列表")
			if !ok {
				t.Fatal("note list search input not found")
			}
			pin1, ok := tt.Find("打开笔记 Note01.md")
			if !ok {
				t.Fatal("pinned note row Note01.md not found")
			}
			pin2, ok := tt.Find("打开笔记 Note02.md")
			if !ok {
				t.Fatal("pinned note row Note02.md not found")
			}
			// Row width must match the header/search input horizontally.
			if pin1.X != searchRect.X || pin1.W != searchRect.W {
				t.Fatalf("row horizontal bounds [%g, %g] != search [%g, %g]", pin1.X, pin1.X+pin1.W, searchRect.X, searchRect.X+searchRect.W)
			}
			// Move pointer onto Note02 so both its hover fill and the list's overlay scrollbar show.
			tt.Move(pin2.X+pin2.W/2, pin2.Y+pin2.H/2)
			settle(tt)

			img := tt.Image()
			// Background of the note-list panel sits to the left of the row.
			panelBg := img.RGBAAt(int(pin1.X)-6, int(pin1.Y+pin1.H/2))
			// Inside the row's right margin (between row fill and scrollbar thumb),
			// the 4 DIP gap before the 12 DIP scrollbar track must stay panelBg.
			gapX := int(pin1.X + pin1.W + 2)
			if got := img.RGBAAt(gapX, int(pin1.Y+pin1.H/2)); got != panelBg {
				t.Fatalf("expected clean panel background at x=%d between row fill and scrollbar, got=%+v want=%+v", gapX, got, panelBg)
			}
			// Inside the row's right-hand interior, the selected fill must remain
			// uniform without a scrollbar thumb drawn across it.
			midFill := img.RGBAAt(int(pin1.X+pin1.W/2), int(pin1.Y+pin1.H-6))
			rightFill := img.RGBAAt(int(pin1.X+pin1.W-6), int(pin1.Y+pin1.H-6))
			if rightFill != midFill {
				t.Fatalf("row fill near right edge (%d) = %+v != interior %+v; scrollbar overlaps row fill", int(pin1.X+pin1.W-6), rightFill, midFill)
			}
			// The scrollbar thumb must actually render in the outer right margin
			// beyond row.X+row.W (at +7..+13 DIP from row end, inside the 16 DIP margin).
			foundThumb := false
			for dx := 4; dx <= 15; dx++ {
				for y := int(pin1.Y); y < int(pin2.Y+pin2.H); y += 2 {
					if img.RGBAAt(int(pin1.X+pin1.W)+dx, y) != panelBg {
						foundThumb = true
						break
					}
				}
				if foundThumb {
					break
				}
			}
			if !foundThumb {
				t.Fatal("expected visible scrollbar thumb in the right margin outside row bounds")
			}
			if snapDir != "" {
				if err := os.MkdirAll(snapDir, 0o755); err != nil {
					t.Fatal(err)
				}
				crop := image.Rect(
					max(0, int(pin1.X)-20),
					max(0, int(searchRect.Y)-56),
					min(img.Bounds().Max.X, int(pin1.X+pin1.W)+24),
					min(img.Bounds().Max.Y, int(pin1.Y)+460),
				)
				f, err := os.Create(filepath.Join(snapDir, fmt.Sprintf("notelist-scrollbar-dark_%t.png", dark)))
				if err != nil {
					t.Fatal(err)
				}
				if err := png.Encode(f, img.SubImage(crop)); err != nil {
					f.Close()
					t.Fatal(err)
				}
				f.Close()
			}
		})
	}
}

func TestNavigationPinRevealsMarkerAfterReorder(t *testing.T) {
	for _, compact := range []bool{false, true} {
		t.Run(fmt.Sprintf("compact=%t", compact), func(t *testing.T) {
			a, tt := newTestApp(t)
			defer tt.Close()
			a.prefs.NoteListCompact = compact
			for i := range 40 {
				if err := writeNative(root(a), fmt.Sprintf("Note%02d.md", i), "# Note\n\nList preview"); err != nil {
					t.Fatal(err)
				}
			}
			a.refreshTree()
			a.refreshSearch()
			tt.SetSize(1600, 850)
			settle(tt)
			a.navigation.sort = "name"
			a.navigation.query = "Note"
			settle(tt)
			for _, rel := range []string{"Note04.md", "Note30.md"} {
				if rel == "Note30.md" {
					a.navigation.locate(rel)
					settle(tt)
				}
				for _, action := range []string{"置顶", "取消置顶"} {
					if err := tt.RightClick("打开笔记 " + rel); err != nil {
						t.Fatal(err)
					}
					if err := tt.ChooseMenuItem(action); err != nil {
						t.Fatal(err)
					}
					row, visible := tt.Find("打开笔记 " + rel)
					pin, shown := tt.Find("置顶")
					if action == "置顶" && (!visible || !shown || !row.Contains(pin.Center())) {
						t.Fatalf("%s pin missing after reorder: row=%v pin=%v", rel, row, pin)
					}
					if action == "取消置顶" && shown {
						t.Fatalf("%s still has a pin at %v", rel, pin)
					}
					if a.navigation.query != "Note" || a.doc.rel != "Welcome.md" {
						t.Fatal("pinning changed the filter or opened another document")
					}
				}
			}
		})
	}
}

func TestNavigationPinnedRowsOnlyHighlightOnInteraction(t *testing.T) {
	snapDir := os.Getenv("FREEFOLIO_PINNED_SNAPSHOT")
	for _, compact := range []bool{false, true} {
		for _, dark := range []bool{false, true} {
			for _, pinCount := range []int{1, 2} {
				name := fmt.Sprintf("compact=%t/dark=%t/pins=%d", compact, dark, pinCount)
				t.Run(name, func(t *testing.T) {
					a, tt := newTestApp(t)
					sp := a.state.ActiveSpace()
					for _, f := range []struct{ rel, body string }{
						{"PinA.md", "# Pin A\n\nFirst pinned note body."},
						{"PinB.md", "# Pin B\n\nSecond pinned note body."},
						{"NormalC.md", "# Normal C\n\nRegular note body."},
					} {
						if err := writeNative(sp.Root, f.rel, f.body); err != nil {
							t.Fatal(err)
						}
					}
					sp.Pin("PinA.md", 0)
					if pinCount == 2 {
						sp.Pin("PinB.md", 1)
					}
					a.refreshTree()
					a.refreshSearch()
					tt.SetSize(1600, 850)
					tt.SetDark(dark)
					a.prefs.NoteListCompact = compact
					if pinCount == 1 {
						a.prefs.NoteListWidth = noteListMinWidth
					}
					a.open("NormalC.md")
					settle(tt)

					pinA, okA := tt.Find("打开笔记 PinA.md")
					if !okA {
						t.Fatal("PinA.md row not found")
					}
					lastPin := pinA
					if pinCount == 2 {
						var okB bool
						lastPin, okB = tt.Find("打开笔记 PinB.md")
						if !okB {
							t.Fatal("PinB.md row not found")
						}
					}

					img := tt.Image()
					snapshot := func(state string) {
						if snapDir == "" {
							return
						}
						if err := os.MkdirAll(snapDir, 0o755); err != nil {
							t.Fatal(err)
						}
						crop := image.Rect(
							max(0, int(pinA.X)-16),
							max(0, int(pinA.Y)-16),
							min(img.Bounds().Max.X, int(pinA.X+pinA.W)+16),
							min(img.Bounds().Max.Y, int(lastPin.Y+lastPin.H)+60),
						)
						file := fmt.Sprintf("pinned-%s-%d-compact_%t-dark_%t.png", state, pinCount, compact, dark)
						writePNG(t, filepath.Join(snapDir, file), img.SubImage(crop))
					}
					snapshot("idle")

					// Check the empty padding through every pinned row and the gap between them.
					bg := img.RGBAAt(int(pinA.X)-4, int(pinA.Y+pinA.H/2))
					x := int(pinA.X) + 6
					for y := int(pinA.Y); y < int(lastPin.Y+lastPin.H); y++ {
						if got := img.RGBAAt(x, y); got != bg {
							t.Fatalf("idle pinned list at (%d,%d) = %+v, want list background %+v", x, y, got, bg)
						}
					}

					a.open("PinA.md")
					tt.Move(lastPin.X+lastPin.W/2, lastPin.Y+lastPin.H/2)
					settle(tt)
					img = tt.Image()
					snapshot("active")
					// Top corners of selected PinA: (x+1, y+1) and (x+w-2, y+1) must be bg;
					// (x+4, y+4) and (x+w-5, y+4) must be filled (not bg).
					for _, pt := range [][2]int{
						{int(pinA.X) + 1, int(pinA.Y) + 1},
						{int(pinA.X+pinA.W) - 2, int(pinA.Y) + 1},
						{int(lastPin.X) + 1, int(lastPin.Y+lastPin.H) - 2},
						{int(lastPin.X+lastPin.W) - 2, int(lastPin.Y+lastPin.H) - 2},
					} {
						if got := img.RGBAAt(pt[0], pt[1]); got != bg {
							t.Fatalf("outer corner (%d,%d) overflowed with %+v, want list bg %+v", pt[0], pt[1], got, bg)
						}
					}
					for _, pt := range [][2]int{
						{int(pinA.X) + 4, int(pinA.Y) + 4},
						{int(pinA.X+pinA.W) - 5, int(pinA.Y) + 4},
						{int(lastPin.X) + 4, int(lastPin.Y+lastPin.H) - 5},
						{int(lastPin.X+lastPin.W) - 5, int(lastPin.Y+lastPin.H) - 5},
					} {
						if got := img.RGBAAt(pt[0], pt[1]); got == bg {
							t.Fatalf("inner 8px corner (%d,%d) missing fill (got bg %+v)", pt[0], pt[1], bg)
						}
					}
				})
			}
		}
	}
}
