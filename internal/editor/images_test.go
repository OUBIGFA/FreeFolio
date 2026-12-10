package editor

import (
	"fmt"
	"image"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/egoist/mygo/ui"
)

func TestMediaTableLoadsVisibleCellsAndUpdatesWithoutInput(t *testing.T) {
	var md strings.Builder
	md.WriteString("| media |\n| --- |\n")
	for i := range 90 {
		fmt.Fprintf(&md, "| ![](https://example.com/%d.png)<br> |\n", i)
	}
	e := New(md.String())
	picture := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 60, 40)))
	loaded := map[string]bool{}
	ready := false
	tt := ui.NewTester(func(c *ui.Context) {
		View(c, e, Options{Width: 900, Theme: c.Theme(), ProbeImage: func(string) ImageResource {
			return ImageResource{Loading: true, Deferred: true}
		}, LoadImage: func(src string) ImageResource {
			loaded[src] = true
			if !ready {
				return ImageResource{Loading: true}
			}
			return ImageResource{Bitmap: picture, Width: 60, Height: 40}
		}})
	}, 900, 600)
	tt.Frame()
	first, last := "https://example.com/0.png", "https://example.com/89.png"
	if !loaded[first] || loaded[last] || len(loaded) > 20 {
		t.Fatalf("first frame requested %d of 90 media, first=%v last=%v", len(loaded), loaded[first], loaded[last])
	}
	ready = true
	e.InvalidateImage(first)
	tt.Frame()
	cell := e.rows[1]
	obj := cell.layout.objects[0]
	if obj.picture != picture || math.Abs(float64(cell.x+obj.rect.X+obj.rect.W/2-cell.rect.X-cell.rect.W/2)) > 1 {
		t.Fatalf("completed table media at %+v in %+v", obj.rect, cell.rect)
	}
	e.Scroll.Y = e.height - e.viewport
	tt.Frame()
	if !loaded[last] {
		t.Fatal("scrolling to the last row did not load it")
	}
	e.ClearImages() // A dormant document can become visible again in the same editor.
	tt.Frame()
	if len(e.images) == 0 {
		t.Fatal("clearing dormant pixels prevented the next visible load")
	}
	if out := ExportMarkdown(e.Doc); out != md.String() {
		t.Fatal("viewing the media rewrote the note")
	}
}

func TestWebLinkLineInsideProseCentersAndKeepsHitTargets(t *testing.T) {
	e, tt := newTester("Before\n[Article](https://example.org)\nAfter")
	tt.Frame()
	r := e.rows[0]
	lines := r.layout.Lines()
	if len(lines) != 3 || lines[0].Rect.X != 0 || lines[2].Rect.X != 0 {
		t.Fatalf("prose lines %+v", lines)
	}
	line := lines[1]
	if math.Abs(float64(line.Rect.X+line.Rect.W/2-r.rect.W/2)) > 1 {
		t.Fatalf("link at %+v in %+v", line.Rect, r.rect)
	}
	if at := r.layout.IndexAt(ui.Point{X: line.Rect.X + line.Rect.W/2, Y: line.Rect.Y + line.Rect.H/2}); at <= line.Start || at >= line.End {
		t.Fatalf("link hit at %d outside %d..%d", at, line.Start, line.End)
	}
}

func TestStandaloneWebLinksAndTableMediaRespectAlignment(t *testing.T) {
	for _, tc := range []struct {
		src      string
		centered bool
	}{
		{"https://example.org/article", true}, {"[An article](https://example.org/article)", true},
		{"See [an article](https://example.org/article)", false}, {"`https://example.org/article`", false},
		{"<p align=\"left\"><a href=\"https://example.org\">source</a></p>", false},
		{"| ![](video.mp4) |\n| --- |\n| text |", true}, {"| ![](photo.png) |\n| :--- |\n| text |", false},
	} {
		e, tt := newTester(tc.src)
		tt.Frame()
		r := e.rows[0]
		line := r.layout.Lines()[0].Rect
		centered := math.Abs(float64(r.x+line.X+line.W/2-r.rect.X-r.rect.W/2)) < 2
		if centered != tc.centered {
			t.Errorf("%s: line %+v in %+v at x=%g", tc.src, line, r.rect, r.x)
		}
	}
}

