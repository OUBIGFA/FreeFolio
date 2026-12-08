package editor

import (
	"encoding/base64"
	"fmt"
	"sync"

	"github.com/OUBIGFA/FreeFolio/internal/fontlibrary"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/font/sfnt"
)

// Whiteboards bundle no fonts. Excalidraw's font IDs name system faces; the
// one exception is Xiaolai, its hand-drawn CJK fallback, which boards use when
// the user has downloaded it in the font library (fontlibrary.Catalog,
// "xiaolai"), and leave to the system's fonts otherwise.
const boardCJKFont = 100

var (
	boardFontMu    sync.Mutex
	boardFontDir   string
	boardFontCache = map[int]loadedBoardFont{}
)

// SetBoardFontDir names the font library's folder, where a downloaded Xiaolai
// is found. Called once at startup, before boards are opened.
func SetBoardFontDir(dir string) {
	boardFontMu.Lock()
	defer boardFontMu.Unlock()
	boardFontDir = dir
	clear(boardFontCache)
}

// ResetBoardFonts forgets the fonts looked up, after the font library
// downloaded or removed a font: the next board text looks again.
func ResetBoardFonts() {
	boardFontMu.Lock()
	defer boardFontMu.Unlock()
	clear(boardFontCache)
}

type loadedBoardFont struct {
	data   []byte
	parsed *sfnt.Font
	err    error
}

// boardFont is the font of id that boards may draw with: only Xiaolai, when
// downloaded. Every other id, and a Xiaolai not downloaded, has no data and
// is drawn with a system face. Lookups are kept, failures too, so text drawn
// in every frame does not touch the disk again.
func boardFont(id int) loadedBoardFont {
	boardFontMu.Lock()
	defer boardFontMu.Unlock()
	if id != boardCJKFont || boardFontDir == "" {
		return loadedBoardFont{}
	}
	if f, ok := boardFontCache[id]; ok {
		return f
	}
	var f loadedBoardFont
	for _, entry := range fontlibrary.Catalog {
		if entry.ID == "xiaolai" && len(entry.Files) == 1 {
			f.data, f.err = fontlibrary.Read(boardFontDir, entry.Files[0])
		}
	}
	if f.err == nil && len(f.data) > 0 {
		f.parsed, f.err = sfnt.Parse(f.data)
	}
	if f.err == nil && f.parsed != nil {
		f.err = ui.RegisterFont(f.data, "Xiaolai")
	}
	if f.err != nil {
		f = loadedBoardFont{err: f.err}
	}
	boardFontCache[id] = f
	return f
}

// covers reports whether f has a glyph for r.
func (f loadedBoardFont) covers(buf *sfnt.Buffer, r rune) bool {
	if f.parsed == nil {
		return false
	}
	g, err := f.parsed.GlyphIndex(buf, r)
	return err == nil && g != 0
}

func boardFontSpans(text string, font whiteboard.Font) []ui.Span {
	family := whiteboard.FontName(font.Family)
	// The hand-drawn face (5) draws what Xiaolai covers with it, when the
	// user downloaded it; the rest falls back to the system's faces.
	var cjk loadedBoardFont
	if font.Family == 5 {
		cjk = boardFont(boardCJKFont)
	}
	var spans []ui.Span
	var buf sfnt.Buffer
	for _, r := range text {
		use := family
		if cjk.covers(&buf, r) {
			use = "Xiaolai"
		}
		if len(spans) > 0 && spans[len(spans)-1].Font == use {
			spans[len(spans)-1].Text += string(r)
		} else {
			spans = append(spans, ui.Span{Text: string(r), Font: use, Size: float32(font.Size)})
		}
	}
	return spans
}
func boardShapeText(text string, font whiteboard.Font, width float64, align string) *ui.TextLayout {
	a := ui.Start
	if align == "center" {
		a = ui.Center
	} else if align == "right" {
		a = ui.End
	}
	return ui.ShapeRichTextWith(boardFontSpans(text, font), ui.Font{Family: whiteboard.FontName(font.Family), Size: float32(font.Size)}, ui.TextShape{Width: float32(width), Align: a})
}
func boardMeasure(text string, font whiteboard.Font) float64 {
	layout := boardShapeText(text, font, 0, "left")
	w, _ := layout.Size()
	return float64(w)
}

// PrepareText runs while an opened scene still belongs to its loading worker.
// Font decompression, registration and initial shaping must finish before the
// board is handed to the view; ordinary edits invalidate the same text cache.
func (b *Board) PrepareText() {
	for _, e := range b.Scene.Elements {
		if !e.IsDeleted && e.Kind == whiteboard.KindText {
			b.elementText(e)
		}
	}
}
func BoardFontData(id int) ([]byte, error) {
	f := boardFont(id)
	if f.err != nil {
		return nil, f.err
	}
	if len(f.data) == 0 {
		return nil, fmt.Errorf("font %d uses a system face", id)
	}
	return f.data, nil
}

// BoardFontCSS embeds the downloaded Xiaolai's glyphs the hand-drawn text of
// this export draws with, subset so one short label does not embed the whole
// font; without it the export names its faces and the viewer's fonts apply.
func BoardFontCSS(scene *whiteboard.Scene) (string, error) {
	f := boardFont(boardCJKFont)
	if f.parsed == nil {
		return "", nil
	}
	var chars []rune
	var buf sfnt.Buffer
	for _, e := range scene.Elements {
		if e.IsDeleted || e.Kind != whiteboard.KindText || e.FontFamily != 5 && e.FontFamily != 0 {
			continue
		}
		for _, r := range e.Text {
			if f.covers(&buf, r) {
				chars = append(chars, r)
			}
		}
	}
	if len(chars) == 0 {
		return "", nil
	}
	sub, err := whiteboard.SubsetFont(f.data, chars, false)
	if err != nil || len(sub) == 0 {
		return "", err
	}
	return fmt.Sprintf("@font-face{font-family:'Xiaolai';src:url(data:font/ttf;base64,%s) format('truetype');}\n", base64.StdEncoding.EncodeToString(sub)), nil
}

func BoardSVG(scene *whiteboard.Scene, o BoardOptions) (string, error) {
	css, err := BoardFontCSS(scene)
	if err != nil {
		return "", err
	}
	return whiteboard.ExportSVG(scene, whiteboard.SVGOptions{EmbedScene: true, FontCSS: css, ResolveImage: func(f *whiteboard.FileData) (string, error) {
		if f.DataURL != "" {
			return f.DataURL, nil
		}
		data, err := boardFileBytes(f, o)
		if err != nil {
			return "", err
		}
		return boardDataURL(f.MIMEType, data), nil
	}})
}
