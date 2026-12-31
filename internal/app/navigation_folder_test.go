package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

func TestCreateInSelectedFolder(t *testing.T) {
	for _, entry := range []string{"wide-note", "narrow-board", "quick-create", "shortcut", "home", "rail"} {
		t.Run(entry, func(t *testing.T) {
			a, tt := newTestApp(t)
			const dir = "Work/Project"
			if err := writeNative(root(a), dir+"/Existing.md", "existing"); err != nil {
				t.Fatal(err)
			}
			a.refreshTree()
			a.open("Journal/Ideas.md")
			a.jumpFolder(a.state.ActiveSpace(), dir, false)
			if entry == "wide-note" {
				a.prefs.SidebarWidth = 320
			}
			if entry == "home" {
				a.showSpaceHome()
			}
			settle(tt)
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			switch entry {
			case "wide-note":
				click("新建文档")
			case "narrow-board":
				click("新建")
				click("新建白板")
			case "quick-create":
				click("快速新建")
				a.newModal.query = "New Plan"
				tt.Frame()
				click("新建白板「New Plan」")
			case "shortcut":
				tt.Key(ui.Cmd, ui.KeyN)
			case "home":
				click("新建白板")
			case "rail":
				a.navigationAction("new")
			}
			board := entry == "narrow-board" || entry == "home" || entry == "quick-create"
			if a.doc == nil || parentDir(a.doc.rel) != dir || vault.IsWhiteboard(a.doc.rel) != board {
				t.Fatalf("wrong destination or document type: %q", a.navigationCurrent())
			}
			if _, err := vault.Read(root(a), a.doc.rel); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(root(a), filepath.Base(a.doc.rel))); !os.IsNotExist(err) {
				t.Fatalf("unexpected root copy: %v", err)
			}
		})
	}
}

func TestCreationDirScope(t *testing.T) {
	a, _ := newTestApp(t)
	a.open("Journal/Ideas.md")
	for folder, want := range map[string]string{".": "", "": "Journal", "Other/Notes": "Other/Notes"} {
		a.navigation.selectFolder(folder)
		if got := a.creationDir(); got != want || a.currentDir() != "Journal" {
			t.Fatalf("selection %q gave %q, want %q, document folder %q", folder, got, want, a.currentDir())
		}
	}
	other := a.state.Add("Other", t.TempDir())
	other.NoteListFolder = "Different"
	a.switchSpace(other.ID)
	if got := a.creationDir(); got != "Different" {
		t.Fatalf("used previous space's selection before first frame: %q", got)
	}
	a.navigation.selectFolder("")
	if got := a.creationDir(); got != "" {
		t.Fatalf("all folders without a document: %q", got)
	}
}

// The list selection must survive a restart even when the open document is
// elsewhere, or no document has been opened in the selected folder.
func TestNavigationFolderPersistsAcrossRestart(t *testing.T) {
	for _, deferred := range []bool{false, true} {
		for _, entry := range []string{"sidebar", "menu", "jump", "root", "all"} {
			t.Run(fmt.Sprintf("%s/deferred=%t", entry, deferred), func(t *testing.T) {
				a, tt := newTestApp(t)
				tt.SetSize(1600, 850)
				if err := writeNative(root(a), "Work/Plan.md", "# Plan\n\nWork note"); err != nil {
					t.Fatal(err)
				}
				a.refreshTree()
				a.refreshSearch()
				settle(tt)
				// An explicit all-folders choice must not be replaced by this
				// document's parent on the next launch.
				a.open("Journal/Ideas.md")
				settle(tt)
				want := "Work"
				switch entry {
				case "sidebar":
					if err := tt.Click("Work"); err != nil {
						t.Fatal(err)
					}
				case "jump":
					a.jumpFolder(a.state.ActiveSpace(), "Work", false)
				default:
					label := "Work"
					current := "全部文件夹"
					if entry == "root" {
						label, want = "根目录", "."
					} else if entry == "all" {
						label, want = "全部文件夹", ""
						if err := tt.Click(current); err != nil {
							t.Fatal(err)
						}
						if err := tt.ChooseMenuItem("根目录"); err != nil {
							t.Fatal(err)
						}
						settle(tt)
						current = "根目录"
					}
					// Use the production menu, including its persistence callback.
					if err := tt.Click(current); err != nil {
						t.Fatal(err)
					}
					if err := tt.ChooseMenuItem(label); err != nil {
						t.Fatal(err)
					}
				}
				settle(tt)
				a.waitNavigationSave()
				cfg := a.cfg
				cfg.DeferStartup = deferred
				b, err := New(cfg)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(b.waitNavigationSave)
				restarted := ui.NewTester(b.View, 1600, 850)
				restarted.Frame()
				if b.navigation.folder != want {
					t.Fatalf("restart folder = %q, want %q", b.navigation.folder, want)
				}
				b.finishLaunch()
				settle(restarted)
				var paths []string
				for _, item := range b.navigation.items {
					paths = append(paths, item.Path)
				}
				switch want {
				case "Work":
					if !slices.Equal(paths, []string{"Work/Plan.md"}) {
						t.Fatalf("restored folder rows = %v", paths)
					}
				case ".":
					if !slices.Equal(paths, []string{"Welcome.md"}) {
						t.Fatalf("root folder rows = %v", paths)
					}
				case "":
					if !slices.Contains(paths, "Welcome.md") || !slices.Contains(paths, "Work/Plan.md") || !slices.Contains(paths, "Journal/Ideas.md") {
						t.Fatalf("all folders lost rows: %v", paths)
					}
				}
			})
		}
	}
}

func TestNavigationFolderRestoresPerSpace(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1600, 850)
	first := a.state.ActiveSpace().ID
	second := addSpace(t, a, "Second", map[string]string{"Work/Plan.md": "# Plan"})
	settle(tt)
	if err := tt.Click("Journal"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	a.switchSpace(second)
	settle(tt)
	if err := tt.Click("Work"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	a.switchSpace(first)
	settle(tt)
	if a.navigation.folder != "Journal" || len(a.navigation.items) != 1 || a.navigation.items[0].Path != "Journal/Ideas.md" {
		t.Fatalf("first space lost selected folder: %q, %+v", a.navigation.folder, a.navigation.items)
	}
	a.switchSpace(second)
	settle(tt)
	if a.navigation.folder != "Work" || len(a.navigation.items) != 1 || a.navigation.items[0].Path != "Work/Plan.md" {
		t.Fatalf("second space lost selected folder: %q, %+v", a.navigation.folder, a.navigation.items)
	}
}
