package app

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/localresource"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
	"github.com/egoist/mygo"
)

type localBobEngine struct {
	root string
}

func (eng localBobEngine) Spec(ctx context.Context, topic string) (string, error) {
	return localresource.BobSpec(ctx, eng.root, topic)
}

func (eng localBobEngine) Eval(ctx context.Context, script string, scene, full bool) (agent.BobEvalOutput, error) {
	res, err := localresource.BobEval(ctx, eng.root, localresource.BobEvalRequest{
		Script: script,
		Scene:  scene,
		Full:   full,
	})
	if err != nil {
		return agent.BobEvalOutput{}, err
	}
	return agent.BobEvalOutput{Report: res.Report, RawJSON: res.RawJSON}, nil
}

func (eng localBobEngine) RenderPreview(ctx context.Context, script string, scene bool) (agent.BobEvalOutput, error) {
	res, err := localresource.BobEval(ctx, eng.root, localresource.BobEvalRequest{
		Script:       script,
		Scene:        scene,
		Preview:      true,
		RenderFormat: "png",
	})
	if err != nil {
		return agent.BobEvalOutput{}, err
	}
	return agent.BobEvalOutput{
		Report:      res.Report,
		RawJSON:     res.RawJSON,
		RenderBytes: res.RenderBytes,
		RenderMIME:  "image/png",
	}, nil
}

func (eng localBobEngine) Inspect(ctx context.Context, data []byte, format string) (model3d.BobInspectReport, error) {
	return localresource.BobInspect(ctx, eng.root, data, format)
}

func (wa *whiteboardAIFeature) importModelScript(ext string, done func(string, error)) {
	parent := wa.host.window()
	if parent == nil || ext != ".js" && ext != ".pipe" {
		return
	}
	wa.host.backgroundResult(func() func() {
		files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: parent, Title: i18n.T("导入脚本"), Filters: []mygo.FileFilter{{Name: ext, Extensions: []string{strings.TrimPrefix(ext, ".")}}}})
		if err != nil {
			return func() { done("", err) }
		}
		if len(files) == 0 {
			return func() {}
		}
		data, err := readBoardBytes(files[0], 1<<20)
		if err == nil && (!utf8.Valid(data) || strings.ContainsRune(string(data), 0)) {
			err = errors.New(i18n.T("请选择 UTF-8 脚本"))
		}
		return func() { done(strings.TrimPrefix(string(data), "\uFEFF"), err) }
	})
}

func (wa *whiteboardAIFeature) saveModelScript(name, script string) {
	if strings.TrimSpace(script) == "" {
		return
	}
	parent := wa.host.window()
	defaultName := strings.TrimSpace(name)
	if defaultName == "" {
		defaultName = "model.pipe"
	}
	filter := mygo.FileFilter{Name: "Bob Pipe", Extensions: []string{"pipe"}}
	if strings.HasSuffix(defaultName, ".js") {
		filter = mygo.FileFilter{Name: "JavaScript", Extensions: []string{"js"}}
	}
	wa.host.backgroundResult(func() func() {
		dest, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      parent,
			Title:       i18n.T("导出脚本"),
			DefaultPath: defaultName,
			Filters:     []mygo.FileFilter{filter},
		})
		if err == nil && dest != "" {
			err = fsutil.WriteFileAtomic(dest, []byte(script), 0644)
		}
		return func() {
			if err != nil {
				wa.host.notify("导出脚本失败；%v", err)
			}
		}
	})
}

func bobEngineInstalled(root string, installed map[string]bool) (supported, ready bool) {
	if strings.TrimSpace(os.Getenv("FREEFOLIO_BOB_BIN")) != "" {
		return true, true
	}
	rt, ok := localresource.BobRuntime()
	if !ok {
		return false, false
	}
	if installed != nil && installed[rt.ID] {
		return true, true
	}
	return true, localresource.Present(root, rt)
}

