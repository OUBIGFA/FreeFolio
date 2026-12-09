package editor

import (
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func TestBoardClearExecutesDirectlyWithUndo(t *testing.T) {
	scene := whiteboard.NewScene()
	el := whiteboard.NewElement("rectangle", 10, 10, 120, 80)
	scene.Elements = append(scene.Elements, el)
	board := NewBoard(scene)

	var undoTitle string
	var undoFn func()
	opts := BoardOptions{
		OfferUndo: func(title, _ string, undo func()) {
			undoTitle = title
			undoFn = undo
		},
	}

	board.RunAction("clear", opts)
	if board.panel == "clear" {
		t.Fatal("clear should execute immediately instead of opening a confirmation panel")
	}
	if len(board.Scene.Elements) != 0 {
		t.Fatalf("expected board to be cleared immediately, got %d elements", len(board.Scene.Elements))
	}
	if undoTitle != "已清空白板" || undoFn == nil {
		t.Fatalf("expected undo toast callback, got title=%q fn=%v", undoTitle, undoFn != nil)
	}

	undoFn()
	if len(board.Scene.Elements) != 1 || board.Scene.Elements[0].ID != el.ID {
		t.Fatalf("undo did not restore cleared element: %+v", board.Scene.Elements)
	}
}
