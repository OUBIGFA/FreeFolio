package agent

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/model3d"
)

const (
	bobMaxPreviewImageBytes = 700_000
	bobMaxToolJSONChars     = 12_000
)

func bobToolJSONLimit(contextWindow int) int {
	if contextWindow <= 0 {
		return bobMaxToolJSONChars
	}
	return min(60_000, max(4000, contextWindow/4))
}

// BobCheckpoint captures intermediate modeling progress so an interrupted run
// can continue from where it stopped instead of starting over.
type BobCheckpoint struct {
	Script      string
	PartialText string
	Diagnostic  string
	History     []Message
	Stage       string
	Step        int
	Reason      string
}

// BobEvalOutput is one local Bob engine evaluation or preview render result.
type BobEvalOutput struct {
	Report      model3d.BobEvalReport
	RawJSON     string
	RenderBytes []byte
	RenderMIME  string
}

// BobEngine abstracts the local Bob binary for the provider-AI modeling loop.
type BobEngine interface {
	Spec(ctx context.Context, topic string) (string, error)
	Eval(ctx context.Context, script string, scene, full bool) (BobEvalOutput, error)
	RenderPreview(ctx context.Context, script string, scene bool) (BobEvalOutput, error)
	Inspect(ctx context.Context, data []byte, format string) (model3d.BobInspectReport, error)
}

// BobProgress reports structured modeling stages for UI localization.
type BobProgress struct {
	Stage    string
	Step     int
	MaxSteps int
	Detail   string
}

// BobModelRequest holds all inputs for one provider-AI Bob modeling run.
type BobModelRequest struct {
	Instruction          string
	ContextTexts         []string
	ReferenceImages      []ContentPart
	ReferenceModelName   string
	ReferenceModelFormat string
	ReferenceModelData   []byte
	ExistingScript       string
	Options              model3d.BobValues
	SupportsTools        bool
	SupportsVision       bool
	ContextWindow        int
	MaxOutputTokens      int
	AutoCompact          bool
	ResumeHistory        []Message
	ResumePartial        string
	ResumeDiagnostic     string
}

// BobModelResult is the verified script and report produced by BobModeler.
type BobModelResult struct {
	Script  string
	Report  model3d.BobEvalReport
	RawJSON string
	Summary string
	Steps   int
}

// BobModeler orchestrates a provider LLM and a local Bob engine to write,
// verify, visually inspect, and refine parametric 3D scenes.
type BobModeler struct {
	Provider     Provider
	Engine       BobEngine
	OnEvent      func(Event)
	OnCheckpoint func(BobCheckpoint)
	Retries      int
	Wait         func(ctx context.Context, attempt int) error
}

type bobCandidate struct {
	script         string
	report         model3d.BobEvalReport
	rawJSON        string
	preview        []byte
	score          int
	lastScript     string
	lastDiagnostic string
}

func scoreBobReport(report model3d.BobEvalReport) int {
	if !report.OK || len(report.Parts) == 0 {
		return 0
	}
	score := 1
	if report.AllWatertight() {
		score += 2
	}
	if len(report.Warnings) == 0 {
		score += 1
	}
	return score
}

func (best *bobCandidate) consider(script string, out BobEvalOutput) {
	score := scoreBobReport(out.Report)
	if score == 0 {
		return
	}
	// Prefer strictly higher quality; on equal quality prefer the newer refinement.
	if score >= best.score {
		if best.script != script {
			best.preview = nil
		}
		best.script = script
		best.report = out.Report
		best.rawJSON = out.RawJSON
		if len(out.RenderBytes) > 0 {
			best.preview = out.RenderBytes
		}
		best.score = score
	}
}

