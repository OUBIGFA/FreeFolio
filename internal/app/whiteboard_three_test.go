package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/localresource"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

type threeProvider struct{ calls int }

func (provider *threeProvider) Complete(_ context.Context, request agent.Request, _ func(agent.Delta)) (agent.Response, error) {
	provider.calls++
	prompt := request.Messages[len(request.Messages)-1].Text
	if strings.Contains(prompt, "Connected input: obj") {
		return agent.Response{Message: agent.Message{Role: agent.Assistant, Text: "input.scale.x=2; scene.add(input)"}}, nil
	}
	reply := "scene.add("
	if provider.calls == 2 {
		if !strings.Contains(prompt, "SyntaxError") || !strings.Contains(prompt, reply) || strings.Contains(prompt, "freefolio-three-") {
			return agent.Response{}, errors.New("missing or unsafe diagnostic")
		}
		reply = "```js\nscene.add(new THREE.Mesh(new THREE.BoxGeometry(2,2,2),new THREE.MeshStandardMaterial()))\n```"
	}
	return agent.Response{Message: agent.Message{Role: agent.Assistant, Text: reply}}, nil
}

func TestThreeWhiteboardPipeline(t *testing.T) {
	app, tester := newTestApp(t)
	app.prefs.AI.Connections = []prefs.AIConnection{{ID: "test-chat", Name: "Test", Protocol: agent.Chat, Models: []agent.ModelInfo{{ID: "model", Name: "model", Enabled: true}}}}
	app.newWhiteboard("")
	tester.Frame()
	board := app.doc.board
	options := app.boardOptionsWith(nil, app.doc)
	models := options.AI.Models(whiteboard.AIThree3D)
	if len(models) != 1 || !models[0].NeedsDownload {
		t.Fatalf("missing availability: %+v", models)
	}
	root := os.Getenv("FREEFOLIO_THREE_TEST_ROOT")
	if root == "" || os.Getenv("FREEFOLIO_OPENCLARE_TEST_ROOT") != root {
		t.Skip("provide the three modeling resources")
	}
	app.prefs.ResourceDir = root
	provider := &threeProvider{}
	app.qa.provider = func(agent.Settings) agent.Provider { return provider }
	models = options.AI.Models(whiteboard.AIThree3D)
	if len(models) != 1 || models[0].NeedsDownload {
		t.Fatalf("installed: %+v", models)
	}
	first := board.AddAINode(whiteboard.AIThree3D, whiteboard.Point{200, 300}, options)
	if node := whiteboard.AINodeOf(board.Scene.ElementByID(first)); node.Connection != "test-chat" {
		t.Fatalf("unexpected automatic provider: %q", node.Connection)
	}
	second := board.AddAINode(whiteboard.AIThree3D, whiteboard.Point{600, 300}, options)
	last := board.AddAINode(whiteboard.AIRetopo, whiteboard.Point{1000, 300}, options)
	change := func(id string, update func(*whiteboard.AINode)) {
		element := board.Scene.ElementByID(id)
		node := whiteboard.AINodeOf(element)
		update(node)
		if err := whiteboard.SetAINode(element, node); err != nil {
			t.Fatal(err)
		}
	}
	board.Edit(options, func() {
		change(first, func(node *whiteboard.AINode) {
			node.Connection, node.Model, node.Instruction = "test-chat", "model", "Create a cube"
		})
		change(second, func(node *whiteboard.AINode) {
			node.Connection, node.Model = "test-chat", "model"
			node.Connect("model3d", first)
			node.Params.Three = model3d.ThreeOptions{Format: "obj"}
		})
		change(last, func(node *whiteboard.AINode) {
			node.Connection, node.Model = "local-remesh", "openclare"
			node.Connect("model3d", second)
			node.Params.OpenClare = model3d.OpenClareOptions{Target: 300, UV: "atlas"}
		})
	})
	board.RunAI([]string{last}, true, false, options)
	for index, id := range []string{first, second, last} {
		node := whiteboard.AINodeOf(board.Scene.ElementByID(id))
		if node.Error != "" || node.Output() == nil || node.Output().Kind != "3d" || node.InputHash == "" {
			t.Fatalf("step %d: %s, runs=%d, calls=%d", index, node.Error, node.Runs, provider.calls)
		}
		data, err := options.AI.ReadFile(node.Output().Path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = model3d.Parse(data); err != nil {
			t.Fatal(err)
		}
		if index == 0 && !strings.Contains(node.ModelScript(), "BoxGeometry") || index == 1 && !strings.Contains(node.ModelScript(), "input.scale.x") || index == 2 && !bytes.Contains(data, []byte("vt ")) {
			t.Fatalf("step %d output invalid", index)
		}
	}
	if provider.calls != 3 {
		t.Fatalf("provider calls: %d", provider.calls)
	}
	if os.Getenv("FREEFOLIO_SNAPSHOT") != "" {
		tester.SetSize(1500, 900)
		settle(tester)
		savePNG(t, filepath.Join(snapshotDir(t, ""), "three-pipeline.png"), tester)
	}
}

func TestScultaNodeUsesDedicatedAvailabilityAndChatModelsWithReasoning(t *testing.T) {
	app, tester := newTestApp(t)
	app.prefs.AI.Connections = []prefs.AIConnection{{
		ID:       "google-conn",
		Name:     "Google Gemini",
		Vendor:   "google",
		Protocol: agent.Gemini,
		Models: []agent.ModelInfo{{
			ID:      "gemini-4-helium",
			Name:    "Gemini 4 Helium",
			Enabled: true,
			Capabilities: agent.Capabilities{
				Reasoning: agent.Supported,
				Efforts:   []string{"minimal", "low", "medium", "high", "xhigh"},
			},
		}},
	}}
	app.newWhiteboard("")
	tester.Frame()
	options := app.boardOptionsWith(nil, app.doc)
	models := options.AI.Models(whiteboard.AISculta3D)
	if len(models) != 1 || models[0].Connection != "google-conn" || models[0].Model != "gemini-4-helium" {
		t.Fatalf("expected only chat models for Sculta, got %+v", models)
	}
	if !models[0].NeedsDownload || !strings.Contains(models[0].Unavailable, "Sculta") {
		t.Fatalf("Sculta availability should check ScultaPack, got %+v", models[0])
	}
	hasReasoning := false
	for _, field := range models[0].TextControls {
		if field.Key == "text.reasoning" && len(field.Choices) == 6 {
			hasReasoning = true
		}
	}
	if !hasReasoning {
		t.Fatalf("Sculta model missing reasoning controls: %+v", models[0].TextControls)
	}
}

func TestBoardAIDefaultRemembersLast3DModelAcrossRoles(t *testing.T) {
	a, _ := newTestApp(t)
	a.prefs.AI.Connections = []prefs.AIConnection{
		{ID: "conn-a", Name: "Provider A", Protocol: agent.Chat, Models: []agent.ModelInfo{{ID: "model-a", Enabled: true}}},
		{ID: "conn-b", Name: "Provider B", Protocol: agent.Chat, Models: []agent.ModelInfo{{ID: "model-b", Enabled: true}}},
	}
	a.resources.dir = a.resources.resourceDirectory()
	a.resources.installed = map[string]bool{}
	if pack, ok := localresource.ThreePack(); ok {
		a.resources.installed[pack.ID] = true
	}
	if pack, ok := localresource.ScultaPack(); ok {
		a.resources.installed[pack.ID] = true
	}
	if rt, ok := localresource.BobRuntime(); ok {
		a.resources.installed[rt.ID] = true
	}
	models := a.boardAI.boardAIModels(whiteboard.AIBob3D)
	var saved editor.BoardAIModel
	for _, m := range models {
		if m.Connection == "conn-b" && m.Model == "model-b" {
			saved = m
		}
	}
	if saved.Connection == "" || saved.NeedsDownload || saved.Unavailable != "" {
		t.Fatalf("expected available provider model for Bob, got %+v", models)
	}
	a.prefs.AI.Whiteboard = map[string]prefs.AIModelRef{
		string(whiteboard.AIBob3D): {Connection: saved.Connection, Model: saved.Model},
	}
	for _, role := range []whiteboard.AIRole{whiteboard.AIThree3D, whiteboard.AISculta3D, whiteboard.AIBob3D} {
		if got := a.boardAI.boardAIDefault(role); got.Connection != "conn-b" || got.Model != "model-b" {
			t.Fatalf("%s default = %+v, want remembered conn-b/model-b", role, got)
		}
	}
}
