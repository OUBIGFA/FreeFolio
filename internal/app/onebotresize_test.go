package app

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
)

func TestOneBotDividerFollowsPanelEdge(t *testing.T) {
	for _, mode := range []string{"space", "files", "top-bar"} {
		t.Run(mode, func(t *testing.T) {
			a, tt := newTestApp(t)
			if mode == "files" && !a.openSystemFile(externalFile(t, "Outside.md", "# Outside")) {
				t.Fatal("open file")
			}
			a.prefs.SidebarLeft, a.prefs.NoteListHidden = true, true
			if mode == "top-bar" {
				a.prefs.SidebarEdge = "top"
			}
			a.qa.open = true
			tt.SetSize(1280, 820)
			for _, pos := range []string{"right", "left", "top", "bottom"} {
				t.Run(pos, func(t *testing.T) {
					a.prefs.OneBotPosition = pos
					dark := pos == "left" || pos == "bottom"
					tt.SetDark(dark)
					tt.SetPreferences(ui.Preferences{ReduceMotion: dark})
					tt.Move(60, 35)
					settle(tt)
					horizontal := pos == "top" || pos == "bottom"
					label, cursor := "调整 OneBot 宽度", ui.CursorResizeEW
					if horizontal {
						label, cursor = "调整 OneBot 高度", ui.CursorResizeNS
					}
					b, ok := tt.Find(label)
					if !ok {
						t.Fatal("missing divider")
					}
					// Sample across the seam away from text, buttons and the pointer tooltip.
					x, y := b.X+b.W/2, b.Y+b.H/2
					dx, dy, span := float32(1), float32(0), b.W
					if horizontal {
						dx, dy, span = 0, 1, b.H
						x = b.X + 40
					}
					sample := func() [10]color.RGBA {
						img := tt.Image()
						var pixels [10]color.RGBA
						for i := range pixels {
							n := float32(i - len(pixels)/2)
							pixels[i] = img.RGBAAt(int(x+n*dx), int(y+n*dy))
						}
						return pixels
					}
					rest := sample()
					first := 5
					if (mode == "files" && (pos == "left" || pos == "top")) || (mode != "files" && (pos == "right" || pos == "bottom" || pos == "top" && mode != "top-bar")) {
						first -= workspaceGutter
					}
					if span != 8 {
						t.Fatalf("unexpected hit target: %v", b)
					}
					for i, pixel := range rest {
						if i < first && pixel != rest[0] || i >= first+workspaceGutter && pixel != rest[len(rest)-1] ||
							i >= first && i < first+workspaceGutter && (pixel != rest[first] || pixel == rest[0] || pixel == rest[len(rest)-1]) {
							t.Fatalf("expected a single gutter at %v: %v", b, rest)
						}
					}
					offset := float32(first-5) + float32(workspaceGutter)/2
					x, y = x+dx*offset, y+dy*offset
					tt.Move(x, y)
					tt.Frame()
					tt.Advance(resizeGripFade)
					tt.Frame()
					x, y = x-dx*offset, y-dy*offset
					hover := sample()
					if tt.Cursor() != cursor || hover[first] == rest[first] {
						t.Fatalf("divider did not highlight under pointer: %v -> %v", rest, hover)
					}
					for i := range workspaceGutter {
						if hover[first+i] != hover[first] {
							t.Fatalf("partial hover: %v", hover)
						}
					}
					copy(hover[first:first+workspaceGutter], rest[first:first+workspaceGutter])
					if hover != rest {
						t.Fatalf("hover painted outside the gutter: %v -> %v", rest, hover)
					}
					tt.Press(x, y)
					tt.Move(x+24*dx, y+24*dy)
					tt.Frame()
					moved, ok := tt.Find(label)
					if !ok || moved.X != b.X+24*dx || moved.Y != b.Y+24*dy {
						t.Fatalf("drag lagged the pointer: %v -> %v", b, moved)
					}
					tt.Release(x+24*dx, y+24*dy)
					settle(tt)
				})
			}
		})
	}
}

