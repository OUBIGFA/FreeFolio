package localresource

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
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
