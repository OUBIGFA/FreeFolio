package app

import (
	"bytes"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func TestDocumentArgumentsAcceptSupportedFormats(t *testing.T) {
	dir := t.TempDir()
	args := []string{"First.md", "Board.EXCALIDRAW", "Drawing.excalidraw.svg", "Paper.pdf", "Source.go", "--flag", "Picture.png"}
	want := []string{filepath.Join(dir, "First.md"), filepath.Join(dir, "Board.EXCALIDRAW"), filepath.Join(dir, "Drawing.excalidraw.svg"), filepath.Join(dir, "Paper.pdf"), filepath.Join(dir, "Source.go")}
	if got := documentArguments(args, dir); !slices.Equal(got, want) {
		t.Fatalf("document arguments = %v, want %v", got, want)
	}
}

func TestDocumentArgumentsAcceptFileURLs(t *testing.T) {
	dir := t.TempDir()
	full := filepath.Join(dir, "白板 drawing.excalidraw.svg")
	uri := (&url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(full), "/")}).String()
	if got := documentArguments([]string{uri}, dir); !slices.Equal(got, []string{full}) {
		t.Fatalf("file URL = %v, want %s", got, full)
	}
}

func TestSystemOpenRoutesDocumentsBySpaceOwnership(t *testing.T) {
	for _, name := range []string{"Note.md", "Board.excalidraw", "Board.excalidraw.svg", "Board.EXCALIDRAW"} {
		for _, browser := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/browser=%v", name, browser), func(t *testing.T) {
				a, tt := newTestApp(t)
				nested := a.state.Add("Nested", filepath.Join(root(a), "Nested"))
				if err := os.MkdirAll(nested.Root, 0700); err != nil {
					t.Fatal(err)
				}
				text := "# Note\n"
				if vault.IsWhiteboard(name) {
					scene := whiteboard.NewScene()
					scene.Elements = append(scene.Elements, whiteboard.NewElement(whiteboard.KindRectangle, 10, 20, 100, 80))
					var err error
					text, err = encodeBoard(name, scene)
					if err != nil {
						t.Fatal(err)
					}
				}
				full := filepath.Join(nested.Root, name)
				if err := os.WriteFile(full, []byte(text), 0600); err != nil {
					t.Fatal(err)
				}
				// Favorites must still open in their owning space through this entry.
				a.state.ToggleFavorite(nested.ID, name)
				if browser && !a.openSystemFile(externalFile(t, "Loose.md", "# Loose\n")) {
					t.Fatal("open loose file")
				}
				if !a.openSystemFile(full) || a.files != nil || a.state.ActiveSpace() != nested || a.doc.space != nested || a.doc.rel != name {
					t.Fatal("document did not open in its owning space")
				}
				if vault.IsWhiteboard(name) && (a.doc.board == nil || len(a.doc.board.Scene.Elements) != 1) {
					t.Fatal("whiteboard was not decoded")
				}
				tt.Frame()
				if data, err := os.ReadFile(full); err != nil || string(data) != text {
					t.Fatal("opening changed the source", err)
				}
				outside := externalFile(t, name, text)
				if !a.openSystemFile(outside) || a.files == nil || a.doc.fullPath() != outside {
					t.Fatal("outside document did not open in file mode")
				}
				if vault.IsWhiteboard(name) && (a.doc.board == nil || len(a.doc.board.Scene.Elements) != 1) {
					t.Fatal("outside whiteboard was not decoded")
				}
			})
		}
	}
}

func TestSystemOpenUsesDeepestSpace(t *testing.T) {
	a, _ := newTestApp(t)
	nested := a.state.Add("Journal", filepath.Join(root(a), "Journal"))
	count := len(a.state.Spaces)
	if !a.openSystemFile(filepath.Join(nested.Root, "Ideas.md")) {
		t.Fatal("open")
	}
	if a.doc.space != nested || a.doc.rel != "Ideas.md" || len(a.state.Spaces) != count {
		t.Fatal("wrong space")
	}
}

