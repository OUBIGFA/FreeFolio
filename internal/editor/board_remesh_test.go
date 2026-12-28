package editor

import (
	"context"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func TestBoardRetopoNodeReadsUpstreamModelAndExposesEveryControl(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	o.AI.Models = func(role whiteboard.AIRole) []BoardAIModel {
		if role == whiteboard.AIRetopo {
			return []BoardAIModel{{Connection: "local-remesh", Model: "autoremesher", Name: "AutoRemesher"}}
		}
		return []BoardAIModel{{Connection: "comfyui-3d", Model: "trellis2", Name: "TRELLIS.2"}}
	}
	o.AI.Default = func(role whiteboard.AIRole) BoardAIModel { return o.AI.Models(role)[0] }
	quads := []byte("v 0 0 0\nv 1 0 0\nv 1 1 0\nv 0 1 0\nf 1 2 3 4\n")
	runner, _ := o.AI.Prepare()
	runner.Media = func(_ context.Context, job BoardAIJob, _ func(string)) ([]BoardAIMedia, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.jobs = append(f.jobs, job)
		rel := "assets/remeshed-" + job.NodeID + ".obj"
		f.files[rel] = quads
		return []BoardAIMedia{{Output: whiteboard.AIOutput{Kind: "3d", Path: rel, MIME: "model/obj", Text: "1 quads"}, Data: quads}}, nil
	}
	o.AI.Prepare = func() (*BoardAIRunner, error) { return runner, nil }
	opened := ""
	o.AI.Open3D = func(rel string) { opened = rel }

	b := NewBoard(whiteboard.NewScene())
	genID := b.AddAINode(whiteboard.AI3D, whiteboard.Point{200, 300}, o)
	glb := []byte("glTF-model-bytes")
	f.files["assets/generated-model.glb"] = glb
	b.updateAINode(o, genID, func(n *whiteboard.AINode) {
		n.AddOutputs([]whiteboard.AIOutput{{Kind: "3d", Path: "assets/generated-model.glb", MIME: "model/gltf-binary"}})
	})
	retopoID := b.AddAINode(whiteboard.AIRetopo, whiteboard.Point{700, 300}, o)
	if n := whiteboard.AINodeOf(b.Scene.ElementByID(retopoID)); n.Connection != "local-remesh" || n.Kind() != "3d" {
		t.Fatalf("new node %+v", n)
	}

	b.RunAI([]string{retopoID}, false, false, o)
	if n := whiteboard.AINodeOf(b.Scene.ElementByID(retopoID)); len(f.jobs) != 0 || !strings.Contains(n.Error, "3D") {
		t.Fatalf("unconnected node ran: jobs=%d error=%q", len(f.jobs), n.Error)
	}
	if err := b.connectAI(b.Scene.ElementByID(genID), b.Scene.ElementByID(retopoID), false); err != nil {
		t.Fatal(err)
	}
	b.RunAI([]string{retopoID}, false, false, o)
	if len(f.jobs) != 1 || f.jobs[0].Model3D == nil || string(f.jobs[0].Model3D.Data) != string(glb) || f.jobs[0].Model3D.Name != "generated-model.glb" {
		t.Fatalf("retopo job %+v", f.jobs)
	}
	n := whiteboard.AINodeOf(b.Scene.ElementByID(retopoID))
	if out := n.Output(); out == nil || out.Kind != "3d" || !model3d.Previewable(out.Path) || out.Text != "1 quads" {
		t.Fatalf("retopo output %+v", n.Outputs)
	}
	// Unchanged inputs reuse the result; a changed control runs again.
	b.RunAI([]string{retopoID}, false, false, o)
	if len(f.jobs) != 1 {
		t.Fatalf("unchanged retopo ran again: %d jobs", len(f.jobs))
	}
	b.updateAINode(o, retopoID, func(n *whiteboard.AINode) { n.Params.Remesh.TargetQuads = 8000 })
	b.RunAI([]string{retopoID}, false, false, o)
	if len(f.jobs) != 2 || f.jobs[1].Node.Params.Remesh.TargetQuads != 8000 {
		t.Fatalf("changed control did not rerun: %+v", f.jobs)
	}

	// Only the remesher keeps a result, so its preview button is the one found.
	b.updateAINode(o, genID, func(n *whiteboard.AINode) { n.Outputs = nil })
	b.selectIDs([]string{retopoID})
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1400, 900)
	tt.Frame()
	if _, ok := tt.Access("目标四边面数"); !ok {
		t.Fatal("missing inline target quads")
	}
	if err := tt.Click("预览 3D"); err != nil || !strings.HasSuffix(opened, ".obj") {
		t.Fatalf("OBJ preview: opened=%q err=%v", opened, err)
	}
	if err := tt.Click("全部设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, label := range []string{"边长缩放", "锐边角度", "平滑法线角度", "曲率自适应密度", "各向异性", "恢复默认参数"} {
		if _, ok := tt.Access(label); !ok {
			t.Fatalf("settings missing %q", label)
		}
	}
	if err := tt.Click("恢复默认参数"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p := whiteboard.AINodeOf(b.Scene.ElementByID(retopoID)).Params.Remesh; p != (model3d.RemeshOptions{}) {
		t.Fatalf("defaults not restored: %+v", p)
	}
}

// Every control stays inside the non-scrolling settings popover at the
// window sizes the 3D settings support; FREEFOLIO_SNAPSHOT saves the frames.
func TestBoardRetopoSettingsFitEveryWindow(t *testing.T) {
	dir := os.Getenv("FREEFOLIO_SNAPSHOT")
	defer i18n.SetLanguage("zh-Hans")
	for _, size := range [][2]int{{1400, 900}, {1080, 760}, {640, 800}, {900, 720}, {900, 700}, {640, 420}} {
		for _, lang := range []string{"zh-Hans", "en"} {
			for _, dark := range []bool{false, true} {
				i18n.SetLanguage(lang)
				b := NewBoard(nil)
				o := (&fakeAI{}).options(t)
				o.AI.Models = func(whiteboard.AIRole) []BoardAIModel {
					return []BoardAIModel{{Connection: "local-remesh", Model: "autoremesher", Name: "AutoRemesher"}}
				}
				o.AI.Default = func(role whiteboard.AIRole) BoardAIModel { return o.AI.Models(role)[0] }
				tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1400, 900)
				tt.SetDark(dark)
				tt.Frame()
				id := b.AddAINode(whiteboard.AIRetopo, b.viewCenter(), o)
				b.updateAINode(o, id, func(n *whiteboard.AINode) {
					n.AddOutputs([]whiteboard.AIOutput{{Kind: "3d", Path: "remeshed-model.obj", Text: "四边面 2360，其他面 0，顶点 2360"}})
				})
				tt.Frame()
				tt.Advance(time.Second)
				tt.Frame()
				if dir != "" {
					saveSnapshot(t, tt, filepath.Join(dir, fmt.Sprintf("retopo-card-%s-%t.png", lang, dark)))
				}
				if err := tt.Click(i18n.T("全部设置")); err != nil {
					t.Fatal(err)
				}
				tt.SetSize(size[0], size[1])
				tt.Frame()
				tt.Advance(time.Second)
				tt.Frame()
				panel, ok := tt.AccessByRole(ui.RoleGroup, i18n.T("节点属性"))
				if !ok || panel.Bounds.X < 0 || panel.Bounds.Y < 0 || panel.Bounds.X+panel.Bounds.W > float32(size[0]+1) || panel.Bounds.Y+panel.Bounds.H > float32(size[1]+1) {
					t.Errorf("%s %v settings clipped: %+v", lang, size, panel.Bounds)
				}
				for _, label := range []string{"目标四边面数", "边长缩放", "锐边角度", "平滑法线角度", "曲率自适应密度", "各向异性", "恢复默认参数"} {
					r, ok := tt.Find(i18n.T(label))
					if !ok || r.Y+r.H > float32(size[1]) {
						t.Errorf("%s %v control %q hidden: %+v", lang, size, label, r)
					}
				}
				if size[1] >= 720 {
					for label, hint := range map[string]string{
						"边长缩放":    "数值越大面越少，用于生成低模",
						"曲率自适应密度": "0 为均匀分布，1 时高曲率处更密",
						"各向异性":    "0 为方形，1 时沿平坦方向拉长",
					} {
						slider, found := tt.AccessByRole(ui.RoleSlider, i18n.T(label))
						if !found || slider.Bounds.H < 28 {
							t.Fatalf("%s %v %s slider needs room for ticks: %+v", lang, size, label, slider.Bounds)
						}
						if size[1] >= 760 {
							caption, visible := tt.Find(i18n.T(hint))
							if !visible || caption.Y < slider.Bounds.Y+slider.Bounds.H+3 || caption.Y+caption.H > panel.Bounds.Y+panel.Bounds.H {
								t.Errorf("%s %v %s slider %+v overlaps caption %+v", lang, size, label, slider.Bounds, caption)
							}
						}
					}
				}
				if dir != "" {
					saveSnapshot(t, tt, filepath.Join(dir, fmt.Sprintf("retopo-settings-%s-%dx%d-%t.png", lang, size[0], size[1], dark)))
				}
			}
		}
	}
}

func saveSnapshot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}
