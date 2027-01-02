package editor

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func TestBoardAIMediaRoomAndSelection(t *testing.T) {
	for _, role := range whiteboard.AIRoles {
		if !aiMediaFirstRole(role) {
			continue
		}
		t.Run(string(role), func(t *testing.T) {
			o := (&fakeAI{}).options(t)
			b := NewBoard(nil)
			defer b.Close()
			tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1280, 880)
			defer tt.Close()
			tt.Frame()
			id := b.AddAINode(role, b.viewCenter(), o)
			e := b.Scene.ElementByID(id)
			l := b.aiLayout(e, b.aiNode(e))
			if l.preview.W < 440 || l.preview.H < 290 || l.preview.H < float32(e.H)*.50 {
				t.Fatalf("small preview on a %gx%g card: %+v", e.W, e.H, l.preview)
			}
			if role == whiteboard.AICompare && (l.preview.W/2-1 < 330 || l.preview.H < 440) {
				t.Fatalf("insufficient room for side-by-side comparison: %v", l.preview)
			}
			// Sample the middle of the left edge, clear of the ports. Only
			// the stroke itself should change, never the pixels outside it.
			b.selectIDs(nil)
			tt.Frame()
			x, y, _, _ := b.canvasRect(e.X, e.Y+e.H/2, 0, 0)
			line := func() []byte {
				img := tt.Image()
				i := img.PixOffset(int(x)-6, int(y))
				return bytes.Clone(img.Pix[i : i+32])
			}
			idle := line()
			b.selectIDs([]string{id})
			tt.Frame()
			active := line()
			if !bytes.Equal(idle[:16], active[:16]) || bytes.Equal(idle[16:], active[16:]) {
				t.Fatalf("selection needs a single visible stroke: idle %x, selected %x", idle, active)
			}
			if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
				saveSnapshot(t, tt, filepath.Join(dir, "media-"+string(role)+".png"))
			}
		})
	}
}

func TestCompactImageCardKeepsMediaAndControlsClear(t *testing.T) {
	for _, size := range [][2]int{{360, 500}, {390, 420}, {480, 430}, {560, 480}, {640, 420}} {
		b := NewBoard(nil)
		defer b.Close()
		o := (&fakeAI{}).options(t)
		o.AI.OpenImage = func(string, bool) {}
		tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, size[0], size[1])
		defer tt.Close()
		tt.Frame()
		id := b.AddAINode(whiteboard.AIImage, b.viewCenter(), o)
		b.updateAINode(o, id, func(n *whiteboard.AINode) {
			for i := range 112 {
				n.Outputs = append(n.Outputs, whiteboard.AIOutput{Kind: "image", Path: "preview.png", Run: i + 1})
			}
			n.Current = 109
		})
		tt.Frame()
		tt.Frame()
		e := b.Scene.ElementByID(id)
		l := b.aiLayout(e, b.aiNode(e))
		x, y, _, _ := b.canvasRect(e.X, e.Y, e.W, e.H)
		dock, ok := tt.AccessByRole(ui.RoleToolbar, "AI 节点")
		if !ok || x-aiPort < dock.Bounds.X+dock.Bounds.W+6 {
			t.Errorf("%v: input ports at %v overlap the tool rail %v", size, x, dock.Bounds)
		}
		if l.preview.H < 100 || l.preview.W < 140 {
			t.Errorf("%v: cramped image preview %v", size, l.preview)
		}
		preview := l.preview
		preview.X += x
		preview.Y += y
		for _, label := range []string{"指令", "图片历史", "模型", "对比图片"} {
			control, ok := tt.Access(label)
			r := control.Bounds
			if !ok || control.Offscreen || r.X < x || r.X+r.W > x+float32(e.W) || r.Y+r.H > y+float32(e.H)-aiFooter ||
				r.X < preview.X+preview.W && r.X+r.W > preview.X && r.Y < preview.Y+preview.H && r.Y+r.H > preview.Y {
				t.Errorf("%v: %s at %v clashes with preview %v or card edge", size, label, r, preview)
			}
		}
		for _, run := range []int{1, 2} {
			b.ai.addRunTrace(newBoardAIRunTrace(b.Scene, run, []string{id}, []string{id}, false))
		}
		tt.Frame()
		actions, found := tt.Find("节点操作")
		status, visible := tt.AccessByRole(ui.RoleStatus, "")
		if !found || !visible || actions.X+actions.W+8 > status.Bounds.X ||
			status.Bounds.X+status.Bounds.W > float32(size[0])-10 {
			t.Errorf("%v: toolbar %v and run status %v need separate space", size, actions, status.Bounds)
		}
		for _, label := range []string{"上一个结果", "下一个结果"} {
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
		}
		if _, hasSize := tt.AccessByRole(ui.RolePopUpButton, "尺寸"); !hasSize {
			if err := tt.Click("全部设置"); err != nil {
				t.Fatal(err)
			}
			openField := func(label string) {
				t.Helper()
				tt.Frame()
				f, ok := tt.AccessByRole(ui.RolePopUpButton, label)
				if !ok {
					t.Fatalf("%v: missing %s", size, label)
				}
				tt.ClickAt(f.Bounds.Center().X, f.Bounds.Center().Y)
				tt.Frame()
			}
			openField("选择设置页面")
			if err := tt.Click("生成参数"); err != nil {
				t.Fatal(err)
			}
			openField("尺寸")
			if _, ok := tt.AccessByRole(ui.RoleListBox, ""); !ok {
				t.Errorf("%v: no size choices in the settings", size)
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			checkAISettingsBounds(t, tt, size[0], size[1])
		}
	}
}

