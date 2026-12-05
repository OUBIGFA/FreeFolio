package agent

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/model3d"
)

func TestHunyuan3DSubmitAndResume(t *testing.T) {
	submits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer key" {
			t.Error("missing key")
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/3d/submit":
			submits++
			if body["model"] != "hy-3d-3.6" || body["prompt"] != "一只小猫" || body["face_count"] != float64(2000000) {
				t.Errorf("body %+v", body)
			}
			_, _ = w.Write([]byte(`{"id":"job-1","status":"queued"}`))
		case "/3d/query":
			_, _ = w.Write([]byte(`{"status":"failed","error":{"message":"test failure"}}`))
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer srv.Close()
	s := Settings{BaseURL: srv.URL, Protocol: Hunyuan3D, Model: "hy-3d-3.6", APIKey: "key", Wait: func(context.Context, int) error { return nil }}
	id := ""
	_, err := s.Generate3D(context.Background(), ThreeDRequest{Prompt: "一只小猫"}, func(task, status string) {
		if task != "" {
			id = task
		}
	})
	if err == nil || id != "job-1" || submits != 1 {
		t.Fatalf("submission %q %d %v", id, submits, err)
	}
	_, err = s.Generate3D(context.Background(), ThreeDRequest{TaskID: id}, nil)
	if err == nil || submits != 1 {
		t.Fatalf("resume submitted a second paid task: %d %v", submits, err)
	}
}

func TestHunyuan3DAllParametersAndPinnedKey(t *testing.T) {
	opts := model3d.Options{Input: "multi", Views: [8]string{"https://example.com/front.png", "https://example.com/back.png", "https://example.com/left.png", "https://example.com/right.png", "https://example.com/top.png", "https://example.com/bottom.png", "https://example.com/left-front.png", "https://example.com/right-front.png"}, GenerateType: "Normal", FaceCount: 100000, StrictFaces: true, PBR: true, Seamless: true, TextureSize: "8k", TextureFormat: "webp", BakeLighting: true, AO: .4, ResultFormat: "fbx"}
	body, err := threeDBody(ThreeDRequest{Options: opts})
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]any{"generate_type": "Normal", "face_count": 100000, "face_strict_mode": true, "enable_pbr": true, "seam_less": true, "tex_res": "8k", "tex_fmt": "webp", "bake_lighting": true, "ao_strength": .4, "result_format": "fbx"} {
		if !reflect.DeepEqual(body[key], want) {
			t.Errorf("%s = %v, want %v", key, body[key], want)
		}
	}
	if len(body["multi_view_images"].([]any)) != 7 {
		t.Fatal("missing a view")
	}
	opts.GenerateType = "Geometry"
	body, err = threeDBody(ThreeDRequest{Options: opts})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"enable_pbr", "seam_less", "tex_res", "tex_fmt", "bake_lighting", "ao_strength"} {
		if _, ok := body[key]; ok {
			t.Errorf("geometry sent inactive %s", key)
		}
	}
	opts.Input = "text"
	opts.Style = "cartoon"
	body, err = threeDBody(ThreeDRequest{Prompt: "cat", Options: opts})
	if err != nil || body["style"] != "cartoon" {
		t.Fatalf("text mode did not retain its own fields: %v", err)
	}
	s := Settings{APIKeys: []string{"key-a", "key-b"}}
	pinned, fingerprint, err := s.Pin3DKey("")
	if err != nil {
		t.Fatal(err)
	}
	s.APIKeys = []string{"key-b", "key-a"}
	resumed, _, err := s.Pin3DKey(fingerprint)
	if err != nil || resumed.APIKey != pinned.APIKey || len(resumed.APIKeys) != 0 {
		t.Fatalf("resume changed credential: %v", err)
	}
	s.APIKeys = []string{"new-key"}
	if _, _, err = s.Pin3DKey(fingerprint); err == nil {
		t.Fatal("missing task key was silently replaced")
	}
}

func TestHunyuan3DSuccessCancellationAndDownloadCredentials(t *testing.T) {
	h, err := os.ReadFile("../model3d/testdata/cube.glb.hex")
	if err != nil {
		t.Fatal(err)
	}
	glb, err := hex.DecodeString(strings.TrimSpace(string(h)))
	if err != nil {
		t.Fatal(err)
	}
	assets := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("credential sent to asset host")
		}
		w.Write(glb)
	}))
	defer assets.Close()
	submits := 0
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret-3d-key" {
			t.Error("task key missing")
		}
		if r.URL.Path == "/3d/submit" {
			submits++
			fmt.Fprint(w, `{"id":"one-task","status":"queued"}`)
			return
		}
		fmt.Fprintf(w, `{"status":"completed","data":[{"type":"glb","url":%q}]}`, assets.URL+"/model.glb")
	}))
	defer api.Close()
	s := Settings{BaseURL: api.URL, Protocol: Hunyuan3D, Model: "hy-3d-3.6", APIKey: "secret-3d-key", Wait: func(ctx context.Context, _ int) error { return ctx.Err() }}
	ctx, cancel := context.WithCancel(context.Background())
	id := ""
	_, err = s.Generate3D(ctx, ThreeDRequest{Prompt: "cat"}, func(task, _ string) { id = task; cancel() })
	if !errors.Is(err, context.Canceled) || id != "one-task" || submits != 1 {
		t.Fatalf("cancel lost task: %s %v", id, err)
	}
	out, err := s.Generate3D(context.Background(), ThreeDRequest{TaskID: id}, nil)
	if err != nil || len(out) != 1 || !bytes.Equal(out[0].Data, glb) || submits != 1 {
		t.Fatalf("resume result changed or resubmitted: %+v %v", out, err)
	}
}

func TestHunyuan3DErrorDoesNotExposeKey(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"error":{"message":"bad secret-3d-key"}}`)
	}))
	defer api.Close()
	s := Settings{BaseURL: api.URL, Protocol: Hunyuan3D, Model: "hy-3d-3.6", APIKey: "secret-3d-key"}
	_, err := s.Generate3D(context.Background(), ThreeDRequest{Prompt: "cat"}, nil)
	if err == nil || strings.Contains(err.Error(), s.APIKey) {
		t.Fatalf("unredacted error: %v", err)
	}
}
func TestHunyuan3DRejectsInvalidInputsBeforeSending(t *testing.T) {
	s := Settings{BaseURL: "https://example.com", Protocol: Hunyuan3D, Model: "hy-3d-3.6", APIKey: "key"}
	for _, r := range []ThreeDRequest{
		{}, {Prompt: "cat", Image: []byte("bad")}, {Prompt: "cat", Options: model3d.Options{FaceCount: 999}},
		{Options: model3d.Options{Input: "multi", Views: [8]string{"https://example.com/a.png"}}},
		{Prompt: "cat", Options: model3d.Options{AO: 0.5}},
	} {
		if _, err := s.Generate3D(context.Background(), r, nil); err == nil {
			t.Fatalf("invalid input accepted: %+v", r)
		}
	}
}
