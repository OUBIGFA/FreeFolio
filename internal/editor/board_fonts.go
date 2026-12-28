package editor

import (
	"encoding/base64"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/fontlibrary"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
	"golang.org/x/image/font/sfnt"
)

// Whiteboards bundle no fonts. Verified optional downloads supply the original
// faces and export subsets; missing downloads use the system's fallback.
const boardCJKFont = 100

var (
	boardFontMu         sync.Mutex
	boardFontDir        string
	boardFontCache      = map[int]loadedBoardFont{}
	boardFontGeneration atomic.Uint64
)

// SetBoardFontDir names the verified download cache, before boards are opened.
func SetBoardFontDir(dir string) {
	boardFontMu.Lock()
	defer boardFontMu.Unlock()
	boardFontDir = dir
	clear(boardFontCache)
	boardFontGeneration.Add(1)
}

// ResetBoardFonts forgets the fonts looked up, after the font library
// downloaded or removed a font: the next board text looks again.
func ResetBoardFonts() {
	boardFontMu.Lock()
	defer boardFontMu.Unlock()
	clear(boardFontCache)
	boardFontGeneration.Add(1)
}

type loadedBoardFont struct {
	data   []byte
	parsed *sfnt.Font
	err    error
}

// Lookups are cached, failures too, so unchanged text does not reread files.
func boardFont(id int) loadedBoardFont {
	boardFontMu.Lock()
	defer boardFontMu.Unlock()
	if id == 0 {
		id = 5 // Omitted font IDs use Excalifont, never a document-only catalog entry.
	}
	if boardFontDir == "" {
		return loadedBoardFont{}
	}
	if f, ok := boardFontCache[id]; ok {
		return f
	}
	var f loadedBoardFont
	family := ""
	for _, entry := range fontlibrary.Catalog {
		if entry.BoardID == id && len(entry.Files) == 1 {
			f.data, f.err = fontlibrary.Read(boardFontDir, entry.Files[0])
			family = entry.Family
		}
	}
	if f.err == nil && len(f.data) > 0 {
		f.parsed, f.err = sfnt.Parse(f.data)
	}
	if f.err == nil && f.parsed != nil {
		f.err = ui.RegisterFont(f.data, family)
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
	id := font.Family
	if id == 0 {
		id = 5
	}
	primary := boardFont(id)
	// Xiaolai supplies missing glyphs without replacing Excalifont's Latin face.
	var cjk loadedBoardFont
	if id == 5 {
		cjk = boardFont(boardCJKFont)
	}
	var spans []ui.Span
	var buf sfnt.Buffer
	for _, r := range text {
		use := family
		if !primary.covers(&buf, r) && cjk.covers(&buf, r) {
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

// BoardFontCSS embeds only the downloaded glyphs actually used by each face.
func BoardFontCSS(scene *whiteboard.Scene) (string, error) {
	chars := map[string][]rune{}
	for _, e := range scene.Elements {
		if e.IsDeleted || e.Kind != whiteboard.KindText {
			continue
		}
		for _, span := range boardFontSpans(e.Text, whiteboard.Font{Family: e.FontFamily, Size: e.FontSize}) {
			chars[span.Font] = append(chars[span.Font], []rune(span.Text)...)
		}
	}
	var css strings.Builder
	for _, entry := range fontlibrary.Catalog {
		if entry.BoardID == 0 || len(chars[entry.Family]) == 0 {
			continue
		}
		f := boardFont(entry.BoardID)
		if f.parsed == nil {
			continue
		}
		sub, err := whiteboard.SubsetFont(f.data, chars[entry.Family], false)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&css, "@font-face{font-family:'%s';src:url(data:font/ttf;base64,%s) format('truetype');}\n", entry.Family, base64.StdEncoding.EncodeToString(sub))
	}
	return css.String(), nil
}

func BoardSVG(scene *whiteboard.Scene, o BoardOptions) (string, error) {
	css, err := BoardFontCSS(scene)
	if err != nil {
		return "", err
	}
	overlay, err := watermarkSVG(o.Watermark)
	if err != nil {
		return "", err
	}
	return whiteboard.ExportSVG(scene, whiteboard.SVGOptions{EmbedScene: true, FontCSS: css, Overlay: overlay, ResolveImage: func(f *whiteboard.FileData) (string, error) {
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
