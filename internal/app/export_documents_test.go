package app

import (
	"archive/zip"
	"bytes"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDocumentExportCreatesNewFilesAndRetainsSource(t *testing.T) {
	a, _ := newTestApp(t)
	a.open("Welcome.md")
	d := a.doc
	before, err := os.ReadFile(d.fullPath())
	if err != nil {
		t.Fatal(err)
	}
	a.exports.start(d, "docx")
	if a.exports.err != "" {
		t.Fatal(a.exports.err)
	}
	file := a.exports.files[0]
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	if len(z.File) < 5 {
		t.Fatal("incomplete Word file")
	}
	a.exports.start(d, "docx")
	if a.exports.files[0] == file {
		t.Fatal("overwrote previous export")
	}
	a.exports.start(d, "png")
	if a.exports.err != "" {
		t.Fatal(a.exports.err)
	}
	b, err = os.ReadFile(a.exports.files[0])
	if err != nil {
		t.Fatal(err)
	}
	if _, err = png.DecodeConfig(bytes.NewReader(b)); err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(a.exports.files[0]) != filepath.Dir(d.fullPath()) {
		t.Fatal("wrong export location")
	}
	after, _ := os.ReadFile(d.fullPath())
	if !bytes.Equal(before, after) {
		t.Fatal("source changed")
	}
}

func TestDatabaseDocumentExportUsesCurrentViewSnapshot(t *testing.T) {
	a, _ := newTestApp(t)
	a.databases.newDatabase("")
	doc := a.documentForExport(a.doc)
	if doc == nil || !doc.HasKind("table") {
		t.Fatal("database export lacks table snapshot")
	}
	if text := editor.ExportMarkdown(doc); strings.Contains(text, "arcmd-db:schema") {
		t.Fatal("schema exported as visible content")
	}
}

func TestDocumentExportReportsMissingAttachment(t *testing.T) {
	a, _ := newTestApp(t)
	a.doc.ed.Engine.ReplaceDocument(editor.ImportMarkdown("![Missing](missing.png)\n"))
	for _, kind := range []string{"docx", "png"} {
		a.exports.start(a.doc, kind)
		if a.exports.err == "" || len(a.exports.files) != 0 {
			t.Fatalf("%s reported success: %+v", kind, a.exports.files)
		}
	}
}
