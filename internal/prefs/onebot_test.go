package prefs

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
)

func TestOneBotConnectionsPersistIndependently(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "prefs.json")}
	p := &Prefs{AI: AI{Active: "two", Connections: []AIConnection{
		{ID: "one", Name: "Office", BaseURL: "https://one.example/v1", Protocol: agent.Chat, Model: "a", Models: []agent.ModelInfo{{ID: "a", Enabled: true}, {ID: "b"}}},
		{ID: "two", Name: "Local", BaseURL: "http://localhost:11434", Protocol: agent.Ollama, Model: "local", Models: []agent.ModelInfo{{ID: "local", Enabled: true}}},
	}}}
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	loaded, err := s.Load()
	if err != nil || loaded.AI.Current() == nil || loaded.AI.Current().ID != "two" || len(loaded.AI.Connections[0].Models) != 2 || loaded.AI.Connections[0].Models[1].Enabled {
		t.Fatalf("connections changed: %+v %v", loaded, err)
	}
}

func TestOneBotStartsFreshWithoutLegacyAI(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "prefs.json")}
	if err := os.WriteFile(s.Path, []byte(`{"version":6,"fontSize":19,"ai":{"provider":"openai","model":"legacy","baseURL":"https://old.example"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := s.Load()
	if err != nil || p.FontSize != 19 || len(p.AI.Connections) != 0 {
		t.Fatalf("fresh AI: %+v %v", p, err)
	}
}

func TestOneBotRejectsDuplicateConnectionIdentity(t *testing.T) {
	p := &Prefs{AI: AI{Connections: []AIConnection{{ID: "same"}, {ID: "same"}}}}
	if err := (Store{Path: filepath.Join(t.TempDir(), "prefs.json")}).Save(p); err == nil {
		t.Fatal("duplicate credential identities accepted")
	}
}

func TestOneBotSizesMigrateAndPersist(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "prefs.json")}
	if err := os.WriteFile(s.Path, []byte(`{"version":7,"fontSize":19,"ai":{"active":"a","connections":[{"id":"a","name":"Local","protocol":"ollama","baseURL":"http://localhost:11434"}]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := s.Load()
	if err != nil || p.Version != CurrentVersion || p.OneBotWidth != 0 || p.OneBotModelListWidth != 0 || p.OneBotModelListHeight != 0 || p.FontSize != 19 || p.AI.Current() == nil {
		t.Fatalf("migration %+v %v", p, err)
	}
	p.OneBotWidth = 560
	p.OneBotComposerHeight = 144
	p.OneBotModelListWidth, p.OneBotModelListHeight = 480, 520
	if err = s.Save(p); err != nil {
		t.Fatal(err)
	}
	q, err := s.Load()
	if err != nil || q.OneBotWidth != 560 || q.OneBotComposerHeight != 144 || q.OneBotModelListWidth != 480 || q.OneBotModelListHeight != 520 || q.AI.Current().ID != "a" {
		t.Fatalf("round trip %+v %v", q, err)
	}
}

func TestOneBotComposerHeightMigratesAndPersists(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "prefs.json")}
	if err := os.WriteFile(s.Path, []byte(`{"version":52,"fontSize":18}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := s.Load()
	if err != nil || p.Version != CurrentVersion || p.OneBotComposerHeight != 0 || p.FontSize != 18 {
		t.Fatalf("v52 migration: %+v err=%v", p, err)
	}
	p.OneBotComposerHeight = 176
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load()
	if err != nil || got.OneBotComposerHeight != 176 {
		t.Fatalf("round trip: %+v err=%v", got, err)
	}
}

func TestWhiteboardAIModelsMigrateAndPersist(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "prefs.json")}
	if err := os.WriteFile(s.Path, []byte(`{"version":14,"fontSize":18}`), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := s.Load()
	if err != nil || p.Version != CurrentVersion || p.FontSize != 18 || p.AI.Whiteboard != nil {
		t.Fatalf("%+v %v", p, err)
	}
	p.AI.Whiteboard = map[string]AIModelRef{"image": {Connection: "c", Model: "gpt-image-1"}}
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	p, err = s.Load()
	if err != nil || p.AI.Whiteboard["image"].Model != "gpt-image-1" {
		t.Fatalf("%+v %v", p.AI, err)
	}
}

func TestOneBotRenamePreferencesMigrateAndPersist(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "prefs.json")}
	if err := os.WriteFile(s.Path, []byte(`{"version":37,"fontSize":18}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := s.Load()
	if err != nil || p.Version != CurrentVersion || !p.AI.AutoRename() || p.AI.RenameModel != nil {
		t.Fatalf("v37 migration: %+v err=%v", p, err)
	}
	p.AI.NoAutoRename = true
	p.AI.RenameModel = &AIModelRef{Connection: "fast", Model: "gpt-4o-mini"}
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load()
	if err != nil || got.AI.AutoRename() || got.AI.RenameModel == nil || got.AI.RenameModel.Connection != "fast" || got.AI.RenameModel.Model != "gpt-4o-mini" {
		t.Fatalf("round trip: %+v err=%v", got.AI, err)
	}
}

func TestOneBotAutoCompactMigratesAndPersists(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "prefs.json")}
	if err := os.WriteFile(s.Path, []byte(`{"version":38,"fontSize":18}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := s.Load()
	if err != nil || p.Version != CurrentVersion || p.AI.AutoCompact {
		t.Fatalf("v38 migration: %+v err=%v", p, err)
	}
	p.AI.AutoCompact = true
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load()
	if err != nil || !got.AI.AutoCompact {
		t.Fatalf("autoCompact round trip: %+v err=%v", got.AI, err)
	}
}

// A gateway's image and video models use its media protocol, its other
// models its own protocol, and the choice persists.
func TestConnectionMediaProtocolRoutesByModel(t *testing.T) {
	c := AIConnection{ID: "gw", Protocol: agent.Chat, MediaProtocol: agent.Media, Models: []agent.ModelInfo{
		{ID: "gpt-4.1", Enabled: true},
		{ID: "gpt-image-1", Enabled: true},
		{ID: "flux-dev", Enabled: true, Capabilities: agent.Capabilities{Output: []string{"image"}}},
	}}
	if c.ProtocolFor("gpt-4.1") != agent.Chat || c.ProtocolFor("gpt-image-1") != agent.Media || c.ProtocolFor("flux-dev") != agent.Media {
		t.Fatal("models not routed by kind")
	}
	if c.GenerationOnly("gpt-4.1") || !c.GenerationOnly("gpt-image-1") {
		t.Fatal("conversation menus would list the wrong models")
	}
	c.MediaProtocol = ""
	if c.ProtocolFor("gpt-image-1") != agent.Chat {
		t.Fatal("empty media protocol must keep the connection protocol")
	}
	c.Protocol, c.MediaProtocol = agent.Anthropic, agent.Media
	if c.ProtocolFor("gpt-image-1") != agent.Anthropic {
		t.Fatal("an incompatible media protocol must be ignored")
	}
	s := Store{Path: filepath.Join(t.TempDir(), "prefs.json")}
	p := &Prefs{AI: AI{Active: "gw", Connections: []AIConnection{{ID: "gw", Name: "Gateway", Protocol: agent.Chat, MediaProtocol: agent.Media}}}}
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	loaded, err := s.Load()
	if err != nil || loaded.AI.Connections[0].MediaProtocol != agent.Media {
		t.Fatalf("media protocol not kept: %v", err)
	}
}

func TestUseDefaultModel(t *testing.T) {
	a := AI{Active: "b", Connections: []AIConnection{
		{ID: "a", Protocol: agent.Chat, Model: "x", Models: []agent.ModelInfo{{ID: "x", Enabled: true}, {ID: "y", Enabled: true}}},
		{ID: "b", Protocol: agent.Chat, Model: "z", Models: []agent.ModelInfo{{ID: "z", Enabled: true}}},
	}}
	if changed, _ := a.UseDefaultModel(); changed {
		t.Fatal("no default changed the model")
	}
	a.DefaultModel = &AIModelRef{Connection: "a", Model: "y"}
	if changed, conn := a.UseDefaultModel(); !changed || !conn || a.Active != "a" || a.Current().Model != "y" {
		t.Fatalf("default not selected: %+v", a)
	}
	a.DefaultModel = &AIModelRef{Connection: "a", Model: "gone"}
	if changed, _ := a.UseDefaultModel(); changed || a.Current().Model != "y" {
		t.Fatal("missing default changed the model")
	}
}

func TestOneBotOpenMigratesAndPersists(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "prefs.json")}
	if err := os.WriteFile(s.Path, []byte(`{"version":48,"oneBotLeft":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := s.Load()
	if err != nil || p.Version != CurrentVersion || p.OneBotOpen || !p.OneBotLeft {
		t.Fatalf("v48 migration: %+v err=%v", p, err)
	}
	p.OneBotOpen = true
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load()
	if err != nil || !got.OneBotOpen {
		t.Fatalf("oneBotOpen true round trip: %+v err=%v", got, err)
	}
	got.OneBotOpen = false
	if err := s.Save(got); err != nil {
		t.Fatal(err)
	}
	got, err = s.Load()
	if err != nil || got.OneBotOpen {
		t.Fatalf("oneBotOpen false round trip: %+v err=%v", got, err)
	}
}
