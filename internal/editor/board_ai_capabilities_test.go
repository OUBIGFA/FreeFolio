package editor

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func TestBoardAIModelLabelsDistinguishSources(t *testing.T) {
	local := BoardAIModel{Connection: "saved-connection", ConnectionName: "Ollama", Model: "model", Local: true}
	if label := local.label(); !strings.HasPrefix(label, i18n.T("本地模型")+" · ") {
		t.Errorf("host local connection label = %q", label)
	}
	for _, connection := range []string{"local", "local-ncnn", "comfyui", "comfyui-rmbg3", "comfyui-sa2va", "comfyui-seedvr2", "comfyui-zimage", "comfyui-qwen-image", "comfyui-ming", "comfyui-layers", "provider-id"} {
		m := BoardAIModel{Connection: connection, ConnectionName: "Engine", Model: "model-id", Name: "Model"}
		want := i18n.T("本地模型")
		if connection == "provider-id" {
			want = i18n.T("供应商模型")
		}
		if label := m.label(); !strings.HasPrefix(label, want+" · ") || !strings.Contains(label, "Engine · Model") {
			t.Errorf("%s label = %q", connection, label)
		}
	}
}

func TestBoardModelMenuGroupsProviders(t *testing.T) {
	defer i18n.SetLanguage("zh-Hans")
	models := []BoardAIModel{
		{Connection: "cloud-a", ConnectionName: "Studio", Model: "fast", Name: "Image Fast"},
		{Connection: "comfyui-zimage", ConnectionName: "ComfyUI", Model: "z", Name: "Z-Image"},
		{Connection: "cloud-a", ConnectionName: "Studio", Model: "pro", Name: "Image Pro"},
		{Connection: "comfyui-qwen-image", ConnectionName: "ComfyUI", Model: "qwen", Name: "Qwen Image", NeedsDownload: true},
		{Connection: "cloud-b", ConnectionName: "Gateway", Model: "pro", Name: "Image Pro"},
	}
	for _, lang := range []string{"zh-Hans", "en"} {
		i18n.SetLanguage(lang)
		b := NewBoard(nil)
		defer b.Close()
		o := BoardOptions{AI: &BoardAI{Models: func(whiteboard.AIRole) []BoardAIModel { return models }}}
		id := b.AddAINode(whiteboard.AIImage, whiteboard.Point{}, o)
		b.chooseAIModel(o, id, b.aiNode(b.Scene.ElementByID(id)), models[0])
		tt := ui.NewTester(func(c *ui.Context) {
			o.Theme = c.Theme()
			ui.Row(c).Width(320).Children(func() {
				b.aiModelSelect(c, o, id, b.aiNode(b.Scene.ElementByID(id)), "picker", false, 26)
			})
		}, 440, 480)
		tt.SetDark(lang == "en")
		tt.Frame()
		tt.Key(0, ui.KeyTab)
		tt.Key(0, ui.KeyDown)
		tt.Advance(time.Second)
		if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
			saveSnapshot(t, tt, filepath.Join(dir, "board-models-"+lang+".png"))
		}
		provider, p := tt.Find("Studio")
		tag, ok := tt.Find(i18n.T("供应商模型"))
		first, a := tt.Find("Image Fast")
		second, z := tt.Find("Image Pro")
		local, l := tt.Find("ComfyUI")
		if !p || !ok || !a || !z || !l || tag.X < provider.X+provider.W+4 || first.X != second.X ||
			!(provider.Y < first.Y && first.Y < second.Y && second.Y < local.Y) || !tt.HasText(i18n.T("本地模型")) || !tt.HasText(models[3].modelLabel()) {
			t.Fatalf("grouped menu %s: %v %v %v %v %v %q", lang, provider, tag, first, second, local, tt.Texts())
		}
		tt.Key(0, ui.KeyDown)
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if n := b.aiNode(b.Scene.ElementByID(id)); n.Connection != "cloud-a" || n.Model != "pro" {
			t.Fatalf("keyboard lost provider identity: %+v", n)
		}
	}
}

