package editor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

// fakeAI records the jobs a run sends and answers them like a service.
type fakeAI struct {
	mu    sync.Mutex
	jobs  []BoardAIJob
	files map[string][]byte
	fail  string
}

func testPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.RGBA{255, 0, 0, 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func (f *fakeAI) options(t *testing.T) BoardOptions {
	data := testPNG(t)
	f.files = map[string][]byte{}
	ai := &BoardAI{
		Models: func(role whiteboard.AIRole) []BoardAIModel {
			return []BoardAIModel{{Connection: "c", ConnectionName: "Svc", Model: "m-" + string(role)}}
		},
		Default: func(role whiteboard.AIRole) BoardAIModel {
			return BoardAIModel{Connection: "c", Model: "m-" + string(role)}
		},
		ReadFile: func(rel string) ([]byte, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if d, ok := f.files[rel]; ok {
				return d, nil
			}
			return nil, errors.New("missing")
		},
	}
	ai.Prepare = func() (*BoardAIRunner, error) {
		return &BoardAIRunner{
			Text: func(_ context.Context, job BoardAIJob) (string, error) {
				f.mu.Lock()
				f.jobs = append(f.jobs, job)
				f.mu.Unlock()
				if f.fail == job.NodeID {
					return "", errors.New("service down")
				}
				job.OnEvent(agent.Event{Kind: agent.TextDelta, Text: "partial"})
				return "answer: " + job.Node.Instruction, nil
			},
			Media: func(_ context.Context, job BoardAIJob, _ func(string)) ([]BoardAIMedia, error) {
				f.mu.Lock()
				defer f.mu.Unlock()
				f.jobs = append(f.jobs, job)
				rel := "assets/ai-" + job.NodeID + ".png"
				f.files[rel] = data
				return []BoardAIMedia{{Output: whiteboard.AIOutput{Kind: "image", Path: rel, MIME: "image/png"}, Data: data}}, nil
			},
			Note: func(name string) (string, error) { return "note body of " + name, nil },
		}, nil
	}
	return BoardOptions{AI: ai}
}

func note(b *Board, text string, x float64) *whiteboard.Element {
	n := whiteboard.NewElement(whiteboard.KindNote, x, 0, 200, 150)
	l := whiteboard.NewElement(whiteboard.KindText, x, 0, 0, 0)
	l.Text, l.OriginalText = text, text
	b.Scene.Elements = append(b.Scene.Elements, n, l)
	_ = b.Scene.BindText(l.ID, n.ID, nil)
	return n
}

func TestBoardAITextNodeRunsCachesAndUndoes(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	b := NewBoard(whiteboard.NewScene())
	a, z := note(b, "苹果", 0), note(b, "香蕉", 0)
	b.selectIDs([]string{a.ID, z.ID})
	id := b.AIFromSelection(whiteboard.AIText, o)
	if id == "" || len(b.Scene.AIInputs(id)) != 2 {
		t.Fatalf("selection node: %q %+v", id, b.Scene.AIInputs(id))
	}
	b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Instruction = "总结" })
	b.RunAI([]string{id}, false, false, o)
	n := whiteboard.AINodeOf(b.Scene.ElementByID(id))
	if n.Output() == nil || n.Output().Text != "answer: 总结" || n.InputHash == "" || n.Model != "m-text" {
		t.Fatalf("result: %+v", n)
	}
	job := f.jobs[0]
	if !strings.Contains(job.Prompt, "苹果") || !strings.Contains(job.Prompt, "香蕉") || !strings.HasPrefix(job.Prompt, "总结") {
		t.Fatalf("prompt %q", job.Prompt)
	}
	b.RunAI([]string{id}, false, false, o)
	if len(f.jobs) != 1 || b.ai.runs[id].status != "cached" {
		t.Fatalf("unchanged node ran again: %d %+v", len(f.jobs), b.ai.runs[id])
	}
	b.RunAI([]string{id}, false, true, o)
	if len(f.jobs) != 2 || len(whiteboard.AINodeOf(b.Scene.ElementByID(id)).Outputs) != 2 {
		t.Fatal("forced run did not add a result")
	}
	b.Undo()
	if len(whiteboard.AINodeOf(b.Scene.ElementByID(id)).Outputs) != 1 {
		t.Fatal("undo did not remove the latest result")
	}
	b.Scene.SetText(b.Scene.ElementByID(a.BoundTextID()).ID, "梨", nil)
	b.RunAI([]string{id}, false, false, o)
	if len(f.jobs) != 3 {
		t.Fatal("changed input did not rerun")
	}
}

func TestBoardAIChainsImagesWritesBackAndBlocksDownstream(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	b := NewBoard(whiteboard.NewScene())
	src := note(b, "a red cat", 0)
	gen := b.AddAINode(whiteboard.AIImage, whiteboard.Point{600, 0}, o)
	edit := b.AddAINode(whiteboard.AIImage, whiteboard.Point{1200, 0}, o)
	text := b.AddAINode(whiteboard.AIText, whiteboard.Point{1800, 0}, o)
	b.edit(o, func() {
		_ = b.connectAI(src, b.Scene.ElementByID(gen), true)
		_ = b.connectAI(b.Scene.ElementByID(gen), b.Scene.ElementByID(edit), true)
		_ = b.connectAI(src, b.Scene.ElementByID(text), true)
	})
	b.updateAINode(o, edit, func(n *whiteboard.AINode) { n.Instruction = "make it blue" })
	b.updateAINode(o, text, func(n *whiteboard.AINode) { n.Params.Write = "replace"; n.Instruction = "rewrite" })
	b.RunAI(nil, false, false, o)
	var editJob *BoardAIJob
	for i := range f.jobs {
		if f.jobs[i].NodeID == edit {
			editJob = &f.jobs[i]
		}
	}
	if editJob == nil || len(editJob.Images) != 1 || editJob.Images[0].MIME != "image/png" || editJob.Prompt != "make it blue" {
		t.Fatalf("edit job %+v", editJob)
	}
	if got := b.Scene.ElementText(src); got != "answer: rewrite" {
		t.Fatalf("write back: %q", got)
	}
	if out := whiteboard.AINodeOf(b.Scene.ElementByID(edit)).Output(); out == nil || out.Kind != "image" {
		t.Fatal("edit result missing")
	}
	// A failing upstream node leaves its downstream unrun.
	f.fail = text
	down := b.AddAINode(whiteboard.AIText, whiteboard.Point{2400, 0}, o)
	b.edit(o, func() { _ = b.connectAI(b.Scene.ElementByID(text), b.Scene.ElementByID(down), true) })
	b.RunAI([]string{down}, true, true, o)
	if b.ai.runs[text].status != "error" || b.ai.runs[down].status != "blocked" || whiteboard.AINodeOf(b.Scene.ElementByID(text)).Error != "service down" {
		t.Fatalf("%+v %+v", b.ai.runs[text], b.ai.runs[down])
	}
	b.placeAIOutput(edit, o)
	if b.Scene.ElementByID(b.SelectedIDs()[0]).Kind != whiteboard.KindImage {
		t.Fatal("placing the result did not insert a picture")
	}
}

