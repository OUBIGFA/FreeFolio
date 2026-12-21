package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/model3d"
)

type fakeBobEngine struct {
	specCalls    []string
	evalCalls    []string
	previewCalls []string
	inspectCalls int
	evalFn       func(script string, scene, full bool) (BobEvalOutput, error)
	previewFn    func(script string) (BobEvalOutput, error)
}

func (f *fakeBobEngine) Spec(_ context.Context, topic string) (string, error) {
	f.specCalls = append(f.specCalls, topic)
	return "Bob-Pipe: Z up, metres, degrees. box(sx,sy,sz) cyl(r,h)", nil
}

func (f *fakeBobEngine) Eval(_ context.Context, script string, scene, full bool) (BobEvalOutput, error) {
	f.evalCalls = append(f.evalCalls, script)
	if f.evalFn != nil {
		return f.evalFn(script, scene, full)
	}
	return BobEvalOutput{
		Report: model3d.BobEvalReport{
			OK:    true,
			Parts: map[string]model3d.BobPartReport{"part": {Faces: 24, Watertight: true, Components: 1}},
		},
		RawJSON: `{"ok":true,"parts":{"part":{"faces":24,"watertight":true,"components":1}}}`,
	}, nil
}

func (f *fakeBobEngine) RenderPreview(_ context.Context, script string, _ bool) (BobEvalOutput, error) {
	f.previewCalls = append(f.previewCalls, script)
	if f.previewFn != nil {
		return f.previewFn(script)
	}
	return BobEvalOutput{
		Report: model3d.BobEvalReport{
			OK:    true,
			Parts: map[string]model3d.BobPartReport{"part": {Faces: 24, Watertight: true, Components: 1}},
		},
		RawJSON:     `{"ok":true,"parts":{"part":{"faces":24,"watertight":true,"components":1}}}`,
		RenderBytes: []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a},
		RenderMIME:  "image/png",
	}, nil
}

func (f *fakeBobEngine) Inspect(_ context.Context, _ []byte, _ string) (model3d.BobInspectReport, error) {
	f.inspectCalls++
	return model3d.BobInspectReport{
		Raw:        "- ref.obj: V=8 F=6 WT=ok NM=0 B=0 g=0 vol=1 bbox=[-0.5,-0.5,0]..[0.5,0.5,1]",
		Verts:      8,
		Faces:      6,
		Watertight: true,
	}, nil
}

type scriptedProvider struct {
	replies []func(req Request) (Response, error)
	seen    []Request
}

func (sp *scriptedProvider) Complete(_ context.Context, req Request, _ func(Delta)) (Response, error) {
	idx := len(sp.seen)
	sp.seen = append(sp.seen, req)
	if idx >= len(sp.replies) {
		return Response{}, errors.New("unexpected extra Complete call")
	}
	return sp.replies[idx](req)
}

func TestBobModelOnlyFinishesAtCleanGeometry(t *testing.T) {
	options, err := model3d.NewBobOptions().Values()
	if err != nil {
		t.Fatal(err)
	}
	engine := &fakeBobEngine{}
	provider := &scriptedProvider{replies: []func(Request) (Response, error){func(req Request) (Response, error) {
		for _, tool := range req.Tools {
			if tool.Name == "bob_render_preview" {
				t.Fatal("model-only request exposed preview rendering")
			}
		}
		return Response{Message: Message{Role: Assistant, Calls: []ToolCall{{ID: "box", Name: "bob_eval", Args: `{"script":"part = box(1,1,1)"}`}}}}, nil
	}}}
	modeler := BobModeler{Provider: provider, Engine: engine}
	result, err := modeler.Run(context.Background(), BobModelRequest{Instruction: "Box", SupportsTools: true, SupportsVision: true, Options: options}, nil)
	if err != nil || result.Script == "" || len(provider.seen) != 1 || len(engine.previewCalls) != 0 || len(engine.evalCalls) != 1 {
		t.Fatalf("model-only result: %+v, requests: %d, err: %v", result, len(provider.seen), err)
	}
}

