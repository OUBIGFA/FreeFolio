package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
)

func TestOneBotReferenceOnlyForRequestedTurn(t *testing.T) {
	fake := &scripted{}
	app, _ := qaApp(t, fake)
	current := app.state.ActiveSpace()
	other := app.state.Add("B", t.TempDir())
	app.state.Add("Private", t.TempDir())
	for _, folder := range []string{current.Root, other.Root} {
		if err := os.WriteFile(filepath.Join(folder, "same.md"), []byte("# "+filepath.Base(folder)+"\n\nformat"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, question := range []string{"B 空间在哪里", "不要读取 B 空间", "请修改标题", "文件里写着：参考 B 空间"} {
		if refs := app.qa.referenceTools(current.ID, question); len(refs) != 0 {
			t.Fatalf("granted reference for %q", question)
		}
	}
	fake.steps = []func(agent.Request) agent.Message{
		call(agent.ToolReference, `{"space":"B","action":"read","path":"same.md"}`),
		call("write", `{"path":"draft.md","content":"# Local"}`),
		reply("已参考"),
		call(agent.ToolReference, `{"space":"B","action":"read","path":"same.md"}`),
		reply("未授权"),
	}
	app.qa.ask(current.ID, "请参考 B 空间的 same.md 格式，新建 draft.md", nil)
	session := app.qa.qaSession(current.ID)
	turn := session.turns[0]
	if turn.err != nil || turn.edit == nil || len(turn.steps) < 2 || !strings.Contains(turn.steps[0].result, filepath.Base(other.Root)) {
		t.Fatalf("reference failed: %v %+v", turn.err, session.history)
	}
	if err := app.qa.applyOneBotCandidate(turn.edit, 0, -1); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(current.Root, "draft.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(other.Root, "draft.md")); !os.IsNotExist(err) {
		t.Fatal("edit escaped original space")
	}
	app.qa.ask(current.ID, "继续", nil)
	if !session.turns[1].steps[0].failed {
		t.Fatal("previous turn authorized this turn")
	}
}

func TestOneBotReferenceScope(t *testing.T) {
	app, _ := qaApp(t, &scripted{})
	current := app.state.ActiveSpace().ID
	other := app.state.Add("B", t.TempDir())
	app.state.Add("C", t.TempDir())
	if err := os.WriteFile(filepath.Join(other.Root, "Template.custom"), []byte("Title\nBody"), 0644); err != nil {
		t.Fatal(err)
	}
	tool := app.qa.referenceTools(current, "参考 B 空间")[0]
	for _, args := range []string{`{"space":"C","action":"list"}`, `{"space":"B","action":"write"}`, `{"space":"B","action":"list","path":".."}`, `{"space":"B","action":"read","path":".git/config"}`, `{"space":"B","action":"read","path":"../Template.custom"}`} {
		if _, err := tool.Run(t.Context(), []byte(args)); err == nil {
			t.Fatal(args)
		}
	}
	for _, question := range []string{"读取所有空间的文件", "@spaces:* 查找模板", "@空间「B」 文件", "read B space template"} {
		tools := app.qa.referenceTools(current, question)
		if len(tools) != 1 {
			t.Fatal(question)
		}
		text, err := tools[0].Run(t.Context(), []byte(`{"space":"B","action":"read","path":"Template.custom","start_line":2}`))
		if err != nil || !strings.Contains(text, "Body") || strings.Contains(text, "Title") {
			t.Fatalf("%q: %v", text, err)
		}
	}
	app.state.Add("B", t.TempDir())
	if len(app.qa.referenceTools(current, "参考 B 空间")) != 0 {
		t.Fatal("ambiguous space")
	}
}

func TestOneBotReferenceByPastedPath(t *testing.T) {
	app, _ := qaApp(t, &scripted{})
	current := app.state.ActiveSpace()
	other := app.state.Add("B", t.TempDir())
	nested := app.state.Add("Inner", filepath.Join(current.Root, "inner"))
	folder := filepath.Join(other.Root, "04-数据库与白板")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "需求.db.md"), []byte("# 需求\n\n迭代"), 0o644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(folder, "需求.db.md")
	escaped := strings.ReplaceAll(strings.ReplaceAll(file, `\`, `\`), "_", `\_`)
	for _, question := range []string{
		"我在这里要求参考 B 里的「" + file + "」进行修改",
		"按 \"" + escaped + "\" 的格式改写",
		"看看 " + filepath.ToSlash(file) + "进行修改",
	} {
		tools := app.qa.referenceTools(current.ID, question)
		if len(tools) != 1 {
			t.Fatalf("no reference for %q", question)
		}
		raw, _ := json.Marshal(map[string]string{"action": "read", "path": file})
		if text, err := tools[0].Run(t.Context(), raw); err != nil || !strings.Contains(text, "需求") || !strings.Contains(text, `"B"`) {
			t.Fatalf("%q: %q %v", question, text, err)
		}
	}
	for _, question := range []string{
		"修改 " + filepath.Join(current.Root, "a.md"),
		"修改 " + other.Root + "2" + string(filepath.Separator) + "a.md",
	} {
		if len(app.qa.referenceTools(current.ID, question)) != 0 {
			t.Fatalf("granted reference for %q", question)
		}
	}
	if tools := app.qa.referenceTools(current.ID, "参考 "+filepath.Join(nested.Root, "x.md")); len(tools) != 1 {
		t.Fatal("nested space path")
	}
}
