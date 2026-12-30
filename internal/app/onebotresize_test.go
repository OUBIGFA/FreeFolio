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
	edge, ok := tt.Find("调整 OneBot 宽度")
	if !ok {
		t.Fatal("missing divider in narrow window")
	}
	x, y := edge.X+edge.W/2, edge.Y+edge.H/2
	tt.Press(x, y)
	tt.Frame()
	tt.Move(x, y+12)
	tt.Release(x, y+12)
	settle(tt)
	if a.prefs.OneBotWidth != 800 {
		t.Fatal("moving along the divider saved the temporarily constrained width")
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

func TestOneBotEmptyHeaderBindsNoticeAbovePresets(t *testing.T) {
	for _, tc := range []struct {
		name      string
		fileMode  bool
		title     string
		firstItem string
	}{
		{name: "space", title: "向「Personal」提问", firstItem: qaExamples[0]},
		{name: "files", fileMode: true, title: "向打开的文件提问", firstItem: fileQAExamples[0]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			setupOneBot(a, "key")
			if tc.fileMode {
				if !a.openSystemFile(externalFile(t, "Outside.md", "# Outside")) {
					t.Fatal("open file")
				}
			} else {
				a.showSpaceHome()
			}
			a.qa.toggleQA()
			settle(tt)

			title, ok := tt.Find(tc.title)
			if !ok {
				t.Fatalf("missing title %q: %v", tc.title, tt.Texts())
			}
			notice, ok := tt.Find("提问时，读到的文档片段会发送给你设置的模型服务")
			if !ok {
				t.Fatal("missing privacy notice")
			}
			preset, ok := tt.Find(tc.firstItem)
			if !ok {
				t.Fatalf("missing preset %q", tc.firstItem)
			}
			titleToNotice := notice.Y - (title.Y + title.H)
			noticeToPreset := preset.Y - (notice.Y + notice.H)
			if titleToNotice < 4 || titleToNotice > 16 {
				t.Fatalf("notice is not tightly bound under title: gap=%.1f title=%+v notice=%+v", titleToNotice, title, notice)
			}
			if noticeToPreset < 40 || noticeToPreset < titleToNotice*3 {
				t.Fatalf("header group is not well separated from presets: titleToNotice=%.1f noticeToPreset=%.1f notice=%+v preset=%+v", titleToNotice, noticeToPreset, notice, preset)
			}
		})
	}
}

func TestOneBotComposerGripOnTopEdge(t *testing.T) {
	for _, pos := range []string{"right", "left", "top", "bottom"} {
		t.Run(pos, func(t *testing.T) {
			a, tt := newTestApp(t)
			setupOneBot(a, "key")
			a.prefs.OneBotPosition = pos
			a.prefs.OneBotWidth = 380
			a.qa.open = true
			a.qa.input = "未发送"
			tt.SetSize(1280, 850)
			tt.SetDark(pos == "left" || pos == "bottom")
			settle(tt)

			// Only the middle of the straight border should change on hover.
			checkGrip := func(visible bool) ui.Rect {
				t.Helper()
				r, ok := tt.Find("调整输入框高度")
				if !ok || r.H != 12 {
					t.Fatalf("unexpected resize area: %+v", r)
				}
				img := tt.Image()
				x, y := int(r.X+r.W/2), int(r.Y+r.H/2)
				for _, dx := range []int{-20, -16, 0, 16, 20} {
					want := visible && dx >= -16 && dx <= 16
					if marked := img.RGBAAt(x+dx, y) != img.RGBAAt(x+32, y); marked != want {
						t.Fatalf("grip at %+v, offset %d: marked=%v, want %v", r, dx, marked, want)
					}
				}
				return r
			}
			r := checkGrip(false)
			field, ok := tt.Find("问题")
			if !ok || abs32(field.Y-(r.Y+r.H/2)-11) > 0.1 {
				t.Fatalf("grip is not centered on the top border: %+v, input %+v", r, field)
			}
			x, y := r.X+20, r.Y+r.H/2
			tt.Move(x, y)
			tt.Frame()
			checkGrip(true)
			if hovered, _ := tt.Find("问题"); hovered != field || tt.Cursor() != ui.CursorResizeNS {
				t.Fatalf("hover moved input or missed top edge: %+v -> %+v, cursor %v", field, hovered, tt.Cursor())
			}
			tt.Move(x, y-8)
			tt.Frame()
			checkGrip(false)

			// Keep the mark while dragging, even outside the width of the card.
			tt.Press(x, y)
			tt.Move(r.X-12, y-32)
			tt.Frame()
			moved := checkGrip(true)
			if abs32(moved.Y-r.Y+32) > 1 {
				t.Fatalf("grip did not follow the pointer: %+v -> %+v", r, moved)
			}
			tt.Release(r.X-12, y-32)
			tt.Frame()
			checkGrip(false)
			if a.qa.input != "未发送" {
				t.Fatalf("drag changed draft: %q", a.qa.input)
			}
		})
	}
}

