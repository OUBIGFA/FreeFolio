package editor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func TestAllSettingsShowsMusicControlsWithoutScrolling(t *testing.T) {
	for _, size := range [][2]int{{1200, 800}, {960, 640}, {640, 420}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			b := NewBoard(nil)
			o := (&fakeAI{}).options(t)
			tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, size[0], size[1])
			tt.Frame()
			if size[1] < 600 {
				b.Zoom = .45
			}
			id := b.AddAINode(whiteboard.AIAudio, b.viewCenter(), o)
			b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Connection = "comfyui-media"; n.Model = "ace15-turbo" })
			tt.Frame()
			tt.Frame()
			if err := tt.Click("全部设置"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			panel, ok := tt.AccessByRole(ui.RoleGroup, "节点属性")
			if !ok {
				t.Fatal("settings missing")
			}
			for _, label := range []string{"速度（BPM）", "调性", "拍号", "歌词", "采样步数", "提示词引导强度", "恢复生成细节默认值"} {
				found := false
				for _, field := range tt.AccessAll() {
					if field.Name == label {
						found = true
						if field.Bounds.Y < 0 || field.Bounds.Y+field.Bounds.H > float32(size[1])+1 || field.Bounds.X < 0 || field.Bounds.X+field.Bounds.W > float32(size[0])+1 || field.Offscreen {
							t.Fatalf("%s is clipped at %v, panel %v", label, field.Bounds, panel.Bounds)
						}
					}
				}
				if !found {
					t.Fatalf("missing %s", label)
				}
			}
			before := panel.Bounds
			tt.Scroll(before.X+20, before.Y+100, 0, 250)
			tt.Frame()
			after, _ := tt.AccessByRole(ui.RoleGroup, "节点属性")
			if before != after.Bounds {
				t.Fatal("settings scrolled")
			}
		})
	}
}

func TestRunningNodeKeepsSettingsClosed(t *testing.T) {
	for _, label := range []string{"运行节点", "连同上游运行", "强制重新运行"} {
		t.Run(label, func(t *testing.T) {
			b := NewBoard(nil)
			o := (&fakeAI{}).options(t)
			tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1200, 800)
			tt.Frame()
			id := b.AddAINode(whiteboard.AIText, b.viewCenter(), o)
			b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Instruction = "test" })
			tt.Frame()
			if err := tt.Click("全部设置"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			for range 3 {
				tt.Frame()
			}
			if b.ai.panel {
				t.Fatal("run kept settings open")
			}
			if _, ok := tt.AccessByRole(ui.RoleGroup, "节点属性"); ok {
				t.Fatal("settings reopened after generation")
			}
			if whiteboard.AINodeOf(b.Scene.ElementByID(id)).Output() == nil {
				t.Fatal("node did not run")
			}
		})
	}
}

func TestSettingsPanelFitsForEveryNodeFamily(t *testing.T) {
	for _, size := range [][2]int{{1200, 800}, {960, 640}, {640, 420}} {
		for _, tc := range []struct {
			role              whiteboard.AIRole
			connection, model string
		}{
			{whiteboard.AIAudio, "comfyui-media", "ace15-turbo"}, {whiteboard.AIAudio, "comfyui-media", "qwen3-tts"}, {whiteboard.AIVideo, "comfyui-media", "wan22-5b"},
			{whiteboard.AIImage, "comfyui-qwen-image", "qwen-image-2.1-int8"}, {whiteboard.AIImage, "provider", "gpt-image-2"}, {whiteboard.AIText, "provider", "text"},
			{whiteboard.AICutout, "comfyui-rmbg3", "rmbg3-fp8"}, {whiteboard.AIUpscale, "comfyui-seedvr2", "seedvr2-3b-int8"}, {whiteboard.AILoRA, "comfyui-zimage", "z-detail"},
			{whiteboard.AILayers, "comfyui-layers", "ming-image-layer-int8"}, {whiteboard.AILayers, "comfyui-layers", "qwen-image-layered-fp8"}, {whiteboard.AIImage, "comfyui-ming", "ming-image-0.2-int8"},
			{whiteboard.AIPrompt, "", ""}, {whiteboard.AIConcat, "", ""}, {whiteboard.AICompare, "", ""},
		} {
			t.Run(fmt.Sprintf("%s/%s/%d", tc.role, tc.model, size[0]), func(t *testing.T) {
				b := NewBoard(nil)
				o := (&fakeAI{}).options(t)
				tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, size[0], size[1])
				tt.Frame()
				b.Zoom = .4
				id := b.AddAINode(tc.role, b.viewCenter(), o)
				b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Connection = tc.connection; n.Model = tc.model })
				tt.Frame()
				tt.Frame()
				if err := tt.Click("全部设置"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				tt.Frame()
				panel, ok := tt.AccessByRole(ui.RoleGroup, "节点属性")
				if !ok {
					t.Fatal("panel missing")
				}
				r := panel.Bounds
				if r.Y < 0 || r.X < 0 || r.Y+r.H > float32(size[1])+1 || r.X+r.W > float32(size[0])+1 {
					t.Fatalf("panel exceeds viewport: %v", r)
				}
			})
		}
	}
}