func TestExplicitLeftMediaCellSurvivesMarkdownSave(t *testing.T) {
	e := New("| Media |\n| --- |\n| ![](a.png) |\n| ![](b.png) |\n")
	e.Engine.AlignCells(e.Doc.Blocks[0].ID, document.CellRange{Row0: 1, Row1: 1, Col0: 0, Col1: 0}, "left")
	reopened := New(ExportMarkdown(e.Doc))
	table := reopened.Doc.Blocks[0]
	if table.Kind != "table" || table.Children[1].Children[0].Align != "left" || table.Children[2].Children[0].Align != "" {
		t.Fatalf("explicit and automatic alignment merged on save: %s", ExportMarkdown(e.Doc))
	}
}

func imageTester(markdown string, width int, resource ImageResource, choose func(string, string), reveal func(string)) (*Editor, *ui.Tester) {
	e := New(markdown)
	tt := ui.NewTester(func(c *ui.Context) {
		View(c, e, Options{Width: float32(width), Theme: c.Theme(),
			LoadImage: func(string) ImageResource { return resource }, ReplaceImage: choose, RevealImage: reveal})
	}, width, 900)
	tt.Frame()
	return e, tt
}

// chooseImage clicks the first picture, as a user does before its controls
// (resize handles, zoom) show.
func chooseImage(t *testing.T, tt *ui.Tester) {
	t.Helper()
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleButton && strings.HasPrefix(info.Name, "查看图片：") {
			tt.Click(info.Name)
			tt.Frame()
			return
		}
	}
	t.Fatal("no picture to choose")
}

func TestImageNaturalSizeAndCenter(t *testing.T) {
	for _, width := range []int{320, 900} {
		for _, size := range []image.Point{{80, 60}, {1200, 600}, {480, 1600}} {
			t.Run(fmt.Sprintf("%d-%v", width, size), func(t *testing.T) {
				bitmap := ui.NewBitmap(image.NewRGBA(image.Rectangle{Max: size}))
				e, _ := imageTester("![说明](image.png)\n\nFollowing paragraph", width, ImageResource{Bitmap: bitmap}, nil, nil)
				r := e.rows[0]
				p := r.picture.bounds
				if math.Abs(float64(p.X+p.W/2-r.rect.X-r.rect.W/2)) > .01 {
					t.Fatal("picture is not centered", p, r.rect)
				}
				if p.W > r.rect.W || p.W > float32(size.X) || math.Abs(float64(p.W/p.H-float32(size.X)/float32(size.Y))) > .01 {
					t.Fatal("image is stretched, cropped, or enlarged", p)
				}
				if size.Y == 1600 && p.H <= 360 {
					t.Fatal("tall picture is still height-capped", p)
				}
				if e.rows[1].rect.Y < p.Y+p.H+18 {
					t.Fatal("picture overlaps following text")
				}
			})
		}
	}
}

