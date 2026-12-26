package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNoteSpecificAssetFolderAndLibrary(t *testing.T) {
	a, tt := newTestApp(t)
	d := a.doc
	d.space.PerDocAssets = true
	ref, err := a.writeAssetFor(d, "", "photo.png", encodeTestPNG(t, 16, 16))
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
	settle(tt)
	thumbnail := a.assetBrowser.thumbnail(a.assetBrowser.items[0])
	if thumbnail == nil {
		t.Fatal("initial thumbnail did not load")
	}
	before := refreshDialogBounds(t, tt)
	host := &delayedScanHost{App: a}
	a.assetBrowser.host = host
	a.assetBrowser.show()
	tt.Frame()
	if !a.assetBrowser.busy || !tt.HasText("photo.png") || refreshDialogBounds(t, tt) != before {
		t.Fatalf("attachment grid moved during refresh: %v", tt.Texts())
	}
	host.apply()
	tt.Frame()
	if refreshDialogBounds(t, tt) != before || a.assetBrowser.thumbnail(a.assetBrowser.items[0]) != thumbnail {
		t.Fatal("attachment grid or unchanged thumbnail replaced after refresh")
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
