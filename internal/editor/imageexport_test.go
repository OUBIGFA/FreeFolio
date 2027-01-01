package editor

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/document"
)

func makeTestPatternImage(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8(40 + (x*180)/max(1, w)),
				G: uint8(30 + (y*190)/max(1, h)),
				B: uint8(160 - (x*90)/max(1, w)),
				A: 255,
			})
		}
	}
	return img
}

func TestLongImageReportsInvalidWhiteboard(t *testing.T) {
	doc := document.New()
	b := document.NewBlock("code", "{invalid}")
	b.Language = "excalidraw"
	doc.Blocks = []*document.Block{b}
	plan := PlanLongImage(FromDocument(doc), LongImageOptions{})
	if plan.Err == nil || len(plan.Parts) != 0 {
		t.Fatal("invalid whiteboard silently exported")
	}
}

func buildRichExportDocument(t *testing.T, withCover bool) (*Editor, Options) {
	t.Helper()

	doc := document.New()
	doc.Blocks = nil
	if withCover {
		doc.Cover = "gradient:dawn"
		doc.Icon = "🚀"
	}

	h1 := document.NewBlock("heading", "FreeFolio Long Image Seamless Architecture")
	h1.Level = 1
	doc.Blocks = append(doc.Blocks, h1)

	// Rich paragraph with inline math, highlights, text colors, keycaps, and multiple hand-drawn annotations.
	para := document.NewBlock("paragraph", "")
	para.Runs = []document.Run{
		{Text: "Introductory paragraph with "},
		{Text: "wavy mark", Style: document.Style{Annotation: "wavy", AnnotationColor: "red"}},
		{Text: ", "},
		{Text: "circled phrase", Style: document.Style{Bold: true, Annotation: "circle", AnnotationColor: "blue"}},
		{Text: ", "},
		{Text: "boxed warning", Style: document.Style{Annotation: "box", AnnotationColor: "orange"}},
		{Text: ", "},
		{Text: "hand highlight", Style: document.Style{Annotation: "highlight", AnnotationColor: "yellow"}},
		{Text: ", shortcut "},
		{Text: "⌘⇧E", Style: document.Style{Kbd: true}},
		{Text: ", inline formula $E = mc^2 + \\frac{\\alpha + \\beta}{\\sqrt{1 - v^2/c^2}}$, and "},
		{Text: "palette highlight", Style: document.Style{Color: "purple", Highlight: "light-purple"}},
		{Text: " wrapping across multiple lines so stripe cuts intersect text and hand-drawn Rough noise strokes directly."},
	}
	doc.Blocks = append(doc.Blocks, para)

	// Multi-line callout spanning across stripe boundaries.
	callout := document.NewBlock("callout", strings.Repeat("Callout body line verifying rounded border, icon, and fill continuity across horizontal bands. ", 5))
	callout.Color = "yellow"
	doc.Blocks = append(doc.Blocks, callout)

	// Syntax-highlighted Go code card with window header chrome and line numbers.
	codeSrc := strings.Join([]string{
		"package export",
		"",
		"import \"fmt\"",
		"",
		"// RenderStripe verifies code card chrome and syntax spans across band seams.",
		"func RenderStripe(index int, scale float64) string {",
		"\tfor step := 0; step < 6; step++ {",
		"\t\tif step%2 == 0 {",
		"\t\t\tfmt.Printf(\"band=%d scale=%.2f\\n\", index, scale)",
		"\t\t}",
		"\t}",
		"\treturn \"ok\"",
		"}",
	}, "\n")
	code := document.NewBlock("code", codeSrc)
	code.Language = "go"
	doc.Blocks = append(doc.Blocks, code)

	// Merged table with ColSpan, RowSpan, cell tones, and wrapped cell text.
	tbl := ImportMarkdown("| Module | Metrics & Span | |\n| --- | --- | --- |\n| 1 | 2 | 3 |\n| 4 | 5 | 6 |\n| 7 | 8 | 9 |").Blocks[0]
	tbl.Children[0].Children[0].Runs = []document.Run{{Text: "Module", Style: document.Style{Bold: true}}}
	tbl.Children[0].Children[1].Runs = []document.Run{{Text: "Metrics & Span", Style: document.Style{Bold: true}}}
	tbl.Children[0].Children[1].ColSpan = 2
	tbl.Children[1].Children[0].Runs = []document.Run{{Text: "Merged Row Group\nSpanning Two Rows"}}
	tbl.Children[1].Children[0].RowSpan = 2
	tbl.Children[1].Children[0].Background = "light-blue"
	tbl.Children[1].Children[1].Runs = []document.Run{{Text: "Throughput $O(N \\log N)$"}}
	tbl.Children[1].Children[2].Runs = []document.Run{{Text: "Zero seam drift across cell rules"}}
	tbl.Children[2].Children[1].Runs = []document.Run{{Text: "Peak RAM"}}
	tbl.Children[2].Children[2].Runs = []document.Run{{Text: "~13 MB per 1024 DIP stripe", Style: document.Style{Highlight: "light-green"}}}
	tbl.Children[3].Children[0].Runs = []document.Run{{Text: "Summary"}}
	tbl.Children[3].Children[1].Runs = []document.Run{{Text: "Bit-exact RGBA output"}}
	tbl.Children[3].Children[2].Runs = []document.Run{{Text: "Verified", Style: document.Style{Annotation: "underline", AnnotationColor: "green"}}}
	doc.Blocks = append(doc.Blocks, tbl)

	// Multi-column block with nested callout, backgrounded paragraph, and task list.
	colLeft := document.NewBlock("column", "")
	colLeftP := document.NewBlock("paragraph", "Left column paragraph with subtle block background fill and bracket mark.")
	colLeftP.Background = "light-orange"
	colLeftP.Runs[0].Style.Annotation = "bracket"
	colLeftTask := document.NewBlock("task", "Completed verification item")
	colLeftTask.Checked = true
	colLeft.Children = []*document.Block{colLeftP, colLeftTask}

	colRight := document.NewBlock("column", "")
	colRightCallout := document.NewBlock("callout", "Right column green callout standing beside left column content.")
	colRightCallout.Color = "green"
	colRightBullet := document.NewBlock("bullet", "Nested bullet item in column two")
	colRight.Children = []*document.Block{colRightCallout, colRightBullet}

	cols := document.NewBlock("columns", "")
	cols.Children = []*document.Block{colLeft, colRight}
	doc.Blocks = append(doc.Blocks, cols)

	// Display math block.
	mathBlk := document.NewBlock("math", `\int_{-\infty}^{\infty} e^{-x^2}\,dx = \sqrt{\pi} \quad \text{and} \quad \sum_{k=1}^{n} k^2 = \frac{n(n+1)(2n+1)}{6}`)
	doc.Blocks = append(doc.Blocks, mathBlk)

	// Mermaid flowchart block.
	mmd := document.NewBlock("code", "flowchart LR\n    Plan[PlanLongImage] --> Band[RenderBand]\n    Band --> Stitch{RenderPart}\n    Stitch -- Light --> PNG1[Seamless Light PNG]\n    Stitch -- Dark --> PNG2[Seamless Dark PNG]")
	mmd.Language = "mermaid"
	doc.Blocks = append(doc.Blocks, mmd)

	// Inline Excalidraw whiteboard block + embedded whiteboard block.
	scene := exportTestBoardScene()
	encodedBoard, err := scene.Encode()
	if err != nil {
		t.Fatalf("encode starter whiteboard: %v", err)
	}
	wbBlk := document.NewBlock("code", encodedBoard)
	wbBlk.Language = "excalidraw"
	doc.Blocks = append(doc.Blocks, wbBlk)

	wbEmbed := document.NewBlock("image", "Architecture Board")
	wbEmbed.URL = "assets/arch.excalidraw.svg"
	doc.Blocks = append(doc.Blocks, wbEmbed)

	// Raster image block with shadow and rounded clip.
	imgBlk := document.NewBlock("image", "Synthetic test figure")
	imgBlk.URL = "assets/figure.png"
	doc.Blocks = append(doc.Blocks, imgBlk)

	rawPic := makeTestPatternImage(480, 260)
	var cachedBmp *ui.Bitmap
	opts := Options{
		Width: 900,
		LoadImage: func(src string) ImageResource {
			if src == "assets/figure.png" {
				if cachedBmp == nil {
					cachedBmp = ui.NewBitmap(rawPic)
				}
				return ImageResource{Bitmap: cachedBmp, Width: 480, Height: 260, Local: true}
			}
			return ImageResource{Problem: ImageMissing}
		},
	}

	return FromOwnedDocument(doc), opts
}

