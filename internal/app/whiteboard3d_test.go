package app

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/localresource"
	"github.com/OUBIGFA/FreeFolio/internal/mdz"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func cube3D(t *testing.T) []byte {
	t.Helper()
	h, err := os.ReadFile("../model3d/testdata/cube.glb.hex")
	if err != nil {
		t.Fatal(err)
	}
	b, err := hex.DecodeString(strings.TrimSpace(string(h)))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func Test3DCloudSavesOriginalModelAndCatalog(t *testing.T) {
	data := cube3D(t)
	submits := 0
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/3d/submit":
			submits++
			fmt.Fprint(w, `{"id":"model-job","status":"queued"}`)
		case "/3d/query":
			fmt.Fprintf(w, `{"status":"completed","data":[{"type":"glb","url":%q}]}`, srv.URL+"/model.glb")
		case "/model.glb":
			w.Write(data)
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer srv.Close()
	a, tt := newTestApp(t)
	a.prefs.AI.Connections = []prefs.AIConnection{{ID: "3d", Name: "3D", Protocol: agent.Hunyuan3D, BaseURL: srv.URL, Models: []agent.ModelInfo{agent.Hunyuan3DModel()}, Model: "hy-3d-3.6"}}
	a.newWhiteboard("")
	tt.Frame()
	d := a.doc
	o := a.boardOptionsWith(nil, d)
	if len(o.AI.Models(whiteboard.AIText)) != 0 {
		t.Fatal("3D model leaked into chat")
	}
	choices := o.AI.Models(whiteboard.AI3D)
	if len(choices) < 2 {
		t.Fatalf("cloud and local models missing: %+v", choices)
	}
	id := d.board.AddAINode(whiteboard.AI3D, whiteboard.Point{}, o)
	n := whiteboard.AINodeOf(d.board.Scene.ElementByID(id))
	n.Connection = "3d"
	n.Model = "hy-3d-3.6"
	n.Instruction = "cat"
	whiteboard.SetAINode(d.board.Scene.ElementByID(id), n)
	d.board.RunAI([]string{id}, false, true, o)
	n = whiteboard.AINodeOf(d.board.Scene.ElementByID(id))
	out := n.Output()
	if out == nil || out.Kind != "3d" || n.Task3D != nil || submits != 1 {
		t.Fatalf("result %+v error=%s", n, n.Error)
	}
	got, err := o.AI.ReadFile(out.Path)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("model bytes changed: %v", err)
	}
	encoded, err := encodeBoard(d.rel, d.board.Scene)
	if err != nil {
		t.Fatal(err)
	}
	scene, err := whiteboard.Decode(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if whiteboard.AINodeOf(scene.ElementByID(id)).Output().Path != out.Path {
		t.Fatal("saved board lost model")
	}
}

func Test3DViewerOpenRotateZoomAndPreserveFile(t *testing.T) {
	a, _ := newTestApp(t)
	var made *fakeWindow
	a.newWindow = func(title string, view func(*ui.Context), close func() bool) windowHandle {
		made = &fakeWindow{title: title, view: view, close: close}
		return made
	}
	data := cube3D(t)
	file := filepath.Join(t.TempDir(), "cube.glb")
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	old := a.doc
	if !a.openSystemFile(file) || made == nil || a.doc != old {
		t.Fatal("GLB did not open in a native viewer")
	}
	w := a.model3D.windows[0]
	if w.model == nil || w.bitmap == nil {
		t.Fatalf("preview failed: %s", w.err)
	}
	tt := ui.NewTester(made.view, 900, 760)
	settle(tt)
	before := w.view.Distance
	if err := tt.Click("放大"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if w.view.Distance >= before {
		t.Fatal("zoom did not change")
	}
	r, ok := tt.Find("3D 模型，拖动旋转，方向键旋转，加减键缩放")
	if !ok {
		t.Fatal("missing viewport")
	}
	yaw := w.view.Yaw
	tt.Press(r.X+r.W/2, r.Y+r.H/2)
	tt.Move(r.X+r.W/2+50, r.Y+r.H/2)
	tt.Frame()
	tt.Release(r.X+r.W/2+50, r.Y+r.H/2)
	settle(tt)
	if w.view.Yaw == yaw {
		t.Fatal("drag did not rotate")
	}
	before = w.view.Distance
	tt.Wheel(r.X+r.W/2, r.Y+r.H/2, 0, -40)
	settle(tt)
	if w.view.Distance >= before {
		t.Fatal("wheel did not zoom")
	}
	if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		savePNG(t, filepath.Join(dir, "model3d-view.png"), tt)
	}
	if !made.close() || len(a.model3D.windows) != 0 {
		t.Fatal("viewer was not released")
	}
	got, _ := os.ReadFile(file)
	if !bytes.Equal(got, data) {
		t.Fatal("viewer changed original GLB")
	}
}

func Test3DTaskSaveReloadAndResumeWithoutResubmit(t *testing.T) {
	data := cube3D(t)
	submits, queries := 0, 0
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/3d/submit":
			submits++
			fmt.Fprint(w, `{"id":"persisted-job","status":"queued"}`)
		case "/3d/query":
			queries++
			if queries == 1 {
				w.WriteHeader(503)
				fmt.Fprint(w, `{"error":{"message":"temporary failure"}}`)
				return
			}
			fmt.Fprintf(w, `{"status":"completed","data":[{"type":"glb","url":%q}]}`, srv.URL+"/model.glb")
		case "/model.glb":
			w.Write(data)
		}
	}))
	defer srv.Close()
	a, tt := newTestApp(t)
	a.prefs.AI.Connections = []prefs.AIConnection{{ID: "3d", Name: "3D", Protocol: agent.Hunyuan3D, BaseURL: srv.URL, Models: []agent.ModelInfo{agent.Hunyuan3DModel()}, Model: "hy-3d-3.6"}}
	a.newWhiteboard("")
	tt.Frame()
	d := a.doc
	o := a.boardOptionsWith(nil, d)
	id := d.board.AddAINode(whiteboard.AI3D, whiteboard.Point{}, o)
	n := whiteboard.AINodeOf(d.board.Scene.ElementByID(id))
	n.Connection = "3d"
	n.Model = "hy-3d-3.6"
	n.Instruction = "cat"
	whiteboard.SetAINode(d.board.Scene.ElementByID(id), n)
	d.board.RunAI([]string{id}, false, true, o)
	if err := d.save(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(d.fullPath())
	if err != nil {
		t.Fatal(err)
	}
	scene, err := whiteboard.Decode(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	n = whiteboard.AINodeOf(scene.ElementByID(id))
	if n.Task3D == nil || n.Task3D.ID != "persisted-job" {
		t.Fatal("saved board lost pending task")
	}
	d.board = editor.NewBoard(scene)
	d.board.RunAI([]string{id}, false, true, a.boardOptionsWith(nil, d))
	n = whiteboard.AINodeOf(d.board.Scene.ElementByID(id))
	if submits != 1 || n.Task3D != nil || n.Output() == nil {
		t.Fatalf("resume did not finish original task: submits=%d error=%s", submits, n.Error)
	}
}

func Test3DMDZipPreservesHistoryAndOpensModel(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	data := cube3D(t)
	a.newWhiteboard("")
	d := a.doc
	o := a.boardOptionsWith(nil, d)
	id := d.board.AddAINode(whiteboard.AI3D, whiteboard.Point{}, o)
	n := whiteboard.AINodeOf(d.board.Scene.ElementByID(id))
	for _, name := range []string{"first.glb", "second.glb"} {
		rel, err := a.writeAssetFor(d, "", name, data)
		if err != nil {
			t.Fatal(err)
		}
		n.Outputs = append(n.Outputs, whiteboard.AIOutput{Kind: "3d", Path: rel, MIME: "model/gltf-binary"})
	}
	whiteboard.SetAINode(d.board.Scene.ElementByID(id), n)
	a.boardChanged(d)
	if err := d.save(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sp.Root, "Models.md"), []byte("# Models\n\n[Board]("+d.rel+")\n"), 0600); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Models.md")
	settle(tt)
	a.mdzFiles.exportMDZ()
	arc, err := mdz.Open(filepath.Join(sp.Root, "Models.mdz"))
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	modelPath := ""
	for _, file := range arc.Files() {
		if strings.HasSuffix(file, ".glb") {
			count++
			modelPath = file
			got, err := arc.ReadFile(file)
			if err != nil || !bytes.Equal(got, data) {
				t.Fatalf("archive model changed: %v", err)
			}
		}
	}
	arc.Close()
	if count != 2 {
		t.Fatalf("history models missing: %d", count)
	}
	var opened *fakeWindow
	a.newWindow = func(title string, view func(*ui.Context), close func() bool) windowHandle {
		opened = &fakeWindow{title: title, view: view, close: close}
		return opened
	}
	t.Cleanup(func() {
		if opened != nil {
			opened.close()
		}
	})
	a.open("Models.mdz")
	settle(tt)
	a.mdzFiles.mdzOpenLink(a.doc, modelPath)
	if len(a.model3D.windows) != 1 || a.model3D.windows[0].model == nil || !bytes.Equal(a.model3D.windows[0].data, data) {
		t.Fatal("archive GLB did not open in native viewer")
	}
}