// Run executes the complete provider-AI Bob modeling workflow.
func (bm *BobModeler) Run(ctx context.Context, req BobModelRequest, onProgress func(BobProgress)) (BobModelResult, error) {
	if bm.Provider == nil {
		return BobModelResult{}, errors.New("bob modeler requires a provider")
	}
	if bm.Engine == nil {
		return BobModelResult{}, errors.New("bob modeler requires a Bob engine")
	}
	reportProgress := func(stage string, step, maxSteps int, detail string) {
		if onProgress != nil {
			onProgress(BobProgress{Stage: stage, Step: step, MaxSteps: maxSteps, Detail: detail})
		}
	}

	reportProgress("spec", 0, req.Options.MaxSteps, "")
	coreSpec, err := bm.Engine.Spec(ctx, "")
	if err != nil {
		return BobModelResult{}, fmt.Errorf("load bob spec: %w", err)
	}

	var refInspect *model3d.BobInspectReport
	if len(req.ReferenceModelData) > 0 {
		reportProgress("inspect", 0, req.Options.MaxSteps, req.ReferenceModelName)
		if insp, ierr := bm.Engine.Inspect(ctx, req.ReferenceModelData, req.ReferenceModelFormat); ierr == nil {
			refInspect = &insp
		}
	}

	best := &bobCandidate{}
	var summary string
	var totalSteps int

	if req.SupportsTools {
		usedFallback, toolSummary, steps, err := bm.runToolLoop(ctx, req, coreSpec, refInspect, best, reportProgress)
		totalSteps += steps
		if err != nil {
			if ctx.Err() != nil {
				return BobModelResult{}, ctx.Err()
			}
			if !usedFallback {
				return BobModelResult{}, err
			}
		}
		summary = toolSummary
		if best.score == 0 && usedFallback {
			fallbackReq := req
			if best.lastScript != "" && strings.TrimSpace(fallbackReq.ExistingScript) == "" {
				fallbackReq.ExistingScript = best.lastScript
				fallbackReq.Options.IterativeEdit = true
			}
			if best.lastDiagnostic != "" && fallbackReq.ResumeDiagnostic == "" {
				fallbackReq.ResumeDiagnostic = best.lastDiagnostic
			}
			fbSummary, fbSteps, fbErr := bm.runScriptLoop(ctx, fallbackReq, coreSpec, refInspect, best, reportProgress)
			totalSteps += fbSteps
			if fbErr != nil {
				return BobModelResult{}, fbErr
			}
			summary = fbSummary
		}
	} else {
		fbSummary, fbSteps, err := bm.runScriptLoop(ctx, req, coreSpec, refInspect, best, reportProgress)
		totalSteps += fbSteps
		if err != nil {
			return BobModelResult{}, err
		}
		summary = fbSummary
	}

	if best.score == 0 {
		return BobModelResult{}, errors.New("AI 未能生成可通过 Bob 校验的 3D 脚本")
	}

	if req.Options.VisualReview && req.SupportsVision && ctx.Err() == nil {
		if revSummary, revSteps := bm.runVisualReview(ctx, req, coreSpec, best, reportProgress); revSteps > 0 {
			totalSteps += revSteps
			if revSummary != "" {
				summary = revSummary
			}
		}
	}

	return BobModelResult{
		Script:  strings.TrimSpace(best.script),
		Report:  best.report,
		RawJSON: best.rawJSON,
		Summary: strings.TrimSpace(summary),
		Steps:   totalSteps,
	}, nil
}

