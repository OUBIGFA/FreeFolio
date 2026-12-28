package app

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/mdz"
)

func TestOriginalAndSharedAttachmentPaths(t *testing.T) {
	a, _ := dropApp(t)
	d := a.doc
	dir := t.TempDir()
	name := filepath.Join(dir, "图 (1)#.png")
	data := encodeTestPNG(t, 8, 8)
	if err := os.WriteFile(name, data, 0600); err != nil {
		t.Fatal(err)
	}
	a.attachments.insertOriginalFiles(d, []string{name}, -1)
	if len(d.ed.ImageURLs()) == 0 {
		t.Fatal("no original reference")
	}
	url := d.ed.ImageURLs()[0]
	if full, err := d.localImage(url); err != nil || filepath.Clean(full) != name {
		t.Fatalf("link %q resolves to %q: %v", url, full, err)
	}
	if _, err := os.Stat(filepath.Join(d.space.Root, "assets")); !os.IsNotExist(err) {
		t.Fatal("unexpected copy")
	}
	a.attachments.setSharedAttachmentDirectory(d.space, dir)
	u, err := a.writeAssetFor(d, "", "duplicate.png", data)
	if err != nil {
		t.Fatal(err)
	}
	if f, err := d.localImage(u); err != nil || filepath.Dir(f) != dir {
		t.Fatalf("shared link %q: %s %v", u, f, err)
	}
	v, err := a.writeAssetFor(d, "", "duplicate.png", data)
	if err != nil || u == v {
		t.Fatal("shared names collided", err)
	}
	if sp, err := a.store.Load(); err != nil || sp.Get(d.space.ID).SharedAttachments != dir {
		t.Fatalf("lost directory: %v", err)
	}
}

func TestManualRemotePicturesKeepFailedAndCode(t *testing.T) {
	a, _ := dropApp(t)
	data := encodeTestPNG(t, 4, 4)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/a.png" {
			http.Error(w, "missing", 404)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(data)
	}))
	defer s.Close()
	text := "![ok](" + s.URL + "/a.png)\n\n![bad](" + s.URL + "/bad.png)\n\n`![code](" + s.URL + "/a.png)`\n"
	d := a.doc
	if err := writeFile(d.space, "Network.md", text); err != nil {
		t.Fatal(err)
	}
	a.open("Network.md")
	d = a.doc
	a.attachments.localizeRemotePictures(d)
	got := d.text()
	if strings.Count(got, s.URL+"/a.png") != 1 || !strings.Contains(got, s.URL+"/bad.png") || !strings.Contains(got, "assets/") {
		t.Fatalf("localized: %s", got)
	}
	d.ed.Undo()
	if d.text() != text {
		t.Fatalf("undo: %s", d.text())
	}
}

// Exercise the editor, Markdown on disk and the portable export against the same physical files.
func TestOriginalAttachmentsMoveAndExport(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	src := t.TempDir()
	if cross := os.Getenv("FREEFOLIO_TEST_ATTACHMENT_ROOT"); cross != "" {
		var err error
		src, err = os.MkdirTemp(cross, "original-")
		if err != nil {
			t.Fatal(err)
		}
	}
	pic := filepath.Join(src, "原 (1)#.png")
	other := filepath.Join(src, "材料 #.zip")
	if err := os.WriteFile(pic, encodeTestPNG(t, 4, 4), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte("attachment"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(sp, "refs.md", "# Refs\n"); err != nil {
		t.Fatal(err)
	}
	a.open("refs.md")
	settle(tt)
	a.prefs.Files.LinkOnDrop = true
	a.editorFileDrop(a.doc, []string{pic, other}, -1)
	if !a.flush() {
		t.Fatal("flush")
	}
	name, _, err := a.moveWithResources(sp, "refs.md", sp, "Journal")
	if err != nil {
		t.Fatal(err)
	}
	disk, err := readFile(sp, name)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{pic, other} {
		if !strings.Contains(disk, attachmentReference(filepath.Join(sp.Root, filepath.FromSlash(name)), file)) {
			t.Fatalf("moved link %s: %s", file, disk)
		}
	}
	a.refreshTree()
	a.open(name)
	settle(tt)
	a.mdzFiles.exportMDZ()
	archive, err := mdz.Open(filepath.Join(sp.Root, "Journal", "refs.mdz"))
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	if !archive.HasFile("assets/"+filepath.Base(pic)) || !archive.HasFile("assets/"+filepath.Base(other)) {
		t.Fatalf("archive entries %v; source %s", archive.Files(), disk)
	}
}

func TestSharedFolderSwitchAndWhiteboardRead(t *testing.T) {
	a, _ := newTestApp(t)
	d := a.doc
	shared := t.TempDir()
	a.attachments.setSharedAttachmentDirectory(d.space, shared)
	ref, err := a.writeAssetFor(d, "", "shared.png", encodeTestPNG(t, 4, 4))
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := boardAttachmentPath(d, ref)
	if err != nil || filepath.Dir(resolved) != shared {
		t.Fatalf("board media %s %v", resolved, err)
	}
	a.attachments.setAttachmentLocation(d.space, "", true)
	stored, err := a.store.Load()
	if err != nil {
		t.Fatal(err)
	}
	absolute := (&url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(resolved), "/")}).String()
	if file, err := selectedFileURL(stored.Get(d.space.ID), absolute); err != nil || file != resolved {
		t.Fatalf("previous folder %s %v", file, err)
	}
	current, err := a.writeAssetFor(d, "", "next.png", encodeTestPNG(t, 4, 4))
	if err != nil || current != "next.png" {
		t.Fatalf("beside note %s %v", current, err)
	}
}

func TestFolderJumpKeyboardSnapshot(t *testing.T) {
	a, tt := newTestApp(t)
	settle(tt)
	if err := tt.Click("目录速跳"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	tt.Type("Jour")
	settle(tt)
	if !tt.HasText("Journal") {
		t.Fatal("filtered folder not visible")
	}
	if dir := os.Getenv("FREEFOLIO_ATTACHMENT_SNAPSHOT"); dir != "" {
		writePNG(t, filepath.Join(dir, "folder-jump.png"), tt.Image())
	}
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if a.palette.open || !a.state.ActiveSpace().IsExpanded("Journal") {
		t.Fatal("Enter did not jump to the selected folder")
	}
}

func TestFolderJumpOnlyListsFolders(t *testing.T) {
	a, _ := newTestApp(t)
	a.openFolderJump()
	a.palette.query = "Jour"
	res := a.results()
	if len(res) == 0 {
		t.Fatal("no folder match")
	}
	res[0].run()
	if !a.state.ActiveSpace().IsExpanded("Journal") {
		t.Fatalf("folder did not expand: %+v", res)
	}
}