func TestBoardDropdownFitsContentAtEveryZoom(t *testing.T) {
	b := NewBoard(nil)
	defer b.Close()
	f := &fakeAI{}
	o := f.options(t)
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1100, 760)
	defer tt.Close()
	tt.Frame()
	id := b.AddAINode(whiteboard.AIImage, b.viewCenter(), o)
	e := b.Scene.ElementByID(id)
	// A manually enlarged node viewed at 45% used to open a 950 DIP
	// history menu for four short labels in a 430 DIP trigger.
	e.X, e.Y, e.W, e.H = 0, 0, 1100, 1190
	b.updateAINode(o, id, func(n *whiteboard.AINode) {
		for i := range 4 {
			path := fmt.Sprintf("assets/view-%d.png", i)
			f.files[path] = galleryPNG(t, uint8(50+i*30))
			n.AddOutputs([]whiteboard.AIOutput{{Kind: "image", Path: path}})
		}
		n.Current = 1
	})
	for _, zoom := range []float64{.45, .3, 1, 2} {
		b.Zoom = zoom
		l := b.aiLayout(e, b.aiNode(e))
		b.PanX = 82
		b.PanY = min(502, 650-210*zoom) - float64(l.history.Y)*zoom
		tt.Frame()
		tt.Frame()
		for _, label := range []string{"图片历史", "模型", "画幅比例"} {
			button, ok := tt.AccessByRole(ui.RolePopUpButton, label)
			if !ok || button.Offscreen {
				t.Fatalf("missing %s at zoom %g", label, zoom)
			}
			tt.ClickAt(button.Bounds.X+10, button.Bounds.Center().Y)
			tt.Frame()
			list, ok := tt.AccessByRole(ui.RoleListBox, "")
			if !ok {
				t.Fatalf("missing %s menu at zoom %g: %v", label, zoom, tt.Texts())
			}
			if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
				saveSnapshot(t, tt, filepath.Join(dir, fmt.Sprintf("dropdown-%s-%.2f.png", label, zoom)))
			}
			r := list.Bounds
			if r.W < 90 || r.W > 270 || r.X < 0 || r.X+r.W > 1100 || r.Y < 0 || r.Y+r.H > 760 {
				t.Errorf("zoom %g: %s trigger %v opened oversized or clipped list %v", zoom, label, button.Bounds, r)
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
		}
	}
}

func TestBoardModelMenuOnImageCardAndSettings(t *testing.T) {
	b := NewBoard(nil)
	defer b.Close()
	o := (&fakeAI{}).options(t)
	models := []BoardAIModel{{Connection: "studio", ConnectionName: "Studio", Model: "fast", Name: "Image Fast"}}
	for i := 1; i <= 32; i++ {
		name := fmt.Sprintf("Image %02d", i)
		models = append(models, BoardAIModel{Connection: "studio", ConnectionName: "Studio", Model: name, Name: name})
	}
	local := BoardAIModel{Connection: "comfyui", ConnectionName: "ComfyUI", Model: "z", Name: "Z-Image"}
	models = append(models, local)
	o.AI.Default = func(whiteboard.AIRole) BoardAIModel { return models[0] }
	o.AI.Models = func(whiteboard.AIRole) []BoardAIModel { return models }
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 780, 580)
	tt.SetScale(1.25)
	tt.Frame()
	id := b.AddAINode(whiteboard.AIImage, b.viewCenter(), o)
	tt.Frame()
	tt.Advance(time.Second)
	for _, view := range []string{"card", "settings"} {
		if view == "settings" {
			if err := tt.Click("全部设置"); err != nil {
				t.Fatal(err)
			}
			tt.Advance(time.Second)
		}
		button, ok := tt.AccessByRole(ui.RolePopUpButton, "模型")
		if view == "settings" {
			// The card remains mounted behind the settings panel.
			inside := false
			ok = false
			for _, field := range tt.AccessAll() {
				if field.Role == ui.RoleGroup && field.Name == "节点属性" {
					inside = true
				}
				if inside && field.Role == ui.RolePopUpButton && field.Name == "模型" {
					button, ok = field, true
					break
				}
			}
		}
		if !ok {
			t.Fatal(view, tt.Texts())
		}
		r := button.Bounds
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		tt.Advance(time.Second)
		if !tt.HasText("Studio") || !tt.HasText("供应商模型") || !tt.HasText("本地模型") {
			t.Fatal(view, tt.Texts())
		}
		if view == "card" {
			for range len(models) - 1 {
				tt.Key(0, ui.KeyDown)
			}
			tt.Advance(time.Second)
		}
		at, ok := tt.Find("Z-Image")
		if !ok || at.Y < 0 || at.Y+at.H > 580 {
			t.Fatalf("%s: last choice outside window: %v", view, at)
		}
		if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
			saveSnapshot(t, tt, filepath.Join(dir, "board-models-"+view+".png"))
		}
		tt.Key(0, ui.KeyEnter)
		tt.Advance(time.Second)
		if n := b.aiNode(b.Scene.ElementByID(id)); n.Connection != local.Connection || n.Model != local.Model {
			t.Fatalf("%s: wrong model %s / %s", view, n.Connection, n.Model)
		}
	}
}

