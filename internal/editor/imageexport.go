package editor

import (
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
	"image"
	"math"
	"sort"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
)

const (
	defaultLongImageScale      = float32(2)
	defaultLongImageWidthDIP   = 900
	defaultLongImageMarginBot  = 56
	defaultLongImageBandHeight = 1024
	defaultLongImageMaxPartPx  = 24000
	longImageBandCullMargin    = float32(96)
)

// LongImageOptions configures full-document long-image planning and striped rendering.
type LongImageOptions struct {
	Editor       Options
	Scale        float32 // device pixels per DIP (defaults to 2 if <= 0)
	MarginTop    int     // extra DIPs above content when no cover banner (default 0; layout starts at pageTop=48)
	MarginBottom int     // DIPs below contentEnd (default 56)
	BandHeight   int     // DIPs rendered per horizontal stripe (default 1024)
	MaxPartPx    int     // max device-pixel height per image before clean line/block split (default 24000)
}

// LongImagePart describes one output image slice of a planned long-image export.
type LongImagePart struct {
	Index     int
	DocTop    float32
	DocBottom float32
	PadTop    int
	PadBottom int
	WidthDIP  int
	HeightDIP int
	WidthPx   int
	HeightPx  int
	BandCount int
}

// LongImagePlan holds the laid-out part geometry and state required to render
// individual horizontal stripes or whole parts seamlessly.
type LongImagePlan struct {
	Err        error
	Parts      []LongImagePart
	TotalBands int
	Scale      float32

	ed            *Editor
	opts          Options
	theme         *ui.Theme
	page          Page
	docEnd        float32
	bandHeightDIP int
}

func sanitizeScale(scale, fallback float32) float32 {
	if scale <= 0 || math.IsNaN(float64(scale)) || math.IsInf(float64(scale), 0) {
		return fallback
	}
	return scale
}

func alignedBandHeightDIP(bandHeight int, scale float32) int {
	if bandHeight <= 0 {
		bandHeight = defaultLongImageBandHeight
	}
	// Ensure bandHeight * scale lands on an exact whole pixel so vertical band
	// translations fold cleanly onto integer device scanlines even at fractional scales.
	for step := 0; step < 64; step++ {
		cand := bandHeight + step
		px := float64(float32(cand) * scale)
		if math.Abs(px-math.Round(px)) < 1e-4 {
			return cand
		}
	}
	return bandHeight
}

func snapCutToPixel(cut, scale float32) float32 {
	if scale <= 0 {
		return cut
	}
	return float32(math.Round(float64(cut*scale))) / scale
}

