package localresource

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestSVGPluginPinnedArchiveRetryAndRemoval(t *testing.T) {
	archive := os.Getenv("FREEFOLIO_SVG_ARCHIVE")
	if archive == "" {
		t.Skip("set pinned SVG archive path")
	}
	root := t.TempDir()
	b, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, svgPluginArchive.RelPath)
	if err = os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(target, b, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = verifyPackFile(root, svgPluginArchive); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = extractSVGPlugin(target, svgPluginDir(root)); err != nil {
			t.Fatal(err)
		}
	}
	nodes := filepath.Join(svgPluginDir(root), "nodes.py")
	data, err := os.ReadFile(nodes)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte(`node_id="FreeFolioUnlimitedSVG"`)) || !bytes.Contains(data, []byte("raise RuntimeError(\"SVG generation is incomplete")) {
		t.Fatal("strict contract missing")
	}
	count := 0
	if err = RemoveSVGPlugin(root, func(string) error { count++; return nil }); err != nil || count == 0 {
		t.Fatalf("remove: %v", err)
	}
	if err = os.WriteFile(nodes, []byte("user modified file"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = extractSVGPlugin(target, svgPluginDir(root)); err == nil {
		t.Fatal("overwrote modified component")
	}
	if err = RemoveSVGPlugin(root, func(string) error { t.Fatal("recycled modified component"); return nil }); err == nil {
		t.Fatal("accepted modified component")
	}
	got, _ := os.ReadFile(nodes)
	if string(got) != "user modified file" {
		t.Fatal("modified component changed")
	}
}