func TestMissingImageCardWrapsAndActionsWork(t *testing.T) {
	for _, width := range []int{320, 900} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			src := "../images/" + strings.Repeat("long-file-name-", 5) + ".png"
			var chosenID, chosenURL, revealed string
			e, tt := imageTester("!["+strings.Repeat("图片说明", 20)+"]("+src+")\n\nFollowing paragraph", width,
				ImageResource{Problem: ImageUnsupported, Local: true},
				func(id, url string) { chosenID, chosenURL = id, url }, func(url string) { revealed = url })
			f := e.rows[0].picture
			if f == nil || len(f.actions) != 2 {
				t.Fatal("missing card actions")
			}
			for _, action := range f.actions {
				r := action.bounds
				if r.X < f.bounds.X || r.X+r.W > f.bounds.X+f.bounds.W || r.Y+r.H > f.bounds.Y+f.bounds.H {
					t.Fatal("action overflow", r, f.bounds)
				}
			}
			if width == 320 && f.actions[0].bounds.Y == f.actions[1].bounds.Y {
				t.Fatal("narrow actions did not wrap")
			}
			if e.rows[1].rect.Y < f.bounds.Y+f.bounds.H+18 {
				t.Fatal("card overlaps following text")
			}
			if err := tt.Click("重新选择图片"); err != nil {
				t.Fatal(err)
			}
			if chosenID != e.Doc.Blocks[0].ID || chosenURL != src {
				t.Fatal("choose targeted another image")
			}
			tt.Key(0, ui.KeyTab)
			if !tt.Focused("在文件夹中显示") {
				t.Fatal("image action is not keyboard reachable")
			}
			tt.Key(0, ui.KeyEnter)
			if revealed != src {
				t.Fatal("reveal did not run")
			}
		})
	}
}

func TestImagePreviewKeyboardAndEscape(t *testing.T) {
	bitmap := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1200, 1600)))
	e, tt := imageTester("![description](photo.png)", 900, ImageResource{Bitmap: bitmap}, nil, nil)
	if err := tt.Click("查看图片：photo.png"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	if !e.imageViewer.open || !tt.HasText("原始大小") {
		t.Fatal("preview did not open")
	}
	if err := tt.Click("原始大小"); err != nil || !e.imageViewer.actual {
		t.Fatal("actual size", err)
	}
	tt.Key(0, ui.KeyEscape)
	if e.imageViewer.open {
		t.Fatal("Escape did not close preview")
	}
}

func TestImageGeometryFollowsIncrementalEdits(t *testing.T) {
	e, tt := imageTester("Before\n\n![description](photo.png)\n\nAfter", 600, ImageResource{Problem: ImageMissing, Local: true}, func(string, string) {}, func(string) {})
	before := e.rows[1].picture.bounds.Y
	focus(e, tt)
	e.SetSelection(0, 0)
	tt.Type(strings.Repeat("words ", 40))
	shifted := e.rows[1].picture.bounds
	button := e.rows[1].picture.actions[0].bounds
	if shifted.Y <= before {
		t.Fatal("picture did not move with the paragraph")
	}
	e.ready = false
	tt.Frame()
	if e.rows[1].picture.bounds != shifted || e.rows[1].picture.actions[0].bounds != button {
		t.Fatal("incremental image geometry differs from a full layout")
	}
}

func TestImagePreviewDoesNotStealTyping(t *testing.T) {
	bitmap := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 80, 60)))
	e, tt := imageTester("Before\n\n![description](photo.png)", 600, ImageResource{Bitmap: bitmap}, nil, nil)
	focus(e, tt)
	e.SetSelection(6, 6)
	tt.Key(0, ui.KeyEnter)
	tt.Type("After")
	if e.imageViewer.open || len(e.Doc.Blocks) != 3 || e.Doc.Blocks[1].Text() != "After" {
		t.Fatal("picture controls intercepted typing")
	}
}

func TestImageSelectionDeleteAndUndo(t *testing.T) {
	bitmap := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 80, 60)))
	e, tt := imageTester("Before\n\n![description](photo.png)\n\nAfter", 600, ImageResource{Bitmap: bitmap}, nil, nil)
	if err := tt.Click("查看图片：photo.png"); err != nil {
		t.Fatal(err)
	}
	if e.Engine.LeafAt(e.Caret).Block.Kind != "image" {
		t.Fatal("picture click left the caret on another block")
	}
	tt.Key(0, ui.KeyDelete)
	if len(e.Doc.Blocks) != 2 {
		t.Fatal("selected picture did not delete")
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyZ)
	if len(e.Doc.Blocks) != 3 || e.Doc.Blocks[1].URL != "photo.png" {
		t.Fatal("picture delete could not be undone")
	}
}

