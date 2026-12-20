package editor

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
	"github.com/egoist/mygo/ui"
)

func TestBoardThreeSettings(t *testing.T) {
	defer i18n.SetLanguage("zh-Hans")
	for _, size := range [][2]int{{640, 420}, {900, 700}, {1250, 820}} {
		for _, role := range []whiteboard.AIRole{whiteboard.AIThree3D, whiteboard.AIRetopo} {
			for _, lang := range []string{"zh-Hans", "en"} {
				i18n.SetLanguage(lang)
				board := NewBoard(nil)
				options := (&fakeAI{}).options(t)
				model := BoardAIModel{Connection: "local-threejs", ConnectionName: "Three.js", Model: "threejs", Name: i18n.T("仅运行脚本"), Local: true}
				labels := []string{"模型", "Three.js 脚本", "插入示例", "模型缩放"}
				if role == whiteboard.AIRetopo {
					model = BoardAIModel{Connection: "local-remesh", Model: "openclare", Name: "openclare"}
					labels = []string{"拓扑预设", "输出面型", "UV 展开", "边长范围", "拓扑高级参数"}
				}
				options.AI.Default = func(whiteboard.AIRole) BoardAIModel { return model }
				options.AI.Models = func(whiteboard.AIRole) []BoardAIModel { return []BoardAIModel{model} }
				tester := ui.NewTester(func(ctx *ui.Context) { BoardView(ctx, board, options) }, 1400, 900)
				tester.SetDark(lang == "en")
				tester.Frame()
				id := board.AddAINode(role, board.viewCenter(), options)
				tester.Frame()
				tester.Advance(time.Second)
				if err := tester.Click(i18n.T("全部设置")); err != nil {
					t.Fatal(err)
				}
				tester.SetSize(size[0], size[1])
				tester.Frame()
				tester.Advance(time.Second)
				tester.Frame()
				if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
					saveSnapshot(t, tester, filepath.Join(dir, fmt.Sprintf("%s-%s-%d.png", model.Model, lang, size[0])))
				}
				for _, label := range labels {
					bounds, ok := tester.Find(i18n.T(label))
					if !ok || bounds.Y < 0 || bounds.Y+bounds.H > float32(size[1]+1) {
						t.Errorf("%v %s %s hidden: %+v", size, lang, label, bounds)
					}
				}
				if role == whiteboard.AIThree3D {
					if err := tester.Click(i18n.T("插入示例")); err != nil {
						t.Fatal(err)
					}
					if board.aiNode(board.Scene.ElementByID(id)).ModelScript() == "" {
						t.Fatal("example did not populate the script")
					}
				}
				if role == whiteboard.AIRetopo {
					if err := tester.Click(i18n.T("模型参数")); err != nil {
						t.Fatal(err)
					}
					tester.Advance(time.Second)
					tester.Frame()
					if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
						saveSnapshot(t, tester, filepath.Join(dir, fmt.Sprintf("controls-%s-%d.png", lang, size[0])))
					}
					if !tester.HasText(i18n.T("硬边角度（0 关闭）")) {
						t.Errorf("%s %v: missing controls", lang, size)
					}
					board.setOpenClareSetting(options, id, "edge_angle", float64(0))
					if got := board.aiNode(board.Scene.ElementByID(id)).Params.OpenClare.Settings; got != "edge_angle = none" {
						t.Errorf("edge setting %q", got)
					}
				}
				board.Close()
			}
		}
	}
}

func TestScultaModelUsesDirectPromptWithoutScriptEditor(t *testing.T) {
	defer i18n.SetLanguage("zh-Hans")
	i18n.SetLanguage("zh-Hans")
	board := NewBoard(nil)
	options := (&fakeAI{}).options(t)
	model := BoardAIModel{Connection: "chat", ConnectionName: "Chat", Model: "model", Name: "model"}
	options.AI.Default = func(whiteboard.AIRole) BoardAIModel { return model }
	options.AI.Models = func(whiteboard.AIRole) []BoardAIModel { return []BoardAIModel{model} }
	id := board.AddAINode(whiteboard.AISculta3D, board.viewCenter(), options)
	if board.aiNode(board.Scene.ElementByID(id)).Role != whiteboard.AISculta3D {
		t.Fatal("Sculta node did not use dedicated AISculta3D role")
	}
	tester := ui.NewTester(func(ctx *ui.Context) { BoardView(ctx, board, options) }, 1400, 900)
	tester.Frame()
	if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
		saveSnapshot(t, tester, filepath.Join(dir, "sculta-card.png"))
	}
	if tester.HasText("建模引擎") {
		t.Fatal("Sculta card must not show an engine switcher")
	}
	if err := tester.Click(i18n.T("全部设置")); err != nil {
		t.Fatal(err)
	}
	tester.Advance(time.Second)
	tester.Frame()
	if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
		saveSnapshot(t, tester, filepath.Join(dir, "sculta-direct-modeling.png"))
	}
	if !tester.HasText(i18n.T("建模说明")) {
		t.Fatal("Sculta does not show the direct modeling prompt")
	}
	if tester.HasText(i18n.T("Three.js 脚本")) || tester.HasText(i18n.T("导出脚本")) {
		t.Fatal("Sculta exposes script editing or export UI")
	}
	i18n.SetLanguage("en")
	tester.SetDark(true)
	tester.SetSize(960, 620)
	tester.Frame()
	if !tester.HasText("Modeling request") || !tester.HasText("Strict watertight checks") {
		t.Fatal("Sculta English controls are missing")
	}
	board.Close()
}

