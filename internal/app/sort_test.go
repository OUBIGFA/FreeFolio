package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

func TestFolderSortByNameAndTime(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()
	dir := filepath.Join(root(a), "Journal")
	base := time.Now().Add(-time.Hour)
	for i, name := range []string{"b.md", "a.md", "c.md"} {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte("# x\n"), 0o644)
		at := base.Add(time.Duration(i) * time.Minute)
		os.Chtimes(p, at, at)
	}
	idea := filepath.Join(dir, "Ideas.md")
	os.Chtimes(idea, base.Add(-time.Hour), base.Add(-time.Hour))
	a.refreshTree()
	names := func() string {
		out := ""
		for _, n := range a.childrenOf("Journal") {
			out += n.Title() + ","
		}
		return out
	}
	sp := a.state.ActiveSpace()
	if err := tt.Click("排序方式"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("按修改时间（新→旧）"); err != nil {
		t.Fatal(err, tt.Menu())
	}
	tt.Frame()
	if names() != "c,a,b,Ideas," {
		t.Fatal("newest first", names())
	}
	a.setSort(sp, "name")
	if names() != "a,b,c,Ideas," {
		t.Fatal("by name", names())
	}
	if sp.SortBy != "name" {
		t.Fatal("kept")
	}
}

func TestPaletteRecentCommandsAndConfirm(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()
	a.openPalette()
	a.palette.query = "开启打字机滚动"
	tt.Frame()
	a.runPaletteAction(a.results()[0])
	if !a.prefs.Typewriter || len(a.prefs.RecentCommands) != 1 || a.prefs.RecentCommands[0] != "开启打字机滚动" {
		t.Fatal("remembered", a.prefs.RecentCommands)
	}
	a.prefs.Typewriter = false
	a.openPalette()
	tt.Frame()
	idle := a.idleResults()
	first := -1
	for i, act := range idle {
		if act.kind == "命令" {
			first = i
			break
		}
	}
	if first < 0 || idle[first].title != "开启打字机滚动" {
		t.Fatal("the command used last comes first", idle)
	}
	// A dangerous command asks twice.
	ran := 0
	act := action{kind: "命令", title: "放弃修改并关闭", danger: true, run: func() { ran++ }}
	a.runPaletteAction(act)
	if ran != 0 || a.palette.confirm != act.title || !a.palette.open {
		t.Fatal("the first Enter asks")
	}
	a.runPaletteAction(act)
	if ran != 1 {
		t.Fatal("the second runs it")
	}
}

