package editor

import (
	"context"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
	"github.com/egoist/mygo/ui"
)

func Test3DCheckpointSurvivesCancelAndReadOnly(t *testing.T) {
	b := NewBoard(nil)
	o := (&fakeAI{}).options(t)
	id := b.AddAINode(whiteboard.AI3D, whiteboard.Point{}, o)
	b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Instruction = "cat" })
	calls := 0
	o.AI.Prepare = func() (*BoardAIRunner, error) {
		return &BoardAIRunner{Media: func(ctx context.Context, job BoardAIJob, progress func(string)) ([]BoardAIMedia, error) {
			calls++
			job.Checkpoint3D(model3d.Task{ID: "cloud-job", Connection: job.Node.Connection, Model: job.Node.Model, Created: time.Now().Unix()})
			return nil, context.Canceled
		}}, nil
	}
	b.RunAI([]string{id}, false, true, o)
	n := whiteboard.AINodeOf(b.Scene.ElementByID(id))
	if n.Task3D == nil || n.Task3D.Hash == "" {
		t.Fatal("canceled job lost its checkpoint")
	}
	b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Instruction = "changed" })
	b.RunAI([]string{id}, false, true, o)
	if calls != 1 {
		t.Fatal("changed input resubmitted old task")
	}
	b.ReadOnly = true
	b.RunAI([]string{id}, false, true, o)
	if calls != 1 {
		t.Fatal("read-only 3D run")
	}
}

func Test3DSettingsSnapshot(t *testing.T) {
	dir := os.Getenv("FREEFOLIO_SNAPSHOT")
	if dir == "" {
		t.Skip("set snapshot directory")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	defer i18n.SetLanguage("zh-Hans")
	for _, size := range [][2]int{{1400, 900}, {900, 700}, {640, 420}} {
		for _, lang := range []string{"zh-Hans", "en"} {
			i18n.SetLanguage(lang)
			for _, mode := range []string{"text", "image", "multi", "local", "trellis"} {
				for _, dark := range []bool{false, true} {
					b := NewBoard(nil)
					o := (&fakeAI{}).options(t)
					conn, model := "cloud", "hy-3d-3.6"
					if mode == "local" {
						conn, model = "comfyui-3d", "hunyuan3d-2.1"
					}
					if mode == "trellis" {
						conn, model = "comfyui-3d", "trellis2"
					}
					o.AI.Models = func(whiteboard.AIRole) []BoardAIModel {
						return []BoardAIModel{{Connection: conn, Model: model, Name: model, Local: conn == "comfyui-3d"}}
					}
					tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1400, 900)
					tt.SetDark(dark)
					tt.Frame()
					id := b.AddAINode(whiteboard.AI3D, b.viewCenter(), o)
					b.updateAINode(o, id, func(n *whiteboard.AINode) {
						n.Connection = conn
						n.Model = model
						n.Params.Geometry.Input = mode
						if conn == "comfyui-3d" {
							n.Params.Geometry.Input = "image"
						}
						n.Instruction = "A small ceramic cat"
					})
					tt.Frame()
					tt.Advance(time.Second)
					tt.Frame()
					if err := tt.Click(i18n.T("全部设置")); err != nil {
						t.Fatal(err)
					}
					tt.SetSize(size[0], size[1])
					tt.Frame()
					tt.Advance(time.Second)
					tt.Frame()
					panel, ok := tt.AccessByRole(ui.RoleGroup, i18n.T("节点属性"))
					if !ok || panel.Bounds.X < 0 || panel.Bounds.Y < 0 || panel.Bounds.X+panel.Bounds.W > float32(size[0]+1) || panel.Bounds.Y+panel.Bounds.H > float32(size[1]+1) {
						t.Errorf("%s %s %v settings clipped: %+v", lang, mode, size, panel.Bounds)
					}
					if mode == "multi" {
						r, ok := tt.Find(i18n.T("右前视图网址"))
						if !ok || r.Y+r.H > float32(size[1]) {
							t.Fatalf("last view field is clipped: %s %v %+v", lang, size, r)
						}
					}
					// A retained task and a previous result must not hide the last field.
					if mode == "multi" && size[1] < 600 {
						b.updateAINode(o, id, func(n *whiteboard.AINode) {
							n.Task3D = &model3d.Task{ID: "pending-job"}
							n.Outputs = []whiteboard.AIOutput{{Kind: "3d", Path: "model.glb"}}
						})
						tt.Frame()
						tt.Frame()
						r, ok := tt.Find(i18n.T("右前视图网址"))
						if !ok || r.Y+r.H > float32(size[1]) {
							t.Fatal("pending task/result hides URLs")
						}
						if !tt.HasText(i18n.T("清除任务")) {
							t.Fatal("short viewport cannot clear task")
						}
					}
					f, err := os.Create(filepath.Join(dir, fmt.Sprintf("3d-%s-%s-%dx%d-%t.png", lang, mode, size[0], size[1], dark)))
					if err != nil {
						t.Fatal(err)
					}
					err = png.Encode(f, tt.Image())
					f.Close()
					if err != nil {
						t.Fatal(err)
					}
				}
			}
		}
	}
}