func TestScultaSettingsFitSmallWindow(t *testing.T) {
	defer i18n.SetLanguage("zh-Hans")
	i18n.SetLanguage("zh-Hans")
	board := NewBoard(nil)
	options := (&fakeAI{}).options(t)
	model := BoardAIModel{Connection: "chat", ConnectionName: "Chat", Model: "model", Name: "model"}
	options.AI.Default = func(whiteboard.AIRole) BoardAIModel { return model }
	options.AI.Models = func(whiteboard.AIRole) []BoardAIModel { return []BoardAIModel{model} }
	tester := ui.NewTester(func(ctx *ui.Context) { BoardView(ctx, board, options) }, 640, 420)
	tester.SetDark(true)
	tester.Frame()
	_ = board.AddAINode(whiteboard.AISculta3D, board.viewCenter(), options)
	tester.Frame()
	if err := tester.Click(i18n.T("全部设置")); err != nil {
		t.Fatal(err)
	}
	tester.Advance(time.Second)
	tester.Frame()
	for _, label := range []string{"建模要求", "网格格式", "CAD 输出", "严格水密检查", "检查装配接触与工艺"} {
		bounds, ok := tester.Find(i18n.T(label))
		if !ok || bounds.X < 0 || bounds.Y < 0 || bounds.X+bounds.W > 641 || bounds.Y+bounds.H > 421 {
			t.Errorf("Sculta setting %q is clipped at 640x420: %+v", label, bounds)
		}
	}
	board.Close()
}

func TestThreeInlineRowHasNoEngineSwitcherOrSquashedSelect(t *testing.T) {
	defer i18n.SetLanguage("zh-Hans")
	i18n.SetLanguage("zh-Hans")
	board := NewBoard(nil)
	defer board.Close()
	options := (&fakeAI{}).options(t)
	caps := agent.Capabilities{Reasoning: agent.Supported, Efforts: []string{"minimal", "low", "medium", "high", "xhigh"}}
	model := BoardAIModel{
		Connection:     "google",
		ConnectionName: "Google Gemini",
		Model:          "gemini-4-helium",
		Name:           "Gemini 4 Helium",
		TextControls:   agent.NodeParameters(agent.Gemini, "google", "gemini-4-helium", caps, agent.Parameters{}),
	}
	options.AI.Default = func(whiteboard.AIRole) BoardAIModel { return model }
	options.AI.Models = func(whiteboard.AIRole) []BoardAIModel { return []BoardAIModel{model} }
	tester := ui.NewTester(func(ctx *ui.Context) { BoardView(ctx, board, options) }, 1200, 800)
	tester.Frame()
	_ = board.AddAINode(whiteboard.AIThree3D, board.viewCenter(), options)
	tester.Frame()
	tester.Advance(time.Second)
	tester.Frame()
	if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
		saveSnapshot(t, tester, filepath.Join(dir, "three-card.png"))
	}
	if tester.HasText("建模引擎") {
		t.Fatal("Three.js card must not contain a modeling engine selector")
	}
	formatBtn, ok := tester.Access(i18n.T("导出格式"))
	if !ok || formatBtn.Bounds.W < 80 {
		t.Fatalf("Three.js inline format selector missing or squashed: %+v (ok=%v)", formatBtn, ok)
	}
	if _, ok := tester.AccessByRole(ui.RoleMenuButton, "推理强度"); !ok {
		t.Fatal("Gemini 4 Helium reasoning selector missing on Three.js card")
	}
}