func (bm *BobModeler) runToolLoop(
	ctx context.Context,
	req BobModelRequest,
	coreSpec string,
	refInspect *model3d.BobInspectReport,
	best *bobCandidate,
	reportProgress func(string, int, int, string),
) (fallback bool, summary string, steps int, err error) {
	maxSteps := max(1, req.Options.MaxSteps)
	evalCount := 0
	jsonLimit := bobToolJSONLimit(req.ContextWindow)
	emitCheckpoint := func(stage string, step int, partial, reason string, history []Message) {
		if bm.OnCheckpoint == nil {
			return
		}
		script := strings.TrimSpace(best.script)
		if script == "" {
			script = strings.TrimSpace(best.lastScript)
		}
		if script == "" && strings.TrimSpace(partial) != "" {
			script = extractBobScript(partial)
		}
		if script == "" && strings.TrimSpace(partial) == "" && len(history) == 0 {
			return
		}
		saved := NeutralHistory(history)
		RepairToolPairs(&saved)
		bm.OnCheckpoint(BobCheckpoint{
			Script:      script,
			PartialText: strings.TrimSpace(partial),
			Diagnostic:  strings.TrimSpace(best.lastDiagnostic),
			History:     saved,
			Stage:       stage,
			Step:        step,
			Reason:      reason,
		})
	}

	tools := []Tool{
		{
			Spec: ToolSpec{
				Name:        "bob_spec",
				Description: "Read Bob's language specification for an advanced topic: materials, scene, anim, sculta, cli, or all.",
				Parameters:  json.RawMessage(`{"type":"object","properties":{"topic":{"type":"string","enum":["core","materials","scene","anim","sculta","cli","all"]}},"required":["topic"]}`),
			},
			Run: func(ctx context.Context, raw json.RawMessage) (string, error) {
				var args struct {
					Topic string `json:"topic"`
				}
				if err := json.Unmarshal(raw, &args); err != nil {
					return "", err
				}
				reportProgress("spec", evalCount, maxSteps, args.Topic)
				return bm.Engine.Spec(ctx, args.Topic)
			},
		},
		{
			Spec: ToolSpec{
				Name:        "bob_eval",
				Description: "Run a complete Bob .pipe script and return JSON geometry checks (watertight, components, genus, volume, bbox, warnings) or exact line/column syntax errors. Always call this to verify your script.",
				Parameters:  json.RawMessage(`{"type":"object","properties":{"script":{"type":"string","description":"Complete Bob .pipe script"},"scene":{"type":"boolean","description":"Export/evaluate full scene (default true)"},"full":{"type":"boolean","description":"Include vertex/triangle/surface_area metrics"}},"required":["script"]}`),
			},
			Mutates: true,
			Run: func(ctx context.Context, raw json.RawMessage) (string, error) {
				var args struct {
					Script string `json:"script"`
					Scene  *bool  `json:"scene"`
					Full   bool   `json:"full"`
				}
				if err := json.Unmarshal(raw, &args); err != nil {
					return "", err
				}
				script := normalizeBobScript(args.Script)
				if script == "" {
					return "", errors.New("script must not be empty")
				}
				if evalCount >= maxSteps {
					return "", ErrIncomplete
				}
				evalCount++
				reportProgress("eval", min(evalCount, maxSteps), maxSteps, "")
				sceneFlag := req.Options.Scene
				if args.Scene != nil {
					sceneFlag = *args.Scene
				}
				out, err := bm.Engine.Eval(ctx, script, sceneFlag, args.Full)
				if err != nil {
					return "", err
				}
				best.lastScript = script
				if !out.Report.OK {
					best.lastDiagnostic = out.Report.Error
				} else if len(out.Report.Warnings) > 0 {
					best.lastDiagnostic = strings.Join(out.Report.Warnings, "; ")
				} else {
					best.lastDiagnostic = ""
				}
				best.consider(script, out)
				emitCheckpoint("eval", evalCount, "", "", nil)
				return formatBobToolFeedback(out, jsonLimit), nil
			},
		},
	}
	if req.Options.VisualReview || req.Options.RenderMode != "none" {
		tools = append(tools, Tool{
			Spec: ToolSpec{
				Name:        "bob_render_preview",
				Description: "Run a fast preview path-trace render (400px, 8 spp) of a Bob script to verify camera framing, lighting and render diagnostics.",
				Parameters:  json.RawMessage(`{"type":"object","properties":{"script":{"type":"string","description":"Complete Bob .pipe script"}},"required":["script"]}`),
			},
			Mutates: true,
			Run: func(ctx context.Context, raw json.RawMessage) (string, error) {
				var args struct {
					Script string `json:"script"`
				}
				if err := json.Unmarshal(raw, &args); err != nil {
					return "", err
				}
				script := normalizeBobScript(args.Script)
				if script == "" {
					return "", errors.New("script must not be empty")
				}
				reportProgress("preview", min(max(evalCount, 1), maxSteps), maxSteps, "")
				out, err := bm.Engine.RenderPreview(ctx, script, req.Options.Scene)
				if err != nil {
					return "", err
				}
				best.lastScript = script
				best.consider(script, out)
				emitCheckpoint("preview", evalCount, "", "", nil)
				return formatBobToolFeedback(out, jsonLimit), nil
			},
		})
	}
	if len(req.ReferenceModelData) > 0 {
		tools = append(tools, Tool{
			Spec: ToolSpec{
				Name:        "bob_inspect",
				Description: "Inspect the connected upstream 3D reference model and return its vertex/face counts, watertight status, genus, volume and bounding box.",
				Parameters:  json.RawMessage(`{"type":"object","properties":{}}`),
			},
			Run: func(ctx context.Context, _ json.RawMessage) (string, error) {
				if refInspect != nil {
					return refInspect.Raw, nil
				}
				insp, err := bm.Engine.Inspect(ctx, req.ReferenceModelData, req.ReferenceModelFormat)
				if err != nil {
					return "", err
				}
				return insp.Raw, nil
			},
		})
	}

	system := buildBobSystemPrompt(coreSpec, req.Options, true)
	initial := buildBobInitialHistory(req, refInspect, true)
	ag := &Agent{
		Provider: bm.Provider,
		System:   system,
		Tools:    tools,
		MaxSteps: max(maxSteps*3, maxSteps+6),
		stopAfterTools: func() bool {
			return evalCount >= maxSteps || req.Options.RenderMode == "none" && best.score == 4
		},
		ContextWindow:    req.ContextWindow,
		MaxOutputTokens:  req.MaxOutputTokens,
		Compaction:       CompactionConfig{Enabled: req.AutoCompact, ContextWindow: req.ContextWindow, MaxOutputTokens: req.MaxOutputTokens},
		EnablePruneTool:  true,
		SelfHeal:         true,
		MaxContinuations: 3,
		EmptyRetries:     1,
		Retries:          max(bm.Retries, 1),
		Wait:             bm.Wait,
	}
	reportProgress("model", 1, maxSteps, "")
	res, runErr := ag.RunSession(ctx, initial, bm.OnEvent)
	steps = res.Steps
	if runErr != nil {
		if ctx.Err() != nil {
			emitCheckpoint("model", evalCount, res.Partial.Text, "canceled", res.History)
			return false, "", steps, ctx.Err()
		}
		if best.score > 0 {
			return false, "", steps, nil
		}
		if isToolUnsupportedError(runErr) {
			return true, "", steps, nil
		}
		if errors.Is(runErr, ErrIncomplete) && res.FinishReason == "length" {
			if res.Partial.Text != "" {
				best.lastDiagnostic = "previous tool call hit output token limit; return the complete .pipe script concisely in a ```pipe code block"
			}
			emitCheckpoint("model", evalCount, res.Partial.Text, "length", res.History)
			return true, "", steps, nil
		}
		emitCheckpoint("model", evalCount, res.Partial.Text, runErr.Error(), res.History)
		return false, "", steps, runErr
	}
	if evalCount >= maxSteps && best.score == 0 {
		emitCheckpoint("eval", evalCount, res.FinalText(), ErrIncomplete.Error(), res.History)
		return false, "", steps, ErrIncomplete
	}
	summary = res.FinalText()
	// If the provider answered with a script directly without calling bob_eval,
	// evaluate it and run repair turns if needed.
	if best.score == 0 {
		if extracted := extractBobScript(summary); extracted != "" {
			out, evalErr := bm.Engine.Eval(ctx, extracted, req.Options.Scene, false)
			if evalErr == nil {
				best.consider(extracted, out)
				if best.score >= 4 {
					return false, summary, steps, nil
				}
			}
		}
		return true, summary, steps, nil
	}
	return false, summary, steps, nil
}