func TestBoardAIIndependentNodesShareRunSnapshot(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	b := NewBoard(nil)
	// A populated scene exposes concurrent initialization of the snapshot index.
	for i := range 1024 {
		b.Scene.Elements = append(b.Scene.Elements, whiteboard.NewElement(whiteboard.KindRectangle, float64(i), 0, 10, 10))
	}
	var ids []string
	for i := range 16 {
		e := b.newAINode(whiteboard.AIText, whiteboard.Point{float64(i * 400), 100}, o)
		n := whiteboard.AINodeOf(e)
		n.Instruction = fmt.Sprintf("node %d", i)
		if err := whiteboard.SetAINode(e, n); err != nil {
			t.Fatal(err)
		}
		b.Scene.Elements = append(b.Scene.Elements, e)
		ids = append(ids, e.ID)
	}
	b.RunAI(ids, false, false, o)
	for i, id := range ids {
		n := whiteboard.AINodeOf(b.Scene.ElementByID(id))
		if out := n.Output(); out == nil || out.Text != fmt.Sprintf("answer: node %d", i) {
			t.Fatalf("independent node %d lost its result: %+v", i, n)
		}
	}
}

func TestBoardAIFrameNoteAndConcatInputs(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	b := NewBoard(whiteboard.NewScene())
	frame := whiteboard.NewElement(whiteboard.KindFrame, 0, 0, 300, 300)
	b.Scene.Elements = append(b.Scene.Elements, frame)
	mark := note(b, "换成陶瓷", 20)
	mark.FrameID = frame.ID
	ref := b.AddAINode(whiteboard.AINote, whiteboard.Point{500, 500}, o)
	b.updateAINode(o, ref, func(n *whiteboard.AINode) { n.Note = "说明" })
	cat := b.AddAINode(whiteboard.AIConcat, whiteboard.Point{900, 500}, o)
	b.updateAINode(o, cat, func(n *whiteboard.AINode) { n.Params.Template = "<{1}>" })
	img := b.AddAINode(whiteboard.AIImage, whiteboard.Point{900, 0}, o)
	b.edit(o, func() {
		_ = b.connectAI(b.Scene.ElementByID(ref), b.Scene.ElementByID(cat), true)
		_ = b.connectAI(frame, b.Scene.ElementByID(img), true)
		_ = b.connectAI(b.Scene.ElementByID(cat), b.Scene.ElementByID(img), true)
	})
	b.RunAI([]string{img}, true, false, o)
	if out := whiteboard.AINodeOf(b.Scene.ElementByID(cat)).Output(); out == nil || out.Text != "<note body of 说明>" {
		t.Fatalf("concat %+v", out)
	}
	job := f.jobs[len(f.jobs)-1]
	if len(job.Images) != 1 || !strings.Contains(job.Prompt, "换成陶瓷") || !strings.Contains(job.Prompt, "<note body of 说明>") {
		t.Fatalf("frame job %+v", job.Prompt)
	}
}

func TestBoardAIConvertImageToReferenceNode(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	b := NewBoard(whiteboard.NewScene())
	data := testPNG(t)
	if err := b.insertImage(data, whiteboard.Point{240, 270}, false); err != nil {
		t.Fatal(err)
	}
	picture := b.Scene.ElementByID(b.SelectedIDs()[0])
	picture.X, picture.Y, picture.W, picture.H = 120, 180, 240, 180
	picture.Crop = &whiteboard.ImageCrop{X: 1, Y: 0, Width: 2, Height: 3, NaturalWidth: 4, NaturalHeight: 4}
	picture.Scale = [2]float64{-1, 1}
	id, fileID := picture.ID, picture.FileID
	original := picture.Clone()
	// Imported attachments may already live on disk instead of in a data URL.
	asset := b.Scene.Files[fileID]
	asset.Path, asset.DataURL = "assets/reference.png", ""
	o.ResolveFile = func(file *whiteboard.FileData) ([]byte, error) {
		if file.Path != "assets/reference.png" {
			return nil, errors.New("unexpected asset")
		}
		return data, nil
	}
	targetID := b.AddAINode(whiteboard.AIImage, whiteboard.Point{800, 360}, o)
	if err := b.connectAI(picture, b.Scene.ElementByID(targetID), true); err != nil {
		t.Fatal(err)
	}
	b.selectIDs([]string{id})
	b.fitted = true
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1200, 800)
	if err := tt.Click("转为节点"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	converted := b.Scene.ElementByID(id)
	n := whiteboard.AINodeOf(converted)
	if n == nil || n.Role != "image-input" || converted.FileID != fileID || len(b.Scene.Files) != 1 || converted.Scale != original.Scale || !reflect.DeepEqual(converted.Crop, original.Crop) {
		t.Fatalf("conversion lost picture data: %+v", converted)
	}
	if len(f.jobs) != 0 || n.Model != "" || n.Connection != "" || len(n.Outputs) != 0 {
		t.Fatal("conversion must reuse the picture without generating it")
	}
	if whiteboard.AINodeOf(b.Scene.ElementByID(targetID)).LinkAt("image.0") != id {
		t.Fatal("conversion broke the existing reference link")
	}
	if !b.Undo() || whiteboard.IsAINode(b.Scene.ElementByID(id)) || b.Scene.ElementByID(id).W != original.W {
		t.Fatal("conversion could not be undone")
	}
	if !b.Redo() || !whiteboard.IsAINode(b.Scene.ElementByID(id)) {
		t.Fatal("conversion could not be redone")
	}
	tt.Frame()
	x, y := slotAt(b, id, "")
	X, Y := slotAt(b, targetID, "image.0")
	drag(tt, x, y, X, Y)
	if whiteboard.AINodeOf(b.Scene.ElementByID(targetID)).LinkAt("image.0") != id {
		t.Fatal("image output did not connect to the reference slot")
	}
	noArrows(t, b)
	for _, upstream := range []bool{false, true} {
		before := len(f.jobs)
		b.RunAI([]string{targetID}, upstream, true, o)
		if len(f.jobs) != before+1 {
			t.Fatalf("generation did not run once: %+v", b.ai.runs[targetID])
		}
		job := f.jobs[len(f.jobs)-1]
		if job.NodeID != targetID || len(job.Images) != 1 || !bytes.Equal(job.Images[0].Data, data) {
			t.Fatalf("reference picture did not reach generation: %+v", job)
		}
	}
	if len(f.jobs) != 2 || len(whiteboard.AINodeOf(b.Scene.ElementByID(id)).Outputs) != 0 {
		t.Fatal("running upstream regenerated the input picture")
	}
	delete(b.Scene.Files, fileID)
	b.RunAI([]string{targetID}, true, true, o)
	if len(f.jobs) != 2 || b.ai.runs[id].status != "error" || b.ai.runs[targetID].status != "blocked" {
		t.Fatal("a missing reference picture reached generation")
	}
}