func assertImagesPixelIdentical(t *testing.T, label string, got, want *image.RGBA, bandHeightDIP int, scale float32) {
	t.Helper()
	if got == nil || want == nil {
		t.Fatalf("%s: nil image (got=%v, want=%v)", label, got != nil, want != nil)
	}
	if got.Bounds() != want.Bounds() {
		t.Fatalf("%s: bounds mismatch: got %v, want %v", label, got.Bounds(), want.Bounds())
	}
	if bytes.Equal(got.Pix, want.Pix) {
		return
	}
	w, h := got.Bounds().Dx(), got.Bounds().Dy()
	diffPixels := 0
	var firstX, firstY int
	var firstGot, firstWant color.RGBA
	maxChannelDiff := 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			gc := got.RGBAAt(x, y)
			wc := want.RGBAAt(x, y)
			if gc != wc {
				if diffPixels == 0 {
					firstX, firstY = x, y
					firstGot, firstWant = gc, wc
				}
				diffPixels++
				for _, d := range []int{
					int(gc.R) - int(wc.R),
					int(gc.G) - int(wc.G),
					int(gc.B) - int(wc.B),
					int(gc.A) - int(wc.A),
				} {
					if d < 0 {
						d = -d
					}
					if d > maxChannelDiff {
						maxChannelDiff = d
					}
				}
			}
		}
	}
	bandPx := int(float32(bandHeightDIP) * scale)
	t.Fatalf("%s: %d/%d pixels differ (max channel delta=%d); first diff at (%d, %d) [bandPx=%d, y%%bandPx=%d]: got RGBA%v, want RGBA%v",
		label, diffPixels, w*h, maxChannelDiff, firstX, firstY, bandPx, firstY%max(1, bandPx), firstGot, firstWant)
}

