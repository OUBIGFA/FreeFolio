package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/search"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

// newTestApp makes an app whose files live in a temporary folder.
func newTestApp(t testing.TB) (*App, *ui.Tester) {
	t.Helper()
	dir := t.TempDir()
	a, err := New(Config{ConfigDir: filepath.Join(dir, "config"), DocumentsDir: filepath.Join(dir, "docs")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.waitNavigationSave)
	t.Cleanup(a.waitPrefsSave)
	// The first run's tour would cover the window: tests of it start it
	// again (tour_test.go).
	a.tour = tour{}
	a.tourSeen()
	// Tests never reach a model service: listing models fails unless a
	// test lists them itself.
	a.qa.listModels = func(agent.Settings) ([]agent.ModelInfo, error) { return nil, errors.New("offline") }
	tt := ui.NewTester(a.View, 1200, 760)
	tt.SetLocale("zh-Hans")
	tt.SetTitleBar(ui.TitleBar{Height: 46, Left: 78})
	return a, tt
}

func root(a *App) string { return a.state.ActiveSpace().Root }

// Documents open for reading. Editing tests explicitly focus the writing
// surface, preserving the test's chosen caret after the pointer click.
func focusDocument(a *App, tt *ui.Tester) {
	tt.Frame()
	anchor, caret := a.doc.ed.Positions()
	a.doc.ed.RequestFocus = true // Margin clicks intentionally blur the editor
	tt.Frame()
	a.doc.ed.SetSelection(anchor, caret)
	tt.Frame()
	tt.Advance(350 * time.Millisecond)
}

func TestFirstRun(t *testing.T) {
	a, tt := newTestApp(t)
	if a.doc == nil || a.doc.rel != "Welcome.md" || a.doc.source {
		t.Fatalf("welcome not open in the live editor: %+v", a.doc)
	}
	for _, s := range []string{"Personal", "Journal", "Ideas", "Welcome.md"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
}

// Opening a document never writes it; editing does, after a rest.
func TestAutosaveOnlyAfterEdits(t *testing.T) {
	a, tt := newTestApp(t)
	before, _ := vault.Read(root(a), "Welcome.md")
	tt.Advance(2 * autosaveDelay)
	tt.Frame()
	if after, _ := vault.Read(root(a), "Welcome.md"); after != before || a.doc.dirty() {
		t.Fatal("opening the document changed it")
	}
	a.doc.ed.SetSelection(0, 0)
	a.doc.ed.ReplaceText(nil, "Hello ")
	tt.Frame()
	if !a.doc.dirty() || tt.HasText("已修改") {
		t.Fatalf("expected dirty without modified badge under autosave, dirty=%v texts=%v", a.doc.dirty(), tt.Texts())
	}
	tt.Advance(autosaveDelay + 50*time.Millisecond)
	tt.Frame()
	got, _ := vault.Read(root(a), "Welcome.md")
	if a.doc.dirty() || !strings.Contains(got, "Hello Welcome to FreeFolio") {
		t.Errorf("after the delay: dirty %v, file starts %q", a.doc.dirty(), got[:min(40, len(got))])
	}
}

func TestSourceModeToggle(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	if !a.doc.source || !strings.HasPrefix(a.doc.preview, "# Welcome to FreeFolio") {
		t.Fatal("source mode not shown")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	if a.doc.source || a.doc.dirty() {
		t.Errorf("back to live: source %v, dirty %v", a.doc.source, a.doc.dirty())
	}
}

func TestFoldersRenameAndMove(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	if err := tt.Click("Journal"); err != nil {
		t.Fatal(err)
	}
	if sp.IsExpanded("Journal") || tt.HasText("Ideas") {
		t.Fatal("click did not close the folder")
	}
	tt.Advance(time.Second) // not a double click
	tt.Click("Journal")
	tt.Advance(time.Second)
	if err := tt.Click("Ideas.md"); err != nil {
		t.Fatal(err)
	}
	if a.doc.rel != "Journal/Ideas.md" {
		t.Fatalf("open = %q", a.doc.rel)
	}
	a.startRename("Journal")
	a.newName = "Notes"
	a.commitRename()
	if a.doc.rel != "Notes/Ideas.md" || !sp.IsExpanded("Notes") {
		t.Errorf("after rename: doc %q, expanded %v", a.doc.rel, sp.Expanded)
	}
	a.moveInto("Welcome.md", "Notes")
	if !a.state.IsFavorite(sp.ID, "Notes/Welcome.md") {
		t.Errorf("pin did not follow the move: %v", a.state.Favorites)
	}
	if _, err := os.Stat(filepath.Join(root(a), "Notes", "Welcome.md")); err != nil {
		t.Error(err)
	}
	tt.Frame()
	if !tt.HasText("Notes") {
		t.Errorf("texts %q", tt.Texts())
	}
}

func TestHistory(t *testing.T) {
	a, tt := newTestApp(t)
	a.open("Journal/Ideas.md")
	tt.Key(ui.Cmd, ui.KeyBracketLeft)
	if a.doc.rel != "Welcome.md" {
		t.Fatalf("back = %q", a.doc.rel)
	}
	tt.Key(ui.Cmd, ui.KeyBracketRight)
	if a.doc.rel != "Journal/Ideas.md" {
		t.Fatalf("forward = %q", a.doc.rel)
	}
}

func TestSidebarFolds(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Advance(time.Second)
	tt.Frame()
	if !a.sidebarHidden || tt.HasText("Journal") {
		t.Fatalf("sidebar still shows: %v", a.sidebarHidden)
	}
	// Pointing at the window's right edge peeks at it.
	tt.Move(1197, 400)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if !a.peek || !tt.HasText("Journal") {
		t.Errorf("no peek: %v", a.peek)
	}
	tt.Move(900, 400)
	tt.Advance(peekDelay + time.Millisecond)
	if a.peek {
		t.Error("peek stayed as the pointer left")
	}
}

func TestSpacesSwitchAndRemember(t *testing.T) {
	a, tt := newTestApp(t)
	a.state.Favorites = nil // a favorite would stay open across the switch
	first := a.state.ActiveSpace()
	a.newSpaceForm()
	a.spaceForm.name = "Work"
	a.submitSpace()
	work := a.state.ActiveSpace()
	if work.Name != "Work" || work.ID == first.ID {
		t.Fatalf("active = %+v", work)
	}
	tt.Frame()
	// An empty folder starts with the page showing how to write.
	if a.doc == nil || a.doc.rel != starterName || !tt.HasText("从这里开始") {
		t.Errorf("starter page missing: %q", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyN)
	if a.doc == nil || a.doc.space != work {
		t.Fatal("new document not in Work")
	}
	tt.Key(ui.Cmd, ui.Key1)
	if a.state.ActiveSpace() != first || a.doc == nil || a.doc.rel != "Welcome.md" {
		t.Fatalf("Cmd+1 did not go back to Personal's last document: %+v", a.doc)
	}
	tt.Key(ui.Cmd, ui.KeyBracketLeft)
	if a.state.ActiveSpace() != work {
		t.Error("back did not cross into the other space")
	}
}

func TestCommandBar(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Key(ui.Cmd, ui.KeyK)
	if !a.palette.open || !tt.HasText("新建文档") {
		t.Fatalf("command bar not shown: %q", tt.Texts())
	}
	a.palette.query = "ideas"
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	if a.palette.open || a.doc.rel != "Journal/Ideas.md" {
		t.Errorf("running the result: open %v, doc %q", a.palette.open, a.doc.rel)
	}
}

func TestResolveLink(t *testing.T) {
	a, _ := newTestApp(t)
	d := openDocument(a.state.ActiveSpace(), "journal/today.md", "", false)
	for url, want := range map[string]string{"ideas.md": "journal/ideas.md", "../Welcome.arcmd#top": "Welcome.arcmd", "/a/b.md": "a/b.md"} {
		if got, ok := d.resolveLink(url); !ok || got != want {
			t.Errorf("resolveLink(%q) = %q, %v; want %q", url, got, ok, want)
		}
	}
	for _, url := range []string{"https://x.dev/a.md", "#h", "image.png", "../../out.md"} {
		if got, ok := d.resolveLink(url); ok {
			t.Errorf("resolveLink(%q) = %q, want none", url, got)
		}
	}
}

func TestBadSpaceColorFallsBack(t *testing.T) {
	a, tt := newTestApp(t)
	a.state.ActiveSpace().Color = "not a color"
	tt.Frame() // must not panic
}

// A launch reopens the last document where it was read to, unless the
// preference starts at the space's home page.
func TestLaunchContinuesReading(t *testing.T) {
	a, tt := newTestApp(t)
	var body []string
	for i := range 200 {
		body = append(body, fmt.Sprintf("Paragraph %d of a long note.", i))
	}
	if err := vault.Write(root(a), "Long.md", "# Long\n\n"+strings.Join(body, "\n\n")); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Long.md")
	settle(tt)
	a.doc.ed.ScrollToReadingBlock(120)
	settle(tt)
	at := a.doc.ed.ReadingBlock()
	if at < 100 {
		t.Fatalf("not scrolled down: block %d", at)
	}
	if !a.noteReading() {
		t.Fatal("reading position not noted")
	}
	a.saveState()

	b, err := New(a.cfg)
	if err != nil {
		t.Fatal(err)
	}
	b.tour = tour{}
	tt2 := ui.NewTester(b.View, 1200, 760)
	settle(tt2)
	if b.doc == nil || b.doc.rel != "Long.md" {
		t.Fatalf("relaunch shows %v", b.doc)
	}
	if got := b.doc.ed.ReadingBlock(); got < at-2 || got > at+2 {
		t.Fatalf("relaunch reads at block %d, left at %d", got, at)
	}

	b.prefs.StartAtHome = true
	b.savePrefs()
	c, err := New(a.cfg)
	if err != nil || c.doc != nil {
		t.Fatalf("home launch shows %v (%v)", c.doc, err)
	}
}

// A launch from the file manager with a file outside the spaces shows that
// file at once; the space's last document waits until the browser is left.
func TestLaunchWithLooseFileDefersSpaceRestore(t *testing.T) {
	a, _ := newTestApp(t)
	if err := vault.Write(root(a), "Long.md", "# Long\n\nBody"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Long.md")
	a.saveState()
	loose := filepath.Join(t.TempDir(), "Loose.md")
	if err := os.WriteFile(loose, []byte("# Loose\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := a.cfg
	cfg.LaunchArgs, cfg.LaunchDir = []string{"Loose.md"}, filepath.Dir(loose)
	b, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if b.files == nil || b.doc == nil || filepath.Base(b.doc.fullPath()) != "Loose.md" {
		t.Fatalf("launch shows %v, want the loose file in the browser", b.doc)
	}
	if d := b.residentDocument(b.state.ActiveSpace().ID, "Long.md"); d != nil {
		t.Fatal("launch parsed the space's last document behind the browser")
	}
	// The file manager's OnOpenFile delivers the same file again.
	if !b.openSystemFile(loose) || len(b.files.order) != 1 {
		t.Fatalf("redelivered launch file: tabs %v", b.files.order)
	}
	if !b.leaveFileMode() || b.doc == nil || b.doc.rel != "Long.md" {
		t.Fatalf("returning to the space shows %v, want Long.md", b.doc)
	}

	// A document inside a space is not loose: the launch restores as usual.
	cfg.LaunchArgs, cfg.LaunchDir = []string{"Long.md"}, root(a)
	c, err := New(cfg)
	if err != nil || c.files != nil || c.doc == nil || c.doc.rel != "Long.md" {
		t.Fatalf("space document launch shows %v (files %v, %v)", c.doc, c.files != nil, err)
	}
}

// A search cache slow to open (an antivirus scanning it after a signature
// update) does not hold up the first frame: the launch goes on without it
// and the deferred refresh takes it in once read, without opening it again.
func TestLaunchDoesNotWaitForSlowSearchCache(t *testing.T) {
	a, _ := newTestApp(t)
	if err := vault.Write(root(a), "Cached.md", "# Cached\n\nbody"); err != nil {
		t.Fatal(err)
	}
	a.refreshSearch()
	if a.search.index == nil || a.search.index.Len() == 0 {
		t.Fatal("no search cache written")
	}
	release := make(chan struct{})
	reads := 0
	loadSearchCache = func(path string) (*search.Index, error) {
		reads++
		<-release
		return search.LoadCache(path)
	}
	t.Cleanup(func() { loadSearchCache = search.LoadCache })
	start := time.Now()
	b, err := New(a.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("launch waited %s for the search cache", took)
	}
	if b.search.index != nil || b.search.pending == nil {
		t.Fatalf("launch: index %v, pending %v", b.search.index != nil, b.search.pending != nil)
	}
	b.tour = tour{}
	tt := ui.NewTester(b.View, 1200, 760)
	tt.Frame()
	close(release)
	b.refreshSearch()
	if b.search.index == nil || b.search.index.Len() == 0 || b.search.pending != nil || reads != 1 {
		t.Fatalf("after refresh: index %v, pending %v, reads %d", b.search.index != nil, b.search.pending != nil, reads)
	}
}
