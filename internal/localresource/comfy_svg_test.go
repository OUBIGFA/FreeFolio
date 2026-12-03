package localresource

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSVGWorkflowReturnsExactVectorAndErrors(t *testing.T) {
	for _, invalid := range []bool{false, true} {
		t.Run(fmt.Sprint(invalid), func(t *testing.T) {
			data := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="20" height="10"><path d="M0 0L20 10"/></svg>`)
			if invalid {
				data = []byte(`<svg><path`)
			}
			var graph map[string]struct {
				Type   string         `json:"class_type"`
				Inputs map[string]any `json:"inputs"`
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/system_stats":
					fmt.Fprint(w, `{"system":{"comfyui_version":"0.46.0"}}`)
				case "/object_info":
					info := map[string]any{}
					for _, n := range []string{"LoadImage", "UnlimitedSVGLoader", "FreeFolioUnlimitedSVG", "SaveSVGNode"} {
						info[n] = map[string]any{}
					}
					_ = json.NewEncoder(w).Encode(info)
				case "/upload/image":
					fmt.Fprint(w, `{"name":"input.png"}`)
				case "/prompt":
					var body struct {
						Prompt json.RawMessage `json:"prompt"`
					}
					_ = json.NewDecoder(r.Body).Decode(&body)
					_ = json.Unmarshal(body.Prompt, &graph)
					fmt.Fprint(w, `{"prompt_id":"vector"}`)
				case "/history/vector":
					fmt.Fprint(w, `{"vector":{"status":{"completed":true},"outputs":{"save":{"images":[{"filename":"vector.svg"}]}}}}`)
				case "/view":
					_, _ = w.Write(data)
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			var input bytes.Buffer
			_ = png.Encode(&input, image.NewNRGBA(image.Rect(0, 0, 20, 10)))
			m := &ComfyManager{}
			got, err := m.GenerateSVG(context.Background(), ComfyConfig{URL: srv.URL}, input.Bytes(), ComfyOptions{})
			if invalid {
				if err == nil {
					t.Fatal("published invalid vector")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, data) {
				t.Fatal("vector bytes changed")
			}
			if graph["svg"].Type != "FreeFolioUnlimitedSVG" || graph["svg"].Inputs["mask"] == nil {
				t.Fatal("strict SVG workflow not used")
			}
		})
	}
}

func TestUnlimitedSVGGraphUsesMaskAndNativeOptions(t *testing.T) {
	g, err := svgGraph("input.png", ComfyOptions{Native: map[string]any{"svg.max_length": 12345, "svg.temperature": .7}})
	if err != nil {
		t.Fatal(err)
	}
	v := g["svg"].(map[string]any)["inputs"].(map[string]any)
	if v["max_length"] != 12345 || v["temperature"] != .7 || v["mask"] == nil {
		t.Fatalf("incorrect SVG inputs %+v", v)
	}
	if _, err = svgGraph("input.png", ComfyOptions{Native: map[string]any{"svg.max_length": 0}}); err == nil {
		t.Fatal("accepted invalid generation limit")
	}
}
func TestSVGComponentRejectsTruncatedGeneration(t *testing.T) {
	s := []byte("    if open_tags:\n        logging.warning(\"SVG stopped at max_length; closed %d open elements. Increase max_length for the full image.\", open_tags)\n")
	b, err := strictSVGPlugin(s)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "raise RuntimeError") {
		t.Fatal("truncation still reported as success")
	}
}
