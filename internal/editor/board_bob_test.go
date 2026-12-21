package editor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
	"github.com/egoist/mygo/ui"
)

func TestBoardBobNodeWorkflowScriptPersistenceAndDownstream3D(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	o.AI.Models = func(role whiteboard.AIRole) []BoardAIModel {
		if role == whiteboard.AIBob3D {
			return []BoardAIModel{
				{Connection: "openai", ConnectionName: "OpenAI", Model: "gpt-5", Name: "GPT-5"},
				{Connection: "local-bob", ConnectionName: "Bob", Model: "bob-script", Name: i18n.T("仅运行脚本"), Local: true},
			}
		}
		if role == whiteboard.AIRetopo {
			return []BoardAIModel{{Connection: "local-remesh", Model: "autoremesher", Name: "AutoRemesher"}}
		}
		return nil
	}
	o.AI.Default = func(role whiteboard.AIRole) BoardAIModel {
		models := o.AI.Models(role)
		if len(models) == 0 {
			return BoardAIModel{}
		}
		return models[0]
	}

	glb := []byte("glTF-bob-model")
	pngBytes := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}
	quads := []byte("v 0 0 0\nv 1 0 0\nv 1 1 0\nv 0 1 0\nf 1 2 3 4\n")
	runner, _ := o.AI.Prepare()
	runner.Media = func(_ context.Context, job BoardAIJob, _ func(string)) ([]BoardAIMedia, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.jobs = append(f.jobs, job)
		if job.Node.Role == whiteboard.AIRetopo {
			rel := "assets/remeshed.obj"
			f.files[rel] = quads
			return []BoardAIMedia{{Output: whiteboard.AIOutput{Kind: "3d", Path: rel, MIME: "model/obj", Text: "1 quads"}, Data: quads}}, nil
		}
		modelRel := "assets/bob-model.glb"
		renderRel := "assets/bob-render.png"
		f.files[modelRel] = glb
		f.files[renderRel] = pngBytes
		return []BoardAIMedia{
			{
				Output:      whiteboard.AIOutput{Kind: "3d", Path: modelRel, MIME: "model/gltf-binary", Text: "三角面 96，顶点 64"},
				Data:        glb,
				ModelScript: `cup = cyl(0.04, 0.09, z0=0) | shell(0.004) | mat("ceramic")`,
				BobReport:   "1 个零件 · 水密通过 · 96 面",
			},
			{
				Output: whiteboard.AIOutput{Kind: "image", Path: renderRel, MIME: "image/png"},
				Data:   pngBytes,
			},
		}, nil
	}
	o.AI.Prepare = func() (*BoardAIRunner, error) { return runner, nil }

	opened3D := ""
	exportedName, exportedScript := "", ""
	o.AI.Open3D = func(rel string) { opened3D = rel }
	o.AI.SaveModelScript = func(name, script string) { exportedName, exportedScript = name, script }

	b := NewBoard(whiteboard.NewScene())
	bobID := b.AddAINode(whiteboard.AIBob3D, whiteboard.Point{200, 300}, o)
	n := whiteboard.AINodeOf(b.Scene.ElementByID(bobID))
	if n == nil || n.Connection != "openai" || n.Model != "gpt-5" || n.Kind() != "3d" {
		t.Fatalf("unexpected new Bob node: %+v", n)
	}

	b.updateAINode(o, bobID, func(node *whiteboard.AINode) {
		node.Title = "咖啡杯"
		node.Instruction = "一个白色陶瓷咖啡杯"
	})
	b.RunAI([]string{bobID}, false, false, o)
	if len(f.jobs) != 1 {
		t.Fatalf("expected 1 Bob job, got %d", len(f.jobs))
	}
	n = whiteboard.AINodeOf(b.Scene.ElementByID(bobID))
	if len(n.Outputs) != 2 || n.Outputs[0].Kind != "3d" || n.Outputs[1].Kind != "image" {
		t.Fatalf("expected 3d + image outputs, got %+v", n.Outputs)
	}
	if !strings.Contains(n.Params.Bob.Script, "cyl(0.04") || !strings.Contains(n.Params.Bob.Report, "水密通过") {
		t.Fatalf("expected persisted script and report, got %+v", n.Params.Bob)
	}

	// Switch the displayed output to the path-traced PNG render (index 1);
	// downstream Quad Retopology must still receive the 3D GLB from this run.
	b.updateAINode(o, bobID, func(node *whiteboard.AINode) { node.Current = 1 })
	retopoID := b.AddAINode(whiteboard.AIRetopo, whiteboard.Point{700, 300}, o)
	if err := b.connectAI(b.Scene.ElementByID(bobID), b.Scene.ElementByID(retopoID), false); err != nil {
		t.Fatal(err)
	}
	b.RunAI([]string{retopoID}, false, false, o)
	if len(f.jobs) != 2 || f.jobs[1].Model3D == nil || string(f.jobs[1].Model3D.Data) != string(glb) {
		t.Fatalf("downstream retopo did not receive Bob GLB while viewing PNG render: %+v", f.jobs)
	}

	// Unchanged inputs reuse the cache; editing the script invalidates it.
	b.updateAINode(o, bobID, func(node *whiteboard.AINode) { node.Current = 0 })
	b.RunAI([]string{bobID}, false, false, o)
	if len(f.jobs) != 2 {
		t.Fatalf("unchanged Bob node ran again: %d jobs", len(f.jobs))
	}
	b.updateAINode(o, bobID, func(node *whiteboard.AINode) {
		node.Params.Bob.Script = `cup = cyl(0.05, 0.1, z0=0) | mat("gold")`
	})
	b.RunAI([]string{bobID}, false, false, o)
	if len(f.jobs) != 3 {
		t.Fatalf("script edit should trigger rerun: %d jobs", len(f.jobs))
	}

	// UI controls: preview 3D, export script, full settings, restore defaults keeps script.
	b.updateAINode(o, bobID, func(node *whiteboard.AINode) {
		node.Current = 0
		node.Params.Bob.Format = "stl"
		node.Params.Bob.MaxSteps = 10
	})
	b.selectIDs([]string{bobID})
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1400, 900)
	tt.Frame()
	if err := tt.Click("预览 3D"); err != nil || opened3D != "assets/bob-model.glb" {
		t.Fatalf("3D preview click failed: opened=%q err=%v", opened3D, err)
	}
	if err := tt.Click("导出脚本"); err != nil || exportedName != "咖啡杯.pipe" || !strings.Contains(exportedScript, "cyl(") {
		t.Fatalf("export script click failed: name=%q script=%q err=%v", exportedName, exportedScript, err)
	}
	if err := tt.Click("全部设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, label := range []string{"建模说明", "Bob 脚本", "3D 格式", "路径追踪渲染", "最大迭代轮数", "视觉自检预览", "基于已有脚本增量修改", "恢复默认参数"} {
		if _, ok := tt.Access(label); !ok {
			t.Fatalf("Bob settings missing control %q", label)
		}
	}
	if err := tt.Click("恢复默认参数"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	after := whiteboard.AINodeOf(b.Scene.ElementByID(bobID)).Params.Bob
	if after.Format != "" || after.MaxSteps != 0 || after.Script == "" {
		t.Fatalf("restore defaults should reset options while preserving script: %+v", after)
	}
}