func TestBoardAIImageConversionMenuAndPermissions(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	b := NewBoard(whiteboard.NewScene())
	if err := b.insertImage(testPNG(t), whiteboard.Point{260, 280}, false); err != nil {
		t.Fatal(err)
	}
	picture := b.Scene.ElementByID(b.SelectedIDs()[0])
	picture.X, picture.Y, picture.W, picture.H = 160, 180, 200, 200
	b.fitted = true
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1200, 800)
	picture.Locked = true
	tt.Frame()
	if tt.HasText("转为节点") {
		t.Fatal("locked picture offers conversion")
	}
	b.convertImagesToNodes(o)
	if whiteboard.IsAINode(picture) {
		t.Fatal("locked picture was converted")
	}
	picture.Locked = false
	o.ReadOnly = true
	tt.Frame()
	b.convertImagesToNodes(o)
	if tt.HasText("转为节点") || whiteboard.IsAINode(picture) {
		t.Fatal("read-only picture was converted")
	}
	o.ReadOnly = false
	tt.Frame()
	tt.RightClickAt(260, 280)
	if err := chooseBoardMenu(tt, "AI 操作", "转为节点"); err != nil {
		t.Fatal(err)
	}
	if !whiteboard.IsAINode(b.Scene.ElementByID(picture.ID)) {
		t.Fatal("context menu did not convert the picture")
	}
}

// slotAt is a node slot's point in the canvas: the output when slot is "".
func slotAt(b *Board, id, slot string) (float32, float32) {
	e := b.Scene.ElementByID(id)
	n := b.aiNode(e)
	l := b.aiLayout(e, n)
	p := aiOutputPoint(e, l)
	for i, sl := range l.slots {
		if sl.Name == slot {
			p = aiInputPoint(e, l, i)
		}
	}
	x, y, _, _ := b.canvasRect(p[0], p[1], 0, 0)
	return x, y
}

func drag(tt *ui.Tester, x, y, X, Y float32) {
	tt.Press(x, y)
	tt.Move((x+X)/2, (y+Y)/2)
	tt.Move(X, Y)
	tt.Release(X, Y)
	tt.Frame()
}

