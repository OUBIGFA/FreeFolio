package editor

import (
	"bytes"
	"context"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func TestMissingConnectedAudioDoesNotFallBackToPreset(t *testing.T) {
	b := NewBoard(nil)
	f := &fakeAI{}
	o := f.options(t)
	from := b.AddAINode(whiteboard.AIAudio, whiteboard.Point{}, o)
	id := b.AddAINode(whiteboard.AIAudio, whiteboard.Point{}, o)
	b.updateAINode(o, id, func(n *whiteboard.AINode) {
		n.Connection = "local-moss"
		n.Model = "moss-tts-nano"
		n.Instruction = "hello"
		n.Connect("reference", from)
	})
	runner, _ := o.AI.Prepare()
	_, err := b.runAINode(context.Background(), b.Scene, id, false, runner, o, func(string) *boardAIResult { return &boardAIResult{cached: true} }, nil, func(string) {})
	if err == nil {
		t.Fatal("missing connected audio silently used a preset voice")
	}
}

func TestMossNativeParametersUndo(t *testing.T) {
	b := NewBoard(nil)
	o := (&fakeAI{}).options(t)
	id := b.AddAINode(whiteboard.AIAudio, whiteboard.Point{}, o)
	b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Params.Native = map[string]any{"moss.threads": 4} })
	b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Params.Native["moss.threads"] = 8 })
	b.Undo()
	if b.aiNode(b.Scene.ElementByID(id)).Params.Native["moss.threads"] != float64(4) {
		t.Fatalf("parameter edit mutated undo state: cached=%#v raw=%#v", b.aiNode(b.Scene.ElementByID(id)).Params.Native, whiteboard.AINodeOf(b.Scene.ElementByID(id)).Params.Native)
	}
}

func TestMossSVGSettingsSnapshot(t *testing.T) {
	dir := os.Getenv("FREEFOLIO_SNAPSHOT")
	if dir == "" {
		t.Skip("set snapshot directory")
	}
	for _, model := range []string{"moss-tts-nano", "unlimited-svg"} {
		f := &fakeAI{}
		o := f.options(t)
		b := NewBoard(nil)
		tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1200, 800)
		tt.Frame()
		role, conn := whiteboard.AIAudio, "local-moss"
		if model == "unlimited-svg" {
			role, conn = whiteboard.AISVG, "comfyui-svg"
		}
		o.AI.Models = func(whiteboard.AIRole) []BoardAIModel {
			return []BoardAIModel{{Connection: conn, Model: model, Name: model, Local: true}}
		}
		o.AI.PickReferenceAudio = func(string) {}
		id := b.AddAINode(role, b.viewCenter(), o)
		b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Model = model; n.Connection = conn })
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		if err := tt.Click("全部设置"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		panel, ok := tt.AccessByRole(ui.RoleGroup, "节点属性")
		if !ok || panel.Bounds.X < 0 || panel.Bounds.Y < 0 || panel.Bounds.X+panel.Bounds.W > 1201 || panel.Bounds.Y+panel.Bounds.H > 801 {
			t.Fatalf("settings clipped: %v", panel.Bounds)
		}
		file, err := os.Create(filepath.Join(dir, model+"-settings.png"))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(file, tt.Image())
		_ = file.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	if source := os.Getenv("FREEFOLIO_SVG_RESULT"); source != "" {
		b, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		s, err := ui.ParseSVG(b)
		if err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(filepath.Join(dir, "svg-result.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err = png.Encode(f, s.Image(768, 576, nil)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMossReferenceIsUndoableAndReadOnly(t *testing.T) {
	b := NewBoard(nil)
	o := (&fakeAI{}).options(t)
	id := b.AddAINode(whiteboard.AIAudio, whiteboard.Point{}, o)
	b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Connection = "local-moss"; n.Model = "moss-tts-nano" })
	if err := b.SetAIReferenceAudio(id, "voice.wav"); err != nil {
		t.Fatal(err)
	}
	if b.aiNode(b.Scene.ElementByID(id)).Params.ReferenceAudio != "voice.wav" {
		t.Fatal("reference not saved")
	}
	b.Undo()
	if b.aiNode(b.Scene.ElementByID(id)).Params.ReferenceAudio != "" {
		t.Fatal("reference import not undoable")
	}
	b.ReadOnly = true
	if err := b.SetAIReferenceAudio(id, "other.wav"); err == nil {
		t.Fatal("read-only reference changed")
	}
}

func TestSVGPreviewAndOutputControls(t *testing.T) {
	data := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="120" height="80"><rect width="120" height="80" fill="red"/></svg>`)
	bm, err := decodeBoardBitmap(data, 256)
	if err != nil {
		t.Fatal(err)
	}
	if bm.w != 120 || bm.h != 80 {
		t.Fatal("SVG geometry changed")
	}
	f := &fakeAI{}
	o := f.options(t)
	b := NewBoard(nil)
	var copied, saved bool
	o.AI.CopySVG = func(rel string, done func(string, error)) { copied = rel == "vector.svg"; done(string(data), nil) }
	o.AI.SaveImage = func(rel string) { saved = rel == "vector.svg" }
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1200, 800)
	tt.Frame()
	id := b.AddAINode(whiteboard.AISVG, b.viewCenter(), o)
	b.updateAINode(o, id, func(n *whiteboard.AINode) {
		n.Connection = "comfyui-svg"
		n.Model = "unlimited-svg"
		n.AddOutputs([]whiteboard.AIOutput{{Kind: "svg", Path: "vector.svg", MIME: "image/svg+xml"}})
	})
	f.files["vector.svg"] = bytes.Clone(data)
	tt.Frame()
	tt.Frame()
	if err = tt.Click("全部设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err = tt.Click("复制 SVG 代码"); err != nil {
		t.Fatal(err)
	}
	if !copied {
		t.Fatal("copy not wired")
	}
	if err = tt.Click("导出 SVG"); err != nil {
		t.Fatal(err)
	}
	if !saved {
		t.Fatal("export not wired")
	}
}
