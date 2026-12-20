package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/localresource"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

// The remesher reads the connected 3D node's attachment and writes a new OBJ
// attachment. Without the downloaded program the node says what to download.
// FREEFOLIO_REMESH_TEST_ROOT supplies the pinned release for the real run.
func TestRetopoNodeRemeshesUpstreamModelAttachment(t *testing.T) {
	rt, supported := localresource.RemeshRuntime()
	if !supported {
		t.Skip("AutoRemesher has no release for this platform")
	}
	a, tt := newTestApp(t)
	a.newWhiteboard("")
	tt.Frame()
	d := a.doc
	o := a.boardOptionsWith(nil, d)
	a.resources.installed = map[string]bool{}
	models := o.AI.Models(whiteboard.AIRetopo)
	if len(models) != 2 || models[0].Connection != "local-remesh" || models[0].Model != "autoremesher" || !models[0].NeedsDownload || models[1].Model != "openclare" || !models[1].NeedsDownload {
		t.Fatalf("remesher before download: %+v", models)
	}

	a.resources.installed["openclare"] = true
	if choice := o.AI.Default(whiteboard.AIRetopo); choice.Model != "openclare" || choice.NeedsDownload {
		t.Fatalf("installed openclare not offered: %+v", choice)
	}
	delete(a.resources.installed, "openclare")
	rel, err := a.writeAssetFor(d, filepath.Dir(d.rel), "generated-model.glb", cube3D(t))
	if err != nil {
		t.Fatal(err)
	}
	b := d.board
	genID := b.AddAINode(whiteboard.AI3D, whiteboard.Point{}, o)
	b.Edit(o, func() {
		e := b.Scene.ElementByID(genID)
		n := whiteboard.AINodeOf(e)
		n.AddOutputs([]whiteboard.AIOutput{{Kind: "3d", Path: rel, MIME: "model/gltf-binary"}})
		_ = whiteboard.SetAINode(e, n)
	})
	id := b.AddAINode(whiteboard.AIRetopo, whiteboard.Point{600, 0}, o)
	if err := b.Connect(o, genID, id, ""); err != nil {
		t.Fatal(err)
	}
	b.Edit(o, func() {
		e := b.Scene.ElementByID(id)
		n := whiteboard.AINodeOf(e)
		n.Connection, n.Model = "local-remesh", "autoremesher"
		n.Params.Remesh.TargetQuads = 1000
		_ = whiteboard.SetAINode(e, n)
	})
	b.RunAI([]string{id}, false, false, o)
	if n := whiteboard.AINodeOf(b.Scene.ElementByID(id)); n.Output() != nil || !strings.Contains(n.Error, "AutoRemesher") {
		t.Fatalf("ran without the remesher: %+v", n)
	}

	src := os.Getenv("FREEFOLIO_REMESH_TEST_ROOT")
	if src == "" || !localresource.Present(src, rt) {
		t.Skip("set FREEFOLIO_REMESH_TEST_ROOT to a folder with the AutoRemesher release")
	}
	root := a.resources.resourceDirectory()
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(src, rt.File))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, rt.File), data, 0o600); err != nil {
		t.Fatal(err)
	}
	b.RunAI([]string{id}, false, false, o)
	n := whiteboard.AINodeOf(b.Scene.ElementByID(id))
	out := n.Output()
	if out == nil || out.Kind != "3d" || !strings.HasSuffix(out.Path, ".obj") || out.Text == "" {
		t.Fatalf("result %+v error=%s", n.Outputs, n.Error)
	}
	got, err := o.AI.ReadFile(out.Path)
	if err != nil {
		t.Fatal(err)
	}
	stats, err := model3d.StatsOBJ(t.Context(), got)
	if err != nil || stats.Quads == 0 || stats.Quads*10 < stats.Faces*9 {
		t.Fatalf("stats %+v %v", stats, err)
	}
	if _, err := model3d.Parse(got); err != nil {
		t.Fatalf("result cannot be previewed: %v", err)
	}
	if orig, err := o.AI.ReadFile(rel); err != nil || len(orig) != len(cube3D(t)) {
		t.Fatal("source model changed")
	}
}
