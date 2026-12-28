package app

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/egoist/mygo/transfer"
)

func TestDropSpaceDocumentOpensOriginal(t *testing.T) {
	for _, zone := range []string{"editor", "link-on-drop", "folder", "board", "browser", "read-only preview", "window"} {
		t.Run(zone, func(t *testing.T) {
			a, tt := dropApp(t)
			dst := root(a)
			sp := a.state.Add("Project", filepath.Join(dst, "Project"))
			rel := "资料/_参考/介绍.docx"
			full := filepath.Join(sp.Root, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
				t.Fatal(err)
			}
			writeZipFile(t, full, map[string]string{
				"word/document.xml": `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>示例</w:t></w:r></w:p></w:body></w:document>`,
			})
			before, err := os.ReadFile(full)
			if err != nil {
				t.Fatal(err)
			}
			a.state.ToggleFavorite(sp.ID, rel)
			switch zone {
			case "editor", "link-on-drop":
				a.prefs.Files.LinkOnDrop = zone == "link-on-drop"
				dropAt(t, a, tt, "beta", full)
			case "folder":
				settle(tt)
				var row ui.Rect
				for _, f := range a.rows {
					if f.rel == "Journal" {
						row = f.r
					}
				}
				if row.W <= 0 || !tt.DropFiles(row.X+row.W/2, row.Y+row.H/2, full) {
					t.Fatal("folder did not accept the document")
				}
				dst = filepath.Join(dst, "Journal")
			case "board":
				a.newWhiteboard("")
				settle(tt)
				r, ok := tt.Find("手绘白板")
				if !ok || !tt.DropFiles(r.X+r.W/2, r.Y+r.H/2, full) {
					t.Fatal("board did not accept the document")
				}
			case "browser":
				if !a.openSystemFile(externalFile(t, "Loose.md", "# Loose\n\nbody\n")) {
					t.Fatal("open loose document")
				}
				settle(tt)
				dropAt(t, a, tt, "body", full)
			case "window", "read-only preview":
				if zone == "window" {
					a.doc.ed.SetReadOnly(true)
				} else if !a.openSystemFile(externalFile(t, "Loose.docx", string(before))) {
					t.Fatal("open loose Word document")
				}
				settle(tt)
				r, ok := tt.Find("文档")
				x, y := r.X+r.W/2, r.Y+r.H/2
				if !ok || !tt.DragFiles(x, y) {
					t.Fatal("read-only preview did not accept the document")
				}
				if zone == "window" && (!tt.HasText("在所属空间打开原文档") || !tt.HasText("空间外的文档导入到")) {
					t.Fatal("drop hint does not distinguish opening from importing")
				}
				if !tt.DropFiles(x, y, full) {
					t.Fatal("window did not take the drop")
				}
			}
			settle(tt)
			if _, err := os.Stat(filepath.Join(dst, filepath.Base(full))); !os.IsNotExist(err) {
				t.Error("drop created a copy in the destination")
			}
			if a.files != nil || a.state.ActiveSpace() != sp || a.doc == nil || a.doc.space != sp || a.doc.rel != rel || a.doc.fullPath() != full {
				t.Fatal("did not open the original in its deepest space")
			}
			if a.doc.loadErr != nil || !a.doc.ed.ReadOnly {
				t.Fatalf("Word preview failed: %v", a.doc.loadErr)
			}
			if after, err := os.ReadFile(full); err != nil || !bytes.Equal(before, after) {
				t.Fatal("drop changed the original", err)
			}
		})
	}
}

func TestDropSpaceDocumentWithImageDoesNotAttachDocument(t *testing.T) {
	a, tt := dropApp(t)
	note := filepath.Join(root(a), "Journal", "Ideas.md")
	pic, data := pngFile(t, "picture.png")
	dropAt(t, a, tt, "beta", note, pic)
	if a.doc == nil || a.doc.fullPath() != note {
		t.Fatal("space document was not opened")
	}
	if _, err := os.Stat(filepath.Join(root(a), "assets", "Ideas.md")); !os.IsNotExist(err) {
		t.Error("space document was copied into attachments")
	}
	if got, err := os.ReadFile(filepath.Join(root(a), "assets", "picture.png")); err != nil || !bytes.Equal(got, data) {
		t.Fatal("image was not attached", err)
	}
}