// PlanLongImage lays out ed for full-height reading export (without A4 diagram
// clamping) and partitions it into one or more LongImageParts whose heights stay
// within opts.MaxPartPx, splitting only at safe block or paragraph-line boundaries.
func PlanLongImage(ed *Editor, opts LongImageOptions) *LongImagePlan {
	if ed == nil || ed.Doc == nil {
		return &LongImagePlan{}
	}
	// Freeze native boards once. Their rough paths are rasterized at the same
	// coordinates for every stripe, avoiding per-stripe pixel rounding changes.
	ed = FromOwnedDocument(ed.Doc.Clone())
	load := opts.Editor.LoadImage
	boards := map[string]ImageResource{}
	var freezeErr error
	var freeze func([]*document.Block)
	freeze = func(blocks []*document.Block) {
		for _, block := range blocks {
			if isWhiteboardBlock(block) {
				scene, err := whiteboard.Decode(block.Text())
				if err != nil {
					freezeErr = err
					return
				}
				data, err := BoardPNG(scene, opts.Editor.BoardOptions)
				if err != nil {
					freezeErr = err
					return
				}
				bmp, err := ui.DecodeBitmap(data)
				if err != nil {
					freezeErr = err
					return
				}
				w, h := bmp.Size()
				key := fmt.Sprintf("freefolio-export-board:%s", block.ID)
				boards[key] = ImageResource{Bitmap: bmp, Width: w, Height: h}
				block.Kind, block.URL, block.Language = "image", key, ""
				block.Runs = nil
			}
			freeze(block.Children)
		}
	}
	freeze(ed.Doc.Blocks)
	if freezeErr != nil {
		return &LongImagePlan{Err: freezeErr}
	}
	opts.Editor.LoadImage = func(url string) ImageResource {
		if image, ok := boards[url]; ok {
			return image
		}
		if load != nil {
			return load(url)
		}
		return ImageResource{Problem: ImageMissing}
	}
	scale := sanitizeScale(opts.Scale, defaultLongImageScale)
	bandH := alignedBandHeightDIP(opts.BandHeight, scale)
	marginBot := opts.MarginBottom
	if marginBot <= 0 {
		marginBot = defaultLongImageMarginBot
	}
	maxPartPx := opts.MaxPartPx
	if maxPartPx <= 0 {
		maxPartPx = defaultLongImageMaxPartPx
	}

	if ed == nil || ed.Doc == nil {
		return &LongImagePlan{
			Scale:         scale,
			bandHeightDIP: bandH,
		}
	}

	eo := opts.Editor
	widthDIP := defaultLongImageWidthDIP
	if eo.Width > 0 && !math.IsNaN(float64(eo.Width)) && !math.IsInf(float64(eo.Width), 0) {
		widthDIP = max(120, int(math.Ceil(float64(eo.Width))))
	}
	eo.Width = float32(widthDIP)
	eo.Resizing = false

	theme := eo.Theme
	if theme == nil {
		theme = ui.LightTheme()
	}
	eo.Theme = theme

	ui.Render(func(c *ui.Context) {
		c.SetTheme(theme)
		ed.sync()
		ed.printing = true
		ed.printPageH = 1e9
		ed.ready = false
		ed.focused = false
		ed.pointerInside = false
		ed.pointer = ui.Point{X: -1e6, Y: -1e6}
		ed.hoverID = ""
		ed.dragID = ""
		ed.dragActive = false
		ed.dragging = false
		ed.fileOver = -1
		ed.fileDragInside = false
		ed.clearBlocks()
		ed.menuOpen = false
		ed.colorOpen = false
		ed.langOpen = false
		ed.imageCaptionID = ""
		ed.imageResize = imageResize{}
		ed.mathEditing = ""
		ed.mermaidEditing = ""
		ed.inlineEditing = ""
		ed.codeNoWrap = eo.CodeNoWrap
		ed.hideFrontmatter = eo.HideFrontmatter
		ed.loadImage = eo.LoadImage
		ed.probeImage = eo.ProbeImage
		ed.loadDatabase = eo.LoadDatabase
		ed.databaseSnapshot = eo.DatabaseSnapshot
		ed.page = pageOf(eo.Page, theme)
		ed.layout(eo)
	}, 1, 1, scale)

	docEnd := max(float32(1), ed.contentEnd)
	if ch := ed.header.coverRect.Y + ed.header.coverRect.H; ch > docEnd {
		docEnd = ch
	}
	if ih := ed.header.iconRect.Y + ed.header.iconRect.H; ih > docEnd {
		docEnd = ih
	}

	hasCover := ed.Doc.Cover != ""
	padTop0 := max(0, opts.MarginTop)
	if hasCover {
		// Cover banner starts at Y=0 in layoutHeader; keep it flush against the top edge.
		padTop0 = 0
	}
	splitPadTop := pageTop
	if opts.MarginTop > 0 {
		splitPadTop += opts.MarginTop
	}

	widthPx := max(1, int(math.Ceil(float64(float32(widthDIP)*scale))))

	buildPart := func(idx int, docTop, docBottom float32, padTop, padBot int) LongImagePart {
		docSpanDIP := max(1, int(math.Ceil(float64(docBottom-docTop))))
		heightDIP := padTop + docSpanDIP + padBot
		heightPx := max(1, int(math.Ceil(float64(float32(heightDIP)*scale))))
		bands := max(1, (heightDIP+bandH-1)/bandH)
		return LongImagePart{
			Index:     idx,
			DocTop:    docTop,
			DocBottom: docBottom,
			PadTop:    padTop,
			PadBottom: padBot,
			WidthDIP:  widthDIP,
			HeightDIP: heightDIP,
			WidthPx:   widthPx,
			HeightPx:  heightPx,
			BandCount: bands,
		}
	}

	var parts []LongImagePart
	singlePart := buildPart(0, 0, docEnd, padTop0, marginBot)
	if singlePart.HeightPx <= maxPartPx {
		parts = []LongImagePart{singlePart}
	} else {
		cuts := collectLongImageCuts(ed, scale)
		maxPartDIP := max(1, int(math.Floor(float64(maxPartPx)/float64(scale))))

		top := float32(0)
		for partIdx := 0; top < docEnd-0.5; partIdx++ {
			padTop := splitPadTop
			if partIdx == 0 {
				padTop = padTop0
			}
			availDocDIP := max(1, maxPartDIP-padTop-marginBot)
			if int(math.Ceil(float64(docEnd-top))) <= availDocDIP {
				parts = append(parts, buildPart(partIdx, top, docEnd, padTop, marginBot))
				break
			}
			limit := top + float32(availDocDIP)
			best := float32(-1)
			minAdvance := min(float32(8), float32(availDocDIP)*0.25)
			for _, c := range cuts {
				if c <= top+minAdvance {
					continue
				}
				if int(math.Ceil(float64(c-top))) <= availDocDIP {
					best = c
				} else {
					break
				}
			}
			if best < 0 {
				best = snapCutToPixel(limit, scale)
				if best <= top {
					best = limit
				}
			}
			parts = append(parts, buildPart(partIdx, top, best, padTop, marginBot))
			top = best
		}
		if len(parts) == 0 {
			parts = []LongImagePart{singlePart}
		}
	}

	totalBands := 0
	for _, pt := range parts {
		totalBands += pt.BandCount
	}

	return &LongImagePlan{
		Parts:         parts,
		TotalBands:    totalBands,
		Scale:         scale,
		ed:            ed,
		opts:          eo,
		theme:         theme,
		page:          ed.page,
		docEnd:        docEnd,
		bandHeightDIP: bandH,
	}
}