func TestOneBotComposerTopDragResizePersistsAndResets(t *testing.T) {
	a, tt := newTestApp(t)
	setupOneBot(a, "key")
	tt.SetSize(1280, 850)
	a.qa.open = true
	settle(tt)

	grip, ok := tt.AccessByRole(ui.RoleSplitter, "调整输入框高度")
	if !ok {
		t.Fatal("missing composer top resize grip")
	}
	fieldBefore, ok := tt.Find("问题")
	if !ok {
		t.Fatal("missing composer input field")
	}
	gx, gy := grip.Bounds.X+grip.Bounds.W/2, grip.Bounds.Y+grip.Bounds.H/2
	tt.Move(gx, gy)

	// A plain click without dragging keeps automatic sizing untouched.
	tt.Press(gx, gy)
	tt.Frame()
	tt.Release(gx, gy)
	settle(tt)
	if a.prefs.OneBotComposerHeight != 0 {
		t.Fatalf("plain click locked composer height to %v", a.prefs.OneBotComposerHeight)
	}

	// Drag upward by 120 DIP: field grows immediately on the drag frame and persists on release.
	const dragDelta = float32(120)
	tt.Press(gx, gy)
	tt.Move(gx, gy-dragDelta)
	tt.Frame()
	during, ok := tt.Find("问题")
	if !ok || abs32((during.H-fieldBefore.H)-dragDelta) > 2 {
		t.Fatalf("composer did not follow upward drag in the same frame: before=%v during=%v", fieldBefore.H, during.H)
	}
	tt.Release(gx, gy-dragDelta)
	settle(tt)
	wantH := fieldBefore.H + dragDelta
	if abs32(a.prefs.OneBotComposerHeight-wantH) > 2 {
		t.Fatalf("saved pref height=%v want ~%v", a.prefs.OneBotComposerHeight, wantH)
	}
	saved, err := a.prefStore.Load()
	if err != nil || abs32(saved.OneBotComposerHeight-a.prefs.OneBotComposerHeight) > 0.01 {
		t.Fatalf("prefs.json did not persist OneBotComposerHeight: saved=%+v err=%v", saved, err)
	}

	// Drag downward by 60 DIP: field shrinks immediately and persists the smaller height.
	grip, _ = tt.AccessByRole(ui.RoleSplitter, "调整输入框高度")
	gx, gy = grip.Bounds.X+grip.Bounds.W/2, grip.Bounds.Y+grip.Bounds.H/2
	beforeDown := a.prefs.OneBotComposerHeight
	tt.Press(gx, gy)
	tt.Move(gx, gy+60)
	tt.Frame()
	duringDown, _ := tt.Find("问题")
	if abs32(duringDown.H-(beforeDown-60)) > 2 {
		t.Fatalf("composer did not follow downward drag: before=%v during=%v", beforeDown, duringDown.H)
	}
	tt.Release(gx, gy+60)
	settle(tt)
	if abs32(a.prefs.OneBotComposerHeight-(beforeDown-60)) > 2 {
		t.Fatalf("downward drag did not persist: %v want ~%v", a.prefs.OneBotComposerHeight, beforeDown-60)
	}

	// Drag back up so the subsequent shrink-clamp test exercises clamping.
	grip, _ = tt.AccessByRole(ui.RoleSplitter, "调整输入框高度")
	gx, gy = grip.Bounds.X+grip.Bounds.W/2, grip.Bounds.Y+grip.Bounds.H/2
	tt.Press(gx, gy)
	tt.Move(gx, gy-80)
	tt.Frame()
	tt.Release(gx, gy-80)
	settle(tt)

	// A fresh app instance loaded from the same config remembers the height.
	reopened, err := New(a.cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reopened.waitNavigationSave)
	t.Cleanup(reopened.waitPrefsSave)
	reopened.tour = tour{}
	reopened.qa.open = true
	rtt := ui.NewTester(reopened.View, 1280, 850)
	settle(rtt)
	restored, ok := rtt.Find("问题")
	if !ok || abs32(restored.H-a.prefs.OneBotComposerHeight) > 1 {
		t.Fatalf("reopened app did not restore composer height: got %v want %v", restored.H, a.prefs.OneBotComposerHeight)
	}

	// Shrinking the window clamps the rendered height without overwriting the saved preference.
	savedBeforeShrink := a.prefs.OneBotComposerHeight
	tt.SetSize(1280, 360)
	settle(tt)
	clamped, ok := tt.Find("问题")
	send, sendOK := tt.Find("发送 (Enter)")
	if !ok || !sendOK || clamped.H >= savedBeforeShrink || send.Y+send.H > 360 {
		t.Fatalf("small window did not clamp composer cleanly: clamped=%+v send=%+v saved=%v", clamped, send, savedBeforeShrink)
	}
	if a.prefs.OneBotComposerHeight != savedBeforeShrink {
		t.Fatalf("window shrink overwrote saved preference: %v -> %v", savedBeforeShrink, a.prefs.OneBotComposerHeight)
	}
	tt.SetSize(1280, 850)
	settle(tt)
	restoredAfterGrow, _ := tt.Find("问题")
	if abs32(restoredAfterGrow.H-savedBeforeShrink) > 1 {
		t.Fatalf("restoring window size did not restore composer height: %v want %v", restoredAfterGrow.H, savedBeforeShrink)
	}

	// Keyboard Up/Down fine-tunes and persists; Enter resets to automatic height.
	grip, _ = tt.AccessByRole(ui.RoleSplitter, "调整输入框高度")
	tt.ClickAt(grip.Bounds.X+grip.Bounds.W/2, grip.Bounds.Y+grip.Bounds.H/2)
	tt.Frame()
	beforeKey := a.prefs.OneBotComposerHeight
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if abs32(a.prefs.OneBotComposerHeight-(beforeKey+oneBotComposerKeyStep)) > 0.5 {
		t.Fatalf("KeyUp did not step height: %v -> %v", beforeKey, a.prefs.OneBotComposerHeight)
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if abs32(a.prefs.OneBotComposerHeight-beforeKey) > 0.5 {
		t.Fatalf("KeyDown did not step height back: %v -> %v", beforeKey, a.prefs.OneBotComposerHeight)
	}

	// Double-click resets to automatic 1-to-6-line sizing and persists zero.
	grip, _ = tt.AccessByRole(ui.RoleSplitter, "调整输入框高度")
	dx, dy := grip.Bounds.X+grip.Bounds.W/2, grip.Bounds.Y+grip.Bounds.H/2
	for range 2 {
		tt.Press(dx, dy)
		tt.Frame()
		tt.Release(dx, dy)
		tt.Frame()
	}
	settle(tt)
	if a.prefs.OneBotComposerHeight != 0 {
		t.Fatalf("double-click did not reset OneBotComposerHeight: %v", a.prefs.OneBotComposerHeight)
	}
	resetField, _ := tt.Find("问题")
	if abs32(resetField.H-fieldBefore.H) > 1 {
		t.Fatalf("reset composer did not return to default height: got %v want %v", resetField.H, fieldBefore.H)
	}
	saved, err = a.prefStore.Load()
	if err != nil || saved.OneBotComposerHeight != 0 {
		t.Fatalf("reset was not persisted: %+v err=%v", saved, err)
	}

	// Horizontal OneBot (bottom docked) clamps cleanly too.
	a.prefs.OneBotPosition = "bottom"
	a.prefs.OneBotWidth = 260
	a.prefs.OneBotComposerHeight = 400
	settle(tt)
	hField, ok := tt.Find("问题")
	hSend, sendOK := tt.Find("发送 (Enter)")
	if !ok || !sendOK || hField.H > 80 || hSend.Y+hSend.H > 850 {
		t.Fatalf("horizontal OneBot composer overflowed: field=%+v send=%+v", hField, hSend)
	}
	if a.prefs.OneBotComposerHeight != 400 {
		t.Fatalf("horizontal OneBot overwrote saved preference: %v", a.prefs.OneBotComposerHeight)
	}
}
