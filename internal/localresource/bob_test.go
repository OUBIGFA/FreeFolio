package localresource

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/model3d"
)

func TestBobRuntimeCatalog(t *testing.T) {
	rt, ok := BobRuntime()
	if !ok {
		t.Skip("Bob runtime unsupported on this platform")
	}
	if rt.ID != "bob" || rt.Size != bobBinarySize || len(rt.SHA) != 64 || !strings.HasPrefix(rt.URL, "https://github.com/Bndrwe/bob/") {
		t.Fatalf("unexpected BobRuntime: %+v", rt)
	}
}

func TestParseBobInspect(t *testing.T) {
	raw := "- /tmp/box.obj: V=8 F=6 WT=ok NM=0 B=0 g=0 vol=1 bbox=[-0.50,-0.50,-0.50]..[0.50,0.50,0.50]\n"
	rep := ParseBobInspect(raw)
	if rep.Verts != 8 || rep.Faces != 6 || !rep.Watertight || rep.NonManifoldEdges != 0 || rep.BoundaryEdges != 0 || rep.Genus != 0 || rep.Volume != 1 || rep.BBox != "[-0.50,-0.50,-0.50]..[0.50,0.50,0.50]" {
		t.Fatalf("unexpected parsed inspect report: %+v", rep)
	}
}

func TestBobRejectsInvalidTopicAndFormats(t *testing.T) {
	if _, err := BobSpec(context.Background(), t.TempDir(), "../etc"); err == nil {
		t.Fatal("expected invalid topic error")
	}
	if _, err := BobEval(context.Background(), t.TempDir(), BobEvalRequest{Script: ""}); err == nil {
		t.Fatal("expected empty script error")
	}
	if _, err := BobEval(context.Background(), t.TempDir(), BobEvalRequest{Script: "p = box(1,1,1)", ModelFormat: "fbx"}); err == nil {
		t.Fatal("expected invalid model format error")
	}
	if _, err := BobEval(context.Background(), t.TempDir(), BobEvalRequest{Script: "p = box(1,1,1)", RenderFormat: "exe"}); err == nil {
		t.Fatal("expected invalid render format error")
	}
}

func TestBobRealExecution(t *testing.T) {
	root := os.Getenv("FREEFOLIO_BOB_TEST_ROOT")
	if root == "" {
		t.Skip("set FREEFOLIO_BOB_TEST_ROOT to a resource directory containing the verified Bob binary")
	}
	ctx := context.Background()

	ver, err := BobVersion(ctx, root)
	if err != nil {
		t.Fatalf("BobVersion failed: %v", err)
	}
	if !strings.Contains(ver, BobVersionTag) {
		t.Fatalf("unexpected version: %q", ver)
	}

	for _, topic := range []string{"", "materials", "scene", "anim", "sculta", "cli"} {
		spec, err := BobSpec(ctx, root, topic)
		if err != nil {
			t.Fatalf("BobSpec(%q) failed: %v", topic, err)
		}
		if len(spec) < 100 {
			t.Fatalf("BobSpec(%q) suspiciously short: %d bytes", topic, len(spec))
		}
	}

	script := `cup = cyl(0.04, 0.09, z0=0, segs=32) | shell(0.004) | mat("ceramic", color=(0.2, 0.4, 0.7))
light("area", at=(-0.4, -0.5, 0.6), look=(0, 0, 0.045), power=15, size=0.4)
camera((0.18, -0.22, 0.14), (0, 0, 0.045), fov=35)
render(size=(320, 240), spp=8)`

	res, err := BobEval(ctx, root, BobEvalRequest{
		Script:       script,
		Scene:        true,
		Full:         true,
		Preview:      true,
		ModelFormat:  "glb",
		RenderFormat: "png",
	})
	if err != nil {
		t.Fatalf("BobEval GLB+PNG failed: %v", err)
	}
	if !res.Report.OK || !res.Report.AllWatertight() || len(res.Report.Parts) != 1 {
		t.Fatalf("unexpected report: %+v", res.Report)
	}
	if len(res.ModelBytes) == 0 || !bytes.HasPrefix(res.ModelBytes, []byte("glTF")) {
		t.Fatalf("invalid GLB output (%d bytes)", len(res.ModelBytes))
	}
	if len(res.RenderBytes) == 0 || !bytes.HasPrefix(res.RenderBytes, []byte{0x89, 'P', 'N', 'G'}) {
		t.Fatalf("invalid PNG output (%d bytes)", len(res.RenderBytes))
	}
	if err := model3d.ValidateAsset("glb", res.ModelBytes); err != nil {
		t.Fatalf("model3d.ValidateAsset rejected Bob GLB: %v", err)
	}
	stats, err := model3d.Stats(ctx, res.ModelBytes)
	if err != nil || stats.Faces == 0 || stats.Vertices == 0 {
		t.Fatalf("model3d.Stats failed on Bob GLB: stats=%+v err=%v", stats, err)
	}

	insp, err := BobInspect(ctx, root, res.ModelBytes, "glb")
	if err != nil {
		t.Fatalf("BobInspect(glb) failed: %v", err)
	}
	if !insp.Watertight || insp.Faces == 0 {
		t.Fatalf("unexpected inspect result: %+v", insp)
	}

	stlRes, err := BobEval(ctx, root, BobEvalRequest{
		Script:      "part = box(1, 1, 1)",
		ModelFormat: "stl",
	})
	if err != nil || !stlRes.Report.OK || len(stlRes.ModelBytes) == 0 {
		t.Fatalf("BobEval STL failed: res=%+v err=%v", stlRes.Report, err)
	}
	if err := model3d.ValidateAsset("stl", stlRes.ModelBytes); err != nil {
		t.Fatalf("model3d.ValidateAsset rejected Bob STL: %v", err)
	}

	gifRes, err := BobEval(ctx, root, BobEvalRequest{
		Script:       `part = box(1, 1, 1) | rot(0, 0, 90 * t) | mat("gold")`,
		RenderFormat: "gif",
		Width:        160,
		Height:       120,
		SPP:          4,
		Frames:       3,
		FPS:          6,
	})
	if err != nil || !gifRes.Report.OK || !bytes.HasPrefix(gifRes.RenderBytes, []byte("GIF8")) {
		t.Fatalf("BobEval GIF failed: report=%+v bytes=%d err=%v", gifRes.Report, len(gifRes.RenderBytes), err)
	}

	still, err := BobEval(ctx, root, BobEvalRequest{Script: "part = box(1,1,1)\nrender(frames=3, fps=6)", Width: 160, Height: 120, SPP: 4, Full: true, RenderFormat: "png", Frames: 3})
	if err != nil || !still.Report.OK || len(still.Report.Written) != 1 || still.Report.Written[0] != "render.png" {
		t.Fatalf("PNG rendered more than one frame: %+v %v", still.Report, err)
	}

	badRes, err := BobEval(ctx, root, BobEvalRequest{Script: "x = box(1, 2, "})
	if err != nil {
		t.Fatalf("expected structured error report, got Go error: %v", err)
	}
	if badRes.Report.OK || !strings.Contains(badRes.Report.Error, "line 1") {
		t.Fatalf("expected line error report, got: %+v", badRes.Report)
	}
}
