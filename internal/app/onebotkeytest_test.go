package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
)

// keyProbe answers with a key it knows and refuses any other, as a service
// refuses a bad key.
type keyProbe struct {
	key   string
	calls *[]string
}

func (p keyProbe) Complete(_ context.Context, req agent.Request, onDelta func(agent.Delta)) (agent.Response, error) {
	*p.calls = append(*p.calls, p.key)
	if p.key != "good" {
		return agent.Response{}, &agent.APIError{Status: 401, Message: "Incorrect API key provided"}
	}
	onDelta(agent.Delta{Text: "Hi"})
	return agent.Response{Message: agent.Message{Role: agent.Assistant, Text: "Hi"}}, nil
}

func keyTestApp(t *testing.T) (*App, *ui.Tester, *[]string) {
	a, tt := newTestApp(t)
	setupOneBot(a, "good")
	a.qa.keyInput = "bad"
	_ = a.qa.saveAIKey()
	a.qa.sync = true
	var calls []string
	a.qa.provider = func(s agent.Settings) agent.Provider {
		if len(s.APIKeys) > 0 || s.Model != "test-model" || s.Parameters != (agent.Parameters{}) {
			t.Errorf("a key is tested alone, with the model and no parameters: %+v", s)
		}
		return keyProbe{key: s.APIKey, calls: &calls}
	}
	a.openSettings(tabAI)
	tt.Frame()
	if err := tt.Click("供应商与连接"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	return a, tt, &calls
}

// Every key can be tested at once; each shows whether it answered.
func TestOneBotTestsAllKeys(t *testing.T) {
	a, tt, calls := keyTestApp(t)
	scrollIntoView(tt, "测试全部 Key", 1200, 760)
	if err := tt.Click("测试全部 Key"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(*calls) != 2 {
		t.Fatalf("tested %q, want both keys", *calls)
	}
	if r, _ := a.qa.keyTestOf("good"); r.busy || r.err != nil {
		t.Fatalf("good key: %+v", r)
	}
	if r, _ := a.qa.keyTestOf("bad"); r.err == nil {
		t.Fatal("the refused key must fail")
	}
	texts := strings.Join(tt.Texts(), "|")
	if !strings.Contains(texts, "可用 · ") || !strings.Contains(texts, "不可用") || !strings.Contains(texts, "Key 2 测试失败：") {
		t.Fatalf("results not shown: %s", texts)
	}
}

// One key can be tested alone, and a change of model leaves its result.
func TestOneBotTestsOneKey(t *testing.T) {
	a, tt, calls := keyTestApp(t)
	scrollIntoView(tt, "测试 Key 2", 1200, 760)
	if err := tt.Click("测试 Key 2"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(*calls) != 1 || (*calls)[0] != "bad" {
		t.Fatalf("tested %q, want only Key 2", *calls)
	}
	if _, ok := a.qa.keyTestOf("good"); ok {
		t.Fatal("Key 1 was not tested")
	}
	c := a.prefs.AI.Current()
	c.Models = append(c.Models, agent.ModelInfo{ID: "other", Enabled: true})
	c.Model = "other"
	if _, ok := a.qa.keyTestOf("bad"); ok {
		t.Fatal("a result must not outlive a change of model")
	}
}

func TestOneBotMediaKeyUsesOnlyImageEndpoint(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Header.Get("Authorization"))
		if r.Method != http.MethodPost || r.URL.Path != "/v1/images/generations" {
			http.Error(w, "only images", http.StatusForbidden)
			return
		}
		if calls[len(calls)-1] != "Bearer good" {
			http.Error(w, "invalid key", http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"data":[{"b64_json":"iVBORw0KGgo="}]}`)
	}))
	defer srv.Close()
	a, tt, _ := keyTestApp(t)
	conn := a.prefs.AI.Current()
	conn.BaseURL, conn.Protocol = srv.URL+"/v1", agent.Media
	tt.Frame()
	scrollIntoView(tt, "测试全部 Key 生图（可能计费）", 1200, 760)
	if err := tt.Click("测试全部 Key 生图（可能计费）"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	good, ok := a.qa.keyTestOf("good")
	bad, tested := a.qa.keyTestOf("bad")
	if strings.Join(calls, ",") != "Bearer good,Bearer bad" || !ok || good.err != nil || !tested || bad.err == nil {
		t.Fatalf("calls=%q good=%+v bad=%+v", calls, good, bad)
	}
}

// The reasoning effort is a select of named levels, the default first.
func TestOneBotReasoningSelect(t *testing.T) {
	a, tt, _ := keyTestApp(t)
	a.prefs.AI.Current().CurrentModel().Capabilities.Efforts = []string{"low", "high"}
	tt.Frame()
	if err := tt.Click("生成参数"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("服务默认"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("高"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
	if got := a.prefs.AI.Current().Parameters.Reasoning; got != "high" {
		t.Fatalf("reasoning = %q, want high", got)
	}
}

func TestOneBotKeyTestGuidesModelFirstAndVerifiesGeminiImageModel(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("x-goog-api-key") != "good-gemini" {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"code":400,"message":"API key not valid","status":"INVALID_ARGUMENT"}}`)
			return
		}
		if r.URL.Path == "/v1beta/models/gemini-3-pro-image" {
			fmt.Fprint(w, `{"name":"models/gemini-3-pro-image"}`)
			return
		}
		http.Error(w, "unexpected route", http.StatusNotFound)
	}))
	defer srv.Close()

	a, tt := newTestApp(t)
	a.qa.addAIConnection("google")
	conn := a.prefs.AI.Current()
	conn.BaseURL = srv.URL + "/v1beta"
	a.qa.sync = true
	a.qa.keyInput = "good-gemini"

	a.openSettings(tabAI)
	tt.Frame()
	if err := tt.Click("供应商与连接"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// Without any enabled model, settings guide the user to Models instead of
	// letting them run a failing key test.
	scrollIntoView(tt, "前往模型页", 1200, 760)
	if err := tt.Click("前往模型页"); err != nil {
		t.Fatalf("expected model-first guide button: %v; texts=%q", err, tt.Texts())
	}
	tt.Frame()
	if a.qa.settingsTab != 0 {
		t.Fatalf("settingsTab = %d, want 0 (Models)", a.qa.settingsTab)
	}
	if len(a.qa.keys) != 1 || a.qa.keys[0] != "good-gemini" {
		t.Fatalf("typed key was not saved before switching to Models: %v", a.qa.keys)
	}

	// Enable only a Gemini image model, add a second invalid key, and verify.
	conn.Models = []agent.ModelInfo{{
		ID:           "gemini-3-pro-image",
		Name:         "Nano Banana Pro",
		Enabled:      true,
		Capabilities: agent.Capabilities{Input: []string{"text", "image"}, Output: []string{"text", "image"}},
	}}
	conn.Model = "gemini-3-pro-image"
	a.qa.keyInput = "bad-gemini"
	if err := a.qa.saveAIKey(); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("供应商与连接"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	scrollIntoView(tt, "测试全部 Key", 1200, 760)
	if err := tt.Click("测试全部 Key"); err != nil {
		t.Fatalf("click test all keys: %v; texts=%q", err, tt.Texts())
	}
	tt.Frame()
	good, okGood := a.qa.keyTestOf("good-gemini")
	bad, okBad := a.qa.keyTestOf("bad-gemini")
	if !okGood || good.err != nil || good.mode != keyTestService {
		t.Fatalf("good Gemini image key failed: ok=%v res=%+v paths=%v", okGood, good, paths)
	}
	if !okBad || bad.err == nil {
		t.Fatalf("bad Gemini image key did not fail: ok=%v res=%+v", okBad, bad)
	}
	texts := strings.Join(tt.Texts(), "|")
	if !strings.Contains(texts, "密钥可用 · ") || !strings.Contains(texts, "API key not valid") {
		t.Fatalf("expected clear Gemini test result, got %s", texts)
	}
}