func TestBoardImageQualityControls(t *testing.T) {
	defer i18n.SetLanguage("zh-Hans")
	for _, tc := range []struct {
		lang, protocol, model string
		w, h                  int
	}{
		{"zh-Hans", agent.Gemini, agent.GeminiNanoBanana3, 1000, 760},
		{"en", agent.Gemini, agent.GeminiNanoBanana3, 640, 420},
		{"en", agent.Media, "gpt-image-2.6-sunburst", 1000, 760},
		{"zh-Hans", agent.Media, "gpt-image-2.6-sunburst", 640, 420},
	} {
		t.Run(tc.lang+tc.model, func(t *testing.T) {
			i18n.SetLanguage(tc.lang)
			b := NewBoard(nil)
			defer b.Close()
			m := BoardAIModel{Connection: "provider", Model: tc.model, Name: tc.model}
			m.Image = agent.ImageOptions(tc.protocol, "", tc.model, agent.Capabilities{})
			m.DefaultSize, m.DefaultAspectRatio = agent.DefaultImageSizing(tc.protocol, "", tc.model)
			o := (&fakeAI{}).options(t)
			o.AI.Models = func(whiteboard.AIRole) []BoardAIModel { return []BoardAIModel{m} }
			o.AI.Default = func(whiteboard.AIRole) BoardAIModel { return m }
			tt := ui.NewTester(func(c *ui.Context) {
				if tc.lang == "en" {
					c.SetTheme(ui.DarkTheme())
				}
				BoardView(c, b, o)
			}, tc.w, tc.h)
			if tc.lang == "en" {
				tt.SetScale(1.25)
			}
			tt.Frame()
			id := b.AddAINode(whiteboard.AIImage, b.viewCenter(), o)
			tt.Frame()
			tt.Advance(time.Second)
			shot := func(part string) {
				if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
					saveSnapshot(t, tt, filepath.Join(dir, tc.lang+"-"+tc.model+"-"+part+".png"))
				}
			}
			field := func(label string) {
				t.Helper()
				f, ok := tt.AccessByRole(ui.RolePopUpButton, i18n.T(label))
				if !ok || f.Disabled {
					t.Fatalf("no active %s: %v", label, tt.Texts())
				}
				tt.ClickAt(f.Bounds.X+f.Bounds.W/2, f.Bounds.Y+f.Bounds.H/2)
				tt.Advance(time.Second)
			}
			click := func(label string) {
				t.Helper()
				if err := tt.Click(i18n.T(label)); err != nil {
					t.Fatalf("click %s: %v %v", label, err, tt.Texts())
				}
				tt.Advance(time.Second)
			}
			label, level, size := "质量", "最高", "1536×864"
			if m.Image.Thinking {
				label, level, size = "质量（推理强度）", "高", "2K"
			}
			field(label)
			shot("choices")
			click(level)
			field("尺寸")
			click(size)
			get := func() whiteboard.AIParams { return whiteboard.AINodeOf(b.Scene.ElementByID(id)).Params }
			if p := get(); p.Quality != m.Image.Quality[len(m.Image.Quality)-1] || p.Size != strings.ReplaceAll(size, "×", "x") {
				t.Fatalf("lost quality or size: %+v", p)
			}
			if !b.Undo() || get().Size != "" || get().Quality == "" {
				t.Fatal("size and quality are not independently undoable")
			}
			tt.Frame()
			shot("card")
			if m.Image.Thinking {
				field("画幅比例")
				first, ok := tt.Find("16:9")
				if !ok {
					t.Fatal("missing aspect ratio")
				}
				tt.Scroll(first.X+12, first.Y+8, 0, 960)
				tt.Advance(time.Second)
				shot("scrolled")
				last, ok := tt.Find("1:8")
				if !ok || last.Y < 6 || last.Y+last.H > float32(tc.h)-6 {
					t.Fatalf("last ratio outside the menu: %v", last)
				}
				click("1:8")
				if get().AspectRatio != "1:8" || get().Quality != "high" {
					t.Fatal("last aspect was not usable")
				}
			}
			click("全部设置")
			shot("settings")
			placement, ok := tt.AccessByRole(ui.RoleSwitch, i18n.T("完成后自动铺开到白板"))
			if !ok || placement.Bounds.Y+placement.Bounds.H > float32(tc.h)-8 {
				t.Errorf("placement clipped: %v", placement.Bounds)
			}
			if !tt.HasText(i18n.T(level)) || !tt.HasText(i18n.T("背景")) {
				t.Fatalf("missing settings: %v", tt.Texts())
			}
			bg, ok := tt.AccessByRole(ui.RolePopUpButton, i18n.T("背景"))
			if !ok || bg.Bounds.W < 144 || bg.Bounds.H < aiFieldHeight {
				t.Fatalf("background field too small: %v", bg.Bounds)
			}
			tt.ClickAt(placement.Bounds.X+55, placement.Bounds.Y+placement.Bounds.H/2)
			tt.Frame()
			if !get().AutoSpread || !b.Undo() || get().AutoSpread {
				t.Fatal("clicking the placement caption should toggle one undoable switch")
			}
			tt.Frame()
			field("背景")
			click("透明")
			raw, err := json.Marshal(b.Scene)
			var reopened whiteboard.Scene
			if err != nil || json.Unmarshal(raw, &reopened) != nil {
				t.Fatal("cannot reopen scene")
			}
			p := whiteboard.AINodeOf(reopened.ElementByID(id)).Params
			if p.ImageBackground != "transparent" || p.Quality != get().Quality || p.Quality == "" {
				t.Fatalf("lost options: %+v", p)
			}
			b.ai.panel = false
			for _, readOnly := range []bool{true, false} {
				o.ReadOnly, b.Scene.ElementByID(id).Locked = readOnly, !readOnly
				tt.Frame()
				if f, ok := tt.AccessByRole(ui.RolePopUpButton, i18n.T(label)); ok && !f.Disabled {
					t.Fatalf("quality editable while protected: readOnly=%v", readOnly)
				}
			}
		})
	}
}