func Test3DInstalledModelRemainsSelectableWhileEngineStopped(t *testing.T) {
	a, _ := newTestApp(t)
	a.prefs.ComfyUI.Dir = "configured-engine"
	a.resources.installed = map[string]bool{"hunyuan3d-2.1": true}
	m := a.boardAI.boardModelAvailability(editor.BoardAIModel{Connection: "comfyui-3d", Model: "hunyuan3d-2.1", Local: true})
	if m.NeedsDownload || m.Unavailable != "" {
		t.Fatalf("downloaded model disabled while stopped: %+v", m)
	}
	pack, _ := localresource.ComfyPack("hunyuan3d-2.1")
	tt := ui.NewTester(func(c *ui.Context) { a.resources.settingsPackRow(c, pack, "", false, "Hunyuan3D 2.1") }, 900, 400)
	settle(tt)
	if !tt.HasText("已下载") {
		t.Fatal("downloaded status missing")
	}
}

func TestTrellis3DPacksListedWithLicensesAndNodes(t *testing.T) {
	a, _ := newTestApp(t)
	a.prefs.ComfyUI.Dir = "configured-engine"
	// Mark the directory inspected so the fixed install state is not replaced.
	a.resources.dir = a.resources.resourceDirectory()
	a.resources.installed = map[string]bool{"trellis2": true}
	var models []string
	for _, p := range a.boardAI.boardEnhancementPresets() {
		if p.Role == whiteboard.AI3D {
			models = append(models, p.Model.Model)
			if p.Model.Connection != "comfyui-3d" || (p.Model.Model != "trellis2") != p.Model.NeedsDownload {
				t.Fatalf("wrong 3D preset %+v", p.Model)
			}
		}
	}
	if strings.Join(models, ",") != "hunyuan3d-2.1,trellis2,pixal3d" {
		t.Fatalf("local 3D models: %v", models)
	}
	a.resources.comfyCaps = &localresource.ComfyCapabilities{NodeTypes: map[string]bool{}}
	for _, n := range localresource.Model3DNodes("trellis2") {
		a.resources.comfyCaps.NodeTypes[n] = true
	}
	if m := a.boardAI.boardModelAvailability(editor.BoardAIModel{Connection: "comfyui-3d", Model: "trellis2", Local: true}); m.Unavailable != "" {
		t.Fatalf("TRELLIS.2 disabled with its nodes present: %+v", m)
	}
	a.resources.installed["pixal3d"] = true
	if m := a.boardAI.boardModelAvailability(editor.BoardAIModel{Connection: "comfyui-3d", Model: "pixal3d", Local: true}); m.Unavailable == "" {
		t.Fatal("Pixal3D enabled without MoGe nodes")
	}
	pack, _ := localresource.ComfyPack("pixal3d")
	_, _, detail := a.resources.packDetailAndBadge(pack)
	tt := ui.NewTester(func(c *ui.Context) { a.resources.settingsPackRow(c, pack, "", false, detail) }, 900, 400)
	settle(tt)
	if !tt.HasText("查看模型许可") || !strings.Contains(detail, "DINOv3") || !strings.Contains(detail, "另需编码器、VAE 与抠图模型") {
		t.Fatalf("license or dependency note missing: %s", detail)
	}
	if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
		savePNG(t, filepath.Join(dir, "pixal3d-pack.png"), tt)
	}
}

