package editor

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

func TestLongCodeFoldsAndItsToggleFollowsTheBlock(t *testing.T) {
	var lines []string
	for i := 1; i <= 40; i++ {
		lines = append(lines, fmt.Sprintf("line(%d)", i))
	}
	e, tt := newTester("```go\n" + strings.Join(lines, "\n") + "\n```\n\nafter\n\n```go\nshort()\n```")
	tt.Frame()
	long, short := e.Doc.Blocks[0], e.Doc.Blocks[2]
	if !e.codeFolded(long) || e.codeFoldable(short) {
		t.Fatal("only the long block folds")
	}
	folded := e.rows[0].rect.H
	if folded > 40+codeFoldLines*22+34+codeFoldLane+1 {
		t.Fatalf("folded height %v", folded)
	}
	var d decoration
	for i := range e.decorations {
		if dc := *e.indexedDecoration(i); dc.id == long.ID {
			d = dc
		}
	}
	if !d.foldable || !d.folded || d.lines != 40 {
		t.Fatalf("decoration %+v", d)
	}
	bounds, _ := tt.Find("文档")
	b := e.codeFoldButton(d)
	x, y := bounds.X+b.X+b.W/2, bounds.Y+b.Y+b.H/2-e.Scroll.Y
	tt.Press(x, y)
	tt.Release(x, y)
	tt.Frame()
	if e.codeFolded(long) || e.rows[0].rect.H <= folded+500 {
		t.Fatal("the toggle opens the block", e.rows[0].rect.H)
	}
	// Open and longer than the view, the toggle waits at the view's foot,
	// so the block folds from wherever it is read.
	for i := range e.decorations {
		if dc := *e.indexedDecoration(i); dc.id == long.ID {
			d = dc
		}
	}
	// Immediately after clicking, the expanding code block stays clipped in
	// lockstep with the sliding sibling below rather than painting over it.
	if afterTop := e.rows[1].rect.Y + e.ownerVisualDY(e.Doc.Blocks[1].ID); d.rect.Y+e.codeBlockMotionHeight(d) > afterTop {
		t.Fatalf("expanding code block overlapped sibling: boxBottom=%v afterVisualTop=%v", d.rect.Y+e.codeBlockMotionHeight(d), afterTop)
	}
	tt.Advance(350 * time.Millisecond)
	b = e.codeFoldButton(d)
	if d.rect.Y+d.rect.H <= e.Scroll.Y+e.viewport || b.Y+b.H != e.Scroll.Y+e.viewport-codeFoldMargin {
		t.Fatalf("toggle %+v, view %v..%v, block %+v", b, e.Scroll.Y, e.Scroll.Y+e.viewport, d.rect)
	}
	// With the block's foot in view, it goes back to its lane below the code.
	e.Scroll.Y = d.rect.Y + d.rect.H - e.viewport/2
	if b = e.codeFoldButton(d); b.Y+b.H != d.rect.Y+d.rect.H-codeFoldMargin {
		t.Fatalf("toggle %+v back in its lane, view %v, block %+v", b, e.Scroll.Y, d.rect)
	}
	e.Scroll.Y = 0
	// Folding with the view scrolled past the block's top goes back to it.
	e.Scroll.Y = e.rows[0].rect.Y + 400
	tt.Frame()
	if e.Scroll.Y <= e.rows[0].rect.Y {
		t.Fatal("the view did not scroll into the block")
	}
	e.ToggleCodeFold(long.ID)
	tt.Frame()
	if !e.codeFolded(long) {
		t.Fatal("folds again")
	}
	if top := e.rows[0].rect.Y; e.Scroll.Y > top {
		t.Fatalf("scroll %v stays past the folded block's top %v", e.Scroll.Y, top)
	}
	// The caret going into the part out of sight opens the block.
	leaf := e.Engine.LeafAt(1)
	at := leaf.Start + strings.Index(long.Text(), "line(30)")
	e.SetSelection(at, at)
	tt.Frame()
	if e.codeFolded(long) {
		t.Fatal("the caret opens the block")
	}
	// Printing shows the whole block.
	e.codeOpen = nil
	e.printing = true
	if e.codeFolded(long) {
		t.Fatal("printed whole")
	}
	e.printing = false
}

