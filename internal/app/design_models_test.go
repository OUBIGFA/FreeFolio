package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/localresource"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func TestDesignModelsListWithoutStartingEngine(t *testing.T) {
	a, _ := newTestApp(t)
	a.prefs.ComfyUI.Dir = t.TempDir()
	a.resources.dir = a.resources.resourceDirectory()
	a.resources.installed = map[string]bool{"ming-image-0.2-int8": true, "ming-image-layer-int8": true, "qwen-image-layered-fp8": true}
	for _, role := range []whiteboard.AIRole{whiteboard.AIImage, whiteboard.AILayers} {
		found := 0
		for _, m := range a.boardAI.boardAIModels(role) {
			if len(localresource.DesignNodes(m.Model)) == 0 {
				continue
			}
			found++
			if !m.Local || m.NeedsDownload || m.Unavailable != "" {
				t.Fatalf("ready local model disabled: %+v", m)
			}
		}
		want := 1
		if role == whiteboard.AILayers {
			want = 2
		}
		if found != want {
			t.Fatalf("%s models: %d", role, found)
		}
	}
	if a.resources.comfyCaps != nil || a.resources.comfy != nil && a.resources.comfy.Running() {
		t.Fatal("listing started engine")
	}
	m := editor.BoardAIModel{Connection: "comfyui-layers", Model: "ming-image-layer-int8"}
	a.resources.comfyCaps = &localresource.ComfyCapabilities{NodeTypes: map[string]bool{}}
	if a.boardAI.boardModelAvailability(m).Unavailable == "" {
		t.Fatal("missing layer nodes allowed")
	}
	for _, id := range []string{"ming-image-0.2-int8", "ming-image-layer-int8", "qwen-image-layered-fp8"} {
		pack, _ := localresource.ComfyPack(id)
		_, _, detail := a.resources.packDetailAndBadge(pack)
		if !strings.Contains(detail, "编码器") || !strings.Contains(detail, "VAE") {
			t.Fatalf("missing dependency information: %s", detail)
		}
	}
}

func TestLayerRunnerSavesEveryOrderedTransparentAttachment(t *testing.T) {
	for _, model := range []string{"ming-image-layer-int8", "qwen-image-layered-fp8"} {
		t.Run(model, func(t *testing.T) {
			a, tt := newTestApp(t)
			a.newWhiteboard("")
			tt.Frame()
			pack, _ := localresource.ComfyPack(model)
			var pictures [][]byte
			for i := 0; i < 3; i++ {
				img := image.NewNRGBA(image.Rect(0, 0, 512, 384))
				img.SetNRGBA(10+i, 10, color.NRGBA{R: 255, A: 128})
				var buf bytes.Buffer
				png.Encode(&buf, img)
				pictures = append(pictures, buf.Bytes())
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/system_stats":
					fmt.Fprint(w, `{}`)
				case "/object_info":
					info := map[string]any{}
					for _, node := range localresource.DesignNodes(model) {
						info[node] = map[string]any{}
					}
					for _, e := range []struct{ node, key, file string }{{"UNETLoader", "unet_name", pack.Files[0].RelPath}, {"CLIPLoader", "clip_name", pack.Dependencies[0].RelPath}, {"VAELoader", "vae_name", pack.Dependencies[1].RelPath}} {
						info[e.node] = map[string]any{"input": map[string]any{"required": map[string]any{e.key: []any{[]string{path.Base(e.file)}}}}}
					}
					json.NewEncoder(w).Encode(info)
				case "/upload/image":
					fmt.Fprint(w, `{"name":"input.png"}`)
				case "/prompt":
					fmt.Fprint(w, `{"prompt_id":"layers"}`)
				case "/history/layers":
					fmt.Fprint(w, `{"layers":{"status":{"completed":true,"status_str":"success"},"outputs":{"10":{"images":[{"filename":"0"},{"filename":"1"},{"filename":"2"}]}}}}`)
				case "/view":
					var index int
					fmt.Sscan(r.URL.Query().Get("filename"), &index)
					w.Write(pictures[index])
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			a.prefs.ComfyUI.URL = srv.URL
			runner, err := a.boardAI.boardAIRunner(a.doc)
			if err != nil {
				t.Fatal(err)
			}
			job := editor.BoardAIJob{Node: whiteboard.AINode{Role: whiteboard.AILayers, Connection: "comfyui-layers", Model: model, Params: whiteboard.AIParams{Layers: 3, LayerResolution: 512}}, Images: []editor.BoardAIImage{{Data: pictures[0], MIME: "image/png"}}}
			result, err := runner.Media(context.Background(), job, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(result) != 3 {
				t.Fatalf("outputs: %d", len(result))
			}
			seen := map[string]bool{}
			for i, r := range result {
				if r.Output.Path == "" || seen[r.Output.Path] || !bytes.Equal(r.Data, pictures[i]) {
					t.Fatalf("layer %d lost order, alpha or path", i)
				}
				seen[r.Output.Path] = true
				data, err := a.boardOptionsWith(nil, a.doc).AI.ReadFile(r.Output.Path)
				if err != nil || !bytes.Equal(data, pictures[i]) {
					t.Fatalf("layer attachment not saved: %v", err)
				}
			}
		})
	}
}