func testColoredPNG(t *testing.T, w, h int, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestBoardAICompareModesSwapAndReadOnly(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	b := NewBoard(whiteboard.NewScene())
	if err := b.InsertImage(testColoredPNG(t, 24, 16, color.NRGBA{R: 220, G: 40, B: 40, A: 255}), whiteboard.Point{-320, 80}); err != nil {
		t.Fatal(err)
	}
	imgA := b.Scene.ElementByID(b.SelectedIDs()[0])
	if err := b.InsertImage(testColoredPNG(t, 24, 16, color.NRGBA{R: 40, G: 80, B: 220, A: 255}), whiteboard.Point{-320, 700}); err != nil {
		t.Fatal(err)
	}
	imgB := b.Scene.ElementByID(b.SelectedIDs()[0])

	cmpID := b.AddAINode(whiteboard.AICompare, whiteboard.Point{600, 400}, o)
	cmpEl := b.Scene.ElementByID(cmpID)
	b.setAILink(cmpID, "a", imgA.ID)
	b.setAILink(cmpID, "b", imgB.ID)
	b.selectIDs([]string{cmpID})
	b.fitted = true

	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1200, 800)
	tt.Frame()
	if status, failed := b.aiStatus(cmpEl, b.aiNode(cmpEl)); failed || status != "对比中" {
		t.Fatalf("compare node status = %q (failed=%v), want 对比中", status, failed)
	}
	if _, ok := tt.Access("对比模式"); !ok {
		t.Fatal("missing compare mode selector")
	}
	if _, ok := tt.Access("对调"); !ok {
		t.Fatal("missing swap button")
	}

	for _, mode := range compareModeValues {
		cmpEl = b.Scene.ElementByID(cmpID)
		b.setCompareMode(o, cmpEl, mode)
		tt.Frame()
		cmpEl = b.Scene.ElementByID(cmpID)
		if got := b.aiCompareMode(cmpEl, b.aiNode(cmpEl)); got != mode {
			t.Fatalf("compare mode = %q, want %q", got, mode)
		}
		if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
			saveSnapshot(t, tt, filepath.Join(dir, "compare-"+mode+".png"))
		}
	}
	for _, bg := range compareBgValues {
		cmpEl = b.Scene.ElementByID(cmpID)
		b.setCompareBg(o, cmpEl, bg)
		tt.Frame()
		cmpEl = b.Scene.ElementByID(cmpID)
		if got := b.aiCompareBg(cmpEl, b.aiNode(cmpEl)); got != bg {
			t.Fatalf("compare bg = %q, want %q", got, bg)
		}
	}

	cmpEl = b.Scene.ElementByID(cmpID)
	b.swapCompareInputs(o, cmpEl)
	tt.Frame()
	cmpEl = b.Scene.ElementByID(cmpID)
	n := b.aiNode(cmpEl)
	if n.LinkAt("a") != imgB.ID || n.LinkAt("b") != imgA.ID {
		t.Fatalf("swap failed: a=%s b=%s", n.LinkAt("a"), n.LinkAt("b"))
	}
	if !b.Undo() {
		t.Fatal("swap could not be undone")
	}
	cmpEl = b.Scene.ElementByID(cmpID)
	n = b.aiNode(cmpEl)
	if n.LinkAt("a") != imgA.ID || n.LinkAt("b") != imgB.ID {
		t.Fatalf("undo swap failed: a=%s b=%s", n.LinkAt("a"), n.LinkAt("b"))
	}

	// Saved small nodes have a full-size interactive view in settings.
	cmpEl.W, cmpEl.H = 400, 340
	b.setCompareMode(o, cmpEl, "slide")
	tt.Frame()
	if err := tt.Click("全部设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	checkAISettingsBounds(t, tt, 1200, 800)
	var slider ui.Rect
	for _, item := range tt.AccessAll() {
		if item.Name == "图片对比分隔线" && item.Bounds.W > slider.W {
			slider = item.Bounds
		}
	}
	if slider.W < 590 || slider.H < 430 {
		t.Fatalf("small comparison in settings: %+v", slider)
	}
	drag(tt, slider.Center().X, slider.Center().Y, slider.X+slider.W*.75, slider.Center().Y)
	if b.aiCompare(cmpEl).split < .70 || cmpEl.W != 400 || cmpEl.H != 340 {
		t.Fatal("settings divider did not move independently of the saved card")
	}
	if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
		saveSnapshot(t, tt, filepath.Join(dir, "compare-settings.png"))
	}
	tt.SetSize(640, 420)
	tt.Frame()
	checkAISettingsBounds(t, tt, 640, 420)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// Read-only browsing allows temporary mode/background inspection without mutating the node.
	o.ReadOnly = true
	tt.Frame()
	cmpEl = b.Scene.ElementByID(cmpID)
	b.setCompareMode(o, cmpEl, "side")
	b.setCompareBg(o, cmpEl, "dark")
	tt.Frame()
	cmpEl = b.Scene.ElementByID(cmpID)
	if b.aiCompareMode(cmpEl, b.aiNode(cmpEl)) != "side" || b.aiCompareBg(cmpEl, b.aiNode(cmpEl)) != "dark" {
		t.Fatal("read-only compare override failed")
	}
	if b.aiNode(cmpEl).Params.CompareMode == "side" || b.aiNode(cmpEl).Params.CompareBg == "dark" {
		t.Fatal("read-only compare override mutated stored node")
	}
}