// Sorting the root newest first sorts the folders it holds, keeps folders
// first, dates a folder by what it holds, and follows a write.
func TestNewestFirstReachesSubfoldersAndFollowsWrites(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()
	base := time.Now().Add(-time.Hour)
	at := func(rel string, d time.Duration) {
		p := filepath.Join(root(a), filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if _, err := os.Stat(p); err != nil {
			os.WriteFile(p, []byte("# x\n"), 0o644)
		}
		os.Chtimes(p, base.Add(d), base.Add(d))
	}
	at("Welcome.md", 30*time.Minute)
	at("Journal/Ideas.md", time.Minute)
	at("Journal/new.md", 2*time.Minute)
	at("Old/a.md", -time.Hour)
	// A folder's own time moves with every save inside it; it must not
	// date the folder.
	os.Chtimes(filepath.Join(root(a), "Old"), base.Add(time.Hour), base.Add(time.Hour))
	sp := a.state.ActiveSpace()
	a.setSort(sp, "modified")
	names := func(dir string) string {
		out := ""
		for _, n := range a.childrenOf(dir) {
			out += n.Title() + ","
		}
		return out
	}
	if got := names(""); got != "Journal,Old,Welcome," {
		t.Fatal("folders first, newest first", got)
	}
	if got := names("Journal"); got != "new,Ideas," {
		t.Fatal("the subfolder follows the root", got)
	}
	// An order left by dragging inside a folder does not take the folder
	// out of the sort: a new document still comes first.
	sp.Place("Journal", []string{"new.md", "Ideas.md"}, "Ideas.md", 0)
	at("Journal/fresh.md", 10*time.Minute)
	a.filesChanged(sp.ID, []mygo.FileEvent{{Op: mygo.FileCreate, Path: "Journal/fresh.md"}})
	if got := names("Journal"); got != "fresh,new,Ideas," || sp.SortBy != "modified" {
		t.Fatal("a drag leaves the sort", got, sp.SortBy)
	}
	at("Journal/Ideas.md", 20*time.Minute)
	a.filesChanged(sp.ID, []mygo.FileEvent{{Op: mygo.FileWrite, Path: "Journal/Ideas.md"}})
	if got := names("Journal"); got != "Ideas,fresh,new," {
		t.Fatal("a write moves the file up", got)
	}
}

// New Document stands right of the search; the final button sorts the space.
func TestSidebarSortButtonSortsRoot(t *testing.T) {
	a, tt := newTestApp(t)
	a.prefs.SidebarWidth = 320
	settle(tt)
	sp := a.state.ActiveSpace()
	search, ok1 := tt.Find("搜索或打开文档")
	newDoc, ok2 := tt.Find("新建文档")
	tree, ok3 := tt.Find("Journal")
	if !ok1 || !ok2 || !ok3 {
		t.Fatal("sidebar parts missing")
	}
	// All actions share a row above the tree, with navigation at the left.
	// All actions share the bottom bar row, with navigation at the left.
	if newDoc.X < search.X+search.W || newDoc.Y+newDoc.H <= search.Y || newDoc.Y >= search.Y+search.H {
		t.Fatal("New Document sits right of the search", search, newDoc)
	}
	back, ok := tt.Find("后退")
	if !ok || back.X+back.W > search.X || back.Y+back.H <= search.Y || back.Y >= search.Y+search.H || back.Y < tree.Y+tree.H {
		t.Fatal("back must sit left of the search in the bottom bar", back, search, tree)
	}
	if err := tt.Click("排序方式"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("按名称"); err != nil {
		t.Fatal(err, tt.Menu())
	}
	tt.Frame()
	if sp.SortBy != "name" {
		t.Fatal("space sorted by name", sp.SortBy)
	}
}

// The note list inherits the sidebar's sort selection and uses current disk
// modification times rather than stale startup search cache timestamps.
func TestNoteListInheritsSidebarSortAndLiveModTimes(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1600, 850)
	sp := a.state.ActiveSpace()
	base := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	writeAt := func(rel, body string, offset time.Duration) {
		t.Helper()
		if err := writeNative(sp.Root, rel, body); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(sp.Root, filepath.FromSlash(rel))
		at := base.Add(offset)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	writeAt("Writing/Alpha.md", "# Alpha\n\nfirst\n", 10*time.Minute)
	writeAt("Writing/Beta.md", "# Beta\n\nsecond\n", 20*time.Minute)
	writeAt("Writing/Gamma.md", "# Gamma\n\nthird\n", 30*time.Minute)
	a.refreshTree()
	a.refreshSearch()
	a.navigation.selectFolder("Writing")
	settle(tt)

	gotPaths := func() string {
		out := ""
		for _, item := range a.navigation.items {
			out += item.Path + ","
		}
		return out
	}

	// Default sidebar manual sort is inherited by the note list.
	if got := gotPaths(); got != "Writing/Alpha.md,Writing/Beta.md,Writing/Gamma.md," {
		t.Fatalf("manual order = %s", got)
	}
	sp.Place("Writing", []string{"Alpha.md", "Beta.md", "Gamma.md"}, "Gamma.md", 0)
	a.refreshTree()
	settle(tt)
	if got := gotPaths(); got != "Writing/Gamma.md,Writing/Alpha.md,Writing/Beta.md," {
		t.Fatalf("custom manual order = %s", got)
	}

	// Switching sidebar sort to newest-modified updates the note list too.
	a.setSort(sp, "modified")
	settle(tt)
	if got := gotPaths(); got != "Writing/Gamma.md,Writing/Beta.md,Writing/Alpha.md," {
		t.Fatalf("modified order = %s", got)
	}

	// Explicit note-list override works and clears when sidebar sort changes.
	a.navigation.sort = "oldest"
	settle(tt)
	if got := gotPaths(); got != "Writing/Alpha.md,Writing/Beta.md,Writing/Gamma.md," {
		t.Fatalf("oldest override = %s", got)
	}
	a.setSort(sp, "name")
	settle(tt)
	if a.navigation.sort != "" || gotPaths() != "Writing/Alpha.md,Writing/Beta.md,Writing/Gamma.md," {
		t.Fatalf("sidebar name sort did not replace override: sort=%q got=%s", a.navigation.sort, gotPaths())
	}
	a.setSort(sp, "modified")
	settle(tt)

	// Updating Alpha on disk (without refreshing the search index) moves it
	// to the top of both the sidebar and the note list.
	writeAt("Writing/Alpha.md", "# Alpha\n\nupdated externally\n", 50*time.Minute)
	a.filesChanged(sp.ID, []mygo.FileEvent{{Op: mygo.FileWrite, Path: "Writing/Alpha.md"}})
	settle(tt)
	if got := gotPaths(); got != "Writing/Alpha.md,Writing/Gamma.md,Writing/Beta.md," {
		t.Fatalf("external write kept stale search-index modtime: %s", got)
	}

	// Saving inside the editor updates both sidebar and note list immediately,
	// even without a watcher callback or search index refresh.
	a.open("Writing/Beta.md")
	settle(tt)
	a.doc.ed.SetSelection(0, 0)
	a.doc.ed.ReplaceText(nil, "Edited ")
	if err := a.doc.write(false); err != nil {
		t.Fatal(err)
	}
	a.documentSaved(a.doc)
	settle(tt)
	if got := gotPaths(); got != "Writing/Beta.md,Writing/Alpha.md,Writing/Gamma.md," {
		t.Fatalf("in-app save did not move Beta to top: %s", got)
	}
}