func TestBobModelerToolLoopFixesSyntaxAndVisualReview(t *testing.T) {
	engine := &fakeBobEngine{
		evalFn: func(script string, _ bool, _ bool) (BobEvalOutput, error) {
			if strings.Contains(script, "broken") {
				return BobEvalOutput{
					Report:  model3d.BobEvalReport{OK: false, Error: "line 1 col 5: syntax error"},
					RawJSON: `{"ok":false,"error":"line 1 col 5: syntax error"}`,
				}, nil
			}
			return BobEvalOutput{
				Report: model3d.BobEvalReport{
					OK:    true,
					Parts: map[string]model3d.BobPartReport{"mug": {Faces: 96, Watertight: true, Components: 1}},
				},
				RawJSON: `{"ok":true,"parts":{"mug":{"faces":96,"watertight":true,"components":1}}}`,
			}, nil
		},
	}
	provider := &scriptedProvider{
		replies: []func(req Request) (Response, error){
			func(req Request) (Response, error) {
				if len(req.Tools) < 3 {
					t.Fatalf("expected bob tools, got %d", len(req.Tools))
				}
				return Response{Message: Message{
					Role: Assistant,
					Calls: []ToolCall{{
						ID:   "call-1",
						Name: "bob_eval",
						Args: `{"script":"mug = broken("}`,
					}},
				}}, nil
			},
			func(req Request) (Response, error) {
				last := req.Messages[len(req.Messages)-1]
				if last.Role != ToolRole || !strings.Contains(last.Text, "syntax error") {
					t.Fatalf("expected syntax error tool feedback, got %+v", last)
				}
				return Response{Message: Message{
					Role: Assistant,
					Calls: []ToolCall{{
						ID:   "call-2",
						Name: "bob_eval",
						Args: `{"script":"mug = cyl(0.04, 0.09, z0=0) | shell(0.004) | mat(\"ceramic\")"}`,
					}},
				}}, nil
			},
			func(_ Request) (Response, error) {
				return Response{Message: Message{Role: Assistant, Text: "Created a watertight ceramic mug."}}, nil
			},
			// Visual review turn receives preview PNG on User message and refines material color.
			func(req Request) (Response, error) {
				if len(req.Messages) != 1 || len(req.Messages[0].Parts) != 1 || req.Messages[0].Parts[0].Type != "image" {
					t.Fatalf("expected visual review image attachment, got %+v", req.Messages)
				}
				return Response{Message: Message{
					Role: Assistant,
					Text: "```pipe\nmug = cyl(0.04, 0.09, z0=0) | shell(0.004) | mat(\"ceramic\", color=(0.2, 0.4, 0.7))\n```",
				}}, nil
			},
		},
	}

	vals, _ := (model3d.BobOptions{}).Values()
	var turns, toolResults int
	modeler := &BobModeler{Provider: provider, Engine: engine, OnEvent: func(event Event) {
		switch event.Kind {
		case StepDone:
			turns++
		case ToolDone:
			toolResults++
		}
	}}
	var stages []string
	res, err := modeler.Run(context.Background(), BobModelRequest{
		Instruction:    "A ceramic coffee mug",
		Options:        vals,
		SupportsTools:  true,
		SupportsVision: true,
	}, func(p BobProgress) { stages = append(stages, p.Stage) })
	if err != nil {
		t.Fatalf("BobModeler.Run failed: %v", err)
	}
	if !strings.Contains(res.Script, "color=(0.2, 0.4, 0.7)") {
		t.Fatalf("expected visual review refined script, got: %s", res.Script)
	}
	if len(engine.previewCalls) != 1 {
		t.Fatalf("expected 1 preview render for visual review, got %d", len(engine.previewCalls))
	}
	if len(stages) == 0 {
		t.Fatal("expected progress updates")
	}
	if turns != res.Steps || toolResults != 2 {
		t.Fatalf("received %d/%d turns and %d tool results", turns, res.Steps, toolResults)
	}
}