func collectLongImageCuts(ed *Editor, scale float32) []float32 {
	var raw []float32
	hasHeaderVisual := ed.Doc != nil && (ed.Doc.Cover != "" || ed.Doc.Icon != "")

	var walk func(current *Editor, offset float32, isRoot bool)
	walk = func(current *Editor, offset float32, isRoot bool) {
		for i, handle := range current.handles {
			if isRoot && i == 0 && !hasHeaderVisual {
				continue
			}
			raw = append(raw, snapCutToPixel(offset+handle.top-4, scale))
		}
		for _, r := range current.rows {

			if r.layout == nil || r.leaf.Block.ID != r.leaf.Owner ||
				r.picture != nil || r.math != nil || (r.mermaid != nil && r.mermaidHidden) ||
				isWhiteboardBlock(r.leaf.Block) || r.dbEmbed {
				continue
			}
			lines := r.layout.Lines()
			for _, l := range lines[1:] {
				raw = append(raw, snapCutToPixel(offset+r.y+l.Rect.Y, scale))
			}
		}
	}
	walk(ed, 0, true)

	sort.Slice(raw, func(i, j int) bool { return raw[i] < raw[j] })
	cuts := raw[:0]
	for _, c := range raw {
		if c <= 0 {
			continue
		}
		if len(cuts) == 0 || c-cuts[len(cuts)-1] >= 0.5 {
			cuts = append(cuts, c)
		}
	}
	return cuts
}

