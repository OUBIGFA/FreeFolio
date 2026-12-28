package editor

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func countNonBackgroundPixels(t *testing.T, pngBytes []byte) (img image.Image, nonBg int) {
	t.Helper()
	decoded, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatalf("png.Decode failed: %v", err)
	}
	b := decoded.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 {
		t.Fatalf("invalid PNG dimensions: %v", b)
	}
	corner := color.NRGBAModel.Convert(decoded.At(b.Min.X, b.Min.Y)).(color.NRGBA)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(decoded.At(x, y)).(color.NRGBA)
			if c != corner {
				nonBg++
			}
		}
	}
	return decoded, nonBg
}

func TestDOCXBridgeLexCodeForDOCX(t *testing.T) {
	theme := ui.LightTheme()
	pg := pageOf(Page{}, theme)

	src := "package main\r\n\r\nimport \"fmt\"\r\n\r\n// greet prints a message\r\nfunc greet(n int) {\r\n\tconst limit = 42\r\n\tfmt.Println(\"hi\", n+limit)\r\n}\r\n"
	lines := LexCodeForDOCX(src, "go", pg)

	wantNorm := strings.ReplaceAll(src, "\r\n", "\n")
	wantSplit := strings.Split(wantNorm, "\n")
	if len(lines) != len(wantSplit) {
		t.Fatalf("line count = %d, want %d", len(lines), len(wantSplit))
	}

	var rebuilt []string
	distinctColors := map[[3]uint8]bool{}
	foundKeyword := false
	foundString := false
	foundComment := false
	foundNumber := false
	foundTabIndent := false

	kwRGB := pg.Tokens.Keyword.SRGB()
	strRGB := pg.Tokens.String.SRGB()
	cmtRGB := pg.Tokens.Comment.SRGB()
	numRGB := pg.Tokens.Number.SRGB()

	for _, ln := range lines {
		var sb strings.Builder
		for _, tok := range ln {
			sb.WriteString(tok.Text)
			if !tok.HasCol {
				t.Fatalf("expected HasCol=true on token %q", tok.Text)
			}
			distinctColors[tok.Color] = true
			if strings.Contains(tok.Text, "\t") {
				foundTabIndent = true
			}
			switch tok.Color {
			case [3]uint8{kwRGB.R, kwRGB.G, kwRGB.B}:
				if strings.Contains(tok.Text, "func") || strings.Contains(tok.Text, "package") {
					foundKeyword = true
				}
			case [3]uint8{strRGB.R, strRGB.G, strRGB.B}:
				if strings.Contains(tok.Text, `"fmt"`) || strings.Contains(tok.Text, `"hi"`) {
					foundString = true
				}
			case [3]uint8{cmtRGB.R, cmtRGB.G, cmtRGB.B}:
				if strings.HasPrefix(tok.Text, "//") {
					foundComment = true
				}
			case [3]uint8{numRGB.R, numRGB.G, numRGB.B}:
				if tok.Text == "42" {
					foundNumber = true
				}
			}
		}
		rebuilt = append(rebuilt, sb.String())
	}

	if got := strings.Join(rebuilt, "\n"); got != wantNorm {
		t.Fatalf("rebuilt code mismatch:\ngot:  %q\nwant: %q", got, wantNorm)
	}
	if len(distinctColors) < 4 || !foundKeyword || !foundString || !foundComment || !foundNumber || !foundTabIndent {
		t.Fatalf("missing expected syntax token coverage: colors=%d kw=%v str=%v cmt=%v num=%v tab=%v",
			len(distinctColors), foundKeyword, foundString, foundComment, foundNumber, foundTabIndent)
	}

	// Empty input returns a single empty line slice.
	emptyLines := LexCodeForDOCX("", "python", Page{})
	if len(emptyLines) != 1 || len(emptyLines[0]) != 0 {
		t.Fatalf("unexpected empty code result: %+v", emptyLines)
	}
}