func (bm *BobModeler) runScriptLoop(
	ctx context.Context,
	req BobModelRequest,
	coreSpec string,
	refInspect *model3d.BobInspectReport,
	best *bobCandidate,
	reportProgress func(string, int, int, string),
) (string, int, error) {
	maxSteps := req.Options.MaxSteps
	if maxSteps < 1 {
		maxSteps = 1
	}
	jsonLimit := bobToolJSONLimit(req.ContextWindow)
	system := buildBobSystemPrompt(coreSpec, req.Options, false)
	history := buildBobInitialHistory(req, refInspect, false)
	ag := &Agent{
		Provider:         bm.Provider,
		System:           system,
		MaxSteps:         6,
		ContextWindow:    req.ContextWindow,
		MaxOutputTokens:  req.MaxOutputTokens,
		Compaction:       CompactionConfig{Enabled: req.AutoCompact, ContextWindow: req.ContextWindow, MaxOutputTokens: req.MaxOutputTokens},
		SelfHeal:         true,
		MaxContinuations: 3,
		EmptyRetries:     1,
		Retries:          max(bm.Retries, 1),
		Wait:             bm.Wait,
	}

	emitCheckpoint := func(stage string, step int, partial, reason string) {
		if bm.OnCheckpoint == nil {
			return
		}
		script := strings.TrimSpace(best.script)
		if script == "" {
			script = strings.TrimSpace(best.lastScript)
		}
		if script == "" && strings.TrimSpace(partial) != "" {
			script = extractBobScript(partial)
		}
		if script == "" && strings.TrimSpace(partial) == "" && len(history) == 0 {
			return
		}
		saved := NeutralHistory(history)
		RepairToolPairs(&saved)
		bm.OnCheckpoint(BobCheckpoint{
			Script:      script,
			PartialText: strings.TrimSpace(partial),
			Diagnostic:  strings.TrimSpace(best.lastDiagnostic),
			History:     saved,
			Stage:       stage,
			Step:        step,
			Reason:      reason,
		})
	}

	var lastErr string
	var lastReply string
	steps := 0
	for attempt := 1; attempt <= maxSteps; attempt++ {
		reportProgress("model", attempt, maxSteps, "")
		res, err := ag.RunSession(ctx, history, bm.OnEvent)
		steps += max(res.Steps, 1)
		if res.Replaced && len(res.History) > 0 {
			history = res.History
		}
		if err != nil {
			if best.score > 0 && ctx.Err() == nil {
				return lastReply, steps, nil
			}
			if len(res.Added) > 0 && !res.Replaced {
				history = append(history, res.Added...)
			}
			reason := err.Error()
			if ctx.Err() != nil {
				reason = "canceled"
			}
			emitCheckpoint("model", attempt, res.Partial.Text, reason)
			return "", steps, err
		}
		if !res.Replaced {
			history = append(history, res.Added...)
		}
		replyText := res.FinalText()
		if strings.TrimSpace(replyText) == "" {
			lastErr = "model returned an empty response"
			continue
		}
		lastReply = replyText

		script := extractBobScript(replyText)
		if script == "" {
			lastErr = "no Bob .pipe code block found in response"
			best.lastDiagnostic = lastErr
			history = append(history, Message{
				Role: User,
				Text: "No valid Bob .pipe script was found. Reply with the complete executable Bob script inside a ```pipe code block.",
			})
			emitCheckpoint("model", attempt, replyText, lastErr)
			continue
		}
		reportProgress("eval", attempt, maxSteps, "")
		out, evalErr := bm.Engine.Eval(ctx, script, req.Options.Scene, false)
		if evalErr != nil {
			best.lastScript = script
			best.lastDiagnostic = evalErr.Error()
			emitCheckpoint("eval", attempt, "", evalErr.Error())
			return "", steps, evalErr
		}
		best.lastScript = script
		best.consider(script, out)
		if out.Report.OK && len(out.Report.Parts) > 0 && out.Report.AllWatertight() && len(out.Report.Warnings) == 0 {
			best.lastDiagnostic = ""
			return lastReply, steps, nil
		}
		feedback := formatBobToolFeedback(out, jsonLimit)
		lastErr = out.Report.Error
		if lastErr == "" && len(out.Report.Parts) == 0 {
			lastErr = "script produced zero named parts"
		}
		best.lastDiagnostic = lastErr
		history = append(history, Message{
			Role: User,
			Text: "Bob eval reported issues:\n" + feedback + "\nFix every error, non-watertight part, and warning, and reply with the complete corrected script in a ```pipe code block.",
		})
		emitCheckpoint("eval", attempt, "", lastErr)
	}
	if best.score > 0 {
		return lastReply, steps, nil
	}
	if lastErr != "" {
		return "", steps, fmt.Errorf("Bob 脚本校验失败：%s", lastErr)
	}
	return "", steps, errors.New("Bob 脚本校验失败")
}

