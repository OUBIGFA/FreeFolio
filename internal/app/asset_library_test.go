package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNoteSpecificAssetFolderAndLibrary(t *testing.T) {
	a, _ := newTestApp(t)
	d := a.doc
	d.space.PerDocAssets = true
	ref, err := a.writeAssetFor(d, "", "photo.png", []byte("image"))
	if err != nil || ref != "Welcome.assets/photo.png" {
		t.Fatalf("%s %v", ref, err)
	}
	if _, err := os.Stat(filepath.Join(d.space.Root, "Welcome.assets", "photo.png")); err != nil {
		t.Fatal(err)
	}
	a.assetBrowser.show()
	if a.assetBrowser.err != "" || len(a.assetBrowser.items) != 1 {
		t.Fatalf("%+v", a.assetBrowser.items)
	}
}

func TestPerNoteAssetsFollowRenameAndMoveWithoutDeletingOriginal(t *testing.T) {
	a, _ := newTestApp(t)
	d := a.doc
	sp := d.space
	sp.PerDocAssets = true
	ref, err := a.writeAssetFor(d, "", "photo.png", []byte("photo"))
	if err != nil {
		t.Fatal(err)
	}
	d.ed.InsertMarkdown("![Photo](" + ref + ")\n")
	if !a.flushForTask() {
		t.Fatal("save")
	}
	a.renameIn(sp, d.rel)
	a.newName = "Renamed"
	a.commitRename()
	if !strings.Contains(d.text(), "Renamed.assets/photo.png") {
		t.Fatal(d.text())
	}
	if _, err := os.Stat(filepath.Join(sp.Root, "Welcome.assets", "photo.png")); err != nil {
		t.Fatal("original asset removed", err)
	}
	if err := os.Mkdir(filepath.Join(sp.Root, "Destination"), 0700); err != nil {
		t.Fatal(err)
	}
	a.moveInto(d.rel, "Destination")
	if _, err := os.Stat(filepath.Join(sp.Root, "Destination", "Renamed.assets", "photo.png")); err != nil {
		t.Fatal(err)
	}
}