func TestDOCXBridgeRenderMermaidPNG(t *testing.T) {
	for _, dark := range []bool{false, true} {
		theme := ui.LightTheme()
		if dark {
			theme = ui.DarkTheme()
		}
		pg := pageOf(Page{}, theme)
		src := "flowchart TD\n    A[Request] --> B{Authorized?}\n    B -- Yes --> C[(Database)]\n    B -- No --> D[403 Forbidden]"
		data, wDIP, hDIP, err := RenderMermaidPNG(src, 620, theme, pg, 0)
		if err != nil {
			t.Fatalf("dark=%v RenderMermaidPNG failed: %v", dark, err)
		}
		if wDIP <= 0 || wDIP > 620 || hDIP <= 0 {
			t.Fatalf("unexpected Mermaid DIP size: %vx%v", wDIP, hDIP)
		}
		img, nonBg := countNonBackgroundPixels(t, data)
		if nonBg < 500 {
			t.Fatalf("Mermaid PNG looks blank: nonBg=%d", nonBg)
		}
		if img.Bounds().Dx() != int(wDIP*2) || img.Bounds().Dy() != int(hDIP*2) {
			t.Fatalf("default 2x scale pixel mismatch: got %v for %vx%v DIP", img.Bounds(), wDIP, hDIP)
		}
	}

	// Error cases & extreme pixel clamping (<= 4096 px).
	if _, _, _, err := RenderMermaidPNG("   ", 500, nil, Page{}, 2); err == nil {
		t.Fatal("expected error for empty Mermaid source")
	}
	if _, _, _, err := RenderMermaidPNG("not valid mermaid syntax", 500, nil, Page{}, 2); err == nil {
		t.Fatal("expected error for invalid Mermaid syntax")
	}

	var hugeSeq strings.Builder
	hugeSeq.WriteString("sequenceDiagram\n    participant A\n    participant B\n")
	for i := 0; i < 80; i++ {
		fmt.Fprintf(&hugeSeq, "    A->>B: Step %d\n", i)
	}
	data, _, _, err := RenderMermaidPNG(hugeSeq.String(), 0, nil, Page{}, 4)
	if err != nil {
		t.Fatalf("huge Mermaid render failed: %v", err)
	}
	img, nonBg := countNonBackgroundPixels(t, data)
	if img.Bounds().Dx() > 4096 || img.Bounds().Dy() > 4096 || nonBg == 0 {
		t.Fatalf("expected clamped <= 4096px non-blank image, got bounds=%v nonBg=%d", img.Bounds(), nonBg)
	}
}

func TestDOCXBridgeRenderWhiteboardPNG(t *testing.T) {
	if _, _, _, err := RenderWhiteboardPNG(nil, 600, nil, Page{}, 2); err == nil {
		t.Fatal("expected error on nil whiteboard scene")
	}

	scene := exportTestBoardScene()
	for _, theme := range []*ui.Theme{ui.LightTheme(), ui.DarkTheme()} {
		pg := pageOf(Page{}, theme)
		data, wDIP, hDIP, err := RenderWhiteboardPNG(scene, 640, theme, pg, 2)
		if err != nil {
			t.Fatalf("RenderWhiteboardPNG failed: %v", err)
		}
		if wDIP <= 0 || hDIP <= 0 {
			t.Fatalf("invalid whiteboard DIP size: %vx%v", wDIP, hDIP)
		}
		img, nonBg := countNonBackgroundPixels(t, data)
		if nonBg < 300 {
			t.Fatalf("whiteboard PNG looks blank: nonBg=%d", nonBg)
		}
		if img.Bounds().Dx() > 4096 || img.Bounds().Dy() > 4096 {
			t.Fatalf("whiteboard PNG exceeded 4096px: %v", img.Bounds())
		}
	}

	// Extreme scale clamping check.
	data, _, _, err := RenderWhiteboardPNG(scene, 5000, nil, Page{}, 8)
	if err != nil {
		t.Fatalf("clamped whiteboard failed: %v", err)
	}
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Bounds().Dx() > 4096 || decoded.Bounds().Dy() > 4096 {
		t.Fatalf("whiteboard clamp violated: %v", decoded.Bounds())
	}
}

func TestDOCXBridgeRenderMathPNG(t *testing.T) {
	theme := ui.LightTheme()
	pg := pageOf(Page{}, theme)

	// Display math.
	dispBytes, dispW, dispH, err := RenderMathPNG(`\frac{-b \pm \sqrt{b^2 - 4ac}}{2a}`, true, 0, 560, theme, pg, 2)
	if err != nil {
		t.Fatalf("display RenderMathPNG failed: %v", err)
	}
	if dispW <= 0 || dispH <= 0 {
		t.Fatalf("invalid display math DIP bounds: %vx%v", dispW, dispH)
	}
	if _, nonBg := countNonBackgroundPixels(t, dispBytes); nonBg < 100 {
		t.Fatalf("display math PNG has too few ink pixels: %d", nonBg)
	}

	// Inline math.
	inBytes, inW, inH, err := RenderMathPNG(`e^{i\pi} + 1 = 0`, false, 16, 0, ui.DarkTheme(), pageOf(Page{}, ui.DarkTheme()), 2)
	if err != nil {
		t.Fatalf("inline RenderMathPNG failed: %v", err)
	}
	if inW <= 0 || inH <= 0 {
		t.Fatalf("invalid inline math DIP bounds: %vx%v", inW, inH)
	}
	if _, nonBg := countNonBackgroundPixels(t, inBytes); nonBg < 50 {
		t.Fatalf("inline math PNG has too few ink pixels: %d", nonBg)
	}

	if _, _, _, err := RenderMathPNG("", true, 16, 400, theme, pg, 2); err == nil {
		t.Fatal("expected error for empty formula")
	}
	if _, _, _, err := RenderMathPNG(`\frac{1}{`, true, 16, 400, theme, pg, 2); err == nil {
		t.Fatal("expected error for malformed TeX")
	}
}