func TestImageNodeUsesProviderResolutionControls(t *testing.T) {
	for _, compact := range []bool{false, true} {
		t.Run(fmt.Sprint(compact), func(t *testing.T) {
			b := NewBoard(nil)
			model := BoardAIModel{Connection: "google", Model: "gemini-3-pro-image", Image: agent.ImageOptions(agent.Gemini, "google", "gemini-3-pro-image", agent.Capabilities{})}
			o := BoardOptions{AI: &BoardAI{Models: func(whiteboard.AIRole) []BoardAIModel { return []BoardAIModel{model} }, Default: func(whiteboard.AIRole) BoardAIModel { return model }}}
			id := b.AddAINode(whiteboard.AIImage, whiteboard.Point{}, o)
			tt := ui.NewTester(func(c *ui.Context) {
				o.Theme = c.Theme()
				n := whiteboard.AINodeOf(b.Scene.ElementByID(id))
				ui.Column(c).Width(360).Children(func() {
					if compact {
						b.aiInlineParams(c, o, id, n, false)
					} else {
						b.aiParamsFields(c, o, id, n)
					}
				})
			}, 600, 600)
			tt.Frame()
			if tt.HasText("质量") {
				t.Fatal("Gemini exposes unsupported OpenAI quality settings")
			}
			field, ok := tt.AccessByRole(ui.RolePopUpButton, "尺寸")
			if !ok {
				t.Fatal("size selector missing")
			}
			tt.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
			if err := tt.Click("2K"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if got := whiteboard.AINodeOf(b.Scene.ElementByID(id)).Params.Size; got != "2K" {
				t.Fatalf("resolution selection=%s", got)
			}
			if !b.Undo() || whiteboard.AINodeOf(b.Scene.ElementByID(id)).Params.Size != "" {
				t.Fatal("resolution edit is not undoable")
			}
		})
	}
}

func TestNewImageNodeDefaultsToInputResolution(t *testing.T) {
	for _, sizes := range [][]string{nil, {"1K", "2K", "4K"}} {
		model := BoardAIModel{Connection: "test", Model: "image", Image: agent.ImageControls{Tiers: sizes}}
		o := BoardOptions{AI: &BoardAI{Default: func(whiteboard.AIRole) BoardAIModel { return model }}}
		board := NewBoard(whiteboard.NewScene())
		id := board.AddAINode(whiteboard.AIImage, whiteboard.Point{}, o)
		params := whiteboard.AINodeOf(board.Scene.ElementByID(id)).Params
		if params.AspectRatio != "" || params.Size != "" {
			t.Fatalf("new node must follow its reference: %+v", params)
		}
	}
}

func noArrows(t *testing.T, b *Board) {
	t.Helper()
	for _, el := range b.Scene.Elements {
		if el.IsLinear() && !el.IsDeleted {
			t.Fatal("a node link became a board line")
		}
	}
}

func TestBoardAIOutputDragPickerAndPanel(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	b := NewBoard(whiteboard.NewScene())
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1200, 800)
	tt.Frame()
	b.ai.bar = true
	tt.Frame()
	if err := tt.Click("文本生成"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	e, n := b.selectedAINode()
	if e == nil || n.Role != whiteboard.AIText {
		t.Fatal("node bar did not add a node")
	}
	b.ai.bar = false
	// Settings live on the card; the full panel opens on demand.
	if _, ok := tt.Find("运行节点"); ok {
		t.Fatal("panel opened by itself")
	}
	if err := tt.Click("全部设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("运行节点"); !ok {
		t.Fatal("full settings missing")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	// A link dragged from the output onto empty canvas offers nodes.
	x, y := slotAt(b, e.ID, "")
	drag(tt, x, y, x+260, y+40)
	if b.ai.picker == nil {
		t.Fatal("picker did not open")
	}
	if err := tt.Click("图像生成"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	var image *whiteboard.Element
	for _, el := range b.Scene.Elements {
		if n := whiteboard.AINodeOf(el); n != nil && n.Role == whiteboard.AIImage {
			image = el
		}
	}
	if image == nil || whiteboard.AINodeOf(image).LinkAt("prompt") != e.ID {
		t.Fatal("picked node not linked into its prompt")
	}
	noArrows(t, b)
	center := b.scenePoint(x+260, y+40)
	if image.X+image.W/2 != center[0] || image.Y+image.H/2 != center[1] {
		t.Fatal("picked node missed the release position")
	}

	// Typing in the card is one undo step.
	b.selectIDs([]string{e.ID})
	b.ai.focusInstruction = true
	tt.Frame()
	tt.Frame()
	tt.Type("写一首诗")
	tt.Frame()
	if whiteboard.AINodeOf(b.Scene.ElementByID(e.ID)).Instruction != "写一首诗" {
		t.Fatal("instruction not stored")
	}
	b.RequestFocus = true
	tt.Frame()
	b.Undo()
	if whiteboard.AINodeOf(b.Scene.ElementByID(e.ID)).Instruction != "" {
		t.Fatal("typing session not undone in one step")
	}
}

func TestBoardAILinkedPromptDisablesFieldAndLinksMove(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	b := NewBoard(whiteboard.NewScene())
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1280, 860)
	tt.Frame()
	promptID := b.AddAINode(whiteboard.AIPrompt, whiteboard.Point{240, 320}, o)
	imgID := b.AddAINode(whiteboard.AIImage, whiteboard.Point{760, 320}, o)
	b.Selected = map[string]bool{}
	tt.Frame()

	area, ok := tt.Access("文字内容")
	if !ok {
		t.Fatal("text node field missing")
	}
	tt.ClickAt(area.Bounds.X+area.Bounds.W/2, area.Bounds.Y+area.Bounds.H/2)
	tt.Type("a sunlit studio")
	tt.Frame()
	if got := whiteboard.AINodeOf(b.Scene.ElementByID(promptID)).Instruction; got != "a sunlit studio" {
		t.Fatalf("inline edit got %q", got)
	}
	if field, ok := tt.Access("指令"); !ok || field.Disabled {
		t.Fatal("unlinked instruction field should be editable")
	}

	// From the image node's free prompt input back onto the text node.
	sx, sy := slotAt(b, imgID, "prompt")
	p := b.Scene.ElementByID(promptID)
	ex, ey, _, _ := b.canvasRect(p.X+p.W/2, p.Y+20, 0, 0)
	drag(tt, sx, sy, ex, ey)
	if got := whiteboard.AINodeOf(b.Scene.ElementByID(imgID)).LinkAt("prompt"); got != promptID {
		t.Fatalf("backward link failed: %q", got)
	}
	noArrows(t, b)
	field, ok := tt.Access("指令")
	if !ok || !field.Disabled || field.Value != "" || !strings.Contains(field.Description, "已连接") {
		t.Fatalf("linked instruction field: %+v", field)
	}
	// Run: the linked text is the prompt, not the node's own instruction.
	b.updateAINode(o, imgID, func(n *whiteboard.AINode) { n.Instruction = "ignored" })
	b.RunAI([]string{imgID}, false, false, o)
	if len(f.jobs) != 1 || f.jobs[0].Prompt != "a sunlit studio" {
		t.Fatalf("prompt %+v", f.jobs)
	}

	// Picking the link up from its input and dropping it on nothing
	// disconnects it, as one undo step.
	sx, sy = slotAt(b, imgID, "prompt")
	drag(tt, sx, sy, sx-80, sy+260)
	if whiteboard.AINodeOf(b.Scene.ElementByID(imgID)).LinkAt("prompt") != "" || b.ai.picker != nil {
		t.Fatal("picked-up link not removed")
	}
	b.Undo()
	if whiteboard.AINodeOf(b.Scene.ElementByID(imgID)).LinkAt("prompt") != promptID {
		t.Fatal("undo did not restore the link")
	}
	tt.Frame()

	// A click on the link selects it; Delete removes it.
	links := b.aiLinks()
	if len(links) != 1 {
		t.Fatal(links)
	}
	mid := aiSplineAt(links[0].curve, 0.3)
	mx, my, _, _ := b.canvasRect(mid[0], mid[1], 0, 0)
	tt.ClickAt(mx, my)
	tt.Frame()
	if b.ai.link == nil || b.ai.link.node != imgID {
		t.Fatal("link not selected")
	}
	tt.Key(0, ui.KeyDelete)
	tt.Frame()
	if whiteboard.AINodeOf(b.Scene.ElementByID(imgID)).LinkAt("prompt") != "" || b.Scene.ElementByID(promptID).IsDeleted {
		t.Fatal("Delete did not remove just the link")
	}
	if field, ok := tt.Access("指令"); !ok || field.Disabled {
		t.Fatal("field stays disabled after unlinking")
	}
}

func TestBoardAILinkCenterSelectsThenDeletesAtEveryZoom(t *testing.T) {
	for _, zoom := range []float64{0.1, 1, 2} {
		t.Run(fmt.Sprint(zoom), func(t *testing.T) {
			b := NewBoard(nil)
			o := BoardOptions{AI: &BoardAI{}}
			tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 960, 640)
			tt.Frame()
			from := b.AddAINode(whiteboard.AIPrompt, whiteboard.Point{0, 0}, o)
			to := b.AddAINode(whiteboard.AIText, whiteboard.Point{520, 0}, o)
			b.setAILink(to, "prompt", from)
			b.Selected = map[string]bool{}
			mid := aiSplineAt(b.aiLinks()[0].curve, .5)
			b.Zoom, b.PanX, b.PanY = zoom, 480-mid[0]*zoom, 300-mid[1]*zoom
			tt.Frame()
			button, ok := tt.Access(i18n.T("选择连线"))
			if !ok || button.Bounds.W < 24 || button.Bounds.H < 24 {
				t.Fatalf("missing usable link center at zoom %v: %+v", zoom, button)
			}
			tt.ClickAt(button.Bounds.X+button.Bounds.W/2, button.Bounds.Y+button.Bounds.H/2)
			if b.ai.link == nil || b.ai.link.node != to || whiteboard.AINodeOf(b.Scene.ElementByID(to)).LinkAt("prompt") != from {
				t.Fatal("center did not select the intact link")
			}
			tt.Frame()
			remove, ok := tt.Access(i18n.T("删除连线"))
			if !ok || remove.Disabled || remove.Bounds.W < 24 || remove.Bounds.H < 24 {
				t.Fatalf("selected link has no usable delete button: %+v", remove)
			}
			tt.ClickAt(remove.Bounds.X+remove.Bounds.W/2, remove.Bounds.Y+remove.Bounds.H/2)
			if whiteboard.AINodeOf(b.Scene.ElementByID(to)).LinkAt("prompt") != "" {
				t.Fatal("second click did not disconnect")
			}
			if !b.Undo() || whiteboard.AINodeOf(b.Scene.ElementByID(to)).LinkAt("prompt") != from {
				t.Fatal("button disconnect was not undoable")
			}
			tt.Frame()
			tt.ClickAt(button.Bounds.X+button.Bounds.W/2, button.Bounds.Y+button.Bounds.H/2)
			tt.ClickAt(480, 500)
			tt.Frame()
			if _, ok := tt.Access(i18n.T("删除连线")); ok || whiteboard.AINodeOf(b.Scene.ElementByID(to)).LinkAt("prompt") != from {
				t.Fatal("clicking elsewhere did not dismiss deletion without changing the link")
			}
			tt.ClickAt(button.Bounds.X+button.Bounds.W/2, button.Bounds.Y+button.Bounds.H/2)
			tt.Key(0, ui.KeyDelete)
			if whiteboard.AINodeOf(b.Scene.ElementByID(to)).LinkAt("prompt") != "" {
				t.Fatal("Delete did not disconnect")
			}
			if !b.Undo() || whiteboard.AINodeOf(b.Scene.ElementByID(to)).LinkAt("prompt") != from {
				t.Fatal("disconnect was not undoable")
			}
			tt.Frame()
			tt.RightClickAt(button.Bounds.X+button.Bounds.W/2, button.Bounds.Y+button.Bounds.H/2)
			if err := chooseBoardMenu(tt, i18n.T("AI 操作"), i18n.T("删除连线")); err != nil {
				t.Fatal(err)
			}
			if whiteboard.AINodeOf(b.Scene.ElementByID(to)).LinkAt("prompt") != "" {
				t.Fatal("context menu did not disconnect")
			}
			b.Undo()
			tt.Frame()
			tt.ClickAt(button.Bounds.X+button.Bounds.W/2, button.Bounds.Y+button.Bounds.H/2)
			b.Scene.ElementByID(to).Locked = true
			tt.Frame()
			if remove, ok := tt.Access(i18n.T("删除连线")); !ok || !remove.Disabled {
				t.Fatal("locked node has an enabled delete button")
			}
			tt.ClickAt(button.Bounds.X+button.Bounds.W/2, button.Bounds.Y+button.Bounds.H/2)
			b.deleteAILink(aiLinkRef{to, "prompt"}, o)
			if whiteboard.AINodeOf(b.Scene.ElementByID(to)).LinkAt("prompt") != from {
				t.Fatal("locked node was disconnected")
			}
			b.Scene.ElementByID(to).Locked = false
			tt.Frame()
			tt.ClickAt(button.Bounds.X+button.Bounds.W/2, button.Bounds.Y+button.Bounds.H/2)
			o.ReadOnly = true
			tt.Frame()
			if _, ok := tt.Access(i18n.T("删除连线")); ok {
				t.Fatal("read-only board exposes a delete button")
			}
			tt.ClickAt(button.Bounds.X+button.Bounds.W/2, button.Bounds.Y+button.Bounds.H/2)
			if whiteboard.AINodeOf(b.Scene.ElementByID(to)).LinkAt("prompt") != from {
				t.Fatal("read-only link was disconnected")
			}
		})
	}
}

func TestBoardAIRejectsIncompatibleAndCyclicLinks(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	b := NewBoard(whiteboard.NewScene())
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1400, 900)
	tt.Frame()
	img := b.AddAINode(whiteboard.AIImage, whiteboard.Point{300, 300}, o)
	cat := b.AddAINode(whiteboard.AIConcat, whiteboard.Point{800, 300}, o)
	text := b.AddAINode(whiteboard.AIText, whiteboard.Point{1200, 300}, o)
	tt.Frame()
	// A picture cannot feed a text-only node.
	x, y := slotAt(b, img, "")
	c := b.Scene.ElementByID(cat)
	cx, cy, _, _ := b.canvasRect(c.X+c.W/2, c.Y+c.H/2, 0, 0)
	drag(tt, x, y, cx, cy)
	if len(whiteboard.AINodeOf(c).Links) != 0 || b.ai.picker != nil {
		t.Fatal("incompatible link made or picker opened over a node")
	}
	// text → concat, then concat → text would be a cycle.
	b.edit(o, func() { _ = b.connectAI(b.Scene.ElementByID(text), c, false) })
	if err := b.Connect(o, cat, text, ""); err == nil {
		t.Fatal("cycle accepted")
	}
	noArrows(t, b)
}