func TestComputeCompareDiffImage(t *testing.T) {
	a := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	b := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	for y := range 4 {
		for x := range 4 {
			a.SetNRGBA(x, y, color.NRGBA{R: 100, G: 100, B: 100, A: 255})
			b.SetNRGBA(x, y, color.NRGBA{R: 100, G: 100, B: 100, A: 255})
		}
	}
	same := computeCompareDiffImage(a, b, nil, nil, false, false, false, false)
	if px := same.NRGBAAt(1, 1); px.R != 0 || px.G != 0 || px.B != 0 || px.A != 255 {
		t.Fatalf("identical images produced non-zero diff: %+v", px)
	}
	b.SetNRGBA(2, 2, color.NRGBA{R: 100, G: 100, B: 100, A: 55})
	diff := computeCompareDiffImage(a, b, nil, nil, false, false, false, false)
	if px := diff.NRGBAAt(2, 2); px.R == 0 || px.B == 0 {
		t.Fatalf("alpha difference was not highlighted: %+v", px)
	}

	largeA := image.NewNRGBA(image.Rect(0, 0, 1500, 1000))
	largeB := image.NewNRGBA(image.Rect(0, 0, 1500, 1000))
	diff1500 := computeCompareDiffImage(largeA, largeB, nil, nil, false, false, false, false)
	if got := diff1500.Bounds(); got.Dx() != 1500 || got.Dy() != 1000 {
		t.Fatalf("1500px diff image downscaled to %dx%d, want 1500x1000", got.Dx(), got.Dy())
	}

	hugeA := image.NewNRGBA(image.Rect(0, 0, 3000, 1500))
	hugeB := image.NewNRGBA(image.Rect(0, 0, 3000, 1500))
	diffHuge := computeCompareDiffImage(hugeA, hugeB, nil, nil, false, false, false, false)
	if got := diffHuge.Bounds(); got.Dx() != boardCompareDiffMaxSide || got.Dy() != boardCompareDiffMaxSide/2 {
		t.Fatalf("3000px diff image sized %dx%d, want %dx%d", got.Dx(), got.Dy(), boardCompareDiffMaxSide, boardCompareDiffMaxSide/2)
	}
}

