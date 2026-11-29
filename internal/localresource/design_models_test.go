package localresource

import (
	"context"
	"encoding/json"
	"image/color"
	"net/http"
	"net/http/httptest"
	"path"
	"reflect"
	"strings"
	"testing"
)

func TestDesignPacksExactDependencies(t *testing.T) {
	for _, id := range []string{"ming-image-0.2-int8", "ming-image-layer-int8", "qwen-image-layered-fp8"} {
		p, ok := ComfyPack(id)
		if !ok {
			t.Fatalf("missing %s", id)
		}
		plan, err := PackDownload(p)
		if err != nil || len(plan.Files) != 3 {
			t.Fatalf("%s: %v %+v", id, err, plan.Files)
		}
		if strings.HasPrefix(id, "ming") && !strings.Contains(p.Dependencies[0].RelPath, "int8_convrot") {
			t.Fatal("Ming encoder must remain INT8")
		}
	}
}

func TestDesignWorkflowKeepsLayerAxisAndExactWeights(t *testing.T) {
	for _, id := range []string{"ming-image-0.2-int8", "ming-image-layer-int8", "qwen-image-layered-fp8"} {
		t.Run(id, func(t *testing.T) {
			p, ok := ComfyPack(id)
			if !ok {
				t.Fatal("missing model")
			}
			var captured map[string]struct {
				Class  string         `json:"class_type"`
				Inputs map[string]any `json:"inputs"`
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/system_stats":
					w.Write([]byte(`{}`))
				case "/object_info":
					info := map[string]any{}
					for _, n := range []string{"ModelSamplingFlux", "ModelSamplingAuraFlow", "CLIPTextEncode", "TextEncodeMingImageEdit", "ConditioningZeroOut", "EmptyLatentImage", "EmptyQwenImageLayeredLatentImage", "KSampler", "VAEDecode", "SaveImage", "LoadImage", "ImageScale", "VAEEncode", "ReferenceLatent", "LatentCut", "LatentCutToBatch"} {
						info[n] = map[string]any{}
					}
					for _, e := range []struct{ node, key, file string }{{"UNETLoader", "unet_name", p.Files[0].RelPath}, {"CLIPLoader", "clip_name", p.Dependencies[0].RelPath}, {"VAELoader", "vae_name", p.Dependencies[1].RelPath}} {
						info[e.node] = map[string]any{"input": map[string]any{"required": map[string]any{e.key: []any{[]string{"sub/" + path.Base(e.file)}}}}}
					}
					json.NewEncoder(w).Encode(info)
				case "/upload/image":
					w.Write([]byte(`{"name":"input.png","subfolder":"","type":"input"}`))
				case "/prompt":
					var body struct {
						Prompt json.RawMessage `json:"prompt"`
					}
					json.NewDecoder(r.Body).Decode(&body)
					json.Unmarshal(body.Prompt, &captured)
					http.Error(w, "captured", 400)
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			req := DesignRequest{Model: id, Prompt: "poster", Layers: 3}
			if id != "ming-image-0.2-int8" {
				req.Images = [][]byte{comfyTestPNG(t, 64, 48, color.NRGBA{R: 255, A: 255})}
			}
			_, err := NewComfyManager().GenerateDesign(context.Background(), ComfyConfig{URL: srv.URL}, req)
			if len(captured) == 0 {
				t.Fatalf("not submitted: %v", err)
			}
			if captured["1"].Inputs["unet_name"] != "sub/"+path.Base(p.Files[0].RelPath) || captured["3"].Inputs["clip_name"] != "sub/"+path.Base(p.Dependencies[0].RelPath) {
				t.Fatal("wrong checkpoint")
			}
			if id != "ming-image-0.2-int8" {
				if captured["7"].Class != "EmptyQwenImageLayeredLatentImage" || captured["7"].Inputs["layers"] != float64(3) || captured["7"].Inputs["batch_size"] != float64(1) {
					t.Fatal("layers must be frames, not independent image batches")
				}
				if captured["cut"].Inputs["index"] != float64(1) || captured["cut"].Inputs["amount"] != float64(3) {
					t.Fatal("composite must be omitted")
				}
				if id == "qwen-image-layered-fp8" {
					if !reflect.DeepEqual(captured["8"].Inputs["positive"], []any{"ref4", float64(0)}) || !reflect.DeepEqual(captured["8"].Inputs["negative"], []any{"ref5", float64(0)}) {
						t.Fatal("Qwen must preserve reference conditioning on both guidance branches")
					}
				} else if captured["4"].Class != "TextEncodeMingImageEdit" || captured["4"].Inputs["images.image_1"] == nil {
					t.Fatal("Ming Layer must see the input through its own image encoder")
				}
			}
		})
	}
}

func TestDesignRejectsInvalidInputsBeforeStartingEngine(t *testing.T) {
	image := comfyTestPNG(t, 64, 48, color.NRGBA{A: 255})
	negative := "text"
	for _, req := range []DesignRequest{
		{Model: "missing", Prompt: "test"},
		{Model: "ming-image-layer-int8", Layers: 3},
		{Model: "qwen-image-layered-fp8", Layers: 17, Images: [][]byte{image}},
		{Model: "ming-image-layer-int8", Layers: 3, Resolution: 640, Images: [][]byte{image}},
		{Model: "ming-image-layer-int8", Layers: 3, Prompt: "Number of layers: 5", Images: [][]byte{image}},
		{Model: "ming-image-0.2-int8", Prompt: "test", Images: [][]byte{image, image}},
		{Model: "ming-image-0.2-int8", Prompt: "test", Options: ComfyOptions{NegativePrompt: &negative}},
		{Model: "ming-image-0.2-int8", Prompt: "test", Count: 5},
	} {
		manager := NewComfyManager()
		_, err := manager.GenerateDesign(context.Background(), ComfyConfig{}, req)
		if err == nil || manager.Running() || strings.Contains(err.Error(), "ComfyUI directory") {
			t.Fatalf("invalid input reached engine: %+v, %v", req, err)
		}
	}
}

func TestDesignNativeControlsMatchWorkflowAndRejectIgnoredParameters(t *testing.T) {
	for _, model := range []string{"ming-image-0.2-int8", "ming-image-layer-int8", "qwen-image-layered-fp8"} {
		connection := "comfyui-layers"
		if model == "ming-image-0.2-int8" {
			connection = "comfyui-ming"
		}
		controls := NativeControls(connection, model, nil)
		for _, key := range []string{"1.weight_dtype", "3.device", "8.sampler_name", "8.scheduler", "8.denoise"} {
			found := false
			for _, c := range controls {
				found = found || c.Key == key
			}
			if !found {
				t.Fatalf("%s missing %s", model, key)
			}
		}
		if err := applyNativeControls(nil, connection, model, map[string]any{"not_supported": 1}, nil); err == nil {
			t.Fatal("unknown parameter ignored")
		}
	}
}

func TestDesignGeometryPreservesRequestedCanvas(t *testing.T) {
	for _, tc := range []struct {
		size, aspect string
		w, h         int
	}{
		{"2560x1440", "", 2560, 1440}, {"1440x2560", "", 1440, 2560},
		{"", "3:2", 2496, 1664}, {"", "2:3", 1664, 2496}, {"", "", 2048, 2048},
	} {
		w, h, err := designGeometry(tc.size, tc.aspect)
		if err != nil || w != tc.w || h != tc.h {
			t.Fatalf("%+v: %dx%d %v", tc, w, h, err)
		}
	}
	if _, _, err := designGeometry("99999x99999", ""); err == nil {
		t.Fatal("oversized canvas allowed")
	}
}