// A few long lines that wrap stand as tall as many short ones and fold
// too, as the prompts of a writing guide do.
func TestWrappedCodeFoldsByItsHeight(t *testing.T) {
	var lines []string
	for i := 1; i <= 8; i++ {
		lines = append(lines, fmt.Sprintf(`{"prompt%d": "%s"}`, i, strings.Repeat("a long wrapped prompt ", 30)))
	}
	e, tt := newTester("```json\n" + strings.Join(lines, "\n") + "\n```\n\nafter")
	tt.Frame()
	b := e.Doc.Blocks[0]
	if codeLines(b, 1<<30) > codeFoldLines || !e.codeFolded(b) {
		t.Fatalf("wrapped block of %d lines not folded", codeLines(b, 1<<30))
	}
	if r := e.rows[0]; r.foldH == 0 || r.layout == nil {
		t.Fatalf("row %+v keeps its whole height", r.rect)
	} else if _, full := r.layout.Size(); full <= r.foldH {
		t.Fatalf("text %v within the fold %v", full, r.foldH)
	}
	// A folded block's toggle stays at its foot even when the block only
	// enters at the foot of the view.
	var d decoration
	for i := range e.decorations {
		if dc := *e.indexedDecoration(i); dc.id == b.ID {
			d = dc
		}
	}
	e.viewport = d.rect.Y - e.Scroll.Y + 60
	if btn := e.codeFoldButton(d); btn.Y+btn.H < d.rect.Y+d.rect.H-30 {
		t.Fatalf("toggle %+v over the folded block %+v", btn, d.rect)
	}
	// One wrapped line under the fold's height stays whole.
	e, tt = newTester("```json\n" + lines[0] + "\n```")
	tt.Frame()
	if e.codeFoldable(e.Doc.Blocks[0]) {
		t.Fatal("a short block folds")
	}
}

// The toggle of a foldable block has a lane of its own below the code, so
// it covers no text, open or folded, and keeps a margin from the block's
// foot. An open block whose foot is out of view keeps its toggle at the
// view's foot instead (TestLongCodeFoldsAndItsToggleFollowsTheBlock), so
// the open case looks with the foot in view.
func TestCodeFoldToggleHasItsOwnLane(t *testing.T) {
	var lines []string
	for i := 1; i <= 20; i++ {
		lines = append(lines, strings.Repeat("x", 200))
	}
	e, tt := newTester("```text\n" + strings.Join(lines, "\n") + "\n```\n\nafter")
	tt.Frame()
	b := e.Doc.Blocks[0]
	for _, open := range []bool{false, true} {
		if open {
			e.ToggleCodeFold(b.ID)
			tt.Frame()
		}
		r := e.rows[0]
		textBottom := r.y + r.foldH
		if r.foldH == 0 {
			_, h := r.layout.Size()
			textBottom = r.y + h
		}
		var d decoration
		for i := range e.decorations {
			if dc := *e.indexedDecoration(i); dc.id == b.ID {
				d = dc
			}
		}
		if open {
			e.Scroll.Y = max(0, d.rect.Y+d.rect.H-e.viewport/2)
		}
		btn := e.codeFoldButton(d)
		if btn.Y < textBottom+codeFoldMargin-0.5 {
			t.Errorf("open=%v: toggle %+v over the text ending at %v", open, btn, textBottom)
		}
		if foot := d.rect.Y + d.rect.H; btn.Y+btn.H > foot-codeFoldMargin+0.5 {
			t.Errorf("open=%v: toggle %+v within %v of the foot %v", open, btn, codeFoldMargin, foot)
		}
	}
}

