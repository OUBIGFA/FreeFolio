package editor

import (
	"encoding/json"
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