func TestBoardModelingUsesSharedModelLabels(t *testing.T) {
	for _, role := range []whiteboard.AIRole{whiteboard.AIBob3D, whiteboard.AIThree3D, whiteboard.AISculta3D} {
		for _, model := range []BoardAIModel{
			{Connection: "provider", ConnectionName: "Studio", Model: "model-id", Name: "Model"},
			{Connection: "ollama", ConnectionName: "Ollama", Model: "local-id", Name: "Local", Local: true},
		} {
			if aiSourceLabel(role) != aiSourceLabel(whiteboard.AIText) || model.sourceLabel(role) != model.label() {
				t.Errorf("%s: %s: %s, want %s", role, aiSourceLabel(role), model.sourceLabel(role), model.label())
			}
		}
	}
}

func TestBoardReasoningMenuUsesSelectedModel(t *testing.T) {
	for _, role := range []whiteboard.AIRole{whiteboard.AIBob3D, whiteboard.AIThree3D, whiteboard.AISculta3D, whiteboard.AIText, whiteboard.AIPromptRefine} {
		t.Run(string(role), func(t *testing.T) {
			board := NewBoard(nil)
			defer board.Close()
			options := (&fakeAI{}).options(t)
			caps := agent.Capabilities{Reasoning: agent.Supported, Efforts: []string{"low", "medium", "high", "xhigh"}}
			model := BoardAIModel{Connection: "google", ConnectionName: "Google", Model: "gemini-4-neon", Name: "Gemini 4 Neon"}
			model.TextControls = agent.NodeParameters(agent.Gemini, "google", model.Model, caps, agent.Parameters{})
			other := BoardAIModel{Connection: "other", Model: "other", Name: "Other"}
			options.AI.Default = func(whiteboard.AIRole) BoardAIModel { return model }
			options.AI.Models = func(whiteboard.AIRole) []BoardAIModel { return []BoardAIModel{model, other} }
			tester := ui.NewTester(func(c *ui.Context) { BoardView(c, board, options) }, 980, 720)
			tester.Frame()
			nodeID := board.AddAINode(role, board.viewCenter(), options)
			element := board.Scene.ElementByID(nodeID)
			board.updateAINode(options, nodeID, func(node *whiteboard.AINode) {
				node.Params.Native = map[string]any{"text.thinking_budget": float64(512)}
			})
			tester.Frame()
			tester.Advance(time.Second)
			if bar, ok := tester.AccessByRole(ui.RoleToolbar, "节点操作"); ok {
				left, top, width, height := board.canvasRect(element.X, element.Y, element.W, element.H)
				bounds := bar.Bounds
				if bounds.X < left+width && bounds.X+bounds.W > left && bounds.Y < top+height && bounds.Y+bounds.H > top {
					t.Fatalf("node covered by action bar: %+v", bounds)
				}
			}
			if err := tester.Click("推理强度"); err != nil {
				t.Fatalf("missing inline reasoning menu: %v %v", err, tester.Texts())
			}
			tester.Advance(300 * time.Millisecond)
			for _, label := range []string{"服务默认", "低", "中", "高", "超高"} {
				if !tester.HasText(label) {
					t.Fatalf("missing %s: %v", label, tester.Texts())
				}
			}
			if tester.HasText("关闭推理") || tester.HasText("开启推理") {
				t.Fatal("undeclared choices exposed")
			}
			if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
				saveSnapshot(t, tester, filepath.Join(dir, "reasoning-"+string(role)+".png"))
			}
			if err := tester.Click("超高"); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			node := whiteboard.AINodeOf(element)
			if node.Params.Native["text.reasoning"] != "xhigh" || node.Params.Native["text.thinking_budget"] != nil {
				t.Fatalf("node override: %v", node.Params.Native)
			}
			data, err := json.Marshal(board.Scene)
			var reopened whiteboard.Scene
			if err != nil || json.Unmarshal(data, &reopened) != nil || whiteboard.AINodeOf(reopened.ElementByID(nodeID)).Params.Native["text.reasoning"] != "xhigh" {
				t.Fatal("reasoning choice lost after reopening")
			}
			if err := tester.Click("全部设置"); err != nil {
				t.Fatal(err)
			}
			tester.Advance(time.Second)
			if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
				saveSnapshot(t, tester, filepath.Join(dir, "reasoning-settings-"+string(role)+".png"))
			}
			if !tester.HasText("超高") {
				t.Fatal("settings did not reflect node selection")
			}
			board.ai.panel = false
			for _, readOnly := range []bool{true, false} {
				options.ReadOnly, element.Locked = readOnly, !readOnly
				tester.Frame()
				if button, visible := tester.AccessByRole(ui.RoleMenuButton, "推理强度"); visible && !button.Disabled {
					t.Fatalf("editable reasoning in protected node; readOnly=%v", readOnly)
				}
			}
			element.Locked = false
			board.chooseAIModel(options, nodeID, board.aiNode(element), other)
			tester.Frame()
			tester.Advance(time.Second)
			if tester.HasText("推理强度") || tester.HasText("超高") || len(board.aiNode(element).Params.Native) != 0 {
				t.Fatal("stale reasoning menu after switching models")
			}
		})
	}
}

