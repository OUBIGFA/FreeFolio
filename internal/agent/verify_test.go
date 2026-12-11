package agent

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAPIErrorParsesGeminiNumericCodeAndStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"error":{"code":400,"message":"API key not valid. Please pass a valid API key.","status":"INVALID_ARGUMENT"}}`)
	}))
	defer srv.Close()
	s := Settings{Protocol: Gemini, BaseURL: srv.URL + "/v1beta", APIKey: "bad-key", Model: "gemini-3-pro-image"}
	err := s.VerifyModelAccess(context.Background())
	var api *APIError
	if !errors.As(err, &api) {
		t.Fatalf("expected APIError, got %v", err)
	}
	if api.Status != 400 || api.Code != "INVALID_ARGUMENT" || !strings.Contains(api.Message, "API key not valid") {
		t.Fatalf("gemini error not parsed cleanly: %+v", api)
	}
}

func TestVerifyModelAccessPerProtocol(t *testing.T) {
	t.Run("gemini model get and list fallback", func(t *testing.T) {
		var paths []string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			paths = append(paths, r.URL.RequestURI())
			if r.Header.Get("x-goog-api-key") != "good-gemini" {
				w.WriteHeader(http.StatusBadRequest)
				fmt.Fprint(w, `{"error":{"code":400,"message":"API key not valid","status":"INVALID_ARGUMENT"}}`)
				return
			}
			switch r.URL.Path {
			case "/v1beta/models/gemini-3-pro-image":
				fmt.Fprint(w, `{"name":"models/gemini-3-pro-image"}`)
			case "/v1beta/models/gemini-nano-banana-3":
				http.Error(w, "not found", http.StatusNotFound)
			case "/v1beta/models":
				fmt.Fprint(w, `{"models":[{"name":"models/gemini-3-pro-image"}]}`)
			default:
				http.Error(w, "unexpected", http.StatusNotFound)
			}
		}))
		defer srv.Close()

		s := Settings{Protocol: Gemini, BaseURL: srv.URL + "/v1beta", APIKey: "good-gemini", Model: "gemini-3-pro-image"}
		if err := s.VerifyModelAccess(context.Background()); err != nil {
			t.Fatalf("gemini direct model verify: %v", err)
		}
		s.Model = GeminiNanoBanana3
		if err := s.VerifyModelAccess(context.Background()); err != nil {
			t.Fatalf("gemini 404 fallback to list: %v", err)
		}
		s.APIKey = "bad-gemini"
		if err := s.VerifyModelAccess(context.Background()); err == nil {
			t.Fatal("invalid gemini key must fail")
		}
		if !strings.Contains(strings.Join(paths, ","), "/v1beta/models?pageSize=1") {
			t.Fatalf("expected bounded fallback query, got %v", paths)
		}
	})

	t.Run("openrouter uses authenticated key endpoint", func(t *testing.T) {
		var gotPath string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			if r.Header.Get("Authorization") != "Bearer sk-or-good" {
				http.Error(w, `{"error":{"message":"Invalid key"}}`, http.StatusUnauthorized)
				return
			}
			fmt.Fprint(w, `{"data":{"label":"test"}}`)
		}))
		defer srv.Close()
		s := Settings{Protocol: Chat, Vendor: "openrouter", BaseURL: srv.URL + "/api/v1", APIKey: "sk-or-good", Model: "google/gemini-3-pro-image"}
		if err := s.VerifyModelAccess(context.Background()); err != nil || gotPath != "/api/v1/key" {
			t.Fatalf("openrouter verify err=%v path=%q", err, gotPath)
		}
	})
}

func TestIsNonChatMediaModel(t *testing.T) {
	cases := []struct {
		protocol string
		model    ModelInfo
		want     bool
	}{
		{Gemini, ModelInfo{ID: "gemini-2.5-flash"}, false},
		{Gemini, ModelInfo{ID: "gemini-3-pro-image"}, true},
		{Gemini, ModelInfo{ID: GeminiNanoBanana3}, true},
		{Gemini, ModelInfo{ID: "imagen-3.0-generate-002"}, true},
		{Gemini, ModelInfo{ID: "veo-2.0-generate-001"}, true},
		{Gemini, ModelInfo{ID: "custom-model", Capabilities: Capabilities{Output: []string{"text", "image"}}}, true},
		{Chat, ModelInfo{ID: "gpt-4o"}, false},
		{Chat, ModelInfo{ID: "gpt-image-1"}, true},
		{Media, ModelInfo{ID: "any"}, true},
	}
	for _, tc := range cases {
		if got := IsNonChatMediaModel(tc.protocol, tc.model); got != tc.want {
			t.Errorf("IsNonChatMediaModel(%q, %q) = %v, want %v", tc.protocol, tc.model.ID, got, tc.want)
		}
	}
}