func TestOneBotModelListResize(t *testing.T) {
	a, tt := newTestApp(t)
	setupOneBot(a, "")
	conn := a.prefs.AI.Current()
	for n := range 40 {
		conn.Models = append(conn.Models, agent.ModelInfo{ID: fmt.Sprintf("model-%02d", n)})
	}
	a.openSettings(tabAI)
	settle(tt)
	tt.Scroll(250, 400, 0, 2000)
	settle(tt)
	shot := func(name string) {
		if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
			savePNG(t, filepath.Join(dir, name+".png"), tt)
		}
	}
	shot("model-list")
	find := func(label string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q", label)
		}
		return r
	}
	before := find("模型列表")
	corner := find("调整模型列表大小")
	if before.H < 10*36 || corner.Y < before.Y+before.H || corner.X+corner.W > before.X+before.W || corner.Y+corner.H > find("手动添加模型").Y {
		t.Fatalf("list %+v, handle %+v", before, corner)
	}
	x, y := corner.X+corner.W/2, corner.Y+corner.H/2
	tt.Press(x, y)
	tt.Move(x-56, y+24)
	tt.Frame()
	tt.Move(x-112, y+48)
	tt.Frame()
	during := find("模型列表")
	tt.Release(x-112, y+48)
	settle(tt)
	after := find("模型列表")
	if after.W != before.W-112 || abs32(after.H-before.H-48) > 0.01 || during != after {
		t.Fatalf("before %+v, dragging %+v, after %+v", before, during, after)
	}
	shot("model-list-resized")
	saved, err := a.prefStore.Load()
	if err != nil {
		t.Fatal(err)
	}
	if saved.OneBotModelListWidth != after.W || abs32(saved.OneBotModelListHeight-after.H) > 0.01 {
		t.Fatalf("saved %v x %v, visible %+v", saved.OneBotModelListWidth, saved.OneBotModelListHeight, after)
	}
	if selected := saved.AI.Current(); selected == nil || selected.Model != "test-model" || !saved.AI.CurrentModelValid() {
		t.Fatal("resizing changed the selected model")
	}
	a.prefs = saved
	tt.SetSize(720, 480)
	settle(tt)
	tt.Scroll(190, 360, 0, 2000)
	settle(tt)
	shot("model-list-clamped")
	narrow, grip := find("模型列表"), find("调整模型列表大小")
	if narrow.H >= after.H || narrow.W >= after.W || grip.W < 20 || grip.X+grip.W != narrow.X+narrow.W || grip.Y < narrow.Y+narrow.H-0.01 {
		t.Fatalf("narrow list %+v, handle %+v", narrow, grip)
	}
	tt.SetSize(1200, 760)
	settle(tt)
	tt.Scroll(250, 400, 0, 2000)
	settle(tt)
	if r := find("模型列表"); r.W != after.W || abs32(r.H-after.H) > 0.01 {
		t.Fatalf("resizing the window overwrote the preference: %+v", r)
	}
	if err := tt.Click("调整模型列表大小"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyUp)
	settle(tt)
	if r := find("模型列表"); r.H >= after.H || r.W != after.W {
		t.Fatalf("keyboard resize %+v", r)
	}
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if r := find("模型列表"); r.W != before.W || abs32(r.H-before.H) > 0.01 {
		t.Fatalf("reset %+v", r)
	}
	corner = find("调整模型列表大小")
	x, y = before.X+before.W/2, corner.Y+corner.H/2
	tt.Press(x, y)
	tt.Move(x+30, y-72)
	tt.Frame()
	tt.Release(x+30, y-72)
	settle(tt)
	if r := find("模型列表"); abs32(r.H-before.H+72) > 0.01 || r.W != before.W {
		t.Fatalf("bottom edge should resize only the height: %+v", r)
	}
	corner = find("调整模型列表大小")
	x, y = corner.X+corner.W/2, corner.Y+corner.H/2
	for range 2 {
		tt.Press(x, y)
		tt.Frame()
		tt.Release(x, y)
		tt.Frame()
	}
	settle(tt)
	saved, err = a.prefStore.Load()
	if err != nil || saved.OneBotModelListWidth != 0 || saved.OneBotModelListHeight != 0 {
		t.Fatalf("double-click did not save automatic sizing: %v", err)
	}
	tt.Scroll(before.X+100, before.Y+80, 0, 2000)
	settle(tt)
	last, grip := find("模型能力：model-39"), find("调整模型列表大小")
	if last.H <= 0 || last.Y+last.H > grip.Y || last.X+last.W > before.X+before.W-scrollbarGutter {
		t.Fatalf("last row action %+v, resize corner %+v", last, grip)
	}
	shot("model-list-end")
	a.qa.modelSearch = "model-01"
	settle(tt)
	if r := find("模型列表"); r.H > 64 || r.H < 36 {
		t.Fatalf("single result %+v", r)
	}
	a.qa.modelSearch = "no matches"
	settle(tt)
	if _, ok := tt.Find("调整模型列表大小"); ok || !tt.HasText("没有匹配的模型") {
		t.Fatal("empty results should show only the empty state")
	}
}

func TestOneBotModelListNarrowSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to render OneBot models")
	defer i18n.SetLanguage("zh-Hans")
	a, tt := newTestApp(t)
	setupOneBot(a, "")
	conn := a.prefs.AI.Current()
	for n := range 32 {
		conn.Models = append(conn.Models, agent.ModelInfo{ID: fmt.Sprintf("example/long-model-name-for-a-narrow-settings-page-%02d", n)})
	}
	a.prefs.Language = "en"
	a.applyLanguage()
	tt.SetSize(640, 520)
	tt.SetDark(true)
	a.openSettings(tabAI)
	settle(tt)
	tt.Scroll(16, 350, 0, 2000)
	settle(tt)
	savePNG(t, filepath.Join(dir, "model-list-en-dark.png"), tt)
}

func TestOneBotOpensBesideWhiteboardWithoutResizeAnimation(t *testing.T) {
	for _, files := range []bool{false, true} {
		t.Run(map[bool]string{false: "space", true: "files"}[files], func(t *testing.T) {
			a, tt := newTestApp(t)
			if files {
				if !a.openSystemFile(externalFile(t, "Board.excalidraw", `{"type":"excalidraw","version":2,"elements":[],"files":{}}`)) {
					t.Fatal("open board")
				}
			} else {
				a.newWhiteboard("")
			}
			settle(tt)
			b := a.doc.board
			zoom, x, y := b.Zoom, b.PanX, b.PanY
			a.qa.toggleQA()
			tt.Frame()
			if a.qa.shown < 200 || a.qa.resizing {
				t.Fatalf("whiteboard stayed in the panel resize animation: width %v", a.qa.shown)
			}
			if b.Zoom != zoom || b.PanX != x || b.PanY != y {
				t.Fatal("opening OneBot moved the whiteboard viewport")
			}
			a.qa.toggleQA()
			tt.Frame()
			if a.qa.shown != 0 {
				t.Fatal("whiteboard kept animating after closing OneBot")
			}
		})
	}
}

func TestOneBotResizeDragPersistsAndKeepsDraft(t *testing.T) {
	for _, left := range []bool{false, true} {
		t.Run(map[bool]string{false: "sidebar-right", true: "sidebar-left"}[left], func(t *testing.T) {
			a, tt := newTestApp(t)
			a.prefs.SidebarLeft = left
			a.qa.open = true
			a.qa.input = "keep my draft"
			tt.SetSize(1400, 850)
			settle(tt)
			edge, ok := tt.Find("调整 OneBot 宽度")
			if !ok {
				t.Fatal("missing divider")
			}
			x, y := edge.X+edge.W/2, edge.Y+edge.H/2
			tt.Press(x, y)
			tt.Move(x-50, y)
			tt.Frame()
			tt.Move(x-100, y)
			tt.Frame()
			tt.Release(x-100, y)
			settle(tt)
			if a.prefs.OneBotWidth != qaWidth+100 || a.qa.shown != qaWidth+100 {
				t.Fatalf("width %v shown %v", a.prefs.OneBotWidth, a.qa.shown)
			}
			p, err := a.prefStore.Load()
			if err != nil || p.OneBotWidth != qaWidth+100 {
				t.Fatal("width was not saved", p, err)
			}
			if a.qa.input != "keep my draft" {
				t.Fatal("resizing lost the draft")
			}
			a.qa.open = false
			settle(tt)
			a.qa.open = true
			settle(tt)
			if a.qa.shown != qaWidth+100 {
				t.Fatal("reopening lost width")
			}
		})
	}
}