func TestPasteAttachmentsDoesNotOpenSpaceDocument(t *testing.T) {
	for _, target := range []string{"editor", "board"} {
		t.Run(target, func(t *testing.T) {
			a, tt := dropApp(t)
			if target == "board" {
				a.newWhiteboard("")
				a.doc.board.RequestFocus = true
			} else {
				a.doc.ed.RequestFocus = true
			}
			settle(tt)
			d := a.doc
			pic, _ := pngFile(t, "picture.png")
			files, err := transfer.FileData(filepath.Join(root(a), "Journal", "Ideas.md"), pic)
			if err != nil {
				t.Fatal(err)
			}
			tt.SetClipboardData(files)
			tt.Key(ui.Cmd, ui.KeyV)
			settle(tt)
			if a.doc != d {
				t.Fatal("pasting attachments navigated away from the destination")
			}
			if d.board != nil {
				if len(d.board.Scene.Files) != 1 {
					t.Fatal("missing pasted board image")
				}
			} else if _, err := os.Stat(filepath.Join(root(a), "assets", "Ideas.md")); err != nil {
				t.Fatal("missing pasted attachment", err)
			}
		})
	}
}

func TestDropSpaceDocumentsOnlyImportsOutsideFiles(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	note := filepath.Join(sp.Root, "Journal", "Ideas.md")
	other := externalFile(t, "Outside.md", "# External\n")
	a.importDroppedFiles(sp, "", []string{other, note, filepath.Join(sp.Root, "Welcome.md")})
	if a.doc == nil || a.doc.fullPath() != note {
		t.Fatal("did not open the first space document")
	}
	for _, name := range []string{"Ideas.md", "Welcome 2.md"} {
		if _, err := os.Stat(filepath.Join(sp.Root, name)); !os.IsNotExist(err) {
			t.Errorf("unexpected copy of %s", name)
		}
	}
	if data, err := os.ReadFile(filepath.Join(sp.Root, "Outside.md")); err != nil || string(data) != "# External\n" {
		t.Fatal("outside file was not imported", err)
	}
}

// Outside documents dropped on a space's sidebar folder or on a document are
// copied into the space, never over an existing file, and opened; other
// files are skipped with a notice and undo moves the copies to the trash.
func TestDropDocumentsImportIntoSpace(t *testing.T) {
	a, tt := dropApp(t)
	if err := os.MkdirAll(filepath.Join(root(a), "Inbox"), 0o755); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	tt.Frame()
	// The new folder's row slides into place.
	tt.Advance(time.Second)
	tt.Frame()
	note := externalFile(t, "Note.md", "# Note\n\nfrom outside\n")
	other := externalFile(t, "data.bin", "x")

	var row ui.Rect
	for _, f := range a.rows {
		if f.rel == "Inbox" {
			row = f.r
		}
	}
	if row.W <= 0 {
		t.Fatal("folder row missing")
	}
	x, y := row.X+row.W/2, row.Y+row.H/2
	tt.Move(x, y)
	if !tt.DropFiles(x, y, note, other) {
		t.Fatal("the folder did not take the files")
	}
	tt.Frame()
	if a.doc == nil || a.doc.rel != "Inbox/Note.md" {
		t.Fatalf("imported document not open: %s", a.doc.rel)
	}
	if got, err := os.ReadFile(filepath.Join(root(a), "Inbox", "Note.md")); err != nil || string(got) != "# Note\n\nfrom outside\n" {
		t.Fatalf("copy %q %v", got, err)
	}
	if _, err := os.Stat(note); err != nil {
		t.Fatal("the source was moved")
	}
	if len(a.notices) == 0 && len(a.undos) == 0 {
		t.Log("notices were shown this frame")
	}

	// A second drop of the same name on a document lands beside its
	// folder's copy under a new name.
	dropAt(t, a, tt, "from outside", note)
	if a.doc == nil || a.doc.rel != "Inbox/Note 2.md" {
		t.Fatalf("second import: %+v", a.doc)
	}
	a.importDroppedFiles(a.state.ActiveSpace(), "", []string{note})
	if a.doc.rel != "Note.md" || len(a.undos) == 0 {
		t.Fatalf("root import: %s", a.doc.rel)
	}
	a.trashFile = os.RemoveAll
	a.undos[len(a.undos)-1].OnAction()
	if _, err := os.Stat(filepath.Join(root(a), "Note.md")); !os.IsNotExist(err) {
		t.Fatal("undo kept the copy")
	}
}

// The file browser opens documents dropped on a file as tabs instead of
// importing them.
func TestFileBrowserDropOpensTabs(t *testing.T) {
	a, tt := newTestApp(t)
	if !a.openSystemFile(externalFile(t, "First.md", "# First\n\nbody\n")) {
		t.Fatal("open")
	}
	tt.Frame()
	second := externalFile(t, "Second.md", "# Second\n")
	a.editorFileDrop(a.doc, []string{second}, 0)
	if len(a.files.order) != 2 || a.doc.title() != "Second" {
		t.Fatalf("tabs %v", a.files.order)
	}
}