func TestBoardAICardControlsStayWhileDragging(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	b := NewBoard(whiteboard.NewScene())
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1200, 800)
	tt.Frame()
	b.AddAINode(whiteboard.AIPrompt, whiteboard.Point{300, 300}, o)
	b.Selected = map[string]bool{}
	tt.Frame()
	present := func(when string) {
		t.Helper()
		if _, ok := tt.Access("文字内容"); !ok {
			t.Fatalf("card field gone %s", when)
		}
	}
	// A selection box from empty canvas, then a pan: the card keeps its
	// widgets in every frame.
	tt.Press(900, 600)
	tt.Move(850, 560)
	tt.Frame()
	present("during a selection box")
	tt.Release(850, 560)
	tt.PressButton(2, 900, 600)
	tt.Move(880, 590)
	tt.Frame()
	present("during a pan")
	tt.ReleaseButton(2, 880, 590)
	tt.Frame()
	// Widgets scale with the board.
	before, _ := tt.Access("文字内容")
	b.Zoom = 0.5
	tt.Frame()
	after, ok := tt.Access("文字内容")
	if !ok || after.Bounds.W > before.Bounds.W*0.6 {
		t.Fatalf("field did not scale: %v → %v", before.Bounds, after.Bounds)
	}
}

func TestBoardAIHeaderRunLinkedCollapseAndPanelTitles(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	b := NewBoard(whiteboard.NewScene())
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1280, 860)
	tt.Frame()
	promptID := b.AddAINode(whiteboard.AIPrompt, whiteboard.Point{220, 320}, o)
	imgID := b.AddAINode(whiteboard.AIImage, whiteboard.Point{760, 320}, o)
	b.updateAINode(o, promptID, func(n *whiteboard.AINode) { n.Instruction = "warm sunset" })
	b.updateAINode(o, imgID, func(n *whiteboard.AINode) { n.Instruction = "a lake" })
	b.selectIDs([]string{imgID})
	tt.Frame()

	imgEl := b.Scene.ElementByID(imgID)
	unlinked := b.aiLayout(imgEl, b.aiNode(imgEl))
	if unlinked.headerRun.W == 0 {
		t.Fatal("missing header run rect")
	}
	if err := tt.Click("运行此节点"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(f.jobs) != 1 {
		t.Fatalf("header run button did not run node: %d", len(f.jobs))
	}

	b.setAILink(imgID, "prompt", promptID)
	tt.Frame()
	linked := b.aiLayout(imgEl, b.aiNode(imgEl))
	if linked.widgets.H >= unlinked.widgets.H || linked.preview.H <= unlinked.preview.H {
		t.Fatalf("linked prompt did not collapse widgets and grow preview: unlinked=%+v linked=%+v", unlinked, linked)
	}
	if field, ok := tt.Access("指令"); !ok || !field.Disabled || !strings.Contains(field.Description, "已连接") {
		t.Fatalf("linked instruction field: %+v", field)
	}

	imgEl.Locked = true
	tt.Frame()
	if btn, ok := tt.Access("运行此节点"); !ok || !btn.Disabled {
		t.Fatalf("locked node run button should be disabled: %+v", btn)
	}
	imgEl.Locked = false
	o.ReadOnly = true
	tt.Frame()
	if btn, ok := tt.Access("运行此节点"); !ok || !btn.Disabled {
		t.Fatalf("read-only board run button should be disabled: %+v", btn)
	}
	o.ReadOnly = false

	for _, panel := range []struct{ id, title string }{
		{"search", "搜索白板内容"},
		{"help", "白板快捷键"},
		{"library", "组件素材库"},
	} {
		b.panel = panel.id
		tt.Frame()
		if !tt.HasText(panel.title) {
			t.Fatalf("panel %q missing semantic title %q", panel.id, panel.title)
		}
	}
}