func TestBoardAICompareKeepsOffscreenUpstreamImageLoadedAtHighZoom(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	pngA := testColoredPNG(t, 8, 8, color.NRGBA{R: 220, G: 40, B: 40, A: 255})
	pngB := testColoredPNG(t, 8, 8, color.NRGBA{R: 40, G: 180, B: 220, A: 255})
	o.AI.ReadFile = func(rel string) ([]byte, error) {
		switch rel {
		case "assets/a.png":
			return pngA, nil
		case "assets/b.png":
			return pngB, nil
		}
		return nil, os.ErrNotExist
	}
	b := NewBoard(whiteboard.NewScene())
	// Place both upstream AIImage nodes far off-screen to the left.
	aID := b.AddAINode(whiteboard.AIImage, whiteboard.Point{-2400, 100}, o)
	bID := b.AddAINode(whiteboard.AIImage, whiteboard.Point{-2400, 700}, o)
	b.updateAINode(o, aID, func(n *whiteboard.AINode) {
		n.Outputs = []whiteboard.AIOutput{{Kind: "image", Path: "assets/a.png", MIME: "image/png"}}
	})
	b.updateAINode(o, bID, func(n *whiteboard.AINode) {
		n.Outputs = []whiteboard.AIOutput{{Kind: "image", Path: "assets/b.png", MIME: "image/png"}}
	})

	cmpID := b.AddAINode(whiteboard.AICompare, whiteboard.Point{400, 300}, o)
	b.setAILink(cmpID, "a", aID)
	b.setAILink(cmpID, "b", bID)

	// Zoom to 80% centered on the compare node so both upstream nodes are outside the viewport.
	b.Zoom, b.PanX, b.PanY = 0.8, 200, 100
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1200, 800)
	tt.Frame()
	tt.Frame()
	if b.ai.media["assets/a.png"] == nil || b.ai.media["assets/b.png"] == nil {
		t.Fatalf("compare node evicted or failed to load offscreen upstream bitmaps: a=%v b=%v", b.ai.media["assets/a.png"] != nil, b.ai.media["assets/b.png"] != nil)
	}
}

