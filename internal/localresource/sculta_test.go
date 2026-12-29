package localresource

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/model3d"
)

func TestExtractScultaNativeArchive(t *testing.T) {
	var data bytes.Buffer
	compressed := gzip.NewWriter(&data)
	archive := tar.NewWriter(compressed)
	for _, entry := range []struct {
		name string
		data []byte
	}{{"sculta", []byte("official cli")}, {"sculta-mcp", []byte("official mcp")}, {"../outside", []byte("ignored")}} {
		if err := archive.WriteHeader(&tar.Header{Name: entry.name, Mode: 0755, Size: int64(len(entry.data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := archive.Write(entry.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := compressed.Close(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := extractScultaTar(context.Background(), bytes.NewReader(data.Bytes()), dir); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "sculta"))
	if err != nil || string(got) != "official cli" {
		t.Fatalf("sculta executable: %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "outside")); err == nil {
		t.Fatal("archive traversal escaped the extraction directory")
	}
}

func TestScultaOfficialRuntimeCatalog(t *testing.T) {
	pack, ok := ScultaPack()
	if !ok {
		t.Skip("Sculta release asset is not published for this build target")
	}
	if pack.License != "MIT" || len(pack.Files) != 1 || pack.Files[0].SHA == "" || pack.Files[0].Size <= 0 {
		t.Fatalf("invalid Sculta runtime catalog: %+v", pack)
	}
	if !strings.Contains(pack.Files[0].URL, "/v"+ScultaVersion+"/") {
		t.Fatalf("unpinned Sculta asset URL: %s", pack.Files[0].URL)
	}
}

func TestScultaOfficialReleasePipeline(t *testing.T) {
	root := os.Getenv("FREEFOLIO_SCULTA_TEST_ROOT")
	if root == "" {
		t.Skip("provide the verified Sculta release archive")
	}
	spec, err := ScultaSpec(context.Background(), root, "pipe")
	if err != nil || len(spec) < 1000 {
		t.Fatalf("Sculta spec: %v, %d bytes", err, len(spec))
	}
	result, err := ScultaModel(context.Background(), root, ScultaRequest{Script: "part = box(12, 10, 3) | cut(cyl(1, 5))", Format: "glb", CAD: "both", Unit: "mm", Dialect: "pipe", Profile: "mechanical", Pivot: "base", Scene: true, Strict: true, Render: true, Draw: true, Size: 160})
	if err != nil {
		t.Fatal(err)
	}
	if err := model3d.ValidateAsset("glb", result.Data); err != nil {
		t.Fatalf("invalid GLB: %v", err)
	}
	if err := model3d.ValidateAsset("step", result.CAD[0].Data); err != nil {
		t.Fatalf("invalid STEP: %v", err)
	}
	if err := model3d.ValidateAsset("3mf", result.CAD[1].Data); err != nil {
		t.Fatalf("invalid 3MF: %v", err)
	}
	if len(result.CAD) != 2 || result.CAD[0].Format != "step" || result.CAD[1].Format != "3mf" {
		t.Fatalf("CAD exports: %+v", result.CAD)
	}
	if len(result.Render) == 0 || result.Render[0] != 0x89 || len(result.Draw) < 4 || string(result.Draw[:4]) != "<svg" {
		t.Fatal("missing preview or drawing")
	}
	if _, err := os.Stat(filepath.Join(root, "sculta-windows-x86_64.zip")); err != nil {
		t.Fatal(err)
	}
	inspection, err := ScultaInspect(context.Background(), root, result.Data, "glb")
	if err != nil || !strings.Contains(inspection, "\"faces\"") {
		t.Fatalf("official input inspection: %s, %v", inspection, err)
	}
	imported, err := ScultaModel(context.Background(), root, ScultaRequest{Script: "part = load(\"input.glb\")", Format: "glb", Unit: "mm", Scene: true, Strict: true, Reference: result.Data, ReferenceFormat: "glb"})
	if err != nil {
		t.Fatalf("isolated reference import: %v", err)
	}
	if err := model3d.ValidateAsset("glb", imported.Data); err != nil {
		t.Fatal(err)
	}
	if _, err := ScultaModel(context.Background(), root, ScultaRequest{Script: "broken = unknown(1)", Format: "glb", Unit: "m", Strict: true}); err == nil {
		t.Fatal("invalid script passed strict evaluation")
	}
}

func TestScultaLegacyLicenseFollowsInstalledArchive(t *testing.T) {
	pack, ok := ScultaPack()
	if !ok {
		t.Skip("no archive for platform")
	}
	root := t.TempDir()
	for _, legacy := range legacyScultaVersions {
		if legacy.RelPath != pack.Files[0].RelPath || legacy.Version != "0.5.1" {
			continue
		}
		resourceVersions.Store(root, versionTable{pack.Files[0].versionKey(): legacy})
		defer resourceVersions.Delete(root)
		old := ActivePack(root, pack)
		if old.License != "GPL-3.0-or-later" || !strings.Contains(old.LicenseURL, "/v0.5.1/") || old.Files[0].SHA != legacy.SHA || old.Name != "Sculta 0.5.1" {
			t.Fatal(old)
		}
		return
	}
	t.Fatal("previous archive is not registered")
}