func (bm *BobModeler) runVisualReview(
	ctx context.Context,
	req BobModelRequest,
	coreSpec string,
	best *bobCandidate,
	reportProgress func(string, int, int, string),
) (string, int) {
	reportProgress("visual", req.Options.MaxSteps, req.Options.MaxSteps, "")
	previewBytes := best.preview
	if len(previewBytes) == 0 {
		out, err := bm.Engine.RenderPreview(ctx, best.script, req.Options.Scene)
		if err != nil || !out.Report.OK || len(out.RenderBytes) == 0 {
			return "", 0
		}
		previewBytes = out.RenderBytes
		best.preview = previewBytes
	}
	if len(previewBytes) > bobMaxPreviewImageBytes {
		return "", 0
	}
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(previewBytes)
	reviewPrompt := fmt.Sprintf(
		"Visual self-check of the rendered preview image for this request:\n%s\n\nCurrent verified Bob script:\n```pipe\n%s\n```\n\nGeometry report:\n%s\n\nInspect the rendered image carefully for proportions, alignment, floating/disconnected parts, clipping, orientation, materials, lighting, and camera framing. If the result accurately fulfills the request, reply with exactly APPROVED. Otherwise reply with a complete improved script inside a ```pipe code block.",
		strings.TrimSpace(req.Instruction),
		best.script,
		clipBobText(best.rawJSON, min(bobToolJSONLimit(req.ContextWindow), 8000)),
	)
	userMsg := Message{
		Role: User,
		Text: reviewPrompt,
		Parts: []ContentPart{
			{Type: "image", MIME: "image/png", Data: dataURL, Name: "preview.png"},
		},
	}
	ag := &Agent{
		Provider:         bm.Provider,
		System:           buildBobSystemPrompt(coreSpec, req.Options, false),
		MaxSteps:         4,
		ContextWindow:    req.ContextWindow,
		MaxOutputTokens:  req.MaxOutputTokens,
		Compaction:       CompactionConfig{Enabled: req.AutoCompact, ContextWindow: req.ContextWindow, MaxOutputTokens: req.MaxOutputTokens},
		SelfHeal:         true,
		MaxContinuations: 2,
		Retries:          1,
		Wait:             bm.Wait,
	}
	res, err := ag.RunSession(ctx, []Message{userMsg}, bm.OnEvent)
	if err != nil {
		return "", 0
	}
	reply := strings.TrimSpace(res.FinalText())
	if reply == "" {
		return "", 0
	}
	if strings.HasPrefix(strings.ToUpper(reply), "APPROVED") {
		return "", max(res.Steps, 1)
	}
	revised := extractBobScript(reply)
	if revised == "" || strings.TrimSpace(revised) == strings.TrimSpace(best.script) {
		return "", max(res.Steps, 1)
	}
	out, evalErr := bm.Engine.Eval(ctx, revised, req.Options.Scene, false)
	if evalErr != nil || !out.Report.OK || len(out.Report.Parts) == 0 {
		return "", max(res.Steps, 1)
	}
	// Only adopt the visual refinement if it does not regress watertightness.
	if scoreBobReport(out.Report) >= best.score {
		best.consider(revised, out)
	}
	return reply, max(res.Steps, 1)
}