func TestBoardAIParametersStayAbovePreview(t *testing.T) {
	for _, role := range []whiteboard.AIRole{whiteboard.AIText, whiteboard.AIImage, whiteboard.AIVideo, whiteboard.AIConcat} {
		for _, linked := range []bool{false, true} {
			if linked && role == whiteboard.AIConcat {
				continue
			}
			for _, zoom := range []float64{0.5, 1, 1.25, 2} {
				t.Run(fmt.Sprintf("%s/linked=%v/zoom=%g", role, linked, zoom), func(t *testing.T) {
					b := NewBoard(nil)
					o := BoardOptions{AI: &BoardAI{}}
					tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1000, 900)
					tt.Frame()
					id := b.AddAINode(role, whiteboard.Point{450, 350}, o)
					if linked {
						from := b.AddAINode(whiteboard.AIPrompt, whiteboard.Point{-600, 350}, o)
						b.setAILink(id, "prompt", from)
					}
					b.Selected = map[string]bool{}
					b.Zoom, b.PanX, b.PanY = zoom, 500-450*zoom, 100
					tt.Frame()
					e := b.Scene.ElementByID(id)
					l := b.aiLayout(e, b.aiNode(e))
					_, previewY, _, previewH := b.canvasRect(e.X+float64(l.preview.X), e.Y+float64(l.preview.Y), 0, float64(l.preview.H))
					labels := map[whiteboard.AIRole][]string{
						whiteboard.AIText:   {"常用指令", "结果写到"},
						whiteboard.AIImage:  {"画幅比例", "尺寸", "数量", "质量"},
						whiteboard.AIVideo:  {"时长", "分辨率", "画幅比例"},
						whiteboard.AIConcat: {"拼接模板"},
					}[role]
					mediaFirst := aiMediaFirstRole(role)
					for _, label := range labels {
						control, ok := tt.Access(i18n.T(label))
						if !ok {
							t.Fatalf("missing parameter %s", label)
						}
						if mediaFirst {
							if control.Bounds.Y+0.5 < previewY+previewH+float32(6*zoom) {
								t.Fatalf("%s overlaps the hero preview: control top=%g, preview bottom=%g", label, control.Bounds.Y, previewY+previewH)
							}
						} else if bottom := control.Bounds.Y + control.Bounds.H; bottom+float32(6*zoom) > previewY+0.5 {
							t.Fatalf("%s overlaps the preview: control bottom=%g, preview top=%g", label, bottom, previewY)
						}
					}
				})
			}
		}
	}
}

