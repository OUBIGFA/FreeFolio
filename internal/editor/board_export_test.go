package editor

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/fontlibrary"
	"github.com/OUBIGFA/FreeFolio/internal/pdf"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
	"golang.org/x/image/font/sfnt"
)

// Optional real-file coverage uses the pinned downloads without installing
// anything into the developer's system font collection.
func TestBoardDownloadedFacesAndExportSubsets(t *testing.T) {
	source := os.Getenv("FREEFOLIO_BOARD_FONTS_TEST")
	if source == "" {
		t.Skip("set FREEFOLIO_BOARD_FONTS_TEST to the verified font downloads")
	}
	dir := t.TempDir()
	for _, entry := range fontlibrary.Catalog {
		if entry.BoardID == 0 {
			continue
		}
		for _, file := range entry.Files {
			name := file.Name
			if entry.ID == "xiaolai" {
				name = "Xiaolai-Regular.ttf.zlib"
			}
			data, err := os.ReadFile(filepath.Join(source, name))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, file.Name), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	SetBoardFontDir(dir)
	t.Cleanup(func() { SetBoardFontDir("") })
	defaultData, err := BoardFontData(0)
	excalifontData, excaliErr := BoardFontData(5)
	if err != nil || excaliErr != nil || !bytes.Equal(defaultData, excalifontData) {
		t.Fatal("default font ID did not use Excalifont", err, excaliErr)
	}
	for _, entry := range fontlibrary.Catalog {
		if entry.BoardID == 0 {
			continue
		}
		data, err := BoardFontData(entry.BoardID)
		if err != nil || len(data) == 0 {
			t.Fatalf("%s: %v", entry.Name, err)
		}
		s := whiteboard.NewScene()
		e := whiteboard.NewElement(whiteboard.KindText, 0, 0, 200, 40)
		e.Text, e.FontFamily = "Hello", entry.BoardID
		if entry.BoardID == boardCJKFont {
			e.FontFamily, e.Text = 5, "中文"
		}
		s.Elements = append(s.Elements, e)
		css, err := BoardFontCSS(s)
		if err != nil || !strings.Contains(css, "font-family:'"+entry.Family+"'") {
			t.Fatalf("%s export: %v %s", entry.Name, err, css)
		}
	}
}

// Boards bundle no fonts: without a downloaded Xiaolai they name system faces
// and embed nothing. FREEFOLIO_XIAOLAI_TEST, the font library's verified
// Xiaolai-Regular.ttf.zlib, also checks the downloaded face is drawn and subset.
func TestBoardFontsUseDownloadedXiaolaiOnly(t *testing.T) {
	t.Cleanup(func() { SetBoardFontDir("") })
	s := whiteboard.NewScene()
	e := whiteboard.NewElement(whiteboard.KindText, 0, 0, 200, 30)
	e.Text = "Hello 中文"
	e.OriginalText = e.Text
	e.FontFamily = 5
	s.Elements = append(s.Elements, e)
	font := whiteboard.Font{Family: 5, Size: 20}

	SetBoardFontDir(t.TempDir())
	if css, err := BoardFontCSS(s); err != nil || css != "" {
		t.Fatalf("export without fonts embeds %q (%v)", css, err)
	}
	if spans := boardFontSpans(e.Text, font); len(spans) != 1 || spans[0].Font != whiteboard.FontName(5) {
		t.Fatalf("text without Xiaolai drawn as %+v", spans)
	}
	if _, err := BoardFontData(5); err == nil {
		t.Fatal("board font data bundled")
	}

	source := os.Getenv("FREEFOLIO_XIAOLAI_TEST")
	if source == "" {
		return
	}
	dir := t.TempDir()
	raw, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "xiaolai.ttf.zlib"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	SetBoardFontDir(dir)
	spans := boardFontSpans("中文", font)
	if len(spans) != 1 || spans[0].Font != "Xiaolai" {
		t.Fatalf("downloaded Xiaolai not drawn: %+v", spans)
	}
	css, err := BoardFontCSS(s)
	if err != nil || !strings.Contains(css, "font-family:'Xiaolai'") {
		t.Fatalf("export css %q (%v)", css, err)
	}
	full, err := BoardFontData(100)
	if err != nil {
		t.Fatal(err)
	}
	sub, err := whiteboard.SubsetFont(full, []rune("中文"), false)
	if err != nil || len(sub) >= len(full)/10 {
		t.Fatalf("Chinese font not subset: %d of %d (%v)", len(sub), len(full), err)
	}
	f, err := sfnt.Parse(sub)
	if err != nil {
		t.Fatal(err)
	}
	var buf sfnt.Buffer
	for _, r := range "中文" {
		if g, err := f.GlyphIndex(&buf, r); err != nil || g == 0 {
			t.Fatalf("subset lost %c", r)
		}
	}
}

func TestWhiteboardInlineVectorExportAndSourceRoundTrip(t *testing.T) {
	s := whiteboard.NewScene()
	e := whiteboard.NewElement(whiteboard.KindRectangle, 0, 0, 150, 90)
	s.Elements = append(s.Elements, e)
	raw, _ := s.Encode()
	source := "# Keep\n\n```excalidraw\n" + raw + "```\n"
	ed := New(source)
	if got := ExportMarkdown(ed.Doc); got != source {
		t.Fatal("unedited whiteboard source rewritten")
	}
	var output bytes.Buffer
	w := pdf.NewWriter(&output, "Board")
	RegisterBoardPDFFonts(w, s)
	page := w.NewVectorPage(600, 400)
	if err := ExportBoardVector(page, s, whiteboard.Box{X: 20, Y: 20, W: 500, H: 300}, BoardOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := w.FinishVectorPage(page); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(output.Bytes(), []byte("%PDF")) {
		t.Fatal("PDF not written")
	}
	text := document.NewBlock("code", raw)
	text.Language = "excalidraw"
	doc := document.New()
	doc.Blocks = []*document.Block{text}
	if !strings.Contains(ExportHTML(doc), "<svg") {
		t.Fatal("HTML exported JSON instead of picture")
	}
	tt := ui.NewTester(func(c *ui.Context) { View(c, ed, Options{Theme: c.Theme(), Width: 700}) }, 740, 600)
	tt.Frame()
	if len(ed.rows) == 0 {
		t.Fatal("inline scene not laid out")
	}
}