func buildBobSystemPrompt(coreSpec string, opts model3d.BobValues, withTools bool) string {
	var sb strings.Builder
	sb.WriteString("You are an expert 3D CAD and procedural modeling engineer using Bob (a headless 3D modeler and CPU path tracer).\n")
	sb.WriteString("Build clean, watertight, well-proportioned, physically grounded 3D models and scenes in Bob-Pipe (.pipe) syntax.\n\n")
	sb.WriteString("## Core Bob Language Reference\n")
	sb.WriteString(coreSpec)
	sb.WriteString("\n\n## Production Modeling Rules\n")
	sb.WriteString("- Use metres, Z up, degrees. Shapes are centred on origin: use z0=0 or align_z0(...) so objects rest accurately on surfaces.\n")
	sb.WriteString("- Give every exported solid a descriptive name (not starting with _); prefix helper sub-parts with _ so they are not exported.\n")
	sb.WriteString("- Ensure every named solid part is watertight (WT=ok), has the intended component count, and produces zero warnings (no missed cuts, no nearly-touching gaps, no empty parts).\n")
	sb.WriteString("- End curved/revolved/booleaned parts with | smooth() where appropriate. Apply realistic PBR materials via mat(...) and set up balanced studio/area/sun lighting and a well-framed camera(...).\n")
	if opts.RenderMode == "gif" {
		sb.WriteString(fmt.Sprintf("- Animation target: GIF (%d frames at %d fps). Animate camera orbit or moving parts smoothly using frame, frames, or t (e.g. a=2*pi*frame/frames) and include render(frames=%d, fps=%d).\n", opts.Frames, opts.FPS, opts.Frames, opts.FPS))
	}
	if withTools {
		sb.WriteString("\n## Tool Workflow\n")
		sb.WriteString("1. Call bob_spec(topic) only when you need advanced topics (materials, scene, anim, sculta, cli).\n")
		sb.WriteString("2. Write the complete .pipe script and validate it with bob_eval.\n")
		sb.WriteString("3. Inspect the JSON report. If there is any syntax error, non-watertight part, or warning, fix it and call bob_eval again until clean.\n")
		sb.WriteString("4. Once verified clean, stop calling tools and give a concise summary of the model.\n")
	} else {
		sb.WriteString("\n## Output Format\n")
		sb.WriteString("Return the complete, self-contained executable Bob script inside a single ```pipe code block.\n")
	}
	return sb.String()
}

