package editor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func TestAISettingsLinkedInstructionAndResult(t *testing.T) {
	defer i18n.SetLanguage("zh-Hans")
	for _, lang := range []string{"zh-Hans", "en"} {
		t.Run(lang, func(t *testing.T) {
			i18n.SetLanguage(lang)
			b := NewBoard(nil)
			defer b.Close()
			o := (&fakeAI{}).options(t)
			m := BoardAIModel{Connection: "studio", ConnectionName: "Studio", Model: "gpt-image-2.6-sunburst"}
			m.Image = agent.ImageOptions(agent.Media, "", m.Model, agent.Capabilities{})
			o.AI.Default = func(whiteboard.AIRole) BoardAIModel { return m }
			o.AI.Models = func(whiteboard.AIRole) []BoardAIModel { return []BoardAIModel{m} }
			o.AI.OpenFile = func(string) {}
			o.AI.OpenImage = func(string, bool) {}
			var saved string
			o.AI.SaveImage = func(path string) { saved = path }
			tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1440, 900)
			defer tt.Close()
			if lang == "en" {
				tt.SetDark(true)
				tt.SetScale(1.25)
			}
			tt.Frame()
			instruction := "拍摄一家清晨刚开门的独立书店。窗外是刚下过雨的街道，灰蓝色的天空映在玻璃上。\n\n桌面上放着一本翻开的旧书和一杯咖啡。保留杯口的蒸汽、书页的折痕和手写铅笔批注。\n\n采用横向构图，让左侧自然光照亮纸张。画面右边留出放置标题的空间。"
			result := "清晨，窗边的木桌上摆着一杯咖啡和一本打开的旧书。\n\n镜头略高于桌面，透过玻璃可以看到雨后的街景。光线从画面左侧进入，照亮带着铅笔批注的书页。背景中的书架轻微虚化。\n\n横幅构图，右侧留白，保留自然的反光和纸张纹理。"
			if lang == "en" {
				instruction = "Photograph a small bookshop just after opening. Rain has left a faint reflection in the window.\n\nKeep the handwritten notes on the page in focus. Leave some quiet space to the right of the cup for a title."
				result = "Morning light falls across the pages of an old book next to a cup of coffee.\n\nUse a shallow depth of field. Keep the book in focus and the street beyond the glass slightly blurred. Leave the right side open."
			}
			source := b.AddAINode(whiteboard.AIPrompt, whiteboard.Point{390, 430}, o)
			b.setAINodeText(o, source, instruction)
			id := b.AddAINode(whiteboard.AIImage, whiteboard.Point{1000, 430}, o)
			b.updateAINode(o, id, func(n *whiteboard.AINode) {
				n.Instruction = "Local draft"
				n.Connect("prompt", source)
				for i := range 4 {
					n.Outputs = append(n.Outputs, whiteboard.AIOutput{Kind: "image", Path: fmt.Sprintf("image-%d.png", i), Prompt: result, Run: i + 1})
				}
				n.Current = 3
			})
			tt.Frame()
			tt.Frame()
			click := func(label string) {
				t.Helper()
				if err := tt.Click(i18n.T(label)); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			click("全部设置")
			snapshot := func(part string) {
				if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
					saveSnapshot(t, tt, filepath.Join(dir, "linked-"+lang+"-"+part+".png"))
				}
			}
			snapshot("wide")
			checkAISettingsBounds(t, tt, 1440, 900)
			for _, text := range []string{instruction, result} {
				found := false
				for _, f := range tt.AccessAll() {
					if f.Role == ui.RoleTextField && f.Value == text && f.ReadOnly && !f.Disabled {
						found = true
						if f.Bounds.W < 370 || f.Bounds.H < 240 {
							t.Errorf("reading area is cramped: %v", f.Bounds)
						}
					}
				}
				if !found {
					t.Error("linked text or result is not selectable")
				}
			}
			tt.SetSize(640, 420)
			tt.Frame()
			snapshot("short")
			checkAISettingsBounds(t, tt, 640, 420)
			click("输入与结果")
			snapshot("results")
			checkAISettingsBounds(t, tt, 640, 420)
			click("上一个结果")
			click("更多图片操作")
			snapshot("menu")
			click("图片另存为")
			if saved != "image-2.png" {
				t.Fatalf("saved %q, expected the result selected in the panel", saved)
			}
			click("断开连接")
			click("常用设置")
			if n := b.aiNode(b.Scene.ElementByID(id)); n.Instruction != "Local draft" || n.LinkAt("prompt") != "" {
				t.Fatal("disconnect failed to restore the local instruction")
			}
			click("附加参数")
			snapshot("extra")
			checkAISettingsBounds(t, tt, 640, 420)
			extraField, ok := tt.AccessByRole(ui.RoleTextField, i18n.T("附加参数（JSON，可选）"))
			if !ok {
				t.Fatal("missing JSON editor")
			}
			tt.ClickAt(extraField.Bounds.Center().X, extraField.Bounds.Center().Y)
			tt.Type(`{"style":"vivid"}`)
			tt.Frame()
			tt.Type("!")
			tt.Frame()
			snapshot("invalid")
			if !tt.HasText(i18n.T("不是有效的 JSON 对象")) || b.aiNode(b.Scene.ElementByID(id)).Params.Extra["style"] != "vivid" {
				t.Fatalf("invalid JSON must leave the last valid parameters in place: draft %q, error %q, saved %+v", b.ai.buf.extra, b.ai.extraErr, b.aiNode(b.Scene.ElementByID(id)).Params.Extra)
			}
			checkAISettingsBounds(t, tt, 640, 420)
		})
	}
}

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
	if _, paged := tt.AccessByRole(ui.RoleButton, i18n.T("下一页")); paged || !tt.HasText(i18n.T("遮罩")) {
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
			{whiteboard.AIPrompt, "", "", 360},
			{whiteboard.AIText, "provider", "chat", 640},
			{whiteboard.AIVideo, "provider", "video", 640},
			{whiteboard.AIAudio, "comfyui-media", "ace15-turbo", 860},
			{whiteboard.AIAudio, "local-moss", "moss-tts-nano", 640},
			{whiteboard.AIImage, "comfyui-zimage", "z-image-gguf-q8", 860},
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

func TestAISettingsChoicesFitTheirColumn(t *testing.T) {
	defer i18n.SetLanguage("zh-Hans")
	i18n.SetLanguage("en")
	o := (&fakeAI{}).options(t)
	var column ui.Element
	tt := ui.NewTester(func(c *ui.Context) {
		column = ui.Column(c).Width(o.aiFieldWidth)
		column.Children(func() {
			aiSegmentedChoice(c, o, "kind", "生成内容", "Normal", []string{"Normal", "Geometry"}, translated("几何与纹理", "仅几何"), false)
			aiSelectControl(c, o, "style", "模型风格", "qinghuaci", []string{"", "qinghuaci"}, translated("默认", "青花瓷"), false)
		})
	}, 960, 760)
	defer tt.Close()
	for _, tc := range []struct {
		width, height int
		field         float32
		dropdown      bool
	}{{640, 420, 170, true}, {640, 600, 158, true}, {900, 760, 227, true}, {960, 640, 267, false}} {
		o.aiFieldWidth = tc.field
		tt.SetSize(tc.width, tc.height)
		tt.Frame()
		_, dropdown := tt.AccessByRole(ui.RolePopUpButton, i18n.T("生成内容"))
		if dropdown != tc.dropdown || column.Truncated() {
			t.Fatalf("column %g: dropdown %t, truncated %t", tc.field, dropdown, column.Truncated())
		}
	}
}

func TestAISettingsLongChoicesKeepLastRowUsable(t *testing.T) {
	defer i18n.SetLanguage("zh-Hans")
	for _, lang := range []string{"zh-Hans", "en"} {
		i18n.SetLanguage(lang)
		for _, role := range []whiteboard.AIRole{whiteboard.AI3D, whiteboard.AIBob3D} {
			t.Run(lang+"/"+string(role), func(t *testing.T) {
				b := NewBoard(nil)
				defer b.Close()
				o := (&fakeAI{}).options(t)
				tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 640, 420)
				defer tt.Close()
				if lang == "en" {
					tt.SetDark(true)
					tt.SetScale(1.5)
				}
				tt.Frame()
				b.Zoom = .4
				id := b.AddAINode(role, b.viewCenter(), o)
				b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Connection, n.Model = "provider", "example" })
				tt.Frame()
				tt.Frame()
				if err := tt.Click(i18n.T("全部设置")); err != nil {
					t.Fatal(err)
				}
				pick := func(label, choice string) {
					t.Helper()
					tt.Frame()
					checkAISettingsBounds(t, tt, 640, 420)
					f, ok := tt.AccessByRole(ui.RolePopUpButton, i18n.T(label))
					if !ok || f.Disabled || f.Bounds.H < aiFieldHeight {
						t.Fatalf("missing or clipped %s: %v", label, f.Bounds)
					}
					tt.ClickAt(f.Bounds.Center().X, f.Bounds.Y+f.Bounds.H-5)
					tt.Frame()
					if err := tt.Click(i18n.T(choice)); err != nil {
						t.Fatal(err)
					}
					tt.Frame()
					after, ok := tt.AccessByRole(ui.RolePopUpButton, i18n.T(label))
					if !ok || after.Value != i18n.T(choice) || after.Bounds.W != f.Bounds.W {
						t.Fatalf("%s changed width or missed selection: %v -> %v", label, f, after)
					}
				}
				if role == whiteboard.AI3D {
					pick("模型风格", "青花瓷")
					pick("结果格式", "STL")
					if !tt.HasText(i18n.T("此格式保留原文件，原生预览仅支持 GLB")) {
						t.Fatal("missing format notice")
					}
				} else {
					pick("路径追踪渲染", "GIF 动画")
					for _, f := range tt.AccessAll() {
						if f.Name == i18n.T("动画帧率 FPS") && f.Value != "" {
							tt.ClickAt(f.Bounds.Center().X, f.Bounds.Center().Y)
							tt.Key(0, ui.KeyUp)
							break
						}
					}
					if got := whiteboard.AINodeOf(b.Scene.ElementByID(id)).Params.Bob.FPS; got != 13 {
						t.Fatalf("could not edit the last row, got %d FPS", got)
					}
				}
				for _, size := range [][2]int{{640, 420}, {640, 600}, {900, 760}, {960, 640}, {640, 420}} {
					tt.SetSize(size[0], size[1])
					tt.Frame()
					tt.Frame()
					checkAISettingsBounds(t, tt, size[0], size[1])
					if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
						saveSnapshot(t, tt, filepath.Join(dir, fmt.Sprintf("choices-%s-%s-%dx%d.png", lang, role, size[0], size[1])))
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
