package editor

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func TestAISidebarWiderAndGroupsShareLeftEdge(t *testing.T) {
	b := NewBoard(nil)
	o := BoardOptions{AI: &BoardAI{Presets: func() []BoardAIPreset {
		return []BoardAIPreset{{Role: whiteboard.AIImage, Model: BoardAIModel{Model: "z-detail", Name: "Z-Image Detailer", BaseModel: "z-image-turbo-int8"}}}
	}}}
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1000, 2600)
	tt.Frame()
	b.ai.bar = true
	tt.Frame()
	found := false
	for _, panel := range tt.AccessAll() {
		if panel.Name == "AI 节点" && panel.Role == ui.RoleGroup {
			found = true
			if panel.Bounds.W < 330 {
				t.Fatal("sidebar too narrow")
			}
		}
	}
	if !found {
		t.Fatal("sidebar missing")
	}
	// Two-column compact node tiles: first-column tiles align with the left
	// edge and every tile keeps generous width without single-column sprawl.
	var leftX float32 = -1
	for _, name := range []string{"文字节点", "文本生成", "生成图像", "图片扩图", "Z-Image Detailer", "头脑风暴"} {
		item, ok := tt.Access(name)
		if !ok {
			t.Fatalf("missing sidebar item %s", name)
		}
		if leftX < 0 {
			leftX = item.Bounds.X
		}
		if item.Bounds.X != leftX || item.Bounds.W < 140 {
			t.Fatalf("first-column tile not aligned: %s %+v (want x=%v)", name, item.Bounds, leftX)
		}
	}
}

func TestAISidebarCategoryColorsAreDistinct(t *testing.T) {
	for _, dark := range []bool{false, true} {
		seen := map[ui.Color]string{}
		for _, tone := range []string{"input", "text", "image", "compose", "process", "model", "video", "audio", "template"} {
			c := aiCategoryColor(tone, dark)
			if prev, dup := seen[c]; dup {
				t.Fatalf("dark=%v: tones %q and %q share color %v", dark, prev, tone, c)
			}
			seen[c] = tone
		}
	}
}

func TestAIPromptNodeStaysEditableAtLowZoom(t *testing.T) {
	b := NewBoard(nil)
	o := BoardOptions{AI: &BoardAI{}}
	id := b.AddAINode(whiteboard.AIPrompt, whiteboard.Point{200, 200}, o)
	b.selectIDs(nil)
	b.Zoom, b.PanX, b.PanY = 0.2, 100, 100
	b.fitted = true
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1200, 800)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("编辑文字节点"); err != nil {
		t.Fatalf("prompt node not clickable at 20%% zoom: %v", err)
	}
	tt.Frame()
	tt.Frame()
	r, ok := tt.Find("文字内容")
	if !ok {
		t.Fatal("expected prompt text area to appear at 20% zoom after click")
	}
	if r.W < 240 || r.H < 100 {
		t.Fatalf("expected readable 1:1 prompt text area at 20%% zoom, got %+v", r)
	}
	tt.Type("hello low zoom")
	tt.Frame()
	n := b.aiNode(b.Scene.ElementByID(id))
	if n == nil || n.Instruction != "hello low zoom" {
		t.Fatalf("prompt text not updated at low zoom: %+v", n)
	}
}

func TestAICatalogIncludesFramingAndUtilityNodes(t *testing.T) {
	b := NewBoard(nil)
	items, _, _ := b.aiBarCatalog(BoardOptions{AI: &BoardAI{}})
	groups := map[string]bool{}
	labels := map[string]bool{}
	for _, it := range items {
		groups[it.group] = true
		labels[it.label] = true
	}
	for _, want := range []string{"图片扩图", "修改比例", "图片裁剪", "调整尺寸", "调色滤镜", "拼图合成", "提示词优化"} {
		if !labels[want] {
			t.Fatalf("catalog missing node %q", want)
		}
	}
	for _, want := range []string{"输入", "文本", "图像", "构图与尺寸", "图片处理", "ComfyUI 模型", "视频", "模板"} {
		if !groups[want] {
			t.Fatalf("catalog missing group %q", want)
		}
	}
}

func TestAISidebarAndLowZoomPromptSnapshot(t *testing.T) {
	dir := os.Getenv("FREEFOLIO_SNAPSHOT")
	if dir == "" {
		t.Skip("set FREEFOLIO_SNAPSHOT to inspect AI sidebar and low-zoom prompt")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		dark bool
	}{
		{"ai-sidebar-light.png", false},
		{"ai-sidebar-dark.png", true},
	} {
		th := ui.LightTheme()
		if tc.dark {
			th = ui.DarkTheme()
		}
		b := NewBoard(nil)
		o := BoardOptions{
			Theme: th,
			AI: &BoardAI{Presets: func() []BoardAIPreset {
				return []BoardAIPreset{{Role: whiteboard.AIImage, Model: BoardAIModel{Model: "z-detail", Name: "Z-Image Detailer", BaseModel: "z-image-turbo-int8"}}}
			}},
		}
		id := b.AddAINode(whiteboard.AIPrompt, whiteboard.Point{500, 320}, o)
		b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Instruction = "25% 缩放下依然可以清晰输入和修改提示词" })
		b.selectIDs([]string{id})
		b.Zoom, b.PanX, b.PanY = 0.25, 300, 120
		b.fitted = true
		b.ai.bar = true
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(th)
			BoardView(c, b, o)
		}, 1280, 960)
		tt.Frame()
		tt.Frame()
		file, err := os.Create(filepath.Join(dir, tc.name))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(file, tt.Image())
		_ = file.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
}
