package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/localresource"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

type fakeBobProvider struct {
	step int
}

func (p *fakeBobProvider) Complete(_ context.Context, req agent.Request, _ func(agent.Delta)) (agent.Response, error) {
	p.step++
	switch p.step {
	case 1:
		// Intentionally trigger a syntax error first to verify real Bob diagnostics round-trip.
		return agent.Response{Message: agent.Message{
			Role: agent.Assistant,
			Calls: []agent.ToolCall{{
				ID:   "call-bad",
				Name: "bob_eval",
				Args: `{"script":"mug = cyl(0.04, "}`,
			}},
		}}, nil
	case 2:
		last := req.Messages[len(req.Messages)-1]
		if last.Role != agent.ToolRole || !strings.Contains(last.Text, "line 1") {
			return agent.Response{}, context.Canceled
		}
		return agent.Response{Message: agent.Message{
			Role: agent.Assistant,
			Calls: []agent.ToolCall{{
				ID:   "call-good",
				Name: "bob_eval",
				Args: `{"script":"mug = cyl(0.04, 0.09, z0=0, segs=32) | shell(0.004) | mat(\"ceramic\", color=(0.85, 0.85, 0.88))\nlight(\"area\", at=(-0.4, -0.5, 0.6), look=(0, 0, 0.045), power=15, size=0.4)\ncamera((0.18, -0.22, 0.14), (0, 0, 0.045), fov=35)\nrender(size=(320, 240), spp=8)"}`,
			}},
		}}, nil
	case 3:
		return agent.Response{Message: agent.Message{Role: agent.Assistant, Text: "Watertight ceramic mug verified."}}, nil
	default:
		// Visual review step confirms preview image.
		return agent.Response{Message: agent.Message{Role: agent.Assistant, Text: "APPROVED"}}, nil
	}
}

func TestWhiteboardBobAvailabilityAndRealEndToEnd(t *testing.T) {
	rt, supported := localresource.BobRuntime()
	if !supported {
		t.Skip("Bob runtime unsupported on this platform")
	}
	a, tt := newTestApp(t)
	a.prefs.AI.Connections = []prefs.AIConnection{{
		ID:       "conn-openai",
		Name:     "OpenAI",
		Protocol: agent.Chat,
		BaseURL:  "https://api.openai.com/v1",
		Models: []agent.ModelInfo{{
			ID:      "gpt-5",
			Name:    "GPT-5",
			Enabled: true,
			Capabilities: agent.Capabilities{
				Tools: agent.Supported,
				Input: []string{"text", "image"},
			},
		}},
	}}
	a.newWhiteboard("")
	tt.Frame()
	d := a.doc
	o := a.boardOptionsWith(nil, d)
	a.resources.installed = map[string]bool{}

	models := o.AI.Models(whiteboard.AIBob3D)
	if len(models) != 1 || models[0].Connection != "conn-openai" || !models[0].NeedsDownload {
		t.Fatalf("unexpected Bob models: %+v", models)
	}

	// Running before downloading Bob must fail with an actionable message.
	b := d.board
	id := b.AddAINode(whiteboard.AIBob3D, whiteboard.Point{}, o)
	b.Edit(o, func() {
		e := b.Scene.ElementByID(id)
		n := whiteboard.AINodeOf(e)
		defaults, err := n.Params.Bob.Values()
		if err != nil || defaults.RenderMode != "none" || defaults.VisualReview {
			t.Fatalf("new Bob node started with expensive render options: %+v, %v", defaults, err)
		}
		n.Params.Bob = model3d.BobOptions{}
		n.Connection, n.Model = "conn-openai", "gpt-5"
		n.Instruction = "Make a ceramic coffee mug"
		_ = whiteboard.SetAINode(e, n)
	})
	b.RunAI([]string{id}, false, false, o)
	if n := whiteboard.AINodeOf(b.Scene.ElementByID(id)); n.Output() != nil || !strings.Contains(n.Error, "Bob") {
		t.Fatalf("expected missing Bob engine error, got: %+v", n)
	}

	// Optional real end-to-end verification when Bob binary is supplied.
	src := os.Getenv("FREEFOLIO_BOB_TEST_ROOT")
	if src == "" || !localresource.Present(src, rt) {
		t.Skip("set FREEFOLIO_BOB_TEST_ROOT to a folder containing the verified Bob binary")
	}
	root := a.resources.resourceDirectory()
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	binBytes, err := os.ReadFile(filepath.Join(src, rt.File))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, rt.File), binBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	a.resources.installed[rt.ID] = true

	prov := &fakeBobProvider{}
	a.qa.provider = func(agent.Settings) agent.Provider { return prov }

	// 1. Provider AI modeling -> real GLB + real PNG path-traced render.
	b.RunAI([]string{id}, false, true, o)
	n := whiteboard.AINodeOf(b.Scene.ElementByID(id))
	if n.Error != "" || len(n.Outputs) < 2 {
		t.Fatalf("provider Bob modeling failed: error=%q outputs=%+v", n.Error, n.Outputs)
	}
	if n.Outputs[0].Kind != "3d" || !strings.HasSuffix(n.Outputs[0].Path, ".glb") {
		t.Fatalf("expected GLB primary output, got %+v", n.Outputs[0])
	}
	if n.Outputs[1].Kind != "image" || !strings.HasSuffix(n.Outputs[1].Path, ".png") {
		t.Fatalf("expected PNG render output, got %+v", n.Outputs[1])
	}
	if !strings.Contains(n.Params.Bob.Script, "cyl(0.04") || !strings.Contains(n.Params.Bob.Report, "水密通过") {
		t.Fatalf("expected persisted Bob script and watertight report: %+v", n.Params.Bob)
	}
	glbBytes, err := o.AI.ReadFile(n.Outputs[0].Path)
	if err != nil || !bytes.HasPrefix(glbBytes, []byte("glTF")) {
		t.Fatalf("invalid saved GLB: err=%v len=%d", err, len(glbBytes))
	}
	if _, err := model3d.Parse(glbBytes); err != nil {
		t.Fatalf("native 3D preview cannot parse Bob GLB: %v", err)
	}
	pngBytes, err := o.AI.ReadFile(n.Outputs[1].Path)
	if err != nil || !bytes.HasPrefix(pngBytes, []byte{0x89, 'P', 'N', 'G'}) {
		t.Fatalf("invalid saved PNG render: err=%v len=%d", err, len(pngBytes))
	}

}