func buildBobUserMessage(req BobModelRequest, refInspect *model3d.BobInspectReport) Message {
	var sb strings.Builder
	instr := strings.TrimSpace(req.Instruction)
	if instr != "" {
		sb.WriteString("Modeling request:\n")
		sb.WriteString(instr)
		sb.WriteString("\n")
	} else {
		sb.WriteString("Build a detailed, clean 3D model matching the provided reference inputs.\n")
	}
	for idx, text := range req.ContextTexts {
		trimmed := strings.TrimSpace(text)
		if trimmed == "" {
			continue
		}
		fmt.Fprintf(&sb, "\nReference specification %d:\n%s\n", idx+1, trimmed)
	}
	if refInspect != nil && refInspect.Raw != "" {
		sb.WriteString("\nConnected upstream 3D reference model (from bob inspect):\n")
		if req.ReferenceModelName != "" {
			sb.WriteString("File: " + req.ReferenceModelName + "\n")
		}
		sb.WriteString(refInspect.Raw + "\n")
	}
	if req.Options.IterativeEdit && strings.TrimSpace(req.ExistingScript) != "" {
		sb.WriteString("\nExisting Bob script on this node (modify incrementally to satisfy the request unless a full redesign is asked):\n```pipe\n")
		sb.WriteString(strings.TrimSpace(req.ExistingScript))
		sb.WriteString("\n```\n")
	}
	fmt.Fprintf(&sb, "\nExport target: format=%s, full_scene=%v, render=%s.\n", req.Options.Format, req.Options.Scene, req.Options.RenderMode)

	msg := Message{Role: User, Text: sb.String()}
	if req.SupportsVision && len(req.ReferenceImages) > 0 {
		msg.Parts = append(msg.Parts, req.ReferenceImages...)
	}
	return msg
}

func buildBobInitialHistory(req BobModelRequest, refInspect *model3d.BobInspectReport, withTools bool) []Message {
	if len(req.ResumeHistory) > 0 {
		history := cloneMessages(req.ResumeHistory)
		RepairToolPairs(&history)
		if len(history) > 0 {
			var sb strings.Builder
			sb.WriteString("Continue the interrupted Bob 3D modeling task from the existing progress instead of starting over.")
			if strings.TrimSpace(req.ExistingScript) != "" {
				sb.WriteString("\n\nLatest Bob script so far:\n```pipe\n")
				sb.WriteString(strings.TrimSpace(req.ExistingScript))
				sb.WriteString("\n```")
			}
			if strings.TrimSpace(req.ResumePartial) != "" {
				sb.WriteString("\n\nPartial output before interruption:\n")
				sb.WriteString(strings.TrimSpace(req.ResumePartial))
			}
			if strings.TrimSpace(req.ResumeDiagnostic) != "" {
				sb.WriteString("\n\nPrevious diagnostic to resolve:\n")
				sb.WriteString(strings.TrimSpace(req.ResumeDiagnostic))
			}
			if withTools {
				sb.WriteString("\n\nFinish refining the script and validate it with bob_eval.")
			} else {
				sb.WriteString("\n\nReturn the complete corrected Bob script inside a single ```pipe code block.")
			}
			history = append(history, Message{Role: User, Text: sb.String()})
			return history
		}
	}
	msg := buildBobUserMessage(req, refInspect)
	if strings.TrimSpace(req.ResumePartial) != "" || strings.TrimSpace(req.ResumeDiagnostic) != "" {
		var sb strings.Builder
		sb.WriteString(msg.Text)
		sb.WriteString("\nContinue from the previous interrupted attempt instead of starting over.")
		if strings.TrimSpace(req.ResumePartial) != "" {
			sb.WriteString("\nPartial output before interruption:\n")
			sb.WriteString(strings.TrimSpace(req.ResumePartial))
		}
		if strings.TrimSpace(req.ResumeDiagnostic) != "" {
			sb.WriteString("\nPrevious diagnostic to resolve:\n")
			sb.WriteString(strings.TrimSpace(req.ResumeDiagnostic))
		}
		msg.Text = sb.String()
	}
	return []Message{msg}
}