func TestAnimatedFrameAt(t *testing.T) {
	a, b := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1))), ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1)))
	r := ImageResource{Bitmap: a, Frames: []*ui.Bitmap{a, b}, Delays: []time.Duration{100 * time.Millisecond, 300 * time.Millisecond}}
	base := time.Unix(0, 0)
	if f, next := r.frameAt(base.Add(50 * time.Millisecond)); f != a || next != 50*time.Millisecond {
		t.Fatal("first frame", next)
	}
	if f, next := r.frameAt(base.Add(150 * time.Millisecond)); f != b || next != 250*time.Millisecond {
		t.Fatal("second frame", next)
	}
	if f, next := (ImageResource{Bitmap: a}).frameAt(base); f != a || next != 0 {
		t.Fatal("still")
	}
}

func TestMarkdownImagesCenterByDefaultAndHonorExplicitAlign(t *testing.T) {
	bmp := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 120, 40)))
	load := func(string) ImageResource { return ImageResource{Bitmap: bmp, Width: 120, Height: 40} }
	makeEditor := func(src string) *Editor {
		e := New(src)
		tt := ui.NewTester(func(c *ui.Context) {
			w, _ := c.Size()
			View(c, e, Options{Width: w, Theme: c.Theme(), LoadImage: load})
		}, 900, 650)
		tt.Frame()
		return e
	}

	// 1. Plain Markdown block image centers by default.
	eDefault := makeEditor("![alt](photo.png)\n")
	rDefault := eDefault.rows[0]
	if rDefault.picture == nil {
		t.Fatal("missing picture on default block image")
	}
	wantCenter := rDefault.rect.X + (rDefault.rect.W-rDefault.picture.bounds.W)/2
	if math.Abs(float64(rDefault.picture.bounds.X-wantCenter)) > 1 {
		t.Fatalf("default image X=%g, want centered %g", rDefault.picture.bounds.X, wantCenter)
	}

	// 2. Explicit left/right alignment on block image is honored and round-trips.
	eLeft := makeEditor(`<p align="left"><img src="photo.png" alt="alt"></p>` + "\n")
	rLeft := eLeft.rows[0]
	if eLeft.Doc.Blocks[0].Align != "left" || math.Abs(float64(rLeft.picture.bounds.X-rLeft.rect.X)) > 1 {
		t.Fatalf("explicit left image: align=%q X=%g rect.X=%g", eLeft.Doc.Blocks[0].Align, rLeft.picture.bounds.X, rLeft.rect.X)
	}
	eLeft.Doc.ImportSource = ""
	if out := ExportMarkdown(eLeft.Doc); !strings.Contains(out, `align="left"`) {
		t.Fatalf("exported explicit left image lost align: %q", out)
	}
	if htmlOut := ExportHTMLPage(eLeft.Doc, testHTMLTheme()); !strings.Contains(htmlOut, `text-align:left`) {
		t.Fatalf("HTML export of left image lost align: %q", htmlOut)
	}

	eRight := makeEditor(`<p align="right"><img src="photo.png" alt="alt"></p>` + "\n")
	rRight := eRight.rows[0]
	wantRight := rRight.rect.X + rRight.rect.W - rRight.picture.bounds.W
	if eRight.Doc.Blocks[0].Align != "right" || math.Abs(float64(rRight.picture.bounds.X-wantRight)) > 1 {
		t.Fatalf("explicit right image: align=%q X=%g want %g", eRight.Doc.Blocks[0].Align, rRight.picture.bounds.X, wantRight)
	}

	// 3. Linked/image-only paragraph centers by default; text+image stays left.
	eLinked := makeEditor("[![badge](badge.png)](https://example.com)\n")
	objs := eLinked.rows[0].layout.Objects()
	if len(objs) != 1 || objs[0].Rect.X < 200 {
		t.Fatalf("linked image paragraph not centered: %+v", objs)
	}
	eMixed := makeEditor("Prefix ![badge](badge.png)\n")
	mixedObjs := eMixed.rows[0].layout.Objects()
	if len(mixedObjs) != 1 || mixedObjs[0].Rect.X > 150 {
		t.Fatalf("mixed text+image paragraph should stay left-aligned: %+v", mixedObjs)
	}

	// 4. Raw HTML block with <img> centers by default unless explicitly aligned.
	eRawCenter := makeEditor("<div><a href=\"x\"><img src=\"a.png\" alt=\"A\"></a></div>\n\nafter\n")
	rawCenterBox := htmlRowOf(t, eRawCenter, eRawCenter.Doc.Blocks[0].ID).html
	var rawCenterImgs []ui.Rect
	for _, op := range rawCenterBox.ops {
		if op.kind == htmlImage {
			rawCenterImgs = append(rawCenterImgs, op.r)
		}
	}
	if len(rawCenterImgs) != 1 || rawCenterImgs[0].X < 200 {
		t.Fatalf("raw HTML image without align not centered: %+v", rawCenterImgs)
	}

	eRawLeft := makeEditor("<div align=\"left\"><a href=\"x\"><img src=\"a.png\" alt=\"A\"></a></div>\n\nafter\n")
	rawLeftBox := htmlRowOf(t, eRawLeft, eRawLeft.Doc.Blocks[0].ID).html
	var rawLeftImgs []ui.Rect
	for _, op := range rawLeftBox.ops {
		if op.kind == htmlImage {
			rawLeftImgs = append(rawLeftImgs, op.r)
		}
	}
	if len(rawLeftImgs) != 1 || rawLeftImgs[0].X > 20 {
		t.Fatalf("raw HTML image with explicit align=left not left-aligned: %+v", rawLeftImgs)
	}
}

