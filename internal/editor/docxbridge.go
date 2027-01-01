package editor

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"math"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/mermaid"
	"github.com/OUBIGFA/FreeFolio/internal/tex"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

const (
	defaultBridgeScale   = float32(2)
	maxBridgeDimensionPx = 4096
)

// DOCXCodeToken represents one syntax-highlighted run on a single source code line.
type DOCXCodeToken struct {
	Text   string
	Color  [3]uint8
	HasCol bool
	Bold   bool
	Italic bool
}

// LexCodeForDOCX tokenizes each line of code using FreeFolio's built-in syntax
// highlighter (page.Tokens) and returns per-line token slices preserving all
// spaces and tabs.
func LexCodeForDOCX(code, lang string, page Page) [][]DOCXCodeToken {
	pg := pageOf(page, ui.LightTheme())
	norm := strings.ReplaceAll(strings.ReplaceAll(code, "\r\n", "\n"), "\r", "\n")
	if norm == "" {
		return [][]DOCXCodeToken{{}}
	}

	spans := codeSpansFor("docx", lang, norm, pg, nil)
	lineCount := 1 + strings.Count(norm, "\n")
	lines := make([][]DOCXCodeToken, 1, lineCount)

	appendTok := func(text string, sp ui.Span) {
		if text == "" {
			return
		}
		var col [3]uint8
		hasCol := false
		if sp.Color != (ui.Color{}) && sp.Color.A > 0 {
			s := sp.Color.SRGB()
			col = [3]uint8{s.R, s.G, s.B}
			hasCol = true
		}
		tok := DOCXCodeToken{
			Text:   text,
			Color:  col,
			HasCol: hasCol,
			Bold:   sp.Weight >= 600,
			Italic: sp.Italic,
		}
		cur := &lines[len(lines)-1]
		if n := len(*cur); n > 0 {
			prev := &(*cur)[n-1]
			if prev.HasCol == tok.HasCol && prev.Color == tok.Color && prev.Bold == tok.Bold && prev.Italic == tok.Italic {
				prev.Text += tok.Text
				return
			}
		}
		*cur = append(*cur, tok)
	}

	for _, sp := range spans {
		rem := sp.Text
		for {
			nl := strings.IndexByte(rem, '\n')
			if nl < 0 {
				appendTok(rem, sp)
				break
			}
			appendTok(rem[:nl], sp)
			lines = append(lines, []DOCXCodeToken{})
			rem = rem[nl+1:]
		}
	}
	return lines
}

func resolveBridgeThemeAndPage(theme *ui.Theme, page Page) (*ui.Theme, Page) {
	if theme == nil {
		theme = ui.LightTheme()
	}
	return theme, pageOf(page, theme)
}

// clampBridgeCanvas computes safe integer DIP canvas bounds and an effective
// pixel scale so rendered pixel dimensions never exceed 4096x4096 while keeping
// natural aspect ratio and uncropped content.
func clampBridgeCanvas(wantW, wantH, scale float32) (canvasW, canvasH int, effScale, fitRatio float32) {
	scale = sanitizeScale(scale, defaultBridgeScale)
	if !(wantW > 0) || math.IsNaN(float64(wantW)) || math.IsInf(float64(wantW), 0) {
		wantW = 1
	}
	if !(wantH > 0) || math.IsNaN(float64(wantH)) || math.IsInf(float64(wantH), 0) {
		wantH = 1
	}

	fitRatio = 1
	maxSideDIP := max(wantW, wantH)
	if maxSideDIP > maxBridgeDimensionPx {
		fitRatio = float32(maxBridgeDimensionPx) / maxSideDIP
		wantW *= fitRatio
		wantH *= fitRatio
	}

	canvasW = max(1, min(maxBridgeDimensionPx, int(math.Ceil(float64(wantW)))))
	canvasH = max(1, min(maxBridgeDimensionPx, int(math.Ceil(float64(wantH)))))

	effScale = scale
	if float32(canvasW)*effScale > maxBridgeDimensionPx {
		effScale = min(effScale, float32(maxBridgeDimensionPx)/float32(canvasW))
	}
	if float32(canvasH)*effScale > maxBridgeDimensionPx {
		effScale = min(effScale, float32(maxBridgeDimensionPx)/float32(canvasH))
	}
	for (int(math.Ceil(float64(float32(canvasW)*effScale))) > maxBridgeDimensionPx ||
		int(math.Ceil(float64(float32(canvasH)*effScale))) > maxBridgeDimensionPx) && effScale > 0 {
		effScale = math.Nextafter32(effScale, 0)
	}
	if effScale <= 0 {
		effScale = 1
	}
	return canvasW, canvasH, effScale, fitRatio
}