// Every Bob settings control stays inside the non-scrolling popover across
// supported window sizes, languages, and light/dark themes.
func TestBoardBobSettingsFitEveryWindow(t *testing.T) {
	dir := os.Getenv("FREEFOLIO_SNAPSHOT")
	defer i18n.SetLanguage("zh-Hans")
	for _, size := range [][2]int{{1400, 900}, {900, 700}, {640, 420}} {
		for _, lang := range []string{"zh-Hans", "en"} {
			for _, dark := range []bool{false, true} {
				i18n.SetLanguage(lang)
				b := NewBoard(nil)
				o := (&fakeAI{}).options(t)
				o.AI.Models = func(whiteboard.AIRole) []BoardAIModel {
					return []BoardAIModel{
						{Connection: "openai", ConnectionName: "OpenAI", Model: "gpt-5", Name: "GPT-5"},
						{Connection: "local-bob", ConnectionName: "Bob", Model: "bob-script", Name: i18n.T("仅运行脚本"), Local: true},
					}
				}
				o.AI.Default = func(role whiteboard.AIRole) BoardAIModel { return o.AI.Models(role)[0] }
				tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1400, 900)
				tt.SetDark(dark)
				tt.Frame()
				id := b.AddAINode(whiteboard.AIBob3D, b.viewCenter(), o)
				b.updateAINode(o, id, func(n *whiteboard.AINode) {
					n.Instruction = "A white ceramic coffee mug on a walnut table"
					n.Params.Bob.Script = `cup = cyl(0.04, 0.09, z0=0) | shell(0.004) | mat("ceramic")`
					n.Params.Bob.Report = "1 个零件 · 水密通过 · 99 面"
					n.AddOutputs([]whiteboard.AIOutput{{Kind: "3d", Path: "bob-model.glb", Text: "三角面 198，顶点 128"}})
				})
				tt.Frame()
				tt.Advance(time.Second)
				tt.Frame()
				if dir != "" && size[0] == 1400 {
					saveSnapshot(t, tt, filepath.Join(dir, fmt.Sprintf("bob-card-%s-%t.png", lang, dark)))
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
					t.Errorf("%s %v dark=%t settings clipped: %+v", lang, size, dark, panel.Bounds)
				}
				for _, label := range []string{"建模说明", "Bob 脚本", "3D 格式", "路径追踪渲染", "最大迭代轮数", "视觉自检预览", "基于已有脚本增量修改", "恢复默认参数"} {
					r, ok := tt.Find(i18n.T(label))
					if !ok || r.Y+r.H > float32(size[1]+1) {
						t.Errorf("%s %v dark=%t control %q hidden: %+v", lang, size, dark, label, r)
					}
				}
				if dir != "" {
					saveSnapshot(t, tt, filepath.Join(dir, fmt.Sprintf("bob-settings-%s-%dx%d-%t.png", lang, size[0], size[1], dark)))
				}
			}
		}
	}
}