func TestExternal3DModelImportDragDropReplaceAndRetopoFeed(t *testing.T) {
	a, tt := newTestApp(t)
	a.newWhiteboard("")
	tt.Frame()
	d := a.doc
	srcDir := t.TempDir()

	glbData := cube3D(t)
	glbPath := filepath.Join(srcDir, "hero.glb")
	if err := os.WriteFile(glbPath, glbData, 0600); err != nil {
		t.Fatal(err)
	}
	objData := []byte("v 0 0 0\nv 1 0 0\nv 1 1 0\nv 0 1 0\nf 1 2 3 4\n")
	objPath := filepath.Join(srcDir, "quads.obj")
	if err := os.WriteFile(objPath, objData, 0600); err != nil {
		t.Fatal(err)
	}
	stlData := []byte("solid tri\nfacet normal 0 0 1\nouter loop\nvertex 0 0 0\nvertex 1 0 0\nvertex 0 1 0\nendloop\nendfacet\nendsolid tri\n")
	stlPath := filepath.Join(srcDir, "part.stl")
	if err := os.WriteFile(stlPath, stlData, 0600); err != nil {
		t.Fatal(err)
	}
	badPath := filepath.Join(srcDir, "broken.glb")
	if err := os.WriteFile(badPath, []byte("not-a-glb"), 0600); err != nil {
		t.Fatal(err)
	}

	// 1. Sidebar "导入 3D 模型" via file picker imports GLB and preserves source file.
	a.pickFiles = func(done func([]string)) { done([]string{glbPath}) }
	o := a.boardOptionsWith(nil, d)
	at := whiteboard.Point{132, 475}
	o.AI.Import3D(at)
	if len(d.board.Scene.Elements) != 1 {
		t.Fatalf("expected 1 imported 3D node, got %d", len(d.board.Scene.Elements))
	}
	nodeEl := d.board.Scene.Elements[0]
	if whiteboard.ElementBounds(nodeEl).Center() != at {
		t.Fatal("import lost the chosen canvas position")
	}
	node := whiteboard.AINodeOf(nodeEl)
	if node == nil || node.Role != whiteboard.AI3DInput || node.Output() == nil || node.Output().Kind != "3d" {
		t.Fatalf("unexpected imported node: %+v", node)
	}
	if !strings.Contains(node.Output().Text, "三角面") || !strings.Contains(node.Output().Text, "顶点") {
		t.Fatalf("missing GLB stats summary: %q", node.Output().Text)
	}
	got, err := o.AI.ReadFile(node.Output().Path)
	if err != nil || !bytes.Equal(got, glbData) {
		t.Fatalf("imported GLB copy mismatch: err=%v", err)
	}

	// 2. Replace3D swaps asset to OBJ with quad stats while keeping the same node.
	a.pickFiles = func(done func([]string)) { done([]string{objPath}) }
	o.AI.Replace3D(nodeEl.ID)
	node = whiteboard.AINodeOf(d.board.Scene.ElementByID(nodeEl.ID))
	if node.Output() == nil || !strings.HasSuffix(node.Output().Path, ".obj") || !strings.Contains(node.Output().Text, "四边面 1") {
		t.Fatalf("Replace3D did not update to quad OBJ: %+v", node.Output())
	}

	// 3. Drag-and-drop STL onto the whiteboard creates another AI3DInput node.
	a.insertBoardFiles(d, []string{stlPath})
	if len(d.board.Scene.Elements) != 2 {
		t.Fatalf("dropped STL did not create node, count=%d", len(d.board.Scene.Elements))
	}
	stlNode := whiteboard.AINodeOf(d.board.Scene.Elements[1])
	if stlNode == nil || stlNode.Role != whiteboard.AI3DInput || !strings.HasSuffix(stlNode.Output().Path, ".stl") {
		t.Fatalf("unexpected STL node: %+v", stlNode)
	}

	// 4. Corrupt 3D file is rejected without mutating the board.
	a.insertBoardFiles(d, []string{badPath})
	if len(d.board.Scene.Elements) != 2 {
		t.Fatalf("corrupt GLB mutated board: count=%d", len(d.board.Scene.Elements))
	}

	// 5. Undo removes the dropped STL node cleanly.
	if !d.board.Undo() || len(d.board.Scene.Elements) != 1 {
		t.Fatalf("undo did not remove imported 3D node, count=%d", len(d.board.Scene.Elements))
	}

	// 6. Opening external OBJ and STL directly opens the native 3D preview window.
	var opened []*fakeWindow
	a.newWindow = func(title string, view func(*ui.Context), close func() bool) windowHandle {
		w := &fakeWindow{title: title, view: view, close: close}
		opened = append(opened, w)
		return w
	}
	if !a.openSystemFile(objPath) || !a.openSystemFile(stlPath) || len(opened) != 2 {
		t.Fatalf("OBJ/STL did not open in native 3D viewer: count=%d", len(opened))
	}
	for _, w := range opened {
		w.close()
	}
}