func TestLongImageSeamFreeEquivalenceLightAndDark(t *testing.T) {
	themes := []struct {
		name  string
		theme *ui.Theme
	}{
		{name: "light", theme: ui.LightTheme()},
		{name: "dark", theme: ui.DarkTheme()},
	}

	for _, tc := range themes {
		t.Run(tc.name, func(t *testing.T) {
			edSmall, optsSmall := buildRichExportDocument(t, true)
			optsSmall.Theme = tc.theme
			optsSmall.Page = pageOf(Page{}, tc.theme)

			// Simulate dirty interactive editing states before export to verify PlanLongImage clears them.
			edSmall.focused = true
			edSmall.pointerInside = true
			edSmall.pointer = ui.Point{X: 220, Y: 180}
			edSmall.SetSelection(0, 12)

			planSmall := PlanLongImage(edSmall, LongImageOptions{
				Editor:     optsSmall,
				Scale:      2,
				BandHeight: 180,
				MaxPartPx:  24000,
			})
			if len(planSmall.Parts) != 1 {
				t.Fatalf("expected 1 part, got %d", len(planSmall.Parts))
			}
			if planSmall.Parts[0].BandCount < 6 {
				t.Fatalf("expected >= 6 horizontal stripes at 180 DIP, got %d (heightDIP=%d)",
					planSmall.Parts[0].BandCount, planSmall.Parts[0].HeightDIP)
			}
			stitched := planSmall.RenderPart(0)

			// The same document IDs seed native hand-drawn annotations. Rebuilding
			// a different document would compare different rough paths, not seams.
			edSingle, optsSingle := FromOwnedDocument(edSmall.Doc.Clone()), optsSmall
			optsSingle.Theme = tc.theme
			optsSingle.Page = pageOf(Page{}, tc.theme)

			planSingle := PlanLongImage(edSingle, LongImageOptions{
				Editor:     optsSingle,
				Scale:      2,
				BandHeight: 4096,
				MaxPartPx:  24000,
			})
			if len(planSingle.Parts) != 1 || planSingle.Parts[0].BandCount != 1 {
				t.Fatalf("expected single 4096-DIP band, got parts=%d bands=%d",
					len(planSingle.Parts), planSingle.TotalBands)
			}
			single := planSingle.RenderPart(0)

			assertImagesPixelIdentical(t, tc.name+" 180-DIP vs 4096-DIP", stitched, single, 180, 2)
		})
	}
}