func TestComparisonSettingsLoadBothImagesAtPreviewResolution(t *testing.T) {
	b := NewBoard(nil)
	defer b.Close()
	f := &fakeAI{}
	o := f.options(t)
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1440, 900)
	defer tt.Close()
	tt.Frame()
	b.Zoom = .2
	photo := boardMediaSizedPNG(t, 1600, 900)
	if err := b.InsertImage(photo, whiteboard.Point{-3000, 0}); err != nil {
		t.Fatal(err)
	}
	img := b.Scene.ElementByID(b.SelectedIDs()[0])
	const path = "assets/landscape.png"
	f.files[path] = photo
	generated := b.AddAINode(whiteboard.AIImage, whiteboard.Point{-3000, 900}, o)
	b.updateAINode(o, generated, func(n *whiteboard.AINode) {
		n.AddOutputs([]whiteboard.AIOutput{{Kind: "image", Path: path}})
	})
	id := b.AddAINode(whiteboard.AICompare, b.viewCenter(), o)
	b.setAILink(id, "a", img.ID)
	b.setAILink(id, "b", generated)
	check := func(minWidth, maxWidth int) {
		t.Helper()
		tt.Frame()
		tt.Frame()
		for _, picture := range []*boardBitmap{b.images[img.FileID], b.ai.media[path]} {
			if picture == nil {
				t.Fatal("missing comparison image")
			}
			if w, _ := picture.bm.Size(); w < minWidth || w > maxWidth {
				t.Errorf("decoded width %d, want %d..%d", w, minWidth, maxWidth)
			}
		}
	}
	check(256, 256)
	if err := tt.Click("全部设置"); err != nil {
		t.Fatal(err)
	}
	check(920, 1600)
	tt.Key(0, ui.KeyEscape)
	check(256, 256)
}

func TestBoardAICompareHandleUsableAtLowZoom(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	b := NewBoard(whiteboard.NewScene())
	if err := b.InsertImage(testColoredPNG(t, 8, 8, color.NRGBA{R: 220, G: 40, B: 40, A: 255}), whiteboard.Point{120, 200}); err != nil {
		t.Fatal(err)
	}
	imgA := b.Scene.ElementByID(b.SelectedIDs()[0])
	if err := b.InsertImage(testColoredPNG(t, 8, 8, color.NRGBA{R: 40, G: 80, B: 220, A: 255}), whiteboard.Point{120, 420}); err != nil {
		t.Fatal(err)
	}
	imgB := b.Scene.ElementByID(b.SelectedIDs()[0])
	cmpID := b.AddAINode(whiteboard.AICompare, whiteboard.Point{600, 320}, o)
	b.setAILink(cmpID, "a", imgA.ID)
	b.setAILink(cmpID, "b", imgB.ID)

	b.Zoom, b.PanX, b.PanY = 0.25, 300, 200
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1200, 800)
	tt.Frame()
	if _, ok := tt.Access("图片对比分隔线"); !ok {
		t.Fatal("compare divider handle is missing at 25% zoom")
	}
}