func TestImageSettingsWithResultAndReferencesRemainVisible(t *testing.T) {
	b := NewBoard(nil)
	o := (&fakeAI{}).options(t)
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 960, 640)
	tt.Frame()
	b.Zoom = .4
	source := b.AddAINode(whiteboard.AIPrompt, whiteboard.Point{}, o)
	id := b.AddAINode(whiteboard.AIImage, b.viewCenter(), o)
	b.updateAINode(o, id, func(n *whiteboard.AINode) {
		n.Connection = "comfyui-qwen-image"
		n.Model = "qwen-image-2.1-int8"
		n.Connect("prompt", source)
		n.Outputs = []whiteboard.AIOutput{{Kind: "image", Path: "test.png", MIME: "image/png", Prompt: strings.Repeat("generated ", 200)}}
	})
	tt.Frame()
	tt.Frame()
	if err := tt.Click("全部设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	panel, ok := tt.AccessByRole(ui.RoleGroup, "节点属性")
	if !ok || panel.Bounds.Y+panel.Bounds.H > 641 {
		t.Fatalf("result actions overflow: %v", panel.Bounds)
	}
	for _, size := range [][2]int{{960, 640}, {640, 420}} {
		tt.SetSize(size[0], size[1])
		tt.Frame()
		if err := tt.Click("输入与结果"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		checkAISettingsBounds(t, tt, size[0], size[1])
		for _, label := range []string{"断开连接", "移除此结果", "放到白板"} {
			f, ok := tt.AccessByRole(ui.RoleButton, label)
			if !ok || f.Offscreen || f.Bounds.W < 16 {
				t.Fatalf("missing action %s: %v", label, f.Bounds)
			}
		}
		if err := tt.Click("常用设置"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		checkAISettingsBounds(t, tt, size[0], size[1])
	}
	tt.SetSize(1680, 1000)
	tt.Frame()
	tt.Frame()
	checkAISettingsBounds(t, tt, 1680, 1000)
	if tt.HasText("输入与结果") || !tt.HasText("移除此结果") || !tt.HasText("断开连接") {
		t.Fatal("roomy window should show both inputs and result alongside parameters")
	}
}

// Check the controls too: an apparently well-positioned shell can clip its
// children, including the last row on a native parameter page.
func checkAISettingsBounds(t *testing.T, tt *ui.Tester, w, h int) ui.Rect {
	t.Helper()
	p, ok := tt.AccessByRole(ui.RoleGroup, i18n.T("节点属性"))
	r := p.Bounds
	if !ok || r.X < 8 || r.Y < 8 || r.X+r.W > float32(w)-8 || r.Y+r.H > float32(h)-8 {
		t.Fatalf("settings exceed %dx%d: %v", w, h, r)
	}
	inside := false
	for _, f := range tt.AccessAll() {
		if f.Role == ui.RoleGroup && f.Name == p.Name {
			inside = true
			continue
		}
		if !inside || f.Name == "" {
			continue
		}
		a := f.Bounds
		if f.Offscreen || a.W < 4 || a.H < 4 || a.X < r.X+3 || a.Y < r.Y+3 || a.X+a.W > r.X+r.W-3 || a.Y+a.H > r.Y+r.H-3 {
			t.Fatalf("%s clipped at %v in panel %v on %dx%d", f.Name, a, r, w, h)
		}
	}
	return r
}

func TestAISettingsLongInputListKeepsSourceNamesAndActions(t *testing.T) {
	defer i18n.SetLanguage("zh-Hans")
	i18n.SetLanguage("en")
	b := NewBoard(nil)
	defer b.Close()
	o := (&fakeAI{}).options(t)
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 640, 420)
	tt.SetScale(1.5)
	tt.Frame()
	b.Zoom = .36
	source := b.AddAINode(whiteboard.AIImageInput, whiteboard.Point{}, o)
	id := b.AddAINode(whiteboard.AIImage, b.viewCenter(), o)
	b.updateAINode(o, id, func(n *whiteboard.AINode) {
		n.Connection, n.Model = "provider", "gpt-image-2"
		for i := range whiteboard.AIMaxListSlots {
			n.Connect(fmt.Sprintf("image.%d", i), source)
		}
		n.Connect("mask", source)
		n.Outputs = []whiteboard.AIOutput{{Kind: "image", Path: "a.png", MIME: "image/png"}}
	})
	tt.Frame()
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(i18n.T(label)); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Frame()
	}
	click("全部设置")
	click("输入与结果")
	for _, want := range []int{8, 1, 8} {
		checkAISettingsBounds(t, tt, 640, 420)
		count := 0
		for _, f := range tt.AccessAll() {
			if f.Name == i18n.T("断开连接") && f.Role == ui.RoleButton && !f.Offscreen {
				count++
			}
		}
		if count != want {
			t.Fatalf("got %d visible disconnect buttons, want %d", count, want)
		}
		if want == 8 {
			click("下一页")
		} else {
			click("上一页")
		}
	}
	tt.SetSize(960, 640)
	tt.Frame()
	tt.Frame()
	checkAISettingsBounds(t, tt, 960, 640)
	if tt.HasText(i18n.T("下一页")) || !tt.HasText(i18n.T("遮罩")) {
		t.Fatal("the full list should fit after resizing")
	}
}