// A long document lays out offscreen blocks by estimate and shapes them
// only as they scroll into view. A code block shaped that way must stand
// folded as its toggle says, with the toggle's lane, as it does when laid
// out at once.
func TestVirtualizedCodeBlockKeepsItsFold(t *testing.T) {
	var parts []string
	for i := range 900 {
		parts = append(parts, fmt.Sprintf("paragraph %d", i))
	}
	var lines []string
	for i := 1; i <= 45; i++ {
		lines = append(lines, fmt.Sprintf(`"key_%d": "%s",`, i, strings.Repeat("a long wrapped value ", 6)))
	}
	parts = append(parts, "```json\n"+strings.Join(lines, "\n")+"\n```", "after")
	e, tt := newTester(strings.Join(parts, "\n\n"))
	if !e.shouldVirtualize() {
		t.Fatal("the document is not virtualized")
	}
	code := e.Doc.Blocks[900]
	idx := e.rowIDs[code.ID]
	if e.indexedRow(idx).layout != nil {
		t.Fatal("the code block was shaped before it came into view")
	}
	e.Scroll.Y = e.indexedRow(idx).rect.Y - 100
	tt.Frame()
	tt.Frame()
	r := *e.indexedRow(idx)
	if r.layout == nil {
		t.Fatal("the code block was not shaped in view")
	}
	d := *e.indexedDecoration(e.decorationIDs[code.ID])
	if !d.foldable || !d.folded {
		t.Fatalf("decoration %+v not folded", d)
	}
	// It stands as tall as the same block laid out at once.
	eager, _ := newTester(parts[900])
	if want := eager.rows[0].rect.H; r.foldH == 0 || r.rect.H != want {
		t.Fatalf("toggle says folded, but the row is %v tall (fold %v), want %v", r.rect.H, r.foldH, want)
	}
	if btn := e.codeFoldButton(d); btn.Y < r.y+r.foldH+codeFoldMargin-0.5 {
		t.Fatalf("toggle %+v over the folded text ending at %v", btn, r.y+r.foldH)
	}
	// Its toggle opens and folds it again, its label following.
	for _, open := range []bool{true, false} {
		e.ToggleCodeFold(code.ID)
		tt.Frame()
		r, d := *e.indexedRow(idx), *e.indexedDecoration(e.decorationIDs[code.ID])
		if d.folded == open || (r.foldH == 0) != open || open && r.rect.H <= eager.rows[0].rect.H {
			t.Fatalf("open=%v: row %v (fold %v), decoration folded=%v", open, r.rect.H, r.foldH, d.folded)
		}
	}
}