func formatBobToolFeedback(out BobEvalOutput, limit int) string {
	if limit <= 0 {
		limit = bobMaxToolJSONChars
	}
	if !out.Report.OK {
		return clipBobText(out.RawJSON, limit)
	}
	var notes []string
	if len(out.Report.Parts) == 0 {
		notes = append(notes, "ERROR: script produced 0 named parts; assign at least one non-underscore part name.")
	}
	if leaky := out.Report.NonWatertightParts(); len(leaky) > 0 {
		notes = append(notes, "ACTION REQUIRED: non-watertight parts: "+strings.Join(leaky, ", "))
	}
	if len(out.Report.Warnings) > 0 {
		notes = append(notes, "WARNINGS TO FIX: "+strings.Join(out.Report.Warnings, "; "))
	}
	body := clipBobText(out.RawJSON, limit)
	if len(notes) == 0 {
		return body
	}
	return body + "\n" + strings.Join(notes, "\n")
}

func isToolUnsupportedError(err error) bool {
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	if strings.Contains(lower, "does not support tool") || strings.Contains(lower, "tool_calls") || strings.Contains(lower, "tools are not supported") || strings.Contains(lower, "function calling is not") || strings.Contains(lower, "unsupported parameter: tools") {
		return true
	}
	var api *APIError
	if errors.As(err, &api) && api.Status == 400 && (strings.Contains(lower, "tool") || strings.Contains(lower, "function")) {
		return true
	}
	return false
}

func normalizeBobScript(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "```") {
		if extracted := extractBobScript(trimmed); extracted != "" {
			return extracted
		}
	}
	return trimmed
}

// extractBobScript extracts a Bob .pipe script from a model response containing
// fenced code blocks (preferring ```pipe / ```bob) or raw script lines.
func extractBobScript(reply string) string {
	lines := strings.Split(strings.ReplaceAll(reply, "\r\n", "\n"), "\n")
	type block struct {
		lang string
		code string
	}
	var blocks []block
	inBlock := false
	lang := ""
	var cur []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			if !inBlock {
				inBlock = true
				lang = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(trimmed, "```")))
				cur = nil
			} else {
				code := strings.TrimSpace(strings.Join(cur, "\n"))
				if code != "" {
					blocks = append(blocks, block{lang: lang, code: code})
				}
				inBlock = false
				lang = ""
				cur = nil
			}
			continue
		}
		if inBlock {
			cur = append(cur, line)
		}
	}
	if len(blocks) > 0 {
		for idx := len(blocks) - 1; idx >= 0; idx-- {
			if blocks[idx].lang == "pipe" || blocks[idx].lang == "bob" || blocks[idx].lang == "bob-pipe" {
				return blocks[idx].code
			}
		}
		return blocks[len(blocks)-1].code
	}
	// Fallback: accept raw script if it clearly contains Bob assignment or render syntax.
	trimmed := strings.TrimSpace(reply)
	if strings.Contains(trimmed, "=") && (strings.Contains(trimmed, "box(") || strings.Contains(trimmed, "cyl(") || strings.Contains(trimmed, "sphere(") || strings.Contains(trimmed, "revolve(") || strings.Contains(trimmed, "extrude2d(") || strings.Contains(trimmed, "tube(") || strings.Contains(trimmed, "gear(") || strings.Contains(trimmed, "loft(")) {
		return trimmed
	}
	return ""
}

func clipBobText(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return text[:limit] + "…"
}