func TestBobModelerFallbackWhenToolsRejected(t *testing.T) {
	engine := &fakeBobEngine{
		evalFn: func(script string, _ bool, _ bool) (BobEvalOutput, error) {
			if strings.Contains(script, "gap") {
				return BobEvalOutput{
					Report: model3d.BobEvalReport{
						OK:       true,
						Parts:    map[string]model3d.BobPartReport{"a": {Faces: 12, Watertight: true, Components: 1}},
						Warnings: []string{"parts almost touch"},
					},
					RawJSON: `{"ok":true,"warnings":["parts almost touch"]}`,
				}, nil
			}
			return BobEvalOutput{
				Report:  model3d.BobEvalReport{OK: true, Parts: map[string]model3d.BobPartReport{"a": {Faces: 12, Watertight: true, Components: 1}}},
				RawJSON: `{"ok":true,"parts":{"a":{"faces":12,"watertight":true,"components":1}}}`,
			}, nil
		},
	}
	provider := &scriptedProvider{
		replies: []func(req Request) (Response, error){
			func(_ Request) (Response, error) {
				return Response{}, &APIError{Status: 400, Message: "tools are not supported for this model"}
			},
			func(_ Request) (Response, error) {
				return Response{Message: Message{Role: Assistant, Text: "```pipe\na = box(1,1,1) # gap\n```"}}, nil
			},
			func(req Request) (Response, error) {
				last := req.Messages[len(req.Messages)-1]
				if !strings.Contains(last.Text, "parts almost touch") {
					t.Fatalf("expected warning feedback in fallback loop, got: %s", last.Text)
				}
				return Response{Message: Message{Role: Assistant, Text: "```pipe\na = box(1,1,1)\n```"}}, nil
			},
		},
	}
	falseVal := false
	vals, _ := (model3d.BobOptions{VisualReview: &falseVal}).Values()
	modeler := &BobModeler{Provider: provider, Engine: engine}
	res, err := modeler.Run(context.Background(), BobModelRequest{
		Instruction:   "A simple box",
		Options:       vals,
		SupportsTools: true,
	}, nil)
	if err != nil {
		t.Fatalf("fallback run failed: %v", err)
	}
	if strings.Contains(res.Script, "gap") || res.Script != "a = box(1,1,1)" {
		t.Fatalf("unexpected final script: %q", res.Script)
	}
}

func TestBobModelerVisualReviewRejectionKeepsVerifiedScript(t *testing.T) {
	engine := &fakeBobEngine{}
	provider := &scriptedProvider{
		replies: []func(req Request) (Response, error){
			func(_ Request) (Response, error) {
				return Response{Message: Message{Role: Assistant, Text: "```pipe\np = box(1,1,1)\n```"}}, nil
			},
			func(_ Request) (Response, error) {
				return Response{}, &APIError{Status: 400, Message: "image input not supported"}
			},
		},
	}
	vals, _ := (model3d.BobOptions{}).Values()
	modeler := &BobModeler{Provider: provider, Engine: engine}
	res, err := modeler.Run(context.Background(), BobModelRequest{
		Instruction:    "A cube",
		Options:        vals,
		SupportsTools:  false,
		SupportsVision: true,
	}, nil)
	if err != nil {
		t.Fatalf("expected graceful degradation on visual review error, got: %v", err)
	}
	if res.Script != "p = box(1,1,1)" {
		t.Fatalf("unexpected script: %q", res.Script)
	}
}

func TestExtractBobScript(t *testing.T) {
	reply := "Here is the script:\n```pipe\npart = box(1, 1, 1)\n```\nDone."
	if got := extractBobScript(reply); got != "part = box(1, 1, 1)" {
		t.Fatalf("got %q", got)
	}
	raw := "part = cyl(0.5, 1.0, z0=0) | smooth()"
	if got := extractBobScript(raw); got != raw {
		t.Fatalf("got %q", got)
	}
}

func TestBobModelerRecoversFromToolOutputLimit(t *testing.T) {
	engine := &fakeBobEngine{}
	provider := &scriptedProvider{replies: []func(Request) (Response, error){
		func(req Request) (Response, error) {
			return Response{
				Message:      Message{Role: Assistant, Calls: []ToolCall{{ID: "call_1", Name: "bob_eval", Args: `{"script":"part = box(`}}},
				FinishReason: "length",
			}, errors.Join(ErrIncomplete, errors.New("output limit reached"))
		},
		func(req Request) (Response, error) {
			return Response{
				Message:      Message{Role: Assistant, Text: "```pipe\npart = box(1, 1, 1)\n```"},
				FinishReason: "stop",
			}, nil
		},
	}}
	falseVal := false
	vals, _ := (model3d.BobOptions{VisualReview: &falseVal, RenderMode: "none"}).Values()
	var checkpoints []BobCheckpoint
	modeler := &BobModeler{
		Provider:     provider,
		Engine:       engine,
		OnCheckpoint: func(cp BobCheckpoint) { checkpoints = append(checkpoints, cp) },
	}
	res, err := modeler.Run(context.Background(), BobModelRequest{
		Instruction:     "Make a box",
		Options:         vals,
		SupportsTools:   true,
		ContextWindow:   200_000,
		MaxOutputTokens: 32_000,
		AutoCompact:     true,
	}, nil)
	if err != nil || res.Script != "part = box(1, 1, 1)" {
		t.Fatalf("expected fallback recovery from tool output limit, got res=%+v err=%v", res, err)
	}
	if len(checkpoints) == 0 {
		t.Fatal("expected checkpoint to be emitted")
	}
}

