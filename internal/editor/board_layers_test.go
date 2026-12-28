package editor

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func TestLayerSettingsHistoryAndUndo(t *testing.T) {
	b := NewBoard(nil)
	o := (&fakeAI{}).options(t)
	o.AI.Models = func(role whiteboard.AIRole) []BoardAIModel {
		return []BoardAIModel{{Connection: "comfyui-layers", ConnectionName: "ComfyUI", Model: "ming-image-layer-int8", Name: "Ming-Image 0.1 Design-Layer (INT8)", Local: true}}
	}
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1200, 800)
	tt.Frame()
	id := b.AddAINode(whiteboard.AILayers, b.viewCenter(), o)
	b.updateAINode(o, id, func(n *whiteboard.AINode) {
		n.Connection = "comfyui-layers"
		n.Model = "ming-image-layer-int8"
		n.Params.Layers = 6
	})
	tt.Frame()
	tt.Frame()
	if err := tt.Click("全部设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	for _, label := range []string{"图层数量", "处理长边", "采样步数", "提示词引导强度"} {
		found := false
		for _, a := range tt.AccessAll() {
			if a.Name == label {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing %s", label)
		}
	}
	if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		file, err := os.Create(filepath.Join(dir, "design-layer-settings.png"))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(file, tt.Image())
		file.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	b.ai.panel = false
	e := b.Scene.ElementByID(id)
	b.updateAINode(o, id, func(n *whiteboard.AINode) {
		for run := 0; run < 2; run++ {
			outs := []whiteboard.AIOutput{}
			for i := 0; i < 6; i++ {
				outs = append(outs, whiteboard.AIOutput{Kind: "image", Path: fmt.Sprintf("layer-%d-%d.png", run, i)})
			}
			n.AddOutputs(outs)
		}
	})
	n := b.aiNode(e)
	_, labels := aiHistoryLabels(n)
	if len(labels) != 12 || labels[6] != "第 1 层 · 第 2 次" || labels[11] != "第 6 层 · 第 2 次" {
		t.Fatalf("wrong layer order: %v", labels)
	}
	if !b.Undo() || len(b.aiNode(b.Scene.ElementByID(id)).Outputs) != 0 {
		t.Fatal("layer history did not undo atomically")
	}
}

func TestLayerNodeRejectsMissingImageBeforeRunner(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	b := NewBoard(nil)
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1000, 800)
	tt.Frame()
	id := b.AddAINode(whiteboard.AILayers, b.viewCenter(), o)
	b.RunAI([]string{id}, false, true, o)
	tt.Frame()
	if len(f.jobs) != 0 {
		t.Fatal("missing image reached model runner")
	}
	if b.aiNode(b.Scene.ElementByID(id)).Error == "" {
		t.Fatal("missing image error not shown")
	}
}