func TestBoardAIImageInputReplacePreservesLinksAndSupportsUndo(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	b := NewBoard(whiteboard.NewScene())
	first := testPNG(t)
	if err := b.insertImage(first, whiteboard.Point{240, 270}, false); err != nil {
		t.Fatal(err)
	}
	pic := b.Scene.ElementByID(b.SelectedIDs()[0])
	pic.Crop = &whiteboard.ImageCrop{X: 0, Y: 0, Width: 2, Height: 2, NaturalWidth: 4, NaturalHeight: 4}
	pic.Scale = [2]float64{-1, 1}
	b.convertImagesToNodes(o)
	targetID := b.AddAINode(whiteboard.AIImage, whiteboard.Point{760, 320}, o)
	if err := b.connectAI(pic, b.Scene.ElementByID(targetID), true); err != nil {
		t.Fatal(err)
	}
	second := testColoredPNG(t, 6, 4, color.NRGBA{R: 20, G: 180, B: 90, A: 255})
	oldFileID := pic.FileID
	picID := pic.ID
	if err := b.ReplaceAIImageInput(picID, second); err != nil {
		t.Fatal(err)
	}
	cur := b.Scene.ElementByID(picID)
	if cur.FileID == oldFileID || cur.Crop != nil || cur.Scale != (whiteboard.Point{1, 1}) {
		t.Fatalf("replace did not update asset or reset transform: %+v", cur)
	}
	if whiteboard.AINodeOf(b.Scene.ElementByID(targetID)).LinkAt("image.0") != picID {
		t.Fatal("replace broke downstream link")
	}
	if !b.Undo() {
		t.Fatal("replace undo returned false")
	}
	cur = b.Scene.ElementByID(picID)
	if cur.FileID != oldFileID || cur.Crop == nil || cur.Scale[0] != -1 {
		t.Fatalf("replace could not be undone: %+v", cur)
	}
	if !b.Redo() {
		t.Fatal("replace redo returned false")
	}
	cur = b.Scene.ElementByID(picID)
	if cur.FileID == oldFileID {
		t.Fatal("replace could not be redone")
	}
	cur.Locked = true
	if err := b.ReplaceAIImageInput(picID, first); err == nil {
		t.Fatal("locked image input allowed replacement")
	}
	cur.Locked = false
	b.ReadOnly = true
	if err := b.ReplaceAIImageInput(picID, first); err == nil {
		t.Fatal("read-only board allowed replacement")
	}
}

func TestBoardAIUpscaleNodeConnectsAndRuns(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	o.AI.Models = func(role whiteboard.AIRole) []BoardAIModel {
		if role == whiteboard.AIUpscale {
			return []BoardAIModel{
				{Connection: "local-ncnn", Model: "realesrgan-x4plus", Name: "Real-ESRGAN x4plus"},
				{Connection: "local-ncnn", Model: "realesrgan-x4plus-anime", Name: "Real-ESRGAN x4plus Anime"},
			}
		}
		return []BoardAIModel{{Connection: "openai", ConnectionName: "OpenAI", Model: "gpt-4o", Name: "gpt-4o"}}
	}
	o.AI.Default = func(role whiteboard.AIRole) BoardAIModel {
		models := o.AI.Models(role)
		if len(models) > 0 {
			return models[0]
		}
		return BoardAIModel{}
	}
	b := NewBoard(whiteboard.NewScene())
	if err := b.InsertImage(testPNG(t), whiteboard.Point{120, 200}); err != nil {
		t.Fatal(err)
	}
	src := b.Scene.ElementByID(b.SelectedIDs()[0])
	upID := b.AddAINode(whiteboard.AIUpscale, whiteboard.Point{560, 260}, o)
	upEl := b.Scene.ElementByID(upID)
	if err := b.connectAI(src, upEl, false); err != nil {
		t.Fatal(err)
	}
	cmpID := b.AddAINode(whiteboard.AICompare, whiteboard.Point{1040, 260}, o)
	if err := b.connectAI(upEl, b.Scene.ElementByID(cmpID), false); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(func(c *ui.Context) { BoardView(c, b, o) }, 1400, 900)
	tt.Frame()
	if _, ok := tt.Access("放大倍数"); !ok {
		t.Fatal("missing inline upscale factor control")
	}
	b.RunAI([]string{upID}, false, false, o)
	if len(f.jobs) != 1 || f.jobs[0].Node.Role != whiteboard.AIUpscale || f.jobs[0].Node.Params.Scale != 4 || f.jobs[0].Node.Model != "realesrgan-x4plus" {
		t.Fatalf("unexpected upscale job: %+v", f.jobs)
	}
	upNode := whiteboard.AINodeOf(b.Scene.ElementByID(upID))
	if len(upNode.Outputs) != 1 || upNode.Outputs[0].Kind != "image" {
		t.Fatalf("upscale did not record image output: %+v", upNode.Outputs)
	}
}