func encodePNGImage(img image.Image) ([]byte, error) {
	if img == nil {
		return nil, errors.New("render produced nil image")
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// RenderMermaidPNG lays out and renders a Mermaid diagram offscreen as PNG,
// returning the encoded PNG bytes and its logical DIP width and height.
func RenderMermaidPNG(src string, width float32, theme *ui.Theme, page Page, scale float32) ([]byte, float32, float32, error) {
	trimmed := strings.TrimSpace(src)
	if trimmed == "" {
		return nil, 0, 0, errors.New("mermaid: empty diagram source")
	}
	t, pg := resolveBridgeThemeAndPage(theme, page)
	scale = sanitizeScale(scale, defaultBridgeScale)

	ed := New("")
	ed.printing = true
	ed.page = pg

	var diag mermaid.Diagram
	var parseErr error
	ui.Render(func(c *ui.Context) {
		c.SetTheme(t)
		diag, parseErr = mermaid.ParseAndLayout(trimmed, ed.measureMermaid)
	}, 1, 1, scale)
	if parseErr != nil {
		return nil, 0, 0, parseErr
	}
	if diag.W <= 0 || diag.H <= 0 {
		return nil, 0, 0, errors.New("mermaid: zero diagram bounds")
	}

	const pad = float32(12)
	diagScale := float32(1)
	if width > 0 && !math.IsNaN(float64(width)) && !math.IsInf(float64(width), 0) {
		availW := max(24, width-2*pad)
		if diag.W > availW {
			diagScale = max(0.05, availW/diag.W)
		}
	}

	wantW := diag.W*diagScale + 2*pad
	wantH := diag.H*diagScale + 2*pad
	canvasW, canvasH, effScale, fitRatio := clampBridgeCanvas(wantW, wantH, scale)
	finalDiagScale := diagScale * fitRatio

	img := ed.renderDiagram(diag, t, canvasW, canvasH, effScale, finalDiagScale, false)
	data, err := encodePNGImage(img)
	if err != nil {
		return nil, 0, 0, err
	}
	return data, float32(canvasW), float32(canvasH), nil
}

// RenderWhiteboardPNG renders an Excalidraw-style whiteboard scene offscreen as PNG,
// returning the encoded PNG bytes and its logical DIP width and height.
func RenderWhiteboardPNG(scene *whiteboard.Scene, width float32, theme *ui.Theme, page Page, scale float32) ([]byte, float32, float32, error) {
	if scene == nil {
		return nil, 0, 0, errors.New("whiteboard: nil scene")
	}
	t, _ := resolveBridgeThemeAndPage(theme, page)
	bounds := whiteboard.SceneBounds(scene).Expand(20)
	if bounds.Empty() {
		bounds = whiteboard.Box{W: 320, H: 180}
	}
	wantW := float32(bounds.W)
	if width > 0 {
		wantW = min(width, wantW)
	}
	wantH := float32(bounds.H) * wantW / float32(bounds.W)
	cw, ch, scale, _ := clampBridgeCanvas(wantW, wantH, sanitizeScale(scale, 2))
	board := NewBoard(scene.Clone())
	defer board.Close()
	board.prepareImages(BoardOptions{Theme: t, Page: page})
	for _, err := range board.imageErrors {
		return nil, 0, 0, err
	}
	board.Zoom = min(float64(cw)/bounds.W, float64(ch)/bounds.H)
	board.PanX = -bounds.X * board.Zoom
	board.PanY = -bounds.Y * board.Zoom
	img := ui.Render(func(c *ui.Context) {
		c.SetTheme(t)
		ui.Box(c).Fill().Background(t.Background).Draw(func(p *ui.Painter, b ui.Rect) { board.paint(p, b, t.Dark, false) })
	}, cw, ch, scale)
	data, err := encodePNGImage(img)
	return data, float32(cw), float32(ch), err
}

// RenderMathPNG lays out and renders a TeX formula (inline or display) offscreen as PNG,
// returning the encoded PNG bytes and its logical DIP width and height.
func RenderMathPNG(src string, display bool, fontSize, width float32, theme *ui.Theme, page Page, scale float32) ([]byte, float32, float32, error) {
	trimmed := strings.TrimSpace(src)
	if trimmed == "" {
		return nil, 0, 0, errors.New("math: empty formula source")
	}
	t, pg := resolveBridgeThemeAndPage(theme, page)
	scale = sanitizeScale(scale, defaultBridgeScale)

	if !(fontSize > 0) || math.IsNaN(float64(fontSize)) || math.IsInf(float64(fontSize), 0) {
		if display {
			fontSize = mathSize
		} else {
			fontSize = 16 * 1.1
		}
	}

	ed := New("")
	ed.printing = true
	ed.page = pg

	padX, padY := float32(4), float32(3)
	if display {
		padX, padY = 8, 6
	}

	var box tex.Box
	var layoutErr error
	ui.Render(func(c *ui.Context) {
		c.SetTheme(t)
		if display {
			lineW := float32(0)
			if width > 0 && !math.IsNaN(float64(width)) && !math.IsInf(float64(width), 0) {
				lineW = max(24, width-2*padX)
			}
			box, layoutErr = tex.LayoutWidth(trimmed, fontSize, lineW, ed.mathMeasurer())
		} else {
			box, layoutErr = tex.LayoutInline(trimmed, fontSize, ed.mathMeasurer())
		}
	}, 1, 1, scale)
	if layoutErr != nil {
		return nil, 0, 0, layoutErr
	}
	if box.W <= 0 && box.Ascent+box.Descent <= 0 {
		return nil, 0, 0, errors.New("math: zero formula bounds")
	}

	drawScale := float32(1)
	if width > 0 && !math.IsNaN(float64(width)) && !math.IsInf(float64(width), 0) {
		availW := max(12, width-2*padX)
		if box.W > availW {
			drawScale = max(0.05, availW/box.W)
		}
	}

	wantW := max(4, box.W*drawScale+2*padX)
	wantH := max(4, (box.Ascent+box.Descent)*drawScale+2*padY)
	canvasW, canvasH, effScale, fitRatio := clampBridgeCanvas(wantW, wantH, scale)
	finalScale := drawScale * fitRatio

	bg := t.Background
	if bg.A < 255 {
		bg = bg.Alpha(1)
	}

	img := ui.Render(func(c *ui.Context) {
		c.SetTheme(t)
		ui.Box(c).Fill().Background(bg).Draw(func(p *ui.Painter, r ui.Rect) {
			fw := box.W * finalScale
			fh := (box.Ascent + box.Descent) * finalScale
			fx := r.X + (r.W-fw)/2
			fy := r.Y + (r.H-fh)/2
			ed.paintFormulaScaled(p, box, fx, fy+box.Ascent*finalScale, finalScale, t)
		})
	}, canvasW, canvasH, effScale)

	data, err := encodePNGImage(img)
	if err != nil {
		return nil, 0, 0, err
	}
	return data, float32(canvasW), float32(canvasH), nil
}

// RenderCoverPNG renders a document header cover banner (Oklab gradient or
// repositioned CoverY picture) offscreen as PNG, returning the encoded PNG bytes
// and its logical DIP width and height.
func RenderCoverPNG(cover string, coverY float64, rawImg image.Image, width, height float32, page Page, scale float32) ([]byte, float32, float32, error) {
	trimmed := strings.TrimSpace(cover)
	if trimmed == "" && rawImg == nil {
		return nil, 0, 0, errors.New("cover: empty cover")
	}
	isGradient := strings.HasPrefix(trimmed, "gradient:")
	hasImage := rawImg != nil && rawImg.Bounds().Dx() > 0 && rawImg.Bounds().Dy() > 0
	if !isGradient && !hasImage {
		return nil, 0, 0, errors.New("cover: missing cover image")
	}

	t, pg := resolveBridgeThemeAndPage(nil, page)
	scale = sanitizeScale(scale, defaultBridgeScale)

	if !(width > 0) || math.IsNaN(float64(width)) || math.IsInf(float64(width), 0) {
		width = defaultLongImageWidthDIP
	}
	if !(height > 0) || math.IsNaN(float64(height)) || math.IsInf(float64(height), 0) {
		height = coverHeight
		if hasImage && !isGradient {
			b := rawImg.Bounds()
			iw, ih := float32(b.Dx()), float32(b.Dy())
			if iw > 0 && ih > 0 {
				height = min(max(width*ih/iw, coverHeight), coverMax)
			}
		}
	}
	if math.IsNaN(coverY) || math.IsInf(coverY, 0) {
		coverY = 0
	}
	coverY = min(max(coverY, -1), 1)

	canvasW, canvasH, effScale, _ := clampBridgeCanvas(width, height, scale)

	bg := t.Background
	if page.Popover != (ui.Color{}) {
		bg = page.Popover
	}
	if bg.A < 255 {
		bg = bg.Alpha(1)
	}

	var bmp *ui.Bitmap
	if hasImage && !isGradient {
		bmp = ui.NewBitmap(rawImg)
	}

	img := ui.Render(func(c *ui.Context) {
		c.SetTheme(t)
		ui.Box(c).Fill().Background(bg).Draw(func(p *ui.Painter, r ui.Rect) {
			if bmp != nil {
				place := coverPlace(bmp, r, coverY)
				p.Clip(r, 0, func() { p.Image(bmp, place, ui.Cover) })
				return
			}
			colors, ok := pg.Covers[strings.TrimPrefix(trimmed, "gradient:")]
			if !ok {
				colors = [2]ui.Color{pg.Hover, pg.Hover}
			}
			p.FillGradient(r, ui.LinearGradient{Angle: 120, From: colors[0], To: colors[1], Oklab: true}, 0)
		})
	}, canvasW, canvasH, effScale)

	data, err := encodePNGImage(img)
	if err != nil {
		return nil, 0, 0, err
	}
	return data, float32(canvasW), float32(canvasH), nil
}

func (ed *Editor) renderDiagram(diag mermaid.Diagram, t *ui.Theme, canvasW, canvasH int, effScale, finalDiagScale float32, transparent bool) *image.RGBA {
	bg := t.Background
	if bg.A < 255 {
		bg = bg.Alpha(1)
	}

	if transparent {
		bg = ui.Color{}
	}
	return ui.Render(func(c *ui.Context) {
		canvas := *t
		canvas.Background = bg
		c.SetTheme(&canvas)
		ui.Box(c).Fill().Background(bg).Draw(func(p *ui.Painter, r ui.Rect) {
			dw := diag.W * finalDiagScale
			dh := diag.H * finalDiagScale
			fx := r.X + (r.W-dw)/2
			fy := r.Y + (r.H-dh)/2
			if finalDiagScale != 1 {
				p.Transform(ui.Scaling(finalDiagScale, finalDiagScale), fx, fy, func() {
					ed.paintMermaidDiagram(p, diag, fx, fy, t)
				})
			} else {
				ed.paintMermaidDiagram(p, diag, fx, fy, t)
			}
		})
	}, canvasW, canvasH, effScale)

}