// A long page shows buttons to its top and end in its right margin, clear
// of the text column; a short one shows none. The end is the page's true
// end even where a long page laid it out by estimate, and quick trips
// back and forth over pictures that cannot show leave the page working.
func TestScrollEndsOnLongPages(t *testing.T) {
	_, short := newTester("one\n\ntwo")
	if _, ok := short.Find("回到顶部"); ok {
		t.Fatal("a short page has the buttons")
	}
	for _, n := range []int{200, 1200} {
		var parts []string
		for i := range n {
			parts = append(parts, fmt.Sprintf("paragraph %d", i))
			if i%40 == 0 {
				parts = append(parts, fmt.Sprintf("![missing %d](missing-%d.png)", i, i), fmt.Sprintf("![gone %d](gone-%d.png)", i, i))
			}
		}
		parts = append(parts, "the last line")
		e, tt := newTester(strings.Join(parts, "\n\n"))
		tt.Frame()
		top, ok := tt.Find("回到顶部")
		if !ok {
			t.Fatalf("%d: a long page has no buttons", n)
		}
		if top.X < 900-e.padding || top.Y < 650-100 {
			t.Fatalf("%d: buttons at %+v, not in the right margin past %v", n, top, 900-e.padding)
		}
		for range 6 {
			for _, label := range []string{"回到底部", "回到顶部"} {
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
		}
		if err := tt.Click("回到底部"); err != nil {
			t.Fatal(err)
		}
		for range 10 {
			tt.Frame()
		}
		if e.scrollTrip.dir != 0 || e.Scroll.Y < e.outlineState.scrollMax-1 || !lastInView(e) {
			t.Fatalf("%d: at %v of %v, trip %+v", n, e.Scroll.Y, e.outlineState.scrollMax, e.scrollTrip)
		}
		if err := tt.Click("回到顶部"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if e.Scroll.Y != 0 {
			t.Fatalf("%d: back at %v, not the top", n, e.Scroll.Y)
		}
	}
}

// lastInView reports whether the page's last block shows in the view.
func lastInView(e *Editor) bool {
	last := e.Doc.Blocks[len(e.Doc.Blocks)-1].ID
	r := e.indexedRow(e.rowIDs[last]).rect
	return r.Y >= e.Scroll.Y && r.Y+r.H <= e.Scroll.Y+e.viewport+1
}

func testCodeFoldPage(dark bool) Page {
	if dark {
		return Page{
			Caption:    ui.Hex("#A0A0A0"),
			CodeFill:   ui.Hex("#262626"),
			CodeBorder: ui.Hex("#383838"),
			CodeText:   ui.Hex("#D6D6D6"),
			Hover:      ui.Hex("#FFFFFF14"),
			Popover:    ui.Hex("#2A2A2A"),
		}
	}
	return Page{
		Caption:    ui.Hex("#6A6A6A"),
		CodeFill:   ui.Hex("#F5F5F5"),
		CodeBorder: ui.Hex("#D6D6D6"),
		CodeText:   ui.Hex("#2B2B2B"),
		Hover:      ui.Hex("#18181814"),
		Popover:    ui.Hex("#FFFFFF"),
	}
}

func foldColorClose(a color.RGBA, b ui.Color, tol int) bool {
	diff := func(x, y uint8) int {
		if x > y {
			return int(x - y)
		}
		return int(y - x)
	}
	return diff(a.R, b.R) <= tol && diff(a.G, b.G) <= tol && diff(a.B, b.B) <= tol
}

// insidePillInterior reports whether (x, y) is strictly inside the rounded
// pill interior, clear of the 1px border stroke and its anti-aliasing.
func insidePillInterior(x, y int, pill ui.Rect, margin float64) bool {
	px, py := float64(x)+0.5, float64(y)+0.5
	rad := float64(pill.H) / 2
	cy := float64(pill.Y) + rad
	if px < float64(pill.X)+margin || px > float64(pill.X+pill.W)-margin ||
		py < float64(pill.Y)+margin || py > float64(pill.Y+pill.H)-margin {
		return false
	}
	leftCX := float64(pill.X) + rad
	rightCX := float64(pill.X+pill.W) - rad
	if px < leftCX {
		dx, dy := px-leftCX, py-cy
		return math.Hypot(dx, dy) <= rad-margin
	}
	if px > rightCX {
		dx, dy := px-rightCX, py-cy
		return math.Hypot(dx, dy) <= rad-margin
	}
	return true
}

// measureFoldInkBounds locates the rendered icon (left cluster) and text (right
// cluster) ink boxes inside the toggle pill by contrasting pixels against fill.
func measureFoldInkBounds(img *image.RGBA, pill ui.Rect, fill ui.Color) (iconBox, textBox image.Rectangle, ok bool) {
	x0 := int(math.Ceil(float64(pill.X)))
	y0 := int(math.Ceil(float64(pill.Y)))
	x1 := int(math.Floor(float64(pill.X + pill.W)))
	y1 := int(math.Floor(float64(pill.Y + pill.H)))
	colActive := make([]bool, x1-x0)
	colMinY := make([]int, x1-x0)
	colMaxY := make([]int, x1-x0)
	for x := x0; x < x1; x++ {
		minY, maxY := y1, y0-1
		for y := y0; y < y1; y++ {
			if !insidePillInterior(x, y, pill, 2.5) {
				continue
			}
			c := img.RGBAAt(x, y)
			if !foldColorClose(c, fill, 6) {
				colActive[x-x0] = true
				if y < minY {
					minY = y
				}
				if y > maxY {
					maxY = y
				}
			}
		}
		colMinY[x-x0] = minY
		colMaxY[x-x0] = maxY
	}
	// Split active x-columns into icon (first span) and text (remaining spans).
	i := 0
	for i < len(colActive) && !colActive[i] {
		i++
	}
	if i == len(colActive) {
		return image.Rectangle{}, image.Rectangle{}, false
	}
	iconStart := i
	for i < len(colActive) && colActive[i] {
		i++
	}
	iconEnd := i
	for i < len(colActive) && !colActive[i] {
		i++
	}
	if i == len(colActive) {
		return image.Rectangle{}, image.Rectangle{}, false
	}
	textStart := i
	textEnd := i
	for j := i; j < len(colActive); j++ {
		if colActive[j] {
			textEnd = j + 1
		}
	}
	spanBox := func(a, b int) image.Rectangle {
		minY, maxY := y1, y0-1
		for k := a; k < b; k++ {
			if colActive[k] {
				if colMinY[k] < minY {
					minY = colMinY[k]
				}
				if colMaxY[k] > maxY {
					maxY = colMaxY[k]
				}
			}
		}
		return image.Rect(x0+a, minY, x0+b, maxY+1)
	}
	// For text, ignore isolated descender tails (like 'p' in "Collapse") when
	// finding the baseline bottom so visual vertical alignment reflects the
	// cap/CJK body rather than a single descender glyph.
	textSpanBox := func(a, b int) image.Rectangle {
		box := spanBox(a, b)
		var maxYs []int
		for k := a; k < b; k++ {
			if colActive[k] {
				maxYs = append(maxYs, colMaxY[k])
			}
		}
		if len(maxYs) > 0 {
			// 75th percentile of active column bottoms captures the baseline body
			// even when one glyph has a descender.
			for i := 0; i < len(maxYs); i++ {
				for j := i + 1; j < len(maxYs); j++ {
					if maxYs[j] < maxYs[i] {
						maxYs[i], maxYs[j] = maxYs[j], maxYs[i]
					}
				}
			}
			box.Max.Y = maxYs[len(maxYs)*3/4] + 1
		}
		return box
	}
	return spanBox(iconStart, iconEnd), textSpanBox(textStart, textEnd), true
}

func TestCodeFoldButtonHoverOpacityAndCentering(t *testing.T) {
	defer i18n.SetLanguage("zh-Hans")

	var lines []string
	for i := 1; i <= 120; i++ {
		lines = append(lines, fmt.Sprintf("const denseCodeLine_%03d = \"0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz\";", i))
	}
	md := "```go\n" + strings.Join(lines, "\n") + "\n```\n\nafter"
	snapDir := os.Getenv("FREEFOLIO_CODEFOLD_SNAPSHOT")

	for _, lang := range []string{"zh-Hans", "en"} {
		i18n.SetLanguage(lang)
		for _, dark := range []bool{false, true} {
			for _, expanded := range []bool{false, true} {
				for _, hover := range []bool{false, true} {
					name := fmt.Sprintf("lang=%s/dark=%t/expanded=%t/hover=%t", lang, dark, expanded, hover)
					t.Run(name, func(t *testing.T) {
						pg := testCodeFoldPage(dark)
						e := New(md)
						tt := ui.NewTester(func(c *ui.Context) {
							w, _ := c.Size()
							View(c, e, Options{Width: w, Theme: c.Theme(), Page: pg})
						}, 900, 650)
						tt.SetDark(dark)
						tt.Frame()

						b := e.Doc.Blocks[0]
						if expanded {
							e.ToggleCodeFold(b.ID)
							tt.Frame()
						}
						d := *e.indexedDecoration(e.decorationIDs[b.ID])
						btn := e.codeFoldButton(d)
						bounds, _ := tt.Find("文档")
						pill := ui.Rect{
							X: bounds.X + btn.X,
							Y: bounds.Y + btn.Y - e.Scroll.Y,
							W: btn.W,
							H: btn.H,
						}
						if hover {
							tt.Move(pill.X+pill.W/2, pill.Y+pill.H/2)
						} else {
							tt.Move(10, 10)
						}
						tt.Frame()

						img := tt.Image()
						if snapDir != "" {
							if err := os.MkdirAll(snapDir, 0o755); err != nil {
								t.Fatal(err)
							}
							crop := image.Rect(
								max(0, int(pill.X)-40),
								max(0, int(pill.Y)-32),
								min(img.Bounds().Max.X, int(pill.X+pill.W)+40),
								min(img.Bounds().Max.Y, int(pill.Y+pill.H)+32),
							)
							sub := img.SubImage(crop)
							fname := fmt.Sprintf("fold-%s-dark_%t-open_%t-hover_%t.png", lang, dark, expanded, hover)
							f, err := os.Create(filepath.Join(snapDir, fname))
							if err != nil {
								t.Fatal(err)
							}
							if err := png.Encode(f, sub); err != nil {
								f.Close()
								t.Fatal(err)
							}
							f.Close()
						}

						wantFill := pg.Popover
						if hover {
							wantFill = compositeOver(pg.Popover, pg.Hover)
						}
						// Sample interior padding strips on left & right of the pill (inside the
						// rounded ends, away from border stroke and icon/text) to ensure opaque
						// background fill with no code bleed-through on hover.
						for _, sx := range []int{int(pill.X) + 9, int(pill.X+pill.W) - 9} {
							for sy := int(pill.Y) + 5; sy <= int(pill.Y+pill.H)-5; sy++ {
								if !insidePillInterior(sx, sy, pill, 2.5) {
									continue
								}
								got := img.RGBAAt(sx, sy)
								if !foldColorClose(got, wantFill, 3) {
									t.Fatalf("pill bg at (%d,%d) = %+v, want %+v (CodeFill=%+v Popover=%+v)", sx, sy, got, wantFill, pg.CodeFill, pg.Popover)
								}
							}
						}

						iconBox, textBox, ok := measureFoldInkBounds(img, pill, wantFill)
						if !ok {
							t.Fatalf("failed to locate icon and text ink inside pill %+v", pill)
						}
						leftPad := float64(iconBox.Min.X) - float64(pill.X)
						rightPad := float64(pill.X+pill.W) - float64(textBox.Max.X)
						if leftPad < 8 || rightPad < 8 {
							t.Fatalf("insufficient horizontal padding: left=%.1f right=%.1f pill=%+v icon=%v text=%v", leftPad, rightPad, pill, iconBox, textBox)
						}
						if math.Abs(leftPad-rightPad) > 2.0 {
							t.Fatalf("horizontal content off-center: leftPad=%.1f rightPad=%.1f icon=%v text=%v pill=%+v", leftPad, rightPad, iconBox, textBox, pill)
						}
						pillMidY := float64(pill.Y) + float64(pill.H)/2
						iconMidY := float64(iconBox.Min.Y+iconBox.Max.Y) / 2
						textMidY := float64(textBox.Min.Y+textBox.Max.Y) / 2
						if math.Abs(iconMidY-pillMidY) > 1.5 {
							t.Fatalf("icon vertical center %.2f != pill center %.2f (icon=%v pill=%+v)", iconMidY, pillMidY, iconBox, pill)
						}
						if math.Abs(textMidY-pillMidY) > 1.5 || math.Abs(textMidY-iconMidY) > 1.5 {
							t.Fatalf("text vertical center %.2f misaligned with pill %.2f / icon %.2f (text=%v icon=%v)", textMidY, pillMidY, iconMidY, textBox, iconBox)
						}
					})
				}
			}
		}
	}
}