func TestSwitchingModelDropsUnsupportedImageTier(t *testing.T) {
	nb3 := BoardAIModel{Connection: "google", Model: "gemini-nano-banana-3", Image: agent.ImageOptions(agent.Gemini, "google", agent.GeminiNanoBanana3, agent.Capabilities{})}
	pro := BoardAIModel{Connection: "google", Model: "gemini-3-pro-image", Image: agent.ImageOptions(agent.Gemini, "google", "gemini-3-pro-image", agent.Capabilities{})}
	o := BoardOptions{AI: &BoardAI{Models: func(whiteboard.AIRole) []BoardAIModel { return []BoardAIModel{nb3, pro} }, Default: func(whiteboard.AIRole) BoardAIModel { return nb3 }}}
	for size, want := range map[string]string{"8K": "", "2K": "2K"} {
		b := NewBoard(whiteboard.NewScene())
		id := b.AddAINode(whiteboard.AIImage, whiteboard.Point{}, o)
		el := b.Scene.ElementByID(id)
		n := whiteboard.AINodeOf(el)
		n.Params.Size, n.Params.AspectRatio = size, "1:8"
		n.Params.Quality, n.Params.ImageBackground = "high", "transparent"
		if err := whiteboard.SetAINode(el, n); err != nil {
			t.Fatal(err)
		}
		b.chooseAIModel(o, id, n, pro)
		got := whiteboard.AINodeOf(b.Scene.ElementByID(id)).Params
		if got.Size != want || got.AspectRatio != "" || got.Quality != "" || got.ImageBackground != "" {
			t.Fatalf("switch from %s to Pro: want size %q and no unsupported options, got %+v", size, want, got)
		}
	}
}

func TestImageNodeDefaultsToProviderWithoutInputAndFollowsInputWhenConnected(t *testing.T) {
	cases := []struct {
		name       string
		model      BoardAIModel
		wantSize   string
		wantAspect string
	}{
		{
			name:       "gemini native default",
			model:      BoardAIModel{Connection: "google", Model: "gemini-3-pro-image", Image: agent.ImageOptions(agent.Gemini, "google", "gemini-3-pro-image", agent.Capabilities{}), DefaultSize: "1K", DefaultAspectRatio: "1:1"},
			wantSize:   "1K",
			wantAspect: "1:1",
		},
		{
			name:       "openai gpt-image default",
			model:      BoardAIModel{Connection: "openai", Model: "gpt-image-1", DefaultSize: "auto", DefaultAspectRatio: "1:1"},
			wantSize:   "自动",
			wantAspect: "1:1",
		},
		{
			name:       "comfyui ming default",
			model:      BoardAIModel{Connection: "comfyui-ming", Model: "ming-design", DefaultSize: "2048x2048", DefaultAspectRatio: "1:1"},
			wantSize:   "2048×2048",
			wantAspect: "1:1",
		},
		{
			name:       "unknown provider universal fallback",
			model:      BoardAIModel{Connection: "custom", Model: "custom-img"},
			wantSize:   "1024×1024",
			wantAspect: "1:1",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := NewBoard(whiteboard.NewScene())
			o := BoardOptions{AI: &BoardAI{
				Models:  func(whiteboard.AIRole) []BoardAIModel { return []BoardAIModel{tc.model} },
				Default: func(whiteboard.AIRole) BoardAIModel { return tc.model },
			}}
			id := b.AddAINode(whiteboard.AIImage, whiteboard.Point{}, o)

			render := func(compact bool) *ui.Tester {
				tt := ui.NewTester(func(c *ui.Context) {
					o.Theme = c.Theme()
					n := whiteboard.AINodeOf(b.Scene.ElementByID(id))
					ui.Column(c).Width(360).Children(func() {
						if compact {
							b.aiInlineParams(c, o, id, n, false)
						} else {
							b.aiParamsFields(c, o, id, n)
						}
					})
				}, 600, 600)
				tt.Frame()
				return tt
			}

			// Without an image input, neither control shows "跟随输入图";
			// both display the provider or universal default.
			tt := render(true)
			if tt.HasText("跟随输入图") {
				t.Fatalf("text-to-image should not show 跟随输入图: %q", tt.Texts())
			}
			sizeBtn, ok := tt.AccessByRole(ui.RolePopUpButton, "尺寸")
			if !ok || sizeBtn.Value != tc.wantSize {
				t.Fatalf("size trigger value = %q (ok=%v), want %q", sizeBtn.Value, ok, tc.wantSize)
			}
			ratioBtn, ok := tt.AccessByRole(ui.RolePopUpButton, "画幅比例")
			if !ok || ratioBtn.Value != tc.wantAspect {
				t.Fatalf("aspect trigger value = %q (ok=%v), want %q", ratioBtn.Value, ok, tc.wantAspect)
			}

			// Connecting an image element automatically switches both defaults
			// to "跟随输入图" without mutating explicit user selections.
			imgEl := whiteboard.NewElement(whiteboard.KindImage, -200, 0, 120, 120)
			imgEl.FileID = "ref.png"
			b.Scene.Elements = append(b.Scene.Elements, imgEl)
			if err := b.Connect(o, imgEl.ID, id, "image.0"); err != nil {
				t.Fatalf("connect image: %v", err)
			}
			ttConnected := render(true)
			sizeBtn, _ = ttConnected.AccessByRole(ui.RolePopUpButton, "尺寸")
			ratioBtn, _ = ttConnected.AccessByRole(ui.RolePopUpButton, "画幅比例")
			if sizeBtn.Value != "跟随输入图" || ratioBtn.Value != "跟随输入图" {
				t.Fatalf("connected image node should default to 跟随输入图: size=%q ratio=%q", sizeBtn.Value, ratioBtn.Value)
			}

			// Settings panel matches the same connected vs unconnected rule.
			ttPanel := render(false)
			if !ttPanel.HasText("跟随输入图") {
				t.Fatalf("connected settings panel missing 跟随输入图: %q", ttPanel.Texts())
			}
		})
	}
}