func TestAISettingsResponsiveColumns(t *testing.T) {
	defer i18n.SetLanguage("zh-Hans")
	for _, lang := range []string{"zh-Hans", "en"} {
		i18n.SetLanguage(lang)
		for _, tc := range []struct {
			role        whiteboard.AIRole
			conn, model string
			minWidth    float32
		}{
			{whiteboard.AIPrompt, "", "", 700},
			{whiteboard.AIText, "provider", "chat", 1050},
			{whiteboard.AIVideo, "provider", "video", 1050},
			{whiteboard.AIAudio, "comfyui-media", "ace15-turbo", 1200},
			{whiteboard.AIAudio, "local-moss", "moss-tts-nano", 1050},
			{whiteboard.AIImage, "comfyui-zimage", "z-image-gguf-q8", 1200},
		} {
			t.Run(lang+"/"+string(tc.role)+"/"+tc.model, func(t *testing.T) {
				b := NewBoard(nil)
				defer b.Close()
				o := (&fakeAI{}).options(t)
				o.AI.Voices = func() []BoardVoice { return []BoardVoice{{ID: "v1", Name: "旁白", Seconds: 4}} }
				o.AI.PickReferenceAudio = func(string) {}
				o.AI.UseVoice = func(string, string) {}
				o.AI.PreviewVoice = func(string) {}
				o.AI.DeleteVoice = func(string) {}
				o.AI.SaveVoice = func(string, string, func(error)) {}
				tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1440, 1000)
				if lang == "en" {
					tt.SetDark(true)
					tt.SetScale(1.5)
				}
				tt.Frame()
				b.Zoom = .4
				id := b.AddAINode(tc.role, b.viewCenter(), o)
				b.updateAINode(o, id, func(n *whiteboard.AINode) {
					n.Connection, n.Model = tc.conn, tc.model
					if tc.conn == "local-moss" {
						n.Params.ReferenceAudio = "assets/narration.wav"
					}
				})
				tt.Frame()
				tt.Frame()
				if err := tt.Click(i18n.T("全部设置")); err != nil {
					t.Fatal(err)
				}
				for _, size := range [][2]int{{1440, 1000}, {960, 640}, {640, 600}, {640, 420}} {
					w, h := size[0], size[1]
					tt.SetSize(w, h)
					tt.Frame()
					tt.Frame()
					r := checkAISettingsBounds(t, tt, w, h)
					if w == 1440 && r.W < tc.minWidth {
						t.Fatalf("settings failed to expand: %v", r)
					}
					if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
						saveSnapshot(t, tt, filepath.Join(dir, fmt.Sprintf("adaptive-%s-%s-%d-%d.png", lang, tc.model, w, h)))
					}
					if tt.HasText(i18n.T("模型参数")) {
						if err := tt.Click(i18n.T("模型参数")); err != nil {
							t.Fatal(err)
						}
						tt.Frame()
						tt.Frame()
						p := checkAISettingsBounds(t, tt, w, h)
						if p.W != r.W {
							t.Fatalf("changing tabs moved the columns: %v -> %v", r, p)
						}
						if err := tt.Click(i18n.T("常用设置")); err != nil {
							t.Fatal(err)
						}
						tt.Frame()
					}
				}
			})
		}
	}
}

func TestAISettingsTextHeightSurvivesWindowResize(t *testing.T) {
	b := NewBoard(nil)
	defer b.Close()
	o := (&fakeAI{}).options(t)
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1440, 1000)
	tt.Frame()
	b.Zoom = .4
	b.AddAINode(whiteboard.AIPrompt, b.viewCenter(), o)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("全部设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	panelGrip := func() ui.Rect {
		t.Helper()
		inside := false
		for _, f := range tt.AccessAll() {
			if f.Role == ui.RoleGroup && f.Name == "节点属性" {
				inside = true
			}
			if inside && f.Role == ui.RoleSplitter && f.Name == "调整输入框大小" {
				return f.Bounds
			}
		}
		t.Fatal("no resize grip inside settings")
		return ui.Rect{}
	}
	height := func() float32 {
		panel, _ := tt.AccessByRole(ui.RoleGroup, "节点属性")
		return panelGrip().Y - panel.Bounds.Y
	}
	before := height()
	grip := panelGrip()
	x, y := grip.X+8, grip.Y+8
	dragTester(tt, x, y, x, y+110)
	tt.Frame()
	after := height()
	if after < before+90 {
		t.Fatalf("drag did not enlarge the editor: %v -> %v", before, after)
	}
	tt.SetSize(640, 420)
	tt.Frame()
	tt.Frame()
	checkAISettingsBounds(t, tt, 640, 420)
	if height() >= after {
		t.Fatal("text area did not shrink with the window")
	}
	tt.SetSize(1440, 1000)
	tt.Frame()
	tt.Frame()
	if got := height(); got < after-1 || got > after+1 {
		t.Fatalf("resize lost the user's height: %v -> %v", after, got)
	}
}
