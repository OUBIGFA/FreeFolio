package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func TestWhiteboardImageInputSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to inspect imported picture nodes")
	for _, dark := range []bool{false, true} {
		name := "whiteboard-image-input"
		if dark {
			name += "-dark"
		}
		t.Run(name, func(t *testing.T) {
			a, tt := coverApp(t, 360, 240)
			data, err := os.ReadFile(filepath.Join(root(a), "assets", "cover.png"))
			if err != nil {
				t.Fatal(err)
			}
			a.prefs.AI.Connections = append(a.prefs.AI.Connections, prefs.AIConnection{ID: "draw", Name: "Draw", Protocol: agent.Media, Models: []agent.ModelInfo{{ID: "gpt-image-1", Enabled: true}}})
			a.newWhiteboard("")
			tt.Frame()
			b := a.doc.board
			if err := b.InsertImage(data, whiteboard.Point{300, 350}); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			// Inserting a user picture already creates the image-input node.
			source := b.SelectedIDs()[0]
			o := a.boardOptionsWith(nil, a.doc)
			if err := tt.Click("设为参考图"); err != nil {
				t.Fatal(err)
			}
			if target := b.SelectedIDs(); len(target) != 1 || len(b.Scene.AIInputs(target[0])) != 1 {
				t.Fatal("reference action did not connect the image to a generator")
			}
			b.Selected = map[string]bool{source: true}
			b.RunAction("fit", o)
			tt.SetDark(dark)
			tt.Frame()
			savePNG(t, filepath.Join(dir, name+".png"), tt)
		})
	}
}

func TestWhiteboardSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to inspect the native whiteboard")
	for _, dark := range []bool{false, true} {
		name := "whiteboard"
		if dark {
			name += "-dark"
		}
		t.Run(name, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.Frame()
			a.newWhiteboard("")
			tt.Frame()
			s, err := editor.MermaidBoard("flowchart LR\n A[客户端 Client] -->|请求| B{API 网关}\n B --> C[(数据库)]", whiteboard.Point{500, 300})
			if err != nil {
				t.Fatal(err)
			}
			a.doc.board = editor.NewBoard(s)
			tt.SetDark(dark)
			a.boardChanged(a.doc)
			tt.Frame()
			savePNG(t, filepath.Join(dir, name+".png"), tt)
		})
	}
}

func TestWhiteboardAISnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to inspect the whiteboard AI nodes")
	for _, dark := range []bool{false, true} {
		name := "whiteboard-ai"
		if dark {
			name += "-dark"
		}
		t.Run(name, func(t *testing.T) {
			model := &scripted{steps: []func(agent.Request) agent.Message{reply("A cozy cafe at dusk, warm light, people reading by the window, watercolor style")}}
			a, tt := qaApp(t, model)
			a.prefs.AI.Connections = append(a.prefs.AI.Connections, prefs.AIConnection{ID: "draw", Name: "Draw", Protocol: agent.Media, BaseURL: "https://api.openai.com/v1", Models: []agent.ModelInfo{{ID: "gpt-image-1", Enabled: true}}})
			tt.Frame()
			a.newWhiteboard("")
			tt.Frame()
			d := a.doc
			b := d.board
			o := a.boardOptionsWith(nil, d)
			src := whiteboard.NewElement(whiteboard.KindNote, 60, 280, 220, 160)
			label := whiteboard.NewElement(whiteboard.KindText, 60, 280, 0, 0)
			label.Text, label.OriginalText = "黄昏的咖啡馆", "黄昏的咖啡馆"
			b.Edit(o, func() {
				b.Scene.Elements = append(b.Scene.Elements, src, label)
				_ = b.Scene.BindText(label.ID, src.ID, editor.BoardMeasure)
			})
			text := b.AddAINode(whiteboard.AIText, whiteboard.Point{640, 360}, o)
			img := b.AddAINode(whiteboard.AIImage, whiteboard.Point{1280, 360}, o)
			if err := b.Connect(o, src.ID, text, ""); err != nil {
				t.Fatal(err)
			}
			if err := b.Connect(o, text, img, ""); err != nil {
				t.Fatal(err)
			}
			b.RunAction("fit", o)
			b.Edit(o, func() {
				n := whiteboard.AINodeOf(b.Scene.ElementByID(text))
				n.Instruction = "生成绘图提示词"
				_ = whiteboard.SetAINode(b.Scene.ElementByID(text), n)
			})
			b.RunAI([]string{text}, false, false, o)
			// Show selected and unselected cards at the same zoom.
			b.Selected = map[string]bool{}
			if !dark {
				b.Selected[text] = true
			}
			tt.SetDark(dark)
			a.boardChanged(d)
			tt.Frame()
			tt.Frame()
			savePNG(t, filepath.Join(dir, name+".png"), tt)
		})
	}
}

func TestWhiteboardAIStudioPanelsSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to inspect the redesigned AI studio panels")
	for _, dark := range []bool{false, true} {
		name := "whiteboard-ai-studio"
		if dark {
			name += "-dark"
		}
		t.Run(name, func(t *testing.T) {
			model := &scripted{steps: []func(agent.Request) agent.Message{reply("Studio lighting portrait, clean neutral backdrop")}}
			a, tt := qaApp(t, model)
			a.prefs.AI.Connections = append(a.prefs.AI.Connections, prefs.AIConnection{ID: "draw", Name: "Draw", Protocol: agent.Media, BaseURL: "https://api.openai.com/v1", Models: []agent.ModelInfo{{ID: "gpt-image-1", Enabled: true}}})
			tt.Frame()
			a.newWhiteboard("")
			tt.Frame()
			d := a.doc
			b := d.board
			o := a.boardOptionsWith(nil, d)
			img := b.AddAINode(whiteboard.AIImage, b.ViewCenter(), o)
			b.Selected = map[string]bool{img: true}
			tt.SetDark(dark)
			a.boardChanged(d)
			tt.Frame()
			// Open the centered settings directly from the selected card.
			if err := tt.Click("全部设置"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			savePNG(t, filepath.Join(dir, name+".png"), tt)
		})
	}
}

func TestWhiteboardShapeContextualBarSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to inspect the contextual shape style bar")
	for _, dark := range []bool{false, true} {
		name := "whiteboard-shape-bar"
		if dark {
			name += "-dark"
		}
		t.Run(name, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.Frame()
			a.newWhiteboard("")
			tt.Frame()
			s, err := editor.MermaidBoard("flowchart LR\n A[客户端 Client] -->|请求| B{API 网关}\n B --> C[(数据库)]", whiteboard.Point{500, 300})
			if err != nil {
				t.Fatal(err)
			}
			a.doc.board = editor.NewBoard(s)
			for _, e := range s.Elements {
				if e.Kind == whiteboard.KindRectangle {
					a.doc.board.Selected = map[string]bool{e.ID: true}
					break
				}
			}
			tt.SetDark(dark)
			a.boardChanged(a.doc)
			tt.Frame()
			tt.Frame()
			savePNG(t, filepath.Join(dir, name+".png"), tt)
		})
	}
}
