package app

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
)

func TestOneBotAssistantSelectionReachesRequest(t *testing.T) {
	provider := &scripted{steps: []func(agent.Request) agent.Message{reply("done"), reply("No edits needed"), reply("ok")}}
	a, tt := qaApp(t, provider)
	if err := json.Unmarshal([]byte(`{"assistants":[{"id":"proof","name":"校对员","prompt":"Keep the author's voice","avatar":"builtin:pen"}]}`), &a.prefs.AI); err != nil {
		t.Fatal(err)
	}
	a.qa.open = true
	a.qa.shown = 440
	settle(tt)
	selectAssistant := func(name string) {
		t.Helper()
		if err := tt.Click("选择助手"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
		settle(tt)
	}
	selectAssistant("校对员")
	if len(provider.reqs) != 0 {
		t.Fatal("choosing an assistant sent a request")
	}
	id := a.state.ActiveSpace().ID
	a.qa.ask(id, "Check this", nil)
	if len(provider.reqs) != 1 || !strings.Contains(provider.reqs[0].System, "Keep the author's voice") || len(provider.reqs[0].Tools) == 0 {
		t.Fatal("assistant prompt or standard tools missing")
	}
	s := a.qa.qaSession(id)
	a.qa.openOneBotConversation(id, s.id)
	s = a.qa.qaSession(id)
	if s.assistantID != "proof" || len(s.turns) != 1 || s.turns[0].assistant == nil || s.turns[0].assistant.Name != "校对员" {
		t.Fatal("history lost the assistant")
	}
	task, err := a.qa.captureOneBotTask("document")
	if err != nil {
		t.Fatal(err)
	}
	a.qa.runOneBotEdit(task, "Review this", 1, false)
	if len(provider.reqs) != 2 || !strings.Contains(provider.reqs[1].System, agent.EditSystem) || !strings.Contains(provider.reqs[1].System, "Keep the author's voice") {
		t.Fatal("edit did not use both role and review instructions")
	}
	for _, req := range provider.reqs {
		if !slices.ContainsFunc(req.Tools, func(s agent.ToolSpec) bool { return s.Name == "web_fetch" }) {
			t.Fatal("public web reader missing from chat or edit request")
		}
	}
	selectAssistant("默认助手")
	a.qa.ask(id, "Continue", nil)
	if len(provider.reqs) != 3 || strings.Contains(provider.reqs[2].System, "Keep the author's voice") {
		t.Fatal("custom prompt survived return to the default assistant")
	}
	selectAssistant("管理助手")
	if a.settingsTab != tabAI || !tt.HasText("添加助手") {
		t.Fatal("chat menu did not open assistant management")
	}
}

func TestAssistantSettingsPersistLocalAndURLAvatars(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(func(c *ui.Context) { ui.Column(c).Fill().Padding(16).Children(func() { a.qa.assistantSettings(c) }) }, 640, 560)
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	enter := func(label, text string) { t.Helper(); click(label); tt.Key(ui.Cmd, ui.KeyA); tt.Type(text); tt.Frame() }
	click("添加助手")
	enter("助手名称", "Proofreader")
	enter("助手提示词", "Review the wording")
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 200, G: 80, B: 40, A: 255})
		}
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, img); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "portrait.png")
	if err := os.WriteFile(src, encoded.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	a.pickFiles = func(done func([]string)) { done([]string{src}) }
	click("本地图片")
	click("保存助手")
	stored, err := a.prefStore.Load()
	if err != nil || len(stored.AI.Assistants) != 1 {
		t.Fatal("profile was not saved", err)
	}
	p := stored.AI.Assistants[0]
	if !strings.HasPrefix(p.Avatar, "local:") || p.Name != "Proofreader" || p.Prompt != "Review the wording" {
		t.Fatal("stored profile", p)
	}
	if err := os.Rename(src, src+".moved"); err != nil {
		t.Fatal(err)
	}
	a.spaceIcons = nil
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleImage, p.Name); !ok {
		t.Fatal("local portrait lost with source moved")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(encoded.Bytes())
	}))
	defer server.Close()
	posts := make(chan func(), 2)
	a.runAsync = func(fn func()) { posts <- fn }
	a.search.async = true
	click("编辑助手 Proofreader")
	click("图片网址")
	enter("头像网址", server.URL+"/portrait.png")
	click("保存助手")
	select {
	case apply := <-posts:
		apply()
	case <-time.After(5 * time.Second):
		t.Fatal("URL avatar did not load")
	}
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleImage, p.Name); !ok {
		t.Fatal("downloaded portrait not displayed")
	}
	stored, err = a.prefStore.Load()
	if err != nil || len(stored.AI.Assistants) != 1 || stored.AI.Assistants[0].ID != p.ID || stored.AI.Assistants[0].Avatar != server.URL+"/portrait.png" {
		t.Fatal("edited profile", err)
	}
	click("编辑助手 Proofreader")
	if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
		writePNG(t, filepath.Join(dir, "assistant-settings.png"), tt.Image())
	}
	click("删除助手")
	stored, err = a.prefStore.Load()
	if err != nil || len(stored.AI.Assistants) != 0 {
		t.Fatal("profile deletion", err)
	}
}

func TestAssistantPromptResizesInBothDirections(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(func(c *ui.Context) { ui.Column(c).Fill().Padding(16).Children(func() { a.qa.assistantSettings(c) }) }, 800, 700)
	tt.Frame()
	if err := tt.Click("添加助手"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	before, ok := tt.Find("助手提示词")
	if !ok || before.H < 160 {
		t.Fatalf("initial prompt box %+v", before)
	}
	handle, ok := tt.Find("调整提示词输入框大小")
	if !ok {
		t.Fatal("missing resize handle")
	}
	a.qa.assistantDraft.Prompt = "Keep this draft"
	x, y := handle.X+handle.W/2, handle.Y+handle.H/2
	tt.Press(x, y)
	tt.Move(x-96, y+64)
	tt.Frame()
	tt.Release(x-96, y+64)
	tt.Frame()
	tt.Frame()
	after, _ := tt.Find("助手提示词")
	if after.W > before.W-80 || after.H < before.H+50 || a.qa.assistantDraft.Prompt != "Keep this draft" {
		t.Fatalf("drag from %+v to %+v", before, after)
	}
	if err := tt.Click("调整提示词输入框大小"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	reset, _ := tt.Find("助手提示词")
	if reset.W != before.W || reset.H != before.H {
		t.Fatalf("reset to %+v", reset)
	}
}