func TestBoardAICompareHoverZoomAndPan(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	b := NewBoard(whiteboard.NewScene())
	if err := b.InsertImage(testColoredPNG(t, 8, 8, color.NRGBA{R: 220, G: 40, B: 40, A: 255}), whiteboard.Point{120, 200}); err != nil {
		t.Fatal(err)
	}
	imgA := b.Scene.ElementByID(b.SelectedIDs()[0])
	if err := b.InsertImage(testColoredPNG(t, 8, 8, color.NRGBA{R: 40, G: 80, B: 220, A: 255}), whiteboard.Point{120, 420}); err != nil {
		t.Fatal(err)
	}
	imgB := b.Scene.ElementByID(b.SelectedIDs()[0])
	cmpID := b.AddAINode(whiteboard.AICompare, whiteboard.Point{600, 320}, o)
	b.setAILink(cmpID, "a", imgA.ID)
	b.setAILink(cmpID, "b", imgB.ID)
	b.selectIDs([]string{cmpID})
	b.Zoom, b.PanX, b.PanY = 1, 0, 0
	b.fitted = true

	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1200, 800)
	tt.Frame()

	info, ok := tt.Access("图片对比分隔线")
	if !ok {
		t.Fatal("missing compare handle")
	}
	cx := info.Bounds.X + info.Bounds.W/2
	cy := info.Bounds.Y + info.Bounds.H/2

	// Pinch zoom in and out while hovering over the compare preview (through MyGo hit-testing).
	beforePinch := b.Zoom
	tt.Move(cx, cy)
	tt.Pinch(cx, cy, 1.25)
	if b.Zoom <= beforePinch {
		t.Fatalf("pinch in over compare preview did not zoom in: before=%v after=%v", beforePinch, b.Zoom)
	}
	zoomedIn := b.Zoom
	tt.Pinch(cx, cy, 0.8)
	if b.Zoom >= zoomedIn {
		t.Fatalf("pinch out over compare preview did not zoom out: before=%v after=%v", zoomedIn, b.Zoom)
	}

	// Wheel / touchpad scroll pans the board when hovering over the compare preview.
	beforePanX, beforePanY := b.PanX, b.PanY
	tt.Scroll(cx, cy, 24, 36)
	if b.PanX == beforePanX && b.PanY == beforePanY {
		t.Fatalf("scroll over compare preview did not pan board")
	}
	afterScrollPanY := b.PanY
	tt.Wheel(cx, cy, 0, -40)
	if b.PanY == afterScrollPanY {
		t.Fatalf("wheel over compare preview did not reach viewport")
	}

	// Ctrl+wheel event zooms at cursor.
	beforeCtrlZoom := b.Zoom
	b.input(ui.InputEvent{Kind: ui.InputScroll, X: cx, Y: cy, DY: -40, Mods: ui.Ctrl}, o)
	if b.Zoom <= beforeCtrlZoom {
		t.Fatalf("Ctrl+wheel did not zoom in: before=%v after=%v", beforeCtrlZoom, b.Zoom)
	}

	// Dragging the compare preview still adjusts the split divider.
	tt.Frame()
	info, ok = tt.Access("图片对比分隔线")
	if !ok {
		t.Fatal("missing compare handle after pan/zoom")
	}
	midY := info.Bounds.Y + info.Bounds.H/2
	tt.Press(info.Bounds.X+info.Bounds.W*0.5, midY)
	tt.Move(info.Bounds.X+info.Bounds.W*0.8, midY)
	tt.Release(info.Bounds.X+info.Bounds.W*0.8, midY)
	cmpEl := b.Scene.ElementByID(cmpID)
	if split := b.aiCompare(cmpEl).split; split <= 0.65 {
		t.Fatalf("dragging compare divider failed: split=%v", split)
	}

	// Toggle mode handle also allows zoom and pan.
	b.setCompareMode(o, cmpEl, "toggle")
	tt.Frame()
	toggleInfo, ok := tt.Access("按住查看图片 A")
	if !ok {
		t.Fatal("missing toggle compare handle")
	}
	txCmp := toggleInfo.Bounds.X + toggleInfo.Bounds.W/2
	tyCmp := toggleInfo.Bounds.Y + toggleInfo.Bounds.H/2
	beforeToggleZoom := b.Zoom
	tt.Pinch(txCmp, tyCmp, 1.2)
	if b.Zoom <= beforeToggleZoom {
		t.Fatalf("pinch over toggle compare node did not zoom: before=%v after=%v", beforeToggleZoom, b.Zoom)
	}

	// Pinch over an inline TextArea zooms the board, while unmodified wheel leaves it to the TextArea.
	promptID := b.AddAINode(whiteboard.AIPrompt, whiteboard.Point{250, 250}, o)
	b.selectIDs([]string{promptID})
	b.Zoom, b.PanX, b.PanY = 1, 0, 0
	tt.Frame()
	ta, ok := tt.Access("文字内容")
	if !ok {
		t.Fatal("missing prompt inline textarea")
	}
	tx := ta.Bounds.X + ta.Bounds.W/2
	ty := ta.Bounds.Y + ta.Bounds.H/2
	tt.Move(tx, ty)
	tt.Frame()
	panBeforeTextWheel := b.PanY
	tt.Wheel(tx, ty, 0, -40)
	if b.PanY != panBeforeTextWheel {
		t.Fatalf("unmodified wheel over inline textarea panned board instead of scrolling text: before=%v after=%v", panBeforeTextWheel, b.PanY)
	}
	tt.Pinch(tx, ty, 1.2)
	if b.Zoom <= 1 {
		t.Fatalf("pinch over prompt textarea did not zoom: zoom=%v", b.Zoom)
	}
}