func TestTrellis3DSettingsShowOnlyWorkflowControls(t *testing.T) {
	b := NewBoard(nil)
	o := (&fakeAI{}).options(t)
	o.AI.Models = func(whiteboard.AIRole) []BoardAIModel {
		return []BoardAIModel{{Connection: "comfyui-3d", Model: "trellis2", Name: "TRELLIS.2", Local: true}}
	}
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1400, 900)
	tt.Frame()
	id := b.AddAINode(whiteboard.AI3D, b.viewCenter(), o)
	b.updateAINode(o, id, func(n *whiteboard.AINode) {
		n.Connection, n.Model = "comfyui-3d", "trellis2"
		n.Params.Geometry.Input = "image"
	})
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if err := tt.Click(i18n.T("全部设置")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, label := range []string{"体素分辨率", "目标面数", "纹理分辨率", "种子（-1 为默认）"} {
		if !tt.HasText(i18n.T(label)) {
			t.Fatalf("missing %s", label)
		}
	}
	for _, label := range []string{"网格解码分辨率", "采样步数", "引导强度"} {
		if tt.HasText(i18n.T(label)) {
			t.Fatalf("%s is not read by the TRELLIS.2 workflow", label)
		}
	}
	b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Params.Geometry.ShapeOnly = true })
	tt.Frame()
	tt.Frame()
	if tt.HasText(i18n.T("纹理分辨率")) {
		t.Fatal("shape-only still shows texture size")
	}
}

func TestAI3DMultiViewSidebarItem(t *testing.T) {
	b := NewBoard(nil)
	defer b.Close()
	o := BoardOptions{
		AI: &BoardAI{
			Models: func(role whiteboard.AIRole) []BoardAIModel {
				if role == whiteboard.AI3D {
					return []BoardAIModel{{Connection: "comfyui-3d", Model: "pixal3d", Name: "Pixal3D"}}
				}
				return nil
			},
		},
	}
	items, _, _ := b.aiBarCatalog(o)
	var found *aiBarItem
	for i := range items {
		if items[i].key == "ai-3d-multiview" {
			found = &items[i]
			break
		}
	}
	if found == nil || found.group != i18n.T("3D") {
		t.Fatalf("missing ai-3d-multiview item in 3D group: %+v", found)
	}
	found.run()
	ids := b.SelectedIDs()
	if len(ids) != 1 {
		t.Fatalf("expected 1 inserted node, got %v", ids)
	}
	n := b.aiNode(b.Scene.ElementByID(ids[0]))
	if n == nil || n.Role != whiteboard.AI3D || n.Params.Geometry.Input != "multi" || !n.SupportsMultiView3D() {
		t.Fatalf("inserted multi-view 3D node not configured: %+v", n)
	}
}