func TestOneBotResizeKeyboardResetAndWindowBounds(t *testing.T) {
	a, tt := newTestApp(t)
	a.qa.open = true
	tt.SetSize(1400, 850)
	settle(tt)
	if err := tt.Click("调整 OneBot 宽度"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyLeft)
	settle(tt)
	if a.qa.shown != qaWidth+10 {
		t.Fatal("keyboard resize", a.qa.shown)
	}
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if a.prefs.OneBotWidth != 0 || a.qa.shown != qaWidth {
		t.Fatal("default width not restored")
	}
	a.prefs.OneBotWidth = 800
	tt.SetSize(760, 620)
	settle(tt)
	docked := float32(0)
	if !a.folded() {
		docked = a.sidebarW()
	}
	if a.qa.shown > a.winW-docked-200 {
		t.Fatal("document squeezed out", a.qa.shown, a.winW, a.sidebarW())
	}
	if a.prefs.OneBotWidth != 800 {
		t.Fatal("temporary window constraint overwrote preferred width")
	}
	tt.SetSize(1600, 900)
	settle(tt)
	if a.qa.shown != 800 {
		t.Fatal("wide window did not restore preferred width", a.qa.shown)
	}
}

func TestOneBotDividerDoubleClickRestoresDefault(t *testing.T) {
	a, tt := newTestApp(t)
	a.qa.open = true
	a.prefs.OneBotWidth = 520
	tt.SetSize(1400, 850)
	settle(tt)
	edge, ok := tt.Find("调整 OneBot 宽度")
	if !ok {
		t.Fatal("missing divider")
	}
	x, y := edge.X+edge.W/2, edge.Y+edge.H/2
	for range 2 {
		tt.Press(x, y)
		tt.Frame()
		tt.Release(x, y)
		tt.Frame()
	}
	settle(tt)
	if a.prefs.OneBotWidth != 0 || a.qa.shown != qaWidth {
		t.Fatal("double-click did not restore default width")
	}
}

// The conversation follows the panel's width in the frame it changes: a
// slide chasing each new width trails behind the pointer.
func TestOneBotConversationFollowsResizeAtOnce(t *testing.T) {
	a, tt := qaApp(t, &scripted{steps: []func(agent.Request) agent.Message{reply("好的")}})
	a.qa.open = true
	tt.SetSize(1400, 850)
	settle(tt)
	question := strings.Repeat("请把这段话整理成更短的说明", 12)
	a.qa.ask(a.state.ActiveSpace().ID, question, nil)
	settle(tt)
	edge, ok := tt.Find("调整 OneBot 宽度")
	if !ok {
		t.Fatal("missing divider")
	}
	x, y := edge.X+edge.W/2, edge.Y+edge.H/2
	before, _ := tt.Find(question)
	tt.Press(x, y)
	tt.Move(x-120, y)
	tt.Frame()
	tt.Frame()
	during, ok := tt.Find(question)
	tt.Release(x-120, y)
	settle(tt)
	after, _ := tt.Find(question)
	if !ok || during != after || during == before {
		t.Fatalf("question lagged the drag: before %+v during %+v after %+v", before, during, after)
	}
	a.prefs.OneBotWidth = 900
	settle(tt)
	tt.SetSize(1000, 850)
	tt.Frame()
	docked := float32(0)
	if !a.folded() {
		docked = a.sidebarW()
	}
	if want := a.qa.oneBotWidth(docked); a.qa.shown != want {
		t.Fatalf("panel slid after the window resized: shown %v want %v", a.qa.shown, want)
	}
}