func TestLongImageCoverFlushAndNoCoverTopSpacing(t *testing.T) {
	theme := ui.LightTheme()
	bg := theme.Background.SRGB()
	isBg := func(c color.RGBA) bool {
		return c.R == bg.R && c.G == bg.G && c.B == bg.B
	}

	// 1. With Cover: cover sits flush against Y=0 with zero blank gap above it.
	edCover, optsCover := buildRichExportDocument(t, true)
	optsCover.Theme = theme
	planCover := PlanLongImage(edCover, LongImageOptions{
		Editor:    optsCover,
		Scale:     2,
		MarginTop: 32, // must be ignored when cover is present
	})
	if planCover.Parts[0].PadTop != 0 || planCover.Parts[0].DocTop != 0 {
		t.Fatalf("with cover: expected PadTop=0 DocTop=0, got PadTop=%d DocTop=%v",
			planCover.Parts[0].PadTop, planCover.Parts[0].DocTop)
	}
	topBandCover := planCover.RenderBand(0, 0)
	nonBgTopRow := 0
	for x := 0; x < topBandCover.Bounds().Dx(); x++ {
		if !isBg(topBandCover.RGBAAt(x, 0)) {
			nonBgTopRow++
		}
	}
	if nonBgTopRow < topBandCover.Bounds().Dx()/2 {
		t.Fatalf("expected cover banner flush at scanline y=0, but only %d/%d pixels differed from background",
			nonBgTopRow, topBandCover.Bounds().Dx())
	}

	// 2. Without Cover: layoutHeader already starts at pageTop=48 DIP, so PadTop defaults to 0
	// (no double-counted 96 DIP blank header) while preserving ~48 DIP clean top breathing room.
	docNoCover := document.New()
	docNoCover.Blocks = []*document.Block{
		func() *document.Block {
			b := document.NewBlock("heading", "Clean Top Margin")
			b.Level = 1
			return b
		}(),
	}
	edNoCover := FromOwnedDocument(docNoCover)
	planNoCover := PlanLongImage(edNoCover, LongImageOptions{
		Editor:     Options{Width: 800, Theme: theme},
		Scale:      2,
		BandHeight: 512,
	})
	if planNoCover.Parts[0].PadTop != 0 {
		t.Fatalf("no cover default MarginTop: expected PadTop=0, got %d", planNoCover.Parts[0].PadTop)
	}
	imgNoCover := planNoCover.RenderPart(0)
	firstInkY := -1
	for y := 0; y < imgNoCover.Bounds().Dy() && firstInkY < 0; y++ {
		for x := 0; x < imgNoCover.Bounds().Dx(); x++ {
			if !isBg(imgNoCover.RGBAAt(x, y)) {
				firstInkY = y
				break
			}
		}
	}
	// At 2x scale, pageTop=48 DIP is 96 px; H1 glyphs begin shortly below y=96 px (well below 160 px).
	if firstInkY < 88 || firstInkY > 150 {
		t.Fatalf("expected first heading ink around 48 DIP (~96..135 px at 2x), got y=%d px", firstInkY)
	}
}

func TestLongImageTallMermaidNotShrunkToA4(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("sequenceDiagram\n    participant C as Client\n    participant G as Gateway\n    participant W as Worker\n")
	for i := 1; i <= 28; i++ {
		fmt.Fprintf(&sb, "    C->>G: Request step %d\n    G->>W: Forward %d\n    W-->>C: Ack %d\n", i, i, i)
	}

	doc := document.New()
	mmd := document.NewBlock("code", sb.String())
	mmd.Language = "mermaid"
	doc.Blocks = []*document.Block{mmd}

	edLong := FromOwnedDocument(doc.Clone())
	plan := PlanLongImage(edLong, LongImageOptions{
		Editor: Options{Width: 900, Theme: ui.LightTheme()},
		Scale:  2,
	})
	if len(plan.Parts) == 0 {
		t.Fatal("expected non-empty plan")
	}
	// 84 sequence messages produce a diagram well over 2000 DIP tall (whereas A4 print clamps to 850 DIP).
	if plan.Parts[0].HeightDIP <= 1400 {
		t.Fatalf("tall Mermaid sequence diagram was clamped: HeightDIP=%d (expected > 1400 DIP)", plan.Parts[0].HeightDIP)
	}
}