// RenderBand renders a single horizontal stripe (bandIdx) of partIdx as an RGBA image.
func (p *LongImagePlan) RenderBand(partIdx, bandIdx int) *image.RGBA {
	if p == nil || p.ed == nil || partIdx < 0 || partIdx >= len(p.Parts) {
		return nil
	}
	part := p.Parts[partIdx]
	if bandIdx < 0 || bandIdx >= part.BandCount {
		return nil
	}

	bandTopDIP := bandIdx * p.bandHeightDIP
	bandDipH := min(p.bandHeightDIP, part.HeightDIP-bandTopDIP)
	if bandDipH <= 0 {
		return nil
	}

	ed := p.ed
	theme := p.theme
	bg := theme.Background
	if bg.A < 255 {
		bg = bg.Alpha(1)
	}

	// Keep part-space bounds and clip identical across every band of the part,
	// using Painter.Transform for exact whole-pixel scanline translation so noise,
	// gradients, rounded corners, shadows, and glyph baselines are 100% seam-free.
	surfaceBounds := ui.Rect{
		X: 0,
		Y: float32(part.PadTop) - part.DocTop,
		W: float32(part.WidthDIP),
		H: p.docEnd + float32(part.PadBottom),
	}
	clipTop := float32(part.PadTop)
	if partIdx == 0 {
		clipTop = 0
	}
	clipBottom := float32(part.PadTop) + (part.DocBottom - part.DocTop)
	if partIdx == len(p.Parts)-1 {
		clipBottom = float32(part.HeightDIP)
	}
	contentClip := ui.Rect{
		X: 0,
		Y: clipTop,
		W: float32(part.WidthDIP),
		H: max(0, clipBottom-clipTop),
	}

	visDocTop := max(0, part.DocTop+float32(bandTopDIP-part.PadTop)-longImageBandCullMargin)
	visDocBottom := min(p.docEnd+longImageBandCullMargin, part.DocTop+float32(bandTopDIP+bandDipH-part.PadTop)+longImageBandCullMargin)

	return ui.Render(func(c *ui.Context) {
		c.SetTheme(theme)
		ui.Box(c).Fill().Background(bg).Draw(func(pt *ui.Painter, _ ui.Rect) {
			if contentClip.H <= 0 {
				return
			}
			ed.printing = true
			ed.printPageH = 1e9
			ed.page = p.page
			ed.Scroll.Y = visDocTop
			ed.viewport = max(1, visDocBottom-visDocTop)
			ed.pointerInside = false
			ed.pointer = ui.Point{X: -1e6, Y: -1e6}
			pt.Transform(ui.Translation(0, -float32(bandTopDIP)), 0, 0, func() {
				pt.Clip(contentClip, 0, func() {
					ed.paint(pt, surfaceBounds, theme, false)
				})
			})
		})
	}, part.WidthDIP, bandDipH, p.Scale)
}

// RenderPart renders all horizontal stripes of partIdx and stitches them into a
// single seamless RGBA image.
func (p *LongImagePlan) RenderPart(partIdx int) *image.RGBA {
	if p == nil || p.ed == nil || partIdx < 0 || partIdx >= len(p.Parts) {
		return nil
	}
	part := p.Parts[partIdx]
	if part.BandCount <= 1 {
		return p.RenderBand(partIdx, 0)
	}

	dst := image.NewRGBA(image.Rect(0, 0, part.WidthPx, part.HeightPx))
	for bandIdx := 0; bandIdx < part.BandCount; bandIdx++ {
		bandImg := p.RenderBand(partIdx, bandIdx)
		if bandImg == nil {
			continue
		}
		yPx := int(math.Round(float64(float32(bandIdx*p.bandHeightDIP) * p.Scale)))
		b := bandImg.Bounds()
		bw := min(part.WidthPx, b.Dx())
		bh := min(part.HeightPx-yPx, b.Dy())
		rowBytes := bw * 4
		for ry := 0; ry < bh; ry++ {
			srcOff := (b.Min.Y+ry)*bandImg.Stride + b.Min.X*4
			dstOff := (yPx + ry) * dst.Stride
			copy(dst.Pix[dstOff:dstOff+rowBytes], bandImg.Pix[srcOff:srcOff+rowBytes])
		}
	}
	return dst
}
