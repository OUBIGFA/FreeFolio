package editor

import (
	"bytes"
	"context"
	"image"
	_ "image/png"
	"math"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

const testPyramidOBJ = `
v 0 0.8 0
v -0.7 -0.6 0.7
v 0.7 -0.6 0.7
v 0.7 -0.6 -0.7
v -0.7 -0.6 -0.7
f 1 2 3
f 1 3 4
f 1 4 5
f 1 5 2
f 2 5 4 3
`

func TestBoard3DNodeFeedsPreviewImageToImageGeneration(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	o.AI.Models = func(role whiteboard.AIRole) []BoardAIModel {
		switch role {
		case whiteboard.AI3D:
			return []BoardAIModel{{Connection: "comfyui-3d", Model: "trellis2", Name: "TRELLIS.2", Local: true}}
		case whiteboard.AIImage:
			return []BoardAIModel{{Connection: "openai", Model: "gpt-image-1", Name: "GPT Image"}}
		}
		return nil
	}
	o.AI.Default = func(role whiteboard.AIRole) BoardAIModel {
		if list := o.AI.Models(role); len(list) > 0 {
			return list[0]
		}
		return BoardAIModel{}
	}

	objData := []byte(testPyramidOBJ)
	f.files["assets/pyramid.obj"] = objData

	b := NewBoard(whiteboard.NewScene())
	defer b.Close()
	id3D := b.Insert3DNode("assets/pyramid.obj", "model/obj", "三角面 6，顶点 5", "pyramid", whiteboard.Point{200, 300}, o)
	imgID := b.AddAINode(whiteboard.AIImage, whiteboard.Point{720, 300}, o)
	b.updateAINode(o, imgID, func(n *whiteboard.AINode) {
		n.Instruction = "render as ceramic sculpture"
	})
	if err := b.connectAI(b.Scene.ElementByID(id3D), b.Scene.ElementByID(imgID), false); err != nil {
		t.Fatalf("connect 3D node to AIImage failed: %v", err)
	}
	if got := b.aiNode(b.Scene.ElementByID(imgID)).LinkAt("image.0"); got != id3D {
		t.Fatalf("image.0 link = %q, want %q", got, id3D)
	}

	b.RunAI([]string{imgID}, false, false, o)
	if len(f.jobs) != 1 {
		t.Fatalf("expected 1 image job, got %d (err=%q)", len(f.jobs), b.aiNode(b.Scene.ElementByID(imgID)).Error)
	}
	if len(f.jobs[0].Images) != 1 || f.jobs[0].Images[0].MIME != "image/png" {
		t.Fatalf("expected 1 PNG reference image from 3D node, got %+v", f.jobs[0].Images)
	}
	firstPNG := bytes.Clone(f.jobs[0].Images[0].Data)
	cfg, format, err := image.DecodeConfig(bytes.NewReader(firstPNG))
	if err != nil || format != "png" || cfg.Width != board3DMaxSide || cfg.Height != board3DMaxSide {
		t.Fatalf("unexpected 3D reference PNG: format=%q size=%dx%d err=%v", format, cfg.Width, cfg.Height, err)
	}

	// Re-running with unchanged 3D view reuses the cached image result.
	b.RunAI([]string{imgID}, false, false, o)
	if len(f.jobs) != 1 {
		t.Fatalf("expected cached image result, got %d jobs", len(f.jobs))
	}

	// Changing the 3D preview angle & material marks the downstream image node
	// stale and supplies a distinct rendered reference image on the next run.
	e3D := b.Scene.ElementByID(id3D)
	n3D := b.aiNode(e3D)
	b.setAI3DMode(o, e3D, n3D, "assets/pyramid.obj", 320, 240, model3d.Normals, false, false)
	st := b.ai.views3D[id3D]
	st.view.Yaw += 1.4
	st.view.Distance = 3.8
	b.commitAI3DPreview(o, e3D, st)
	if !b.aiNode(b.Scene.ElementByID(imgID)).Stale {
		t.Fatal("expected downstream AIImage node to be marked stale after 3D preview change")
	}

	b.RunAI([]string{imgID}, false, false, o)
	if len(f.jobs) != 2 {
		t.Fatalf("expected fresh image generation after 3D preview change, got %d jobs", len(f.jobs))
	}
	if bytes.Equal(firstPNG, f.jobs[1].Images[0].Data) {
		t.Fatal("expected updated 3D preview PNG to differ after angle and shading change")
	}

	// Running an AI3D -> AIImage chain in one batch renders the freshly generated
	// 3D output and passes it to AIImage.
	baseRunner, _ := o.AI.Prepare()
	origMedia := baseRunner.Media
	o.AI.Prepare = func() (*BoardAIRunner, error) {
		return &BoardAIRunner{
			Media: func(ctx context.Context, job BoardAIJob, progress func(string)) ([]BoardAIMedia, error) {
				if job.Node.Role == whiteboard.AI3D {
					f.mu.Lock()
					f.jobs = append(f.jobs, job)
					f.files["assets/generated.obj"] = objData
					f.mu.Unlock()
					return []BoardAIMedia{{Output: whiteboard.AIOutput{Kind: "3d", Path: "assets/generated.obj", MIME: "model/obj"}, Data: objData}}, nil
				}
				return origMedia(ctx, job, progress)
			},
		}, nil
	}
	gen3D := b.AddAINode(whiteboard.AI3D, whiteboard.Point{200, 900}, o)
	b.updateAINode(o, gen3D, func(n *whiteboard.AINode) {
		n.Connection = "cloud"
		n.Model = "hy-3d-3.6"
		n.Instruction = "pyramid"
	})
	genImg := b.AddAINode(whiteboard.AIImage, whiteboard.Point{720, 900}, o)
	b.updateAINode(o, genImg, func(n *whiteboard.AINode) { n.Instruction = "studio photo" })
	if err := b.connectAI(b.Scene.ElementByID(gen3D), b.Scene.ElementByID(genImg), false); err != nil {
		t.Fatal(err)
	}
	b.RunAI([]string{genImg}, true, false, o)
	if len(f.jobs) != 4 {
		t.Fatalf("expected upstream 3D + downstream image jobs, got %d (3d err=%q, img err=%q)", len(f.jobs), b.aiNode(b.Scene.ElementByID(gen3D)).Error, b.aiNode(b.Scene.ElementByID(genImg)).Error)
	}
	lastJob := f.jobs[len(f.jobs)-1]
	if lastJob.Node.Role != whiteboard.AIImage || len(lastJob.Images) != 1 || lastJob.Images[0].MIME != "image/png" {
		t.Fatalf("expected downstream AIImage to receive rendered 3D PNG, got %+v", lastJob)
	}
}

func TestBoard3DCardDirectInteractionAndExplicitOpen(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	f.files["assets/cube.obj"] = []byte(testPyramidOBJ)
	opened := ""
	o.AI.Open3D = func(rel string) { opened = rel }

	b := NewBoard(whiteboard.NewScene())
	defer b.Close()
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1400, 900)
	tt.Frame()

	id := b.Insert3DNode("assets/cube.obj", "model/obj", "三角面 6，顶点 5", "cube", b.viewCenter(), o)
	tt.Frame()
	tt.Frame()

	stage, ok := tt.Access(i18n.T("3D 预览区域"))
	if !ok {
		t.Fatal("missing interactive 3D preview stage")
	}
	cx := stage.Bounds.X + stage.Bounds.W*0.35
	cy := stage.Bounds.Y + stage.Bounds.H*0.6

	// Left-drag rotates the 3D view directly without opening the preview window.
	tt.Press(cx, cy)
	tt.Move(cx+60, cy-25)
	tt.Release(cx+60, cy-25)
	tt.Frame()
	if opened != "" {
		t.Fatalf("dragging 3D stage should not open preview window, got %q", opened)
	}
	st := b.ai.views3D[id]
	if st == nil || math.Abs(st.view.Yaw-ai3DDefaultYaw) < 0.1 {
		t.Fatalf("expected drag to rotate Yaw, got state=%+v", st)
	}
	if p := b.aiNode(b.Scene.ElementByID(id)).Params.Preview3D; p == nil || math.Abs(p.Yaw-st.view.Yaw) > 1e-6 {
		t.Fatalf("expected rotated view to persist on release, got %+v", p)
	}

	// Scrolling over the 3D stage zooms the 3D model rather than panning the board.
	panX, panY, zoom := b.PanX, b.PanY, b.Zoom
	distBefore := st.view.Distance
	tt.Scroll(cx, cy, 0, 120)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if st.view.Distance <= distBefore {
		t.Fatalf("expected wheel scroll to zoom 3D distance: before=%v after=%v", distBefore, st.view.Distance)
	}
	if b.PanX != panX || b.PanY != panY || b.Zoom != zoom {
		t.Fatalf("scrolling over 3D stage moved board viewport: before=(%v,%v,%v) after=(%v,%v,%v)", panX, panY, zoom, b.PanX, b.PanY, b.Zoom)
	}
	if opened != "" {
		t.Fatalf("scrolling 3D stage should not open preview window, got %q", opened)
	}

	// Right-drag pans the 3D camera without opening the preview window.
	tt.PressButton(1, cx, cy)
	tt.Move(cx+40, cy-20)
	tt.ReleaseButton(1, cx+40, cy-20)
	tt.Frame()
	if math.Abs(st.view.PanX) < 1e-3 && math.Abs(st.view.PanY) < 1e-3 {
		t.Fatalf("expected right-drag to pan 3D view, got pan=(%v,%v)", st.view.PanX, st.view.PanY)
	}
	if opened != "" {
		t.Fatalf("right-dragging 3D stage should not open preview window, got %q", opened)
	}

	// Switching material via the inline "材质" menu updates shading mode.
	if err := tt.Click(i18n.T("材质")); err != nil {
		t.Fatalf("click material menu failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click(i18n.T("白模+线条")); err != nil {
		t.Fatalf("select clay+edges mode failed: %v", err)
	}
	tt.Frame()
	if st.view.Shading != model3d.Clay || !st.view.Edges || st.view.Wireframe {
		t.Fatalf("expected Clay+Edges mode, got %+v", st.view)
	}
	if opened != "" {
		t.Fatalf("switching material should not open preview window, got %q", opened)
	}

	// Clicking "复位视角" resets camera orbit/zoom/pan while preserving material mode.
	if err := tt.Click(i18n.T("复位视角")); err != nil {
		t.Fatalf("click reset view failed: %v", err)
	}
	tt.Frame()
	if math.Abs(st.view.Yaw-ai3DDefaultYaw) > 1e-6 || math.Abs(st.view.Pitch-ai3DDefaultPitch) > 1e-6 ||
		math.Abs(st.view.Distance-ai3DDefaultDistance) > 1e-6 || st.view.PanX != 0 || st.view.PanY != 0 {
		t.Fatalf("reset view did not restore defaults: %+v", st.view)
	}
	if st.view.Shading != model3d.Clay || !st.view.Edges {
		t.Fatalf("reset view should keep selected material mode, got %+v", st.view)
	}
	if opened != "" {
		t.Fatalf("resetting view should not open preview window, got %q", opened)
	}

	// Actively clicking "预览 3D" opens the dedicated 3D preview window.
	if err := tt.Click(i18n.T("预览 3D")); err != nil {
		t.Fatalf("click 预览 3D failed: %v", err)
	}
	tt.Frame()
	if opened != "assets/cube.obj" {
		t.Fatalf("expected Open3D(assets/cube.obj), got %q", opened)
	}
}

func TestBoardPickerMenuShowsAllOptionsWithoutScrollWhenSpaceAllows(t *testing.T) {
	o := (&fakeAI{}).options(t)
	b := NewBoard(nil)
	defer b.Close()
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1400, 900)
	tt.Frame()

	// Drag from an image node (20 downstream roles): all 20 must be visible inside
	// the 1400x900 viewport without a scrollbar.
	imgID := b.AddAINode(whiteboard.AIImage, b.viewCenter(), o)
	b.ai.picker = &aiPicker{at: b.viewCenter(), from: imgID, typ: whiteboard.AITypeImage}
	tt.Frame()

	roles := aiPickerRoles(b.ai.picker)
	if len(roles) < 15 {
		t.Fatalf("expected full downstream image role list, got %d", len(roles))
	}
	panel, ok := tt.AccessByRole(ui.RoleMenu, i18n.T("接入新节点"))
	if !ok {
		t.Fatal("missing picker menu")
	}
	if panel.Bounds.Y < 0 || panel.Bounds.Y+panel.Bounds.H > 901 {
		t.Fatalf("picker clipped outside 900px viewport: %+v", panel.Bounds)
	}
	for _, role := range roles {
		r, found := tt.Find(i18n.T(aiRoleNames[role]))
		if !found {
			t.Fatalf("picker missing option %q", aiRoleNames[role])
		}
		if r.Y < panel.Bounds.Y-1 || r.Y+r.H > panel.Bounds.Y+panel.Bounds.H+1 {
			t.Fatalf("option %q clipped or hidden behind scroll: item=%+v panel=%+v", aiRoleNames[role], r, panel.Bounds)
		}
	}

	// Drag from a 3D node: "图像生成" must appear in the picker and connect on click.
	id3D := b.AddAINode(whiteboard.AI3D, b.viewCenter(), o)
	b.ai.picker = &aiPicker{at: whiteboard.Point{b.viewCenter()[0] + 450, b.viewCenter()[1]}, from: id3D, typ: whiteboard.AIType3D}
	tt.Frame()
	if err := tt.Click(i18n.T(aiRoleNames[whiteboard.AIImage])); err != nil {
		t.Fatalf("clicking 图像生成 from 3D picker failed: %v", err)
	}
	tt.Frame()
	ids := b.SelectedIDs()
	if len(ids) != 1 || b.aiNode(b.Scene.ElementByID(ids[0])).Role != whiteboard.AIImage || b.aiNode(b.Scene.ElementByID(ids[0])).LinkAt("image.0") != id3D {
		t.Fatalf("3D picker did not spawn linked AIImage node: selected=%v", ids)
	}

	// When the viewport is genuinely too small, the picker stays inside bounds and scrolls.
	b.ai.picker = &aiPicker{at: b.viewCenter(), from: imgID, typ: whiteboard.AITypeImage}
	tt.SetSize(420, 320)
	tt.Frame()
	smallPanel, ok := tt.AccessByRole(ui.RoleMenu, i18n.T("接入新节点"))
	if !ok {
		t.Fatal("missing picker menu in small viewport")
	}
	if smallPanel.Bounds.Y < 0 || smallPanel.Bounds.Y+smallPanel.Bounds.H > 321 || smallPanel.Bounds.X < 0 || smallPanel.Bounds.X+smallPanel.Bounds.W > 421 {
		t.Fatalf("small-viewport picker escaped bounds: %+v", smallPanel.Bounds)
	}
}