func TestLongImageMultiPartSplittingAtSafeBoundaries(t *testing.T) {
	theme := ui.LightTheme()
	bg := theme.Background.SRGB()
	isBgRow := func(img *image.RGBA, y int) bool {
		w := img.Bounds().Dx()
		for x := 0; x < w; x++ {
			c := img.RGBAAt(x, y)
			if c.R != bg.R || c.G != bg.G || c.B != bg.B {
				return false
			}
		}
		return true
	}

	doc := document.New()
	doc.Blocks = nil
	for section := 1; section <= 8; section++ {
		h := document.NewBlock("heading", fmt.Sprintf("Section %d — Safe Multi-Part Pagination", section))
		h.Level = 2
		doc.Blocks = append(doc.Blocks, h)

		p := document.NewBlock("paragraph", strings.Repeat(
			fmt.Sprintf("Paragraph %d text with inline formula $x_%d^2 + y_%d^2 = r^2$ flowing across multiple wrapped lines cleanly. ", section, section, section),
			4,
		))
		doc.Blocks = append(doc.Blocks, p)

		if section%2 == 0 {
			m := document.NewBlock("math", fmt.Sprintf(`\sum_{k=1}^{%d} \frac{1}{k^2} < \frac{\pi^2}{6}`, section*10))
			doc.Blocks = append(doc.Blocks, m)
		}
	}

	const maxPartPx = 1500 // 750 DIP at 2x scale
	edSplit := FromOwnedDocument(doc.Clone())
	planSplit := PlanLongImage(edSplit, LongImageOptions{
		Editor:     Options{Width: 860, Theme: theme},
		Scale:      2,
		BandHeight: 180,
		MaxPartPx:  maxPartPx,
	})
	if len(planSplit.Parts) < 3 {
		t.Fatalf("expected >= 3 split parts, got %d", len(planSplit.Parts))
	}

	edRef := FromOwnedDocument(doc.Clone())
	planRef := PlanLongImage(edRef, LongImageOptions{
		Editor:     Options{Width: 860, Theme: theme},
		Scale:      2,
		BandHeight: 4096,
		MaxPartPx:  maxPartPx,
	})
	if len(planRef.Parts) != len(planSplit.Parts) {
		t.Fatalf("part count mismatch across BandHeights: %d vs %d", len(planSplit.Parts), len(planRef.Parts))
	}

	for i, part := range planSplit.Parts {
		if part.HeightPx > maxPartPx {
			t.Fatalf("part %d exceeded MaxPartPx: %d > %d", i, part.HeightPx, maxPartPx)
		}
		if i > 0 {
			if part.PadTop != pageTop {
				t.Fatalf("part %d expected PadTop=%d, got %d", i, pageTop, part.PadTop)
			}
			if part.DocTop != planSplit.Parts[i-1].DocBottom {
				t.Fatalf("part %d DocTop=%v != prev DocBottom=%v", i, part.DocTop, planSplit.Parts[i-1].DocBottom)
			}
		}
		if part.PadBottom != defaultLongImageMarginBot {
			t.Fatalf("part %d expected PadBottom=%d, got %d", i, defaultLongImageMarginBot, part.PadBottom)
		}

		imgStriped := planSplit.RenderPart(i)
		imgSingle := planRef.RenderPart(i)
		assertImagesPixelIdentical(t, fmt.Sprintf("part-%d", i), imgStriped, imgSingle, 180, 2)

		// Verify top framing margin (first 80 px of subsequent parts) and bottom framing margin
		// (last 80 px of non-final parts) are pure paper background with zero sliced glyph fragments.
		if i > 0 {
			for y := 0; y < 80; y++ {
				if !isBgRow(imgStriped, y) {
					t.Fatalf("part %d top padding row y=%d contains ink (sliced block/line above DocTop)", i, y)
				}
			}
		}
		if i < len(planSplit.Parts)-1 {
			h := imgStriped.Bounds().Dy()
			for y := h - 80; y < h; y++ {
				if !isBgRow(imgStriped, y) {
					t.Fatalf("part %d bottom padding row y=%d/%d contains ink (sliced block/line below DocBottom)", i, y, h)
				}
			}
		}
	}

	// Out-of-bounds guards must return nil cleanly without panicking.
	if planSplit.RenderBand(-1, 0) != nil || planSplit.RenderBand(0, 999) != nil || planSplit.RenderPart(999) != nil {
		t.Fatal("expected out-of-range RenderBand/RenderPart calls to return nil")
	}
}
