package editor

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func TestAISettingsFirstFrame(t *testing.T) {
	for _, role := range []whiteboard.AIRole{whiteboard.AIImage, whiteboard.AIPrompt} {
		t.Run(string(role), func(t *testing.T) {
			b := NewBoard(nil)
			defer b.Close()
			o := (&fakeAI{}).options(t)
			tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1440, 900)
			defer tt.Close()
			tt.Frame()
			b.AddAINode(role, b.viewCenter(), o)
			tt.Frame()
			for _, reduced := range []bool{false, true} {
				tt.SetReduceMotion(reduced)
				// Use the native driver so the wrapper cannot settle extra frames
				// between the pointer release and the first visible layout.
				if err := tt.Tester.Click("全部设置"); err != nil {
					t.Fatal(err)
				}
				var first ui.Rect
				var opening []byte
				for frame := range 6 {
					panel, ok := tt.AccessByRole(ui.RoleGroup, "节点属性")
					if !ok {
						t.Fatalf("settings missing on frame %d", frame)
					}
					r := panel.Bounds
					if frame == 0 {
						first = r
						opening = tt.Image().Pix
					} else if !bytes.Equal(opening, tt.Image().Pix) {
						t.Errorf("frame %d: popup or background changed after opening", frame)
					}
					if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" && !reduced {
						saveSnapshot(t, tt, filepath.Join(dir, fmt.Sprintf("opening-%s-%d.png", role, frame)))
					}
					if r != first || math.Abs(float64(r.Center().X-720)) > 1 || math.Abs(float64(r.Center().Y-450)) > 1 {
						t.Errorf("frame %d: first %v, now %v, want a stable centered popup", frame, first, r)
					}
					tt.Tester.Frame()
				}
				tt.Key(0, ui.KeyEscape)
				tt.Frame()
			}
		})
	}
}

func dragTester(tt *ui.Tester, x0, y0, x1, y1 float32) {
	tt.Press(x0, y0)
	tt.Frame()
	tt.Move(x1, y1)
	tt.Frame()
	tt.Release(x1, y1)
	tt.Frame()
}

func TestAISettingsPopupDragPinAndOutsideDismiss(t *testing.T) {
	b := NewBoard(nil)
	opts := (&fakeAI{}).options(t)
	tt := ui.NewTester(func(c *ui.Context) {
		BoardView(c, b, opts)
	}, 1280, 860)
	tt.Frame()
	id := b.AddAINode(whiteboard.AIImage, b.viewCenter(), opts)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("全部设置"); err != nil {
		t.Fatalf("failed to open all settings: %v", err)
	}
	tt.Frame()
	tt.Frame()

	before, ok := tt.Find("节点属性")
	if !ok {
		t.Fatal("settings popup not rendered")
	}
	titleRect, ok := tt.Find("图像生成")
	if !ok {
		t.Fatal("settings popup title missing")
	}

	// Move the popup away from the center before pinning.
	cx, cy := titleRect.X+24, titleRect.Y+titleRect.H/2
	dragTester(tt, cx, cy, cx-80, cy+60)
	tt.Frame()
	afterDrag, ok := tt.Find("节点属性")
	if !ok {
		t.Fatal("settings popup closed while dragging")
	}
	if before.X-afterDrag.X < 40 || afterDrag.Y-before.Y < 30 {
		t.Fatalf("settings popup did not move on drag: before=%+v after=%+v", before, afterDrag)
	}

	// Pin the popup: outside clicks and RunAI must keep it open.
	if err := tt.Click("置顶弹窗"); err != nil {
		t.Fatalf("pin button missing: %v", err)
	}
	tt.Frame()
	if !b.ai.settingsPopup.pinned {
		t.Fatal("settings popup did not enter pinned state")
	}
	// A pinned popup stays in place even if the canvas behind it moves.
	panX, panY, zoom := b.PanX, b.PanY, b.Zoom
	tt.Wheel(afterDrag.X+20, afterDrag.Y+20, 0, 40)
	tt.HoldModifiers(ui.Ctrl)
	tt.Scroll(afterDrag.X+20, afterDrag.Y+20, 0, 24)
	tt.HoldModifiers(0)
	if b.PanX != panX || b.PanY != panY || b.Zoom != zoom {
		t.Fatalf("scroll over pinned settings moved canvas: (%v, %v, %v) -> (%v, %v, %v)", panX, panY, zoom, b.PanX, b.PanY, b.Zoom)
	}
	tt.Scroll(10, 200, 0, 24)
	if b.PanY == panY {
		t.Fatal("pinned settings blocked scrolling outside the popup")
	}
	tt.ClickAt(10, 10)
	tt.Frame()
	if !b.ai.panel {
		t.Fatal("outside click closed pinned settings popup")
	}
	b.RunAI([]string{id}, false, false, opts)
	tt.Frame()
	if !b.ai.panel {
		t.Fatal("RunAI closed pinned settings popup")
	}

	// Pinned popup must remain freely draggable.
	titleRect, ok = tt.Find("图像生成")
	if !ok {
		t.Fatal("pinned settings popup title missing")
	}
	beforePinnedDrag, _ := tt.Find("节点属性")
	cx, cy = titleRect.X+24, titleRect.Y+titleRect.H/2
	dragTester(tt, cx, cy, cx-40, cy+36)
	tt.Frame()
	afterPinnedDrag, ok := tt.Find("节点属性")
	if !ok {
		t.Fatal("pinned settings popup disappeared during drag")
	}
	if beforePinnedDrag.X-afterPinnedDrag.X < 20 || afterPinnedDrag.Y-beforePinnedDrag.Y < 16 {
		t.Fatalf("pinned settings popup did not move on drag: before=%+v after=%+v", beforePinnedDrag, afterPinnedDrag)
	}

	// Unpin and click outside: popup auto-closes and resets state.
	if err := tt.Click("取消置顶"); err != nil {
		t.Fatalf("unpin button missing: %v", err)
	}
	tt.Frame()
	if b.ai.settingsPopup.pinned {
		t.Fatal("settings popup did not unpin")
	}
	tt.ClickAt(10, 10)
	tt.Frame()
	if b.ai.panel {
		t.Fatal("outside click did not close unpinned settings popup")
	}
}

