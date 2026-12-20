package app

import (
	"context"
	"errors"
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/localresource"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
	"path"
	"strings"
)

func (wa *whiteboardAIFeature) runSculta(ctx context.Context, doc *document, job editor.BoardAIJob, progress func(string), runner *editor.BoardAIRunner, root string) ([]editor.BoardAIMedia, error) {
	o := job.Node.Params.Three
	s := model3d.ScultaOptions{Script: o.Script, Format: o.Format, CAD: o.CAD, Drawing: o.Drawing, View: o.View, Size: o.Size, Unit: o.Unit, Dialect: o.Dialect, Profile: o.Profile, Pivot: o.Pivot, Smooth: o.Smooth, LastOnly: o.LastOnly, Relaxed: o.Relaxed, Disjoint: o.Disjoint, RawBox: o.RawBox, Tolerance: o.Tolerance, MaxSteps: o.MaxSteps, StartFresh: o.StartFresh, Critique: o.Critique}
	if o.Strict != nil {
		s.Relaxed = !*o.Strict
	}
	if o.Scene != nil {
		s.LastOnly = !*o.Scene
	}
	s, err := s.Values()
	if err != nil {
		return nil, err
	}
	pack, supported := localresource.ScultaPack()
	if !supported {
		return nil, errors.New(i18n.T("此平台暂不支持 Sculta 建模"))
	}
	if !localresource.PackPresent(root, pack) {
		return nil, errors.New(i18n.T("请在设置的可选资源中下载 Sculta"))
	}
	if runner == nil || job.Node.Connection == "local-threejs" {
		return nil, errors.New(i18n.T("请选择对话模型"))
	}
	if progress == nil {
		progress = func(string) {}
	}
	request := localresource.ScultaRequest{Script: s.Script, Format: s.Format, CAD: s.CAD, Unit: s.Unit, Dialect: s.Dialect, Profile: s.Profile, Pivot: s.Pivot, Strict: !s.Relaxed, Scene: !s.LastOnly, Render: s.Drawing == "png" || s.Drawing == "both", Draw: s.Drawing == "svg" || s.Drawing == "both", Size: s.Size, Smooth: s.Smooth, Tolerance: s.Tolerance, Disjoint: s.Disjoint, RawBox: s.RawBox, Critique: *s.Critique}
	if job.Model3D != nil {
		request.Reference = job.Model3D.Data
		request.ReferenceFormat = model3d.FormatFromPath(job.Model3D.Name)
	}
	var referenceReport string
	if len(request.Reference) > 0 {
		referenceReport, err = localresource.ScultaInspect(ctx, root, request.Reference, request.ReferenceFormat)
		if err != nil {
			return nil, err
		}
	}
	spec, err := localresource.ScultaSpec(ctx, root, s.Dialect)
	if err != nil {
		return nil, err
	}
	for attempt := 1; attempt <= s.MaxSteps; attempt++ {
		progress(fmt.Sprintf(i18n.T("正在 AI 建模（%d/%d）"), attempt, s.MaxSteps))
		prompt := fmt.Sprintf("Generate complete Sculta code only. Follow the selected official Sculta dialect below. Use the requested units, profile, pivot and outputs. Create named parts. Prefer stable geometry, use features and clearance checks to refine assemblies, and resolve all strict geometry warnings.\nOfficial Sculta %s language reference:\n%s\n\nModeling request:\n%s\n\nSettings: dialect=%s; unit=%s; profile=%s; pivot=%s; mesh=%s; CAD=%s; drawing=%s; view=%s; image size=%d; smoothing angle=%d; contact tolerance=%g; strict=%t; full scene=%t; report disjoint=%t; raw bounding box=%t; critique=%t", localresource.ScultaVersion, spec, job.Prompt, s.Dialect, s.Unit, s.Profile, s.Pivot, s.Format, s.CAD, s.Drawing, s.View, s.Size, s.Smooth, s.Tolerance, !s.Relaxed, !s.LastOnly, s.Disjoint, s.RawBox, *s.Critique)
		if len(request.Reference) > 0 {
			prompt += fmt.Sprintf("\nConnected input file: input.%s. Load it with load(\"input.%s\").", request.ReferenceFormat, request.ReferenceFormat)
			prompt += "\nOfficial Sculta inspection report for the connected input:\n" + referenceReport
		}
		if attempt > 1 || !s.StartFresh && s.Script != "" {
			prompt += "\nExisting Sculta script:\n" + request.Script
		}
		reply, err := runner.Text(ctx, editor.BoardAIJob{Node: job.Node, Prompt: prompt, Images: job.Images, OnEvent: job.OnEvent})
		if err != nil {
			return nil, err
		}
		request.Script = threeScript(reply)
		progress(i18n.T("正在校验 Sculta 模型"))
		result, runErr := localresource.ScultaModel(ctx, root, request)
		if runErr == nil {
			return wa.saveScultaResults(doc, job, request, result)
		}
		if attempt == s.MaxSteps {
			return nil, runErr
		}
		request.Script += "\n# Previous Sculta diagnostic: " + strings.ReplaceAll(runErr.Error(), "\n", " ")
	}
	return nil, errors.New(i18n.T("Sculta 建模失败"))
}

func (wa *whiteboardAIFeature) saveScultaResults(doc *document, job editor.BoardAIJob, req localresource.ScultaRequest, result localresource.ScultaResult) ([]editor.BoardAIMedia, error) {
	if doc == nil || doc.closed.Load() {
		return nil, errors.New("Sculta: document was closed")
	}
	stats, err := model3d.Stats(context.Background(), result.Data)
	if err != nil {
		return nil, err
	}
	root := path.Dir(doc.rel)
	rel, err := wa.host.writeAssetFor(doc, root, "sculta-model."+req.Format, result.Data)
	if err != nil {
		return nil, err
	}
	media := []editor.BoardAIMedia{{Output: whiteboard.AIOutput{Kind: "3d", Path: rel, MIME: mimeFor3D(req.Format), Text: format3DSummary(stats), Prompt: job.Prompt}, Data: result.Data, ModelScript: req.Script}}
	for _, cad := range result.CAD {
		asset, writeErr := wa.host.writeAssetFor(doc, root, "sculta-model."+cad.Format, cad.Data)
		if writeErr != nil {
			return nil, writeErr
		}
		media = append(media, editor.BoardAIMedia{Output: whiteboard.AIOutput{Kind: "cad", Path: asset, MIME: mimeFor3D(cad.Format), Text: strings.TrimSpace(result.Report), Prompt: job.Prompt}, Data: cad.Data})
	}
	if len(result.Render) > 0 {
		asset, writeErr := wa.host.writeAssetFor(doc, root, "sculta-render.png", result.Render)
		if writeErr != nil {
			return nil, writeErr
		}
		media = append(media, editor.BoardAIMedia{Output: whiteboard.AIOutput{Kind: "image", Path: asset, MIME: "image/png", Prompt: job.Prompt}, Data: result.Render})
	}
	if len(result.Draw) > 0 {
		asset, writeErr := wa.host.writeAssetFor(doc, root, "sculta-drawing.svg", result.Draw)
		if writeErr != nil {
			return nil, writeErr
		}
		media = append(media, editor.BoardAIMedia{Output: whiteboard.AIOutput{Kind: "svg", Path: asset, MIME: "image/svg+xml", Prompt: job.Prompt}, Data: result.Draw})
	}
	return media, nil
}