func formatBobReportSummary(report model3d.BobEvalReport) string {
	partsCount := len(report.Parts)
	state := i18n.T("水密通过")
	if leaky := report.NonWatertightParts(); len(leaky) > 0 {
		state = fmt.Sprintf(i18n.T("%d 个零件非水密"), len(leaky))
	}
	summary := fmt.Sprintf(i18n.T("%d 个零件 · %s · %d 面"), partsCount, state, report.TotalFaces())
	if len(report.Warnings) > 0 {
		summary += fmt.Sprintf(i18n.T(" · %d 条告警"), len(report.Warnings))
	}
	return summary
}

func localizeBobProgress(p agent.BobProgress) string {
	switch p.Stage {
	case "spec":
		return i18n.T("正在读取 Bob 语法")
	case "inspect":
		return i18n.T("正在检查参考 3D 模型")
	case "model":
		if p.Step > 0 && p.MaxSteps > 0 {
			return fmt.Sprintf(i18n.T("正在 AI 建模（%d/%d）"), p.Step, p.MaxSteps)
		}
		return i18n.T("正在 AI 建模")
	case "eval":
		if p.Step > 0 && p.MaxSteps > 0 {
			return fmt.Sprintf(i18n.T("正在校验几何（%d/%d）"), p.Step, p.MaxSteps)
		}
		return i18n.T("正在校验几何")
	case "preview":
		return i18n.T("正在渲染快览")
	case "visual":
		return i18n.T("正在视觉自检")
	default:
		return i18n.T("正在运行 Bob")
	}
}