func TestBoardAICheckpointResumeFlow(t *testing.T) {
	b := NewBoard(whiteboard.NewScene())
	var runs int
	var sawResume bool
	var sawScript string
	o := BoardOptions{
		Theme: ui.LightTheme(),
		AI: &BoardAI{
			Models: func(role whiteboard.AIRole) []BoardAIModel {
				if role == whiteboard.AIBob3D {
					return []BoardAIModel{{Connection: "conn-1", ConnectionName: "Provider", Model: "model-1", Name: "Model 1"}}
				}
				return nil
			},
			Default: func(role whiteboard.AIRole) BoardAIModel {
				return BoardAIModel{Connection: "conn-1", ConnectionName: "Provider", Model: "model-1", Name: "Model 1"}
			},
			Prepare: func() (*BoardAIRunner, error) {
				return &BoardAIRunner{
					Media: func(ctx context.Context, job BoardAIJob, progress func(string)) ([]BoardAIMedia, error) {
						runs++
						if runs == 1 {
							job.Checkpoint(whiteboard.AICheckpoint{
								Script:     "mug = cyl(0.04, 0.09, z0=0)",
								Diagnostic: "output limit reached",
								Stage:      "model",
								Step:       1,
								Reason:     "length",
							})
							return nil, errors.New("the model did not finish the response: output limit reached")
						}
						sawResume = job.Resume
						if job.Node.Checkpoint != nil {
							sawScript = job.Node.Checkpoint.Script
						}
						return []BoardAIMedia{{
							Output:      whiteboard.AIOutput{Kind: "3d", Path: "assets/mug.glb", MIME: "model/gltf-binary", Text: "1 个零件 · 水密通过 · 96 面"},
							ModelScript: "mug = cyl(0.04, 0.09, z0=0) | shell(0.004)",
							BobReport:   "1 个零件 · 水密通过 · 96 面",
						}}, nil
					},
				}, nil
			},
		},
	}
	id := b.AddAINode(whiteboard.AIBob3D, whiteboard.Point{200, 160}, o)
	b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Instruction = "Make a ceramic mug" })

	b.RunAI([]string{id}, false, true, o)
	node := b.aiNode(b.Scene.ElementByID(id))
	if node.Error == "" || !node.Checkpoint.HasProgress() || node.Checkpoint.Script != "mug = cyl(0.04, 0.09, z0=0)" {
		t.Fatalf("expected checkpoint preserved after interruption: err=%q cp=%+v", node.Error, node.Checkpoint)
	}

	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1280, 800)
	tt.Frame()
	if _, ok := tt.Find(i18n.T("继续生成")); !ok {
		t.Fatalf("expected 继续生成 button on interrupted node card")
	}
	if err := tt.Click(i18n.T("继续生成")); err != nil {
		t.Fatalf("click 继续生成: %v", err)
	}
	tt.Frame()
	if !sawResume || sawScript != "mug = cyl(0.04, 0.09, z0=0)" {
		t.Fatalf("resume did not carry checkpoint: resume=%v script=%q", sawResume, sawScript)
	}
	node = b.aiNode(b.Scene.ElementByID(id))
	if node.Error != "" || node.Checkpoint != nil || node.ModelScript() != "mug = cyl(0.04, 0.09, z0=0) | shell(0.004)" {
		t.Fatalf("expected completed node with cleared checkpoint: err=%q cp=%+v script=%q", node.Error, node.Checkpoint, node.ModelScript())
	}
}