func TestBobModelerCheckpointsAndResumesWithoutRestarting(t *testing.T) {
	engine := &fakeBobEngine{
		evalFn: func(script string, _ bool, _ bool) (BobEvalOutput, error) {
			if strings.Contains(script, "broken") {
				return BobEvalOutput{
					Report:  model3d.BobEvalReport{OK: false, Error: "line 1: bad radius"},
					RawJSON: `{"ok":false,"error":"line 1: bad radius"}`,
				}, nil
			}
			return BobEvalOutput{
				Report:  model3d.BobEvalReport{OK: true, Parts: map[string]model3d.BobPartReport{"vase": {Faces: 48, Watertight: true, Components: 1}}},
				RawJSON: `{"ok":true,"parts":{"vase":{"faces":48,"watertight":true,"components":1}}}`,
			}, nil
		},
	}
	// Run 1 fails with a transient error after producing a draft script & diagnostic.
	run1Provider := &scriptedProvider{replies: []func(Request) (Response, error){
		func(req Request) (Response, error) {
			return Response{Message: Message{Role: Assistant, Text: "```pipe\nvase = broken(1)\n```"}, FinishReason: "stop"}, nil
		},
		func(req Request) (Response, error) {
			return Response{}, errors.New("network dropped")
		},
	}}
	falseVal := false
	vals, _ := (model3d.BobOptions{VisualReview: &falseVal, RenderMode: "none", MaxSteps: 3}).Values()
	var lastCP BobCheckpoint
	m1 := &BobModeler{
		Provider:     run1Provider,
		Engine:       engine,
		OnCheckpoint: func(cp BobCheckpoint) { lastCP = cp },
	}
	if _, err := m1.Run(context.Background(), BobModelRequest{Instruction: "A vase", Options: vals}, nil); err == nil {
		t.Fatal("expected run 1 to fail on network drop")
	}
	if lastCP.Script != "vase = broken(1)" || !strings.Contains(lastCP.Diagnostic, "bad radius") || len(lastCP.History) == 0 {
		t.Fatalf("unexpected checkpoint: %+v", lastCP)
	}
	// Run 2 resumes from checkpoint without starting over.
	var sawPriorScript, sawPriorDiag bool
	run2Provider := &scriptedProvider{replies: []func(Request) (Response, error){
		func(req Request) (Response, error) {
			last := req.Messages[len(req.Messages)-1].Text
			sawPriorScript = strings.Contains(last, "vase = broken(1)")
			sawPriorDiag = strings.Contains(last, "bad radius")
			return Response{Message: Message{Role: Assistant, Text: "```pipe\nvase = cyl(0.05, 0.2, z0=0)\n```"}, FinishReason: "stop"}, nil
		},
	}}
	m2 := &BobModeler{Provider: run2Provider, Engine: engine}
	res, err := m2.Run(context.Background(), BobModelRequest{
		Instruction:      "A vase",
		Options:          vals,
		ExistingScript:   lastCP.Script,
		ResumeHistory:    lastCP.History,
		ResumePartial:    lastCP.PartialText,
		ResumeDiagnostic: lastCP.Diagnostic,
	}, nil)
	if err != nil || res.Script != "vase = cyl(0.05, 0.2, z0=0)" {
		t.Fatalf("resume run failed: res=%+v err=%v", res, err)
	}
	if !sawPriorScript || !sawPriorDiag {
		t.Fatalf("resumed run did not receive prior script/diagnostic: script=%v diag=%v", sawPriorScript, sawPriorDiag)
	}
}