func (wa *whiteboardAIFeature) runBob3D(
	ctx context.Context,
	d *document,
	job editor.BoardAIJob,
	progress func(string),
	settings func(whiteboard.AINode) (agent.Settings, error),
	providerFor func(agent.Settings) agent.Provider,
	resourceDir string,
) ([]editor.BoardAIMedia, error) {
	vals, err := job.Node.Params.Bob.Values()
	if err != nil {
		return nil, err
	}
	supported, ready := bobEngineInstalled(resourceDir, nil)
	if !supported {
		return nil, errors.New(i18n.T("此平台暂不支持 Bob 3D 建模"))
	}
	if !ready {
		return nil, errors.New(i18n.T("请在设置的可选资源中下载 Bob 引擎"))
	}
	report := func(text string) {
		if progress != nil {
			progress(text)
		}
	}

	var finalScript string
	if job.Node.Connection == "local-bob" {
		finalScript = strings.TrimSpace(job.Node.Params.Bob.Script)
		if finalScript == "" {
			finalScript = strings.TrimSpace(job.Prompt)
		}
		if finalScript == "" {
			return nil, errors.New(i18n.T("请输入 Bob 脚本或选择对话模型"))
		}
		report(i18n.T("正在执行 Bob 脚本"))
	} else {
		s, err := settings(job.Node)
		if err != nil {
			return nil, err
		}
		if s.Protocol == agent.Media {
			return nil, errors.New(i18n.T("图像/视频供应商不能驱动 Bob 建模，请选择对话模型"))
		}
		s, err = s.WithNodeParameters(job.Node.Params.Native)
		if err != nil {
			return nil, err
		}
		var provider agent.Provider = s.NewProvider()
		if providerFor != nil {
			provider = providerFor(s)
		}
		var refImages []agent.ContentPart
		for _, img := range job.Images {
			refImages = append(refImages, agent.ContentPart{
				Type: "image",
				MIME: img.MIME,
				Data: "data:" + img.MIME + ";base64," + base64.StdEncoding.EncodeToString(img.Data),
				Name: img.Label,
			})
		}
		req := agent.BobModelRequest{
			Instruction:     job.Prompt,
			ReferenceImages: refImages,
			ExistingScript:  job.Node.Params.Bob.Script,
			Options:         vals,
			SupportsTools:   s.Capabilities.Tools != agent.Unsupported,
			SupportsVision:  len(s.Capabilities.Input) == 0 || s.Capabilities.Accepts("image"),
			ContextWindow:   s.Capabilities.Context,
			MaxOutputTokens: effectiveMaxOutput(s),
			AutoCompact:     wa.host.preferences().AI.AutoCompact,
		}
		if job.Resume && job.Node.Checkpoint.HasProgress() {
			cp := job.Node.Checkpoint
			if strings.TrimSpace(cp.Script) != "" {
				req.ExistingScript = cp.Script
				req.Options.IterativeEdit = true
			}
			req.ResumeHistory = agentMessagesFromCheckpoint(cp.History)
			req.ResumePartial = cp.PartialText
			req.ResumeDiagnostic = cp.Diagnostic
		}
		if job.Model3D != nil && len(job.Model3D.Data) > 0 {
			req.ReferenceModelName = job.Model3D.Name
			req.ReferenceModelFormat = model3d.FormatFromPath(job.Model3D.Name)
			req.ReferenceModelData = job.Model3D.Data
		}
		modeler := &agent.BobModeler{
			Provider: provider,
			Engine:   localBobEngine{root: resourceDir},
			OnEvent:  job.OnEvent,
			OnCheckpoint: func(cp agent.BobCheckpoint) {
				if job.Checkpoint == nil {
					return
				}
				job.Checkpoint(whiteboard.AICheckpoint{
					Script:      cp.Script,
					PartialText: cp.PartialText,
					Diagnostic:  cp.Diagnostic,
					History:     checkpointMessagesFromAgent(cp.History),
					Stage:       cp.Stage,
					Step:        cp.Step,
					Reason:      cp.Reason,
				})
			},
			Retries: 2,
		}
		modelRes, err := modeler.Run(ctx, req, func(p agent.BobProgress) {
			report(localizeBobProgress(p))
		})
		if err != nil {
			return nil, err
		}
		finalScript = modelRes.Script
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	renderFmt := ""
	if vals.RenderMode != "none" {
		renderFmt = vals.RenderMode
		report(i18n.T("正在导出 3D 与渲染"))
	} else {
		report(i18n.T("正在导出 3D 模型"))
	}
	evalRes, err := localresource.BobEval(ctx, resourceDir, localresource.BobEvalRequest{
		Script:       finalScript,
		Scene:        vals.Scene,
		Full:         true,
		ModelFormat:  vals.Format,
		RenderFormat: renderFmt,
		Width:        vals.RenderWidth,
		Height:       vals.RenderHeight,
		SPP:          vals.SPP,
		Frames:       vals.Frames,
		FPS:          vals.FPS,
	})
	if err != nil {
		return nil, err
	}
	if !evalRes.Report.OK {
		return nil, fmt.Errorf("Bob: %s", evalRes.Report.Error)
	}
	if len(evalRes.ModelBytes) == 0 {
		return nil, errors.New(i18n.T("Bob 脚本未生成任何可导出的 3D 零件"))
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	modelRel, err := wa.host.writeAssetFor(d, path.Dir(d.rel), "bob-model."+vals.Format, evalRes.ModelBytes)
	if err != nil {
		return nil, err
	}
	var summary string
	if model3d.Previewable(modelRel) {
		if stats, err := model3d.Stats(ctx, evalRes.ModelBytes); err == nil {
			summary = format3DSummary(stats)
		}
	}
	reportSummary := formatBobReportSummary(evalRes.Report)
	if summary == "" {
		summary = reportSummary
	}

	out := []editor.BoardAIMedia{{
		Output: whiteboard.AIOutput{
			Kind:   "3d",
			Path:   modelRel,
			MIME:   mimeFor3D(vals.Format),
			Text:   summary,
			Prompt: job.Prompt,
		},
		Data:        evalRes.ModelBytes,
		ModelScript: finalScript,
		BobReport:   reportSummary,
	}}

	if len(evalRes.RenderBytes) > 0 && renderFmt != "" {
		renderMIME := "image/png"
		if renderFmt == "gif" {
			renderMIME = "image/gif"
		}
		renderRel, err := wa.host.writeAssetFor(d, path.Dir(d.rel), "bob-render."+renderFmt, evalRes.RenderBytes)
		if err != nil {
			return nil, err
		}
		out = append(out, editor.BoardAIMedia{
			Output: whiteboard.AIOutput{
				Kind:   "image",
				Path:   renderRel,
				MIME:   renderMIME,
				Prompt: job.Prompt,
			},
			Data: evalRes.RenderBytes,
		})
	}
	return out, nil
}