func TestImageLineCentersWithoutBlankLineOrEnter(t *testing.T) {
	const source = "Before\n![](photo.png)\nAfter"
	for _, mode := range []string{"open", "type", "soft break"} {
		t.Run(mode, func(t *testing.T) {
			e := New("")
			if mode == "open" {
				e = New(source)
			}
			bmp := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 120, 40)))
			tt := ui.NewTester(func(c *ui.Context) {
				w, _ := c.Size()
				View(c, e, Options{Width: w, Theme: c.Theme(), LoadImage: func(string) ImageResource { return ImageResource{Bitmap: bmp, Width: 120, Height: 40} }})
			}, 900, 650)
			tt.Frame()
			if mode != "open" {
				if mode == "soft break" {
					e.ReplaceText(nil, "Before\u2028")
				}
				for _, char := range "![](photo.png)" {
					e.ReplaceText(nil, string(char))
					tt.Frame()
				}
			}
			for _, r := range e.rows {
				if r.picture != nil {
					if math.Abs(float64(r.picture.bounds.X+r.picture.bounds.W/2-r.rect.X-r.rect.W/2)) > 1 {
						t.Fatal("picture is off center", r.picture.bounds, r.rect)
					}
					return
				}
				if r.layout == nil {
					continue
				}
				for _, o := range r.layout.objects {
					if o.image {
						if math.Abs(float64(o.rect.X+o.rect.W/2-r.rect.W/2)) > 1 {
							t.Fatalf("image at x=%g width=%g in a %g column, text %q", o.rect.X, o.rect.W, r.rect.W, r.leaf.Block.Text())
						}
						if at := r.layout.IndexAt(ui.Point{X: o.rect.X + o.rect.W/2, Y: o.rect.Y + o.rect.H/2}); at != o.start+1 {
							t.Fatalf("centered image hit at %d, want %d", at, o.start+1)
						}
						rects := r.layout.SelectionRects(ui.TextInputRange{Start: o.start, End: o.end})
						if len(rects) != 1 || math.Abs(float64(rects[0].X-o.rect.X)) > 1 {
							t.Fatalf("selection %v, picture %v", rects, o.rect)
						}
						return
					}
				}
			}
			t.Fatal("no image on the first frame after completing the syntax")
		})
	}
}
