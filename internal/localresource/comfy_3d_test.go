package localresource

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/model3d"
)

func TestHunyuan3DGraphUsesNativeGeometry(t *testing.T) {
	g, err := hunyuan3DGraph("input.png", ComfyOptions{}, model3d.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for id, kind := range map[string]string{"model": "ImageOnlyCheckpointLoader", "sample": "KSampler", "decode": "VAEDecodeHunyuan3D", "mesh": "VoxelToMesh", "save": "SaveGLB"} {
		if g[id].(map[string]any)["class_type"] != kind {
			t.Fatalf("%s is not %s", id, kind)
		}
	}
	if g["model"].(map[string]any)["inputs"].(map[string]any)["ckpt_name"] != "hunyuan_3d_v2.1.safetensors" {
		t.Fatal("wrong checkpoint")
	}
	for _, p := range []model3d.Options{{Octree: 1024}, {Resolution: 8193}, {Chunks: 999}, {Algorithm: "unknown"}} {
		if _, err := hunyuan3DGraph("input.png", ComfyOptions{}, p); err == nil {
			t.Fatalf("invalid options accepted: %+v", p)
		}
	}
	pack, ok := ComfyPack("hunyuan3d-2.1")
	if !ok || pack.MinVRAMGiB != 10 || len(pack.Files) != 1 || pack.TotalSize() != 7365943290 {
		t.Fatalf("invalid model pack %+v", pack)
	}
}

func TestHunyuan3DHistoryReturnsOriginalGLB(t *testing.T) {
	h, err := os.ReadFile("../model3d/testdata/cube.glb.hex")
	if err != nil {
		t.Fatal(err)
	}
	glb, err := hex.DecodeString(strings.TrimSpace(string(h)))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/prompt":
			fmt.Fprint(w, `{"prompt_id":"geometry"}`)
		case "/history/geometry":
			fmt.Fprint(w, `{"geometry":{"status":{"completed":true},"outputs":{"save":{"3d":[{"filename":"model.glb","subfolder":"freefolio/3d","type":"output"}]}}}}`)
		case "/view":
			if r.URL.Query().Get("filename") != "model.glb" || r.URL.Query().Get("subfolder") != "freefolio/3d" {
				t.Error("wrong file request")
			}
			w.Write(glb)
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer srv.Close()
	m := NewComfyManager()
	defer m.Stop()
	graph, err := hunyuan3DGraph("input.png", ComfyOptions{}, model3d.Options{})
	if err != nil {
		t.Fatal(err)
	}
	out, err := m.runFilesWorkflow(context.Background(), srv.URL, graph)
	if err != nil || len(out) != 1 || !bytes.Equal(out[0].Data, glb) || out[0].Filename != "model.glb" {
		t.Fatalf("3D history output: %+v %v", out, err)
	}
}

// Every link must target a node in the graph, and the graph may only use the
// nodes the availability check verifies.
func checkGraphNodes(t *testing.T, model string, g map[string]any) {
	t.Helper()
	allowed := map[string]bool{}
	for _, n := range Model3DNodes(model) {
		allowed[n] = true
	}
	for id, raw := range g {
		node := raw.(map[string]any)
		if !allowed[node["class_type"].(string)] {
			t.Fatalf("%s uses unchecked node %s", id, node["class_type"])
		}
		for name, v := range node["inputs"].(map[string]any) {
			if ref, ok := v.([]any); ok {
				if _, ok := g[ref[0].(string)]; !ok {
					t.Fatalf("%s.%s links missing node %v", id, name, ref[0])
				}
			}
		}
	}
}

func TestTrellis2GraphsFollowNativeTemplate(t *testing.T) {
	inputs := func(g map[string]any, id string) map[string]any {
		return g[id].(map[string]any)["inputs"].(map[string]any)
	}
	for _, tc := range []struct {
		model, unet string
		pad         float64
	}{{"trellis2", "trellis_2_int8_convrot.safetensors", 1}, {"pixal3d", "pixal3d_int8_convrot.safetensors", 1.1}} {
		g, err := model3DGraph(tc.model, "input.png", ComfyOptions{}, model3d.Options{})
		if err != nil {
			t.Fatal(err)
		}
		checkGraphNodes(t, tc.model, g)
		if inputs(g, "unet")["unet_name"] != tc.unet || inputs(g, "crop")["pad_factor"] != tc.pad {
			t.Fatalf("%s uses wrong weights or crop", tc.model)
		}
		if inputs(g, "upsample")["target_resolution"] != 1536 || inputs(g, "bake")["texture_size"] != 4096 || inputs(g, "decimate")["target_face_count"] != 700000 {
			t.Fatalf("%s defaults differ from the template", tc.model)
		}
		if ref := inputs(g, "save")["mesh"].([]any); ref[0] != "final" {
			t.Fatalf("%s saves an untextured mesh", tc.model)
		}
		_, hasFOV := g["fov"]
		if hasFOV != (tc.model == "pixal3d") {
			t.Fatalf("%s MoGe field of view: %v", tc.model, hasFOV)
		}
		seed := int64(7)
		g, err = model3DGraph(tc.model, "input.png", ComfyOptions{Seed: &seed}, model3d.Options{ShapeOnly: true, VoxelResolution: 1024, TargetFaces: 200000})
		if err != nil {
			t.Fatal(err)
		}
		checkGraphNodes(t, tc.model, g)
		if _, ok := g["texture"]; ok || inputs(g, "save")["mesh"].([]any)[0] != "smooth" {
			t.Fatalf("%s shape-only still runs the texture stage", tc.model)
		}
		if inputs(g, "upsample")["target_resolution"] != 1024 || inputs(g, "shape")["seed"] != uint64(7) {
			t.Fatalf("%s ignores chosen parameters", tc.model)
		}
		steps := 20
		for _, bad := range []struct {
			o ComfyOptions
			p model3d.Options
		}{{p: model3d.Options{VoxelResolution: 512}}, {p: model3d.Options{BakeSize: 8192}}, {p: model3d.Options{TargetFaces: 2000001}}, {o: ComfyOptions{Steps: steps}}} {
			if _, err := model3DGraph(tc.model, "input.png", bad.o, bad.p); err == nil {
				t.Fatalf("%s accepted %+v", tc.model, bad)
			}
		}
	}
	if _, err := model3DGraph("unknown", "input.png", ComfyOptions{}, model3d.Options{}); err == nil {
		t.Fatal("unknown model accepted")
	}
}

func TestTrellis2PacksShareVerifiedDependencies(t *testing.T) {
	trellis, ok1 := ComfyPackByModel("trellis2")
	pixal, ok2 := ComfyPackByModel("pixal3d")
	if !ok1 || !ok2 || trellis.Kind != "3d-geometry" || pixal.Kind != "3d-geometry" {
		t.Fatal("TRELLIS.2 packs missing")
	}
	shared := map[string]string{}
	for _, f := range trellis.ResourceFiles() {
		if f.SHA == "" || f.Size == 0 || !strings.Contains(f.URL, "/resolve/") || strings.Contains(f.URL, "/resolve/main/") {
			t.Fatalf("unpinned file %+v", f)
		}
		shared[f.RelPath] = f.SHA
	}
	matched := 0
	for _, f := range pixal.Dependencies {
		if sha, ok := shared[f.RelPath]; ok {
			if sha != f.SHA {
				t.Fatalf("shared file differs: %s", f.RelPath)
			}
			matched++
		}
	}
	if matched != len(trellis.Dependencies) || len(pixal.Dependencies) != matched+1 {
		t.Fatal("Pixal3D must reuse every TRELLIS.2 dependency and add MoGe only")
	}
}

func TestTrellis2GenerationChecksNodesAndReturnsGLB(t *testing.T) {
	h, err := os.ReadFile("../model3d/testdata/cube.glb.hex")
	if err != nil {
		t.Fatal(err)
	}
	glb, err := hex.DecodeString(strings.TrimSpace(string(h)))
	if err != nil {
		t.Fatal(err)
	}
	for _, complete := range []bool{false, true} {
		var graph map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/system_stats":
				fmt.Fprint(w, `{"system":{"comfyui_version":"0.46.2"}}`)
			case "/object_info":
				info := map[string]any{}
				for _, n := range Model3DNodes("pixal3d") {
					if complete || n != "MoGeInference" {
						info[n] = map[string]any{}
					}
				}
				_ = json.NewEncoder(w).Encode(info)
			case "/upload/image":
				fmt.Fprint(w, `{"name":"input.png"}`)
			case "/prompt":
				var body struct {
					Prompt map[string]any `json:"prompt"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				graph = body.Prompt
				fmt.Fprint(w, `{"prompt_id":"pixal"}`)
			case "/history/pixal":
				fmt.Fprint(w, `{"pixal":{"status":{"completed":true},"outputs":{"save":{"3d":[{"filename":"model.glb","subfolder":"freefolio/3d","type":"output"}]}}}}`)
			case "/view":
				_, _ = w.Write(glb)
			default:
				http.NotFound(w, r)
			}
		}))
		var input bytes.Buffer
		_ = png.Encode(&input, image.NewNRGBA(image.Rect(0, 0, 8, 8)))
		m := &ComfyManager{}
		out, err := m.GenerateGeometry(context.Background(), ComfyConfig{URL: srv.URL}, "pixal3d", input.Bytes(), ComfyOptions{}, model3d.Options{})
		srv.Close()
		if !complete {
			if err == nil || !strings.Contains(err.Error(), "MoGeInference") || graph != nil {
				t.Fatalf("missing node not reported before submit: %v", err)
			}
			continue
		}
		if err != nil || !bytes.Equal(out.Data, glb) {
			t.Fatalf("Pixal3D output: %v", err)
		}
		if graph["condition"].(map[string]any)["class_type"] != "Pixal3DConditioning" {
			t.Fatal("Pixal3D graph not submitted")
		}
	}
}

func TestPixal3DMultiViewGraphAndUnsupportedModels(t *testing.T) {
	if nodes := Model3DMultiViewNodes("pixal3d"); len(nodes) == 0 {
		t.Fatal("expected Pixal3D multi-view required nodes")
	}
	for _, unsupported := range []string{"trellis2", "hunyuan3d-2.1"} {
		if nodes := Model3DMultiViewNodes(unsupported); len(nodes) != 0 {
			t.Fatalf("%s should not declare multi-view nodes: %v", unsupported, nodes)
		}
	}

	graph, err := pixal3DMultiViewGraph(map[string]string{
		"front": "front.png",
		"left":  "left.png",
		"back":  "back.png",
		"right": "right.png",
	}, ComfyOptions{}, model3d.Options{})
	if err != nil {
		t.Fatal(err)
	}
	cond := graph["condition"].(map[string]any)
	if cond["class_type"] != "Pixal3DMultiViewConditioning" {
		t.Fatalf("expected Pixal3DMultiViewConditioning, got %v", cond["class_type"])
	}
	inputs := cond["inputs"].(map[string]any)
	for _, view := range []string{"front", "left", "back", "right"} {
		if _, ok := inputs[view]; !ok {
			t.Fatalf("missing view input %q in multi-view conditioning", view)
		}
		if _, ok := graph["crop_"+view]; !ok {
			t.Fatalf("missing crop node for %q", view)
		}
	}
	if _, err := pixal3DMultiViewGraph(map[string]string{}, ComfyOptions{}, model3d.Options{}); err == nil {
		t.Fatal("empty multi-view input should be rejected")
	}
}
