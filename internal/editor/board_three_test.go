package editor

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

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
