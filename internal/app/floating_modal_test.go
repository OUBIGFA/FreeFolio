package app

import (
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
)

func dragAppTester(tt *ui.Tester, x0, y0, x1, y1 float32) {
	tt.Press(x0, y0)
	tt.Frame()
	tt.Move(x1, y1)
	tt.Frame()
	tt.Release(x1, y1)
	tt.Frame()
}

func TestAppFloatingModalsDragPinAndOutsideDismiss(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1200, 820)
	tt.Frame()

	// 1. Standard modalHeader modal (workflow entries).
	a.workflows.open = true
	tt.Frame()
	tt.Frame()

	titleRect, ok := tt.Find("自定义常用入口")
	if !ok {
		t.Fatal("workflow entries modal did not open")
	}
	dragAppTester(tt, titleRect.X+24, titleRect.Y+titleRect.H/2, titleRect.X+90, titleRect.Y+60)
	tt.Frame()
	movedRect, ok := tt.Find("自定义常用入口")
	if !ok {
		t.Fatal("workflow entries modal closed during drag")
	}
	if movedRect.X-titleRect.X < 45 || movedRect.Y-titleRect.Y < 30 {
		t.Fatalf("workflow entries modal did not move on drag: before=%+v after=%+v", titleRect, movedRect)
	}

	// Pin keeps modal open on outside click and still allows dragging.
	if err := tt.Click("置顶弹窗"); err != nil {
		t.Fatalf("pin button missing on modal: %v", err)
	}
	tt.Frame()
	tt.ClickAt(16, 16)
	tt.Frame()
	if !a.workflows.open {
		t.Fatal("outside click closed pinned modal")
	}
	beforePinnedDrag, _ := tt.Find("自定义常用入口")
	dragAppTester(tt, beforePinnedDrag.X+24, beforePinnedDrag.Y+beforePinnedDrag.H/2, beforePinnedDrag.X-50, beforePinnedDrag.Y+40)
	tt.Frame()
	afterPinnedDrag, _ := tt.Find("自定义常用入口")
	if beforePinnedDrag.X-afterPinnedDrag.X < 25 || afterPinnedDrag.Y-beforePinnedDrag.Y < 20 {
		t.Fatalf("pinned modal did not move on drag: before=%+v after=%+v", beforePinnedDrag, afterPinnedDrag)
	}

	// Unpin restores outside-click dismiss and resets drag state on reopen.
	if err := tt.Click("取消置顶"); err != nil {
		t.Fatalf("unpin button missing on modal: %v", err)
	}
	tt.Frame()
	tt.ClickAt(16, 16)
	tt.Frame()
	if a.workflows.open {
		t.Fatal("outside click did not close unpinned modal")
	}
	if a.workflows.popup.dx != 0 || a.workflows.popup.dy != 0 || a.workflows.popup.pinned {
		t.Fatalf("closed modal did not reset floating state: %+v", a.workflows.popup)
	}

	// 2. Document sync status modal.
	a.docSync.open = true
	a.docSync.forDoc = a.doc
	tt.Frame()
	tt.Frame()
	var syncTitle ui.Rect
	for _, info := range tt.AccessAll() {
		if info.Name == "同步状态" && info.Bounds.Y > 60 {
			syncTitle = info.Bounds
			break
		}
	}
	if syncTitle.W == 0 {
		t.Fatal("document sync status modal missing")
	}
	dragAppTester(tt, syncTitle.X+16, syncTitle.Y+syncTitle.H/2, syncTitle.X+70, syncTitle.Y+50)
	tt.Frame()
	var syncMoved ui.Rect
	for _, info := range tt.AccessAll() {
		if info.Name == "同步状态" && info.Bounds.Y > 60 {
			syncMoved = info.Bounds
			break
		}
	}
	if syncMoved.W == 0 || syncMoved.X-syncTitle.X < 35 || syncMoved.Y-syncTitle.Y < 25 {
		t.Fatalf("document sync status modal did not move on drag: before=%+v after=%+v", syncTitle, syncMoved)
	}
	if err := tt.Click("置顶弹窗"); err != nil {
		t.Fatalf("document sync status pin button missing: %v", err)
	}
	tt.Frame()
	tt.ClickAt(16, 16)
	tt.Frame()
	if !a.docSync.open {
		t.Fatal("outside click closed pinned document sync status modal")
	}
	if err := tt.Click("取消置顶"); err != nil {
		t.Fatalf("document sync status unpin button missing: %v", err)
	}
	tt.Frame()
	tt.ClickAt(16, 16)
	tt.Frame()
	if a.docSync.open {
		t.Fatal("outside click did not close unpinned document sync status modal")
	}

	// 3. Command palette pin & outside dismiss.
	a.openPalette()
	tt.Frame()
	tt.Frame()
	if err := tt.Click("置顶弹窗"); err != nil {
		t.Fatalf("palette pin button missing: %v", err)
	}
	tt.Frame()
	tt.ClickAt(16, 16)
	tt.Frame()
	if !a.palette.open {
		t.Fatal("outside click closed pinned palette")
	}
	if err := tt.Click("取消置顶"); err != nil {
		t.Fatalf("palette unpin button missing: %v", err)
	}
	tt.Frame()
	tt.ClickAt(16, 16)
	tt.Frame()
	if a.palette.open {
		t.Fatal("outside click did not close unpinned palette")
	}

	// 4. Two modals open simultaneously in the same frame must not collide on overlay keys.
	a.workflows.open = true
	a.workflows.popup.pinned = true
	a.docSync.open = true
	a.docSync.forDoc = a.doc
	tt.Frame()
	if !a.workflows.open || !a.docSync.open {
		t.Fatalf("two simultaneous modals did not stay open: workflows=%v docSync=%v", a.workflows.open, a.docSync.open)
	}
	a.workflows.open = false
	a.docSync.open = false
	tt.Frame()
}