func TestBoardAICutoutDisablesUnsupportedPromptAndRestoresIt(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	b := NewBoard(nil)
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1280, 860)
	tt.Frame()
	promptID := b.AddAINode(whiteboard.AIPrompt, whiteboard.Point{240, 320}, o)
	id := b.AddAINode(whiteboard.AICutout, whiteboard.Point{760, 320}, o)
	b.updateAINode(o, id, func(n *whiteboard.AINode) {
		n.Connection, n.Model, n.Instruction = "local", "ben2", "keep this note"
	})
	b.Selected = map[string]bool{}
	tt.Frame()
	field, ok := tt.Access(i18n.T("抠图说明"))
	if !ok || !field.Disabled || !strings.Contains(field.Description, i18n.T("此模型不支持提示词")) {
		t.Fatalf("unsupported prompt field is not explained and disabled: %+v", field)
	}
	tt.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
	tt.Type("must not be saved")
	tt.Frame()
	if b.aiNode(b.Scene.ElementByID(id)).Instruction != "keep this note" {
		t.Fatal("disabled prompt accepted typing")
	}
	sx, sy := slotAt(b, promptID, "")
	ex, ey := slotAt(b, id, "prompt")
	e := b.Scene.ElementByID(id)
	l := b.aiLayout(e, b.aiNode(e))
	if b.aiBeginDrag(aiInputPoint(e, l, 1)) {
		t.Fatal("disabled prompt started a reverse connection")
	}
	drag(tt, sx, sy, ex, ey)
	if b.aiNode(b.Scene.ElementByID(id)).LinkAt("prompt") != "" {
		t.Fatal("unsupported prompt accepted a dragged link")
	}
	if err := b.connectAI(b.Scene.ElementByID(promptID), e, false); err == nil {
		t.Fatal("dropping text on the node body accepted an unsupported prompt")
	}
	b.selectIDs([]string{id})
	b.ai.panel = true
	tt.Frame()
	found := false
	for _, prop := range tt.AccessAll() {
		if prop.Name == i18n.T("指令") && prop.Role == ui.RoleTextField {
			found = true
			if !prop.Disabled || !strings.Contains(prop.Description, i18n.T("此模型不支持提示词")) {
				t.Fatalf("property panel prompt is editable or unexplained: %+v", prop)
			}
		}
	}
	if !found {
		t.Fatal("property panel prompt missing")
	}
	b.ai.panel = false
	b.chooseAIModel(o, id, b.aiNode(e), BoardAIModel{Connection: "comfyui-sa2va", Model: "Sa2VA"})
	tt.Frame()
	if field, ok := tt.Access(i18n.T("抠图说明")); !ok || field.Disabled || field.Value != "keep this note" {
		t.Fatalf("supported model did not restore the saved prompt: %+v", field)
	}
	if err := b.connectAI(b.Scene.ElementByID(promptID), e, false); err != nil {
		t.Fatalf("supported prompt rejected text: %v", err)
	}
	b.chooseAIModel(o, id, b.aiNode(e), BoardAIModel{Connection: "local", Model: "ben2"})
	if len(b.aiLinks()) != 0 {
		t.Fatal("disabled prompt link remains active on the canvas")
	}
	if !b.Undo() || len(b.aiLinks()) != 1 || b.aiNode(e).LinkAt("prompt") != promptID {
		t.Fatal("undo did not restore the supported model and its prompt link")
	}
}

func TestSwitchingBoardAIModelKeepsNodeInstruction(t *testing.T) {
	b := NewBoard(nil)
	defer b.Close()
	o := (&fakeAI{}).options(t)
	id := b.AddAINode(whiteboard.AIThree3D, whiteboard.Point{}, o)
	b.updateAINode(o, id, func(n *whiteboard.AINode) {
		n.Connection, n.Model, n.Instruction = "provider-a", "model-a", "make a sealed enclosure"
	})
	b.chooseAIModel(o, id, b.aiNode(b.Scene.ElementByID(id)), BoardAIModel{
		Connection: "provider-b", ConnectionName: "Provider B", Model: "model-b", Name: "Model B", Instruction: "default instruction",
	})
	n := b.aiNode(b.Scene.ElementByID(id))
	if n.Connection != "provider-b" || n.Model != "model-b" {
		t.Fatalf("model not switched: %+v", n)
	}
	if n.Instruction != "make a sealed enclosure" {
		t.Fatalf("switching provider cleared instruction: %q", n.Instruction)
	}
}