func TestBoardPanelsDragPinAndOutsideDismiss(t *testing.T) {
	b := NewBoard(whiteboard.NewScene())
	b.panel = "help"
	opts := (&fakeAI{}).options(t)
	tt := ui.NewTester(func(c *ui.Context) {
		BoardView(c, b, opts)
	}, 1200, 800)
	tt.Frame()
	tt.Frame()

	titleRect, ok := tt.Find("白板快捷键")
	if !ok {
		t.Fatal("help panel header missing")
	}
	dragTester(tt, titleRect.X+20, titleRect.Y+titleRect.H/2, titleRect.X-100, titleRect.Y+60)
	tt.Frame()
	movedTitle, ok := tt.Find("白板快捷键")
	if !ok {
		t.Fatal("help panel closed on drag")
	}
	if titleRect.X-movedTitle.X < 50 || movedTitle.Y-titleRect.Y < 30 {
		t.Fatalf("help panel did not move on drag: before=%+v after=%+v", titleRect, movedTitle)
	}

	if err := tt.Click("置顶弹窗"); err != nil {
		t.Fatalf("help panel pin button missing: %v", err)
	}
	tt.Frame()
	tt.ClickAt(40, 200)
	tt.Frame()
	if b.panel != "help" {
		t.Fatalf("canvas click closed pinned help panel: %q", b.panel)
	}

	if err := tt.Click("取消置顶"); err != nil {
		t.Fatalf("help panel unpin button missing: %v", err)
	}
	tt.Frame()
	tt.ClickAt(40, 200)
	tt.Frame()
	if b.panel != "" {
		t.Fatalf("canvas click did not close unpinned help panel: %q", b.panel)
	}

	// Verify AI node drawer drag + pin + outside click.
	b.ai.bar = true
	tt.Frame()
	tt.Frame()
	barBefore, ok := tt.Find("搜索节点")
	if !ok {
		t.Fatal("AI node bar not rendered")
	}
	var barHeader ui.Rect
	for _, info := range tt.AccessAll() {
		if info.Name == "AI 节点" && info.Bounds.X >= 60 && info.Bounds.H < 40 {
			barHeader = info.Bounds
			break
		}
	}
	if barHeader.W == 0 {
		barHeader = ui.Rect{X: barBefore.X, Y: barBefore.Y - 46, W: 160, H: 24}
	}
	dragTester(tt, barHeader.X+20, barHeader.Y+barHeader.H/2, barHeader.X+90, barHeader.Y+50)
	tt.Frame()
	barAfter, _ := tt.Find("搜索节点")
	if barAfter.X-barBefore.X < 40 || barAfter.Y-barBefore.Y < 25 {
		t.Fatalf("AI node bar did not move on drag: before=%+v after=%+v", barBefore, barAfter)
	}
	if err := tt.Click("置顶弹窗"); err != nil {
		t.Fatalf("AI node bar pin button missing: %v", err)
	}
	tt.Frame()
	tt.ClickAt(900, 400)
	tt.Frame()
	if !b.ai.bar {
		t.Fatal("canvas click closed pinned AI node bar")
	}
	if err := tt.Click("取消置顶"); err != nil {
		t.Fatalf("AI node bar unpin button missing: %v", err)
	}
	tt.Frame()
	tt.ClickAt(900, 400)
	tt.Frame()
	if b.ai.bar {
		t.Fatal("canvas click did not close unpinned AI node bar")
	}
}

func TestEditorErrorDialogDragAndPin(t *testing.T) {
	b := NewBoard(whiteboard.NewScene())
	b.ai.errorOpen = true
	b.ai.errorTitle = "运行失败"
	b.ai.errorText = "详细错误信息"
	tt := ui.NewTester(func(c *ui.Context) {
		BoardView(c, b, BoardOptions{Theme: ui.LightTheme()})
	}, 1000, 720)
	tt.Frame()
	tt.Frame()

	before, ok := tt.Find("完整错误")
	if !ok {
		t.Fatal("error dialog missing")
	}
	titleRect, ok := tt.Find("运行失败")
	if !ok {
		t.Fatal("error dialog title missing")
	}
	dragTester(tt, titleRect.X+24, titleRect.Y+titleRect.H/2, titleRect.X+70, titleRect.Y+50)
	tt.Frame()
	after, ok := tt.Find("完整错误")
	if !ok {
		t.Fatal("error dialog closed on drag")
	}
	if after.X-before.X < 35 || after.Y-before.Y < 25 {
		t.Fatalf("error dialog did not move on drag: before=%+v after=%+v", before, after)
	}

	if err := tt.Click("置顶弹窗"); err != nil {
		t.Fatalf("error dialog pin button missing: %v", err)
	}
	tt.Frame()
	tt.ClickAt(12, 12)
	tt.Frame()
	if !b.ai.errorOpen {
		t.Fatal("outside click closed pinned error dialog")
	}

	if err := tt.Click("取消置顶"); err != nil {
		t.Fatalf("error dialog unpin button missing: %v", err)
	}
	tt.Frame()
	tt.ClickAt(12, 12)
	tt.Frame()
	if b.ai.errorOpen {
		t.Fatal("outside click did not close unpinned error dialog")
	}
}
