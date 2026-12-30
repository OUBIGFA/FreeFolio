package docx

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/document"
)

func readDocxDocumentXML(t *testing.T, data []byte) string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("open docx zip: %v", err)
	}
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			rc, err := f.Open()
			if err != nil {
				t.Fatalf("open word/document.xml: %v", err)
			}
			defer rc.Close()
			raw, err := io.ReadAll(rc)
			if err != nil {
				t.Fatalf("read word/document.xml: %v", err)
			}
			return string(raw)
		}
	}
	t.Fatal("word/document.xml not found in docx")
	return ""
}

func makeSampleDocxTable(style string, headerRow, headerCol bool) *document.Block {
	tbl := document.Table(3, 3)
	tbl.NoHeader = !headerRow
	tbl.HeaderCol = headerCol
	tbl.TableStyle = style
	rows := [][]string{
		{"模型", "参数量", "延迟"},
		{"Small", "7B", "120ms"},
		{"Medium", "32B", "210ms"},
	}
	for r, vals := range rows {
		for c, v := range vals {
			tbl.Children[r].Children[c].Runs = []document.Run{{Text: v}}
		}
	}
	return tbl
}

func TestTableHeaderColAndStylesDOCXExport(t *testing.T) {
	t.Run("three-line with header col", func(t *testing.T) {
		doc := &document.Document{
			Format:  "arcmd",
			Version: document.CurrentVersion,
			Blocks:  []*document.Block{makeSampleDocxTable(document.TableStyleThreeLine, true, true)},
		}
		raw, err := Export(doc, Options{Title: "ThreeLine"})
		if err != nil {
			t.Fatalf("docx.Export: %v", err)
		}
		xmlStr := readDocxDocumentXML(t, raw)
		for _, want := range []string{
			`w:firstRow="1"`,
			`w:firstColumn="1"`,
			`<w:top w:val="single" w:sz="12"`,
			`<w:bottom w:val="single" w:sz="12"`,
			`<w:insideH w:val="none"`,
			`<w:insideV w:val="none"`,
			`<w:tcBorders><w:bottom w:val="single" w:sz="6"`,
		} {
			if !strings.Contains(xmlStr, want) {
				t.Fatalf("three-line DOCX missing %q", want)
			}
		}
		// Three-line omits gray header shading.
		if strings.Contains(xmlStr, `w:fill="F2F3F5"`) {
			t.Fatal("three-line DOCX should not paint gray header shading")
		}
		// Header column cell "Small" must be bold.
		idx := strings.Index(xmlStr, ">Small<")
		if idx < 0 {
			t.Fatal("missing Small cell in DOCX")
		}
		snippet := xmlStr[max(0, idx-160):idx]
		if !strings.Contains(snippet, "<w:b/>") {
			t.Fatalf("header-col cell Small should be bold; snippet=%s", snippet)
		}
	})

	t.Run("horizontal rules", func(t *testing.T) {
		doc := &document.Document{
			Format:  "arcmd",
			Version: document.CurrentVersion,
			Blocks:  []*document.Block{makeSampleDocxTable(document.TableStyleHorizontal, true, false)},
		}
		raw, err := Export(doc, Options{Title: "Horizontal"})
		if err != nil {
			t.Fatalf("docx.Export: %v", err)
		}
		xmlStr := readDocxDocumentXML(t, raw)
		for _, want := range []string{
			`<w:top w:val="none"`,
			`<w:left w:val="none"`,
			`<w:right w:val="none"`,
			`<w:insideV w:val="none"`,
			`<w:insideH w:val="single" w:sz="4"`,
			`<w:tcBorders><w:bottom w:val="single" w:sz="8"`,
		} {
			if !strings.Contains(xmlStr, want) {
				t.Fatalf("horizontal DOCX missing %q", want)
			}
		}
	})

	t.Run("striped with header col", func(t *testing.T) {
		doc := &document.Document{
			Format:  "arcmd",
			Version: document.CurrentVersion,
			Blocks:  []*document.Block{makeSampleDocxTable(document.TableStyleStriped, true, true)},
		}
		raw, err := Export(doc, Options{Title: "Striped"})
		if err != nil {
			t.Fatalf("docx.Export: %v", err)
		}
		xmlStr := readDocxDocumentXML(t, raw)
		for _, want := range []string{
			`<w:insideV w:val="none"`,
			`<w:tcBorders><w:right w:val="single" w:sz="4"`,
			`w:fill="F8F8F9"`,
		} {
			if !strings.Contains(xmlStr, want) {
				t.Fatalf("striped DOCX missing %q", want)
			}
		}
	})
}