func TestSystemOpenExternalMarkdownPreservesSource(t *testing.T) {
	a, _ := newTestApp(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "External.md")
	text := "# External\n\nUntouched Markdown.\n"
	if err := os.WriteFile(file, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	if !a.openSystemFile(file) || a.doc.rel != "External.md" {
		t.Fatal("open")
	}
	count := len(a.state.Spaces)
	if !a.openSystemFile(file) || len(a.state.Spaces) != count {
		t.Fatal("duplicate space")
	}
	if data, _ := os.ReadFile(file); string(data) != text {
		t.Fatal("source changed")
	}
	if _, err := os.Stat(filepath.Join(dir, "External.arcmd")); !os.IsNotExist(err) {
		t.Fatal("opening converted Markdown")
	}
	if a.openSystemFile(dir) || a.openSystemFile(file+".missing") {
		t.Fatal("invalid input accepted")
	}
}

func TestSystemOpenRespectsUnsavedConflict(t *testing.T) {
	a, _ := newTestApp(t)
	old := a.doc
	a.doc.ed.ReplaceText(nil, "unsaved")
	a.doc.conflict = true
	count := len(a.state.Spaces)
	dir := t.TempDir()
	file := filepath.Join(dir, "External.md")
	if err := os.WriteFile(file, []byte("# Test"), 0600); err != nil {
		t.Fatal(err)
	}
	if a.openSystemFile(file) || a.doc != old || len(a.state.Spaces) != count {
		t.Fatal("conflict was bypassed")
	}
}

func TestForwardedArgumentsKeepFirstFile(t *testing.T) {
	dir := t.TempDir()
	absolute := filepath.Join(dir, "Absolute.arcmd")
	files := documentArguments([]string{"First.md", "--flag", absolute}, dir)
	if len(files) != 2 || files[0] != filepath.Join(dir, "First.md") || files[1] != absolute {
		t.Fatal(files)
	}
	if files := documentArguments(nil, dir); len(files) != 0 {
		t.Fatal(files)
	}
}

func TestLooseFileNeverRegistersInWorkspace(t *testing.T) {
	a, tt := newTestApp(t)
	path := filepath.Join(a.cfg.ConfigDir, "spaces.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	file := externalFile(t, "Loose.md", "# Loose\n")
	if !a.openSystemFile(file) {
		t.Fatal("open failed")
	}
	tt.Frame()
	if a.files == nil || !tt.HasText("Loose.md") || !tt.HasText("返回空间") {
		t.Fatal("file mode is missing")
	}
	a.doc.ed.ReplaceText(nil, "Edited ")
	if !a.flush() {
		t.Fatal("flush")
	}
	a.saveState()
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("opening an individual file changed the workspace registry")
	}
}

func TestSystemOpenDoesNotFocusDocument(t *testing.T) {
	for _, tc := range []struct {
		name string
		text string
	}{
		{name: "text", text: "# Note\n\nBody text\n"},
		{name: "image", text: "![Picture](missing.png)\n\nBody text\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			file := externalFile(t, tc.name+".md", tc.text)
			if !a.openSystemFile(file) {
				t.Fatal("open failed")
			}
			tt.Frame()
			if a.doc == nil || a.doc.ed.Focused() || tt.Focused("文档") || a.doc.ed.RequestFocus {
				t.Fatalf("opening %s focused the document: editorFocused=%v surfaceFocused=%v request=%v", tc.name, a.doc != nil && a.doc.ed.Focused(), tt.Focused("文档"), a.doc != nil && a.doc.ed.RequestFocus)
			}
		})
	}
}

func TestSaveAsRescuesConflictAndRoutesDestination(t *testing.T) {
	a, _ := newTestApp(t)
	original := externalFile(t, "original.md", "# Original\\n")
	if !a.openSystemFile(original) {
		t.Fatal("open")
	}
	a.doc.ed.SetSelection(a.doc.ed.Len(), a.doc.ed.Len())
	a.doc.ed.ReplaceText(nil, " rescue")
	if err := os.WriteFile(original, []byte("Changed elsewhere"), 0600); err != nil {
		t.Fatal(err)
	}
	a.checkDisk()
	if !a.doc.conflict {
		t.Fatal("expected conflict")
	}
	dest := filepath.Join(root(a), "Recovered.md")
	// The copy, even one inside a space, takes the original's tab.
	if !a.saveAs(dest) || a.files == nil || a.doc.fullPath() != dest || len(a.files.order) != 1 || a.files.order[0] != a.doc.rel {
		t.Fatal("did not continue in the saved copy's tab")
	}
	b, err := os.ReadFile(dest)
	if err != nil || !bytes.Contains(b, []byte("rescue")) {
		t.Fatal("destination lost edits", err)
	}
	b, err = os.ReadFile(original)
	if err != nil || string(b) != "Changed elsewhere" {
		t.Fatal("original overwritten", err)
	}
}

func TestSaveAsKeepsUneditedBytesAndSplit(t *testing.T) {
	a, _ := newTestApp(t)
	a.addSplitPane()
	group, previous := a.split, a.doc
	original := externalFile(t, "raw.md", "---\\ntitle: Raw\\n---\\n\\n# Title\\n\\n")
	if !a.openSystemFile(original) {
		t.Fatal("open")
	}
	dest := filepath.Join(t.TempDir(), "copy.md")
	if !a.saveAs(dest) || a.doc.fullPath() != dest {
		t.Fatal("save as")
	}
	b, err := os.ReadFile(dest)
	want, _ := os.ReadFile(original)
	if err != nil || !bytes.Equal(b, want) {
		t.Fatal("save as rewrote an unedited document")
	}
	if !a.leaveFileMode() || a.doc != previous || a.split != group {
		t.Fatal("lost workspace split")
	}
}

// Opening a file while the settings page covers the window leaves the
// settings for the file browser, which shows the file.
func TestLooseFileClosesSettings(t *testing.T) {
	a, tt := newTestApp(t)
	a.openSettings(tabFiles)
	tt.Frame()
	if !a.settingsOpen {
		t.Fatal("settings not open")
	}
	if !a.openSystemFile(externalFile(t, "Loose.md", "# Loose\n")) {
		t.Fatal("open failed")
	}
	tt.Frame()
	if a.settingsOpen || a.files == nil || !tt.HasText("返回空间") {
		t.Fatalf("file browser hidden: settings %v, files %v", a.settingsOpen, a.files != nil)
	}
	// Showing it again from the settings page leaves them as well.
	a.openSettings(tabFiles)
	if !a.openSystemFile(a.doc.fullPath()) || a.settingsOpen {
		t.Fatal("reopening the shown file kept the settings page")
	}
}
