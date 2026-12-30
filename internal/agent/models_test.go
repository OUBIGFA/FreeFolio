package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestModelDiscoveryKeepsCapabilitiesAndPages(t *testing.T) {
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Header.Get("x-api-key") != "test-key" || r.Header.Get("anthropic-version") == "" {
			t.Error("missing native authentication/version")
		}
		if r.URL.Query().Get("after_id") == "" {
			w.Write([]byte(`{"data":[{"id":"alpha","display_name":"Alpha","max_input_tokens":10000,"max_tokens":2000,"capabilities":{"thinking":{"supported":true},"vision":{"supported":true}}}],"has_more":true,"last_id":"alpha"}`))
		} else {
			w.Write([]byte(`{"data":[{"id":"beta","display_name":"Beta"}],"has_more":false}`))
		}
	}))
	defer srv.Close()
	models, err := (Settings{BaseURL: srv.URL + "/v1", Protocol: Anthropic, APIKey: "test-key"}).DiscoverModels(context.Background())
	if err != nil || requests != 2 || len(models) != 2 {
		t.Fatalf("discovery: %+v, %v, requests %d", models, err, requests)
	}
	if models[0].ID != "alpha" || models[0].Capabilities.Context != 10000 || models[0].Capabilities.Reasoning != Supported || !models[0].Capabilities.Accepts("image") {
		t.Fatalf("metadata lost: %+v", models[0])
	}
	if models[1].Capabilities.Reasoning != Unknown {
		t.Fatal("missing capability must remain unknown")
	}
}

func TestModelCatalogDoesNotInventUnknownCapabilities(t *testing.T) {
	data := []byte(`{"openai":{"models":{"model-a":{"id":"model-a","name":"Model A","tool_call":true,"reasoning":false,"temperature":false,"modalities":{"input":["text","image"],"output":["text"]},"limit":{"context":128000,"output":8000}}}}}`)
	models, err := ParseCatalog(data, "openai")
	if err != nil || len(models) != 1 || models[0].Capabilities.Tools != Supported || models[0].Capabilities.Temperature != Unsupported {
		t.Fatalf("catalog: %+v %v", models, err)
	}
	merged := MergeModelInfo(ModelInfo{ID: "model-a", Capabilities: Capabilities{Context: 64000}, Source: "provider"}, models[0])
	if merged.Capabilities.Context != 64000 || merged.Capabilities.Tools != Supported {
		t.Fatalf("provider data must win: %+v", merged)
	}
	var encoded map[string]any
	b, _ := json.Marshal(merged)
	json.Unmarshal(b, &encoded)
	if encoded["id"] != "model-a" {
		t.Fatal("model identity lost")
	}
}

func TestModelCatalogAddsNanoBanana3UntilModelsDevListsIt(t *testing.T) {
	models, err := ParseCatalog([]byte(`{"google":{"models":{}}}`), "google")
	if err != nil || len(models) != 2 || models[0].ID != GeminiNanoBanana21 || models[1].ID != GeminiNanoBanana3 || !SupportsMedia(Gemini, "google", models[1].Capabilities, MediaImage) || models[0].Capabilities.MaxOutput != 32768 {
		t.Fatalf("Nano Banana 3 missing: %+v, %v", models, err)
	}
	models, err = ParseCatalog([]byte(`{"google":{"models":{"gemini-nano-banana-3":{"type":"image","name":"listed","modalities":{"output":["text","image"]}}}}}`), "google")
	if err != nil || len(models) != 2 || models[1].ID != GeminiNanoBanana3 || models[1].Source != "https://models.dev" {
		t.Fatalf("models.dev record did not take over: %+v, %v", models, err)
	}
	if models, _ := ParseCatalog([]byte(`{"openai":{"models":{}}}`), "openai"); len(models) != 0 {
		t.Fatalf("Gemini model added to another vendor: %+v", models)
	}
}

func TestGeminiHeliumCatalogEffortsMatchProviderOptions(t *testing.T) {
	data := []byte(`{
		"google":{"models":{
			"gemini-helium":{"id":"gemini-helium","name":"Gemini Helium","reasoning":true,"reasoning_options":[{"type":"effort","values":["minimal","low","medium","high","xhigh"]}],"canonical_model_id":"google/gemini-helium"},
			"gemini-3.1-pro-preview":{"id":"gemini-3.1-pro-preview","name":"Gemini 3.1 Pro Preview","reasoning":true,"reasoning_options":[{"type":"effort","values":["low","medium","high"]}]},
			"gemini-2.5-flash":{"id":"gemini-2.5-flash","name":"Gemini 2.5 Flash","reasoning":true,"reasoning_options":[{"type":"toggle"},{"type":"budget_tokens","min":0,"max":24576}]}
		}},
		"ofox":{"models":{
			"google/gemini-4-helium":{"id":"google/gemini-4-helium","name":"Gemini Helium","reasoning":true,"reasoning_options":[{"type":"effort","values":["minimal","low","medium","high","xhigh"]}],"canonical_model_id":"google/gemini-helium"}
		}},
		"nano-gpt":{"models":{
			"google/gemini-3.1-pro-preview-high":{"id":"google/gemini-3.1-pro-preview-high","name":"Gemini 3.1 Pro Preview High","reasoning":true,"reasoning_options":[],"canonical_model_id":"google/gemini-3.1-pro-preview"}
		}}
	}`)
	models, err := ParseCatalog(data, "google")
	if err != nil {
		t.Fatalf("models.dev catalog: %+v, %v", models, err)
	}
	byID := map[string]ModelInfo{}
	for _, model := range models {
		byID[model.ID] = model
	}
	want := []string{"", "minimal", "low", "medium", "high", "xhigh"}
	for _, id := range []string{"gemini-helium", "gemini-4-helium"} {
		m, ok := byID[id]
		if !ok {
			t.Fatalf("%s missing from catalog: %+v", id, models)
		}
		if got := ReasoningChoices(Gemini, "google", m.ID, m.Capabilities); !slices.Equal(got, want) {
			t.Fatalf("%s catalog reasoning options: %v", id, got)
		}
	}
	if _, leaked := byID["gemini-3.1-pro-preview-high"]; leaked {
		t.Fatal("fixed-effort gateway variant with empty reasoning_options must not be aliased")
	}
	if got := ReasoningChoices(Gemini, "google", "gemini-2.5-flash", byID["gemini-2.5-flash"].Capabilities); !slices.Equal(got, []string{"", "off", "on"}) {
		t.Fatalf("toggle reasoning options: %v", got)
	}
	// Without declared efforts from provider or catalog, no reasoning selector is fabricated.
	for _, parameter := range NodeParameters(Gemini, "google", "gemini-4-helium", Capabilities{}, Parameters{}) {
		if parameter.Key == "text.reasoning" {
			t.Fatalf("undeclared reasoning options should not appear: %v", parameter.Choices)
		}
	}
}

