package spacebackup

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestBackupRestorePreservesFilesAndRejectsWrongPassword(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	os.MkdirAll(filepath.Join(root, "assets"), 0700)
	os.WriteFile(filepath.Join(root, "中文.md"), []byte("# Note"), 0600)
	os.WriteFile(filepath.Join(root, "assets", "x.bin"), []byte{1, 2, 3}, 0600)
	name, err := Create(context.Background(), root, out, "work", "secret")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Inspect(context.Background(), name, "wrong"); err == nil {
		t.Fatal("wrong password accepted")
	}
	plan, err := Inspect(context.Background(), name, "secret")
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Files) != 2 {
		t.Fatal(plan.Files)
	}
	dst, err := plan.Restore(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dst, "assets", "x.bin"))
	if !bytes.Equal(b, []byte{1, 2, 3}) {
		t.Fatal(b)
	}
	b, _ = os.ReadFile(filepath.Join(root, "中文.md"))
	if string(b) != "# Note" {
		t.Fatal("source changed")
	}
}

func TestBackupRejectsTraversalAndChangedArchive(t *testing.T) {
	var raw bytes.Buffer
	z := zip.NewWriter(&raw)
	w, _ := z.Create("../outside.md")
	w.Write([]byte("bad"))
	z.Close()
	name := filepath.Join(t.TempDir(), "bad.zip")
	os.WriteFile(name, raw.Bytes(), 0600)
	if _, err := Inspect(context.Background(), name, ""); err == nil {
		t.Fatal("unsafe archive accepted")
	}
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "note.md"), []byte("old"), 0600)
	name, err := Create(context.Background(), root, t.TempDir(), "work", "")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := Inspect(context.Background(), name, "")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(name, []byte("changed"), 0600)
	if _, err := plan.Restore(context.Background(), t.TempDir()); err == nil {
		t.Fatal("changed archive restored")
	}
}