func TestDOCXBridgeRenderCoverPNG(t *testing.T) {
	pg := pageOf(Page{}, ui.LightTheme())

	// 1. Gradient cover.
	gradBytes, gw, gh, err := RenderCoverPNG("gradient:forest", 0, nil, 800, 200, pg, 2)
	if err != nil {
		t.Fatalf("gradient RenderCoverPNG failed: %v", err)
	}
	if gw != 800 || gh != 200 {
		t.Fatalf("expected 800x200 DIP, got %vx%v", gw, gh)
	}
	gradImg, nonUniform := countNonBackgroundPixels(t, gradBytes)
	if nonUniform < 1000 || gradImg.Bounds().Dx() != 1600 || gradImg.Bounds().Dy() != 400 {
		t.Fatalf("unexpected gradient cover image: bounds=%v nonUniform=%d", gradImg.Bounds(), nonUniform)
	}

	// 2. Picture cover with distinct top (red) and bottom (blue) halves to verify CoverY repositioning.
	raw := image.NewRGBA(image.Rect(0, 0, 400, 800))
	for y := 0; y < 800; y++ {
		c := color.RGBA{R: 220, G: 40, B: 40, A: 255}
		if y >= 400 {
			c = color.RGBA{R: 30, G: 80, B: 230, A: 255}
		}
		for x := 0; x < 400; x++ {
			raw.SetRGBA(x, y, c)
		}
	}

	// coverY = -1 aligns top of tall image; coverY = +1 aligns bottom of tall image.
	topBytes, _, _, err := RenderCoverPNG("assets/cover.png", -1, raw, 400, 200, pg, 1)
	if err != nil {
		t.Fatalf("top coverY failed: %v", err)
	}
	botBytes, _, _, err := RenderCoverPNG("assets/cover.png", 1, raw, 400, 200, pg, 1)
	if err != nil {
		t.Fatalf("bottom coverY failed: %v", err)
	}
	topDecoded, _ := png.Decode(bytes.NewReader(topBytes))
	botDecoded, _ := png.Decode(bytes.NewReader(botBytes))
	topCenter := color.NRGBAModel.Convert(topDecoded.At(200, 100)).(color.NRGBA)
	botCenter := color.NRGBAModel.Convert(botDecoded.At(200, 100)).(color.NRGBA)
	if !(topCenter.R > topCenter.B && botCenter.B > botCenter.R) {
		t.Fatalf("CoverY repositioning did not shift image as expected: top=%v bot=%v", topCenter, botCenter)
	}

	// 3. Error & clamp checks.
	if _, _, _, err := RenderCoverPNG("", 0, nil, 800, 200, pg, 2); err == nil {
		t.Fatal("expected error for empty cover")
	}
	if _, _, _, err := RenderCoverPNG("assets/missing.png", 0, nil, 800, 200, pg, 2); err == nil {
		t.Fatal("expected error when non-gradient cover has nil rawImg")
	}
	clampedBytes, _, _, err := RenderCoverPNG("gradient:sea", 0, nil, 9000, 3000, pg, 4)
	if err != nil {
		t.Fatalf("clamped cover failed: %v", err)
	}
	clampedImg, err := png.Decode(bytes.NewReader(clampedBytes))
	if err != nil {
		t.Fatal(err)
	}
	if clampedImg.Bounds().Dx() > 4096 || clampedImg.Bounds().Dy() > 4096 {
		t.Fatalf("cover clamp violated: %v", clampedImg.Bounds())
	}
}

func exportTestBoardScene() *whiteboard.Scene {
	s := whiteboard.NewScene()
	e := whiteboard.NewElement(whiteboard.KindRectangle, 20, 20, 180, 100)
	e.ID, e.Seed, e.Updated, e.VersionNonce = "export-fixture", 42, 0, 1
	e.FillColor = "#60a5fa"
	s.Elements = append(s.Elements, e)
	return s
}