func TestDiscoverGeminiThinkingBaseModelAndProviderEfforts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"models":[
			{"name":"models/gemini-4-helium","baseModelId":"gemini-helium","displayName":"Gemini 4 Helium","inputTokenLimit":1048576,"outputTokenLimit":65536,"thinking":true,"temperature":1.0,"supportedGenerationMethods":["generateContent"]},
			{"name":"models/custom-thinker","displayName":"Custom Thinker","thinking":true,"supportedThinkingLevels":["LOW","HIGH"],"supportedGenerationMethods":["generateContent"]}
		]}`))
	}))
	defer srv.Close()
	models, err := (Settings{BaseURL: srv.URL + "/v1beta", Protocol: Gemini, APIKey: "k"}).DiscoverModels(context.Background())
	if err != nil || len(models) != 2 {
		t.Fatalf("discover: %+v, %v", models, err)
	}
	byID := map[string]ModelInfo{}
	for _, m := range models {
		byID[m.ID] = m
	}
	helium := byID["gemini-4-helium"]
	if helium.BaseModelID != "gemini-helium" || helium.Capabilities.Reasoning != Supported || helium.Capabilities.Temperature != Supported {
		t.Fatalf("gemini metadata lost: %+v", helium)
	}
	catalog := map[string]ModelInfo{
		"gemini-helium": {ID: "gemini-helium", Capabilities: Capabilities{Reasoning: Supported, Efforts: []string{"minimal", "low", "medium", "high", "xhigh"}}, Source: "https://models.dev"},
	}
	fallback, ok := MatchCatalogModel(helium, catalog)
	if !ok {
		t.Fatal("baseModelId did not match catalog")
	}
	merged := MergeModelInfo(helium, fallback)
	if got := ReasoningChoices(Gemini, "google", merged.ID, merged.Capabilities); !slices.Equal(got, []string{"", "minimal", "low", "medium", "high", "xhigh"}) {
		t.Fatalf("merged baseModelId efforts: %v", got)
	}
	custom := byID["custom-thinker"]
	if got := ReasoningChoices(Gemini, "google", custom.ID, custom.Capabilities); !slices.Equal(got, []string{"", "low", "high"}) {
		t.Fatalf("provider-returned supportedThinkingLevels lost: %v", got)
	}
}

func TestModelCatalogKeepsGeminiImageModels(t *testing.T) {
	// models.dev now gives native image models their own type, alongside chat.
	data := []byte(`{"google":{"models":{
		"gemini-3-pro-image":{"id":"gemini-3-pro-image","type":"image","modalities":{"input":["text","image"],"output":["text","image"]}},
		"gemini-chat":{"id":"gemini-chat","type":"chat","modalities":{"output":["text"]}},
		"embedding":{"id":"embedding","type":"embedding","modalities":{"output":["embedding"]}}
	}}}`)
	models, err := ParseCatalog(data, "google")
	// Google supplies two missing image model cards.
	if err != nil || len(models) != 4 {
		t.Fatalf("image catalog entries lost: %+v, %v", models, err)
	}
	for _, m := range models {
		if got := SupportsMedia(Gemini, "google", m.Capabilities, MediaImage); got != (m.ID == "gemini-3-pro-image" || m.ID == GeminiNanoBanana3 || m.ID == GeminiNanoBanana21) {
			t.Fatalf("wrong image capability: %+v", m)
		}
	}
}

func TestOneBotModelReasoningV2(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want []string
	}{
		{`{"supported":true,"toggle":true,"effort":["default","low","high"],"budget":{"min":0}}`, []string{"off", "low", "high"}},
		{`{"supported":true,"budget":{"min":1}}`, []string{"on"}},
		{`{"supported":false,"effort":["high"]}`, nil},
		{`{"supported":true,"effort":["default"]}`, nil},
	} {
		models, err := ParseCatalog([]byte(`{"demo":{"models":{"sample":{"reasoning":`+tc.raw+`}}}}`), "demo")
		if err != nil || len(models) != 1 || !slices.Equal(models[0].Capabilities.Efforts, tc.want) {
			t.Fatalf("catalog %s: %+v %v", tc.raw, models, err)
		}
	}
}
