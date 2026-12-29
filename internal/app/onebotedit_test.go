package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func TestOneBotFilePatchAllowsPartialReviewAndKeepsUnrelatedEdits(t *testing.T) {
	a, _ := newTestApp(t)
	setupOneBot(a, "key")
	editTestTask(t, a)
	a.doc.ed.Engine.ReplaceDocument(editor.ImportMarkdown("first\n\nkeep\n\nlast\n"))
	if err := a.doc.save(); err != nil {
		t.Fatal(err)
	}
	task, err := a.qa.captureOneBotTask("document")
	if err != nil {
		t.Fatal(err)
	}
	w, _ := agent.NewEditWorkspace(oneBotEditFiles(task), nil)
	patch := "*** Begin Patch\n*** Update File: " + a.doc.rel + "\n@@\n-first\n+FIRST\n@@\n-last\n+LAST\n*** End Patch"
	if err = w.Patch(patch); err != nil {
		t.Fatal(err)
	}
	// A separate paragraph can be changed after capture without invalidating
	// the two actual patch targets.
	keep := a.doc.ed.LeafAtIndex(1)
	a.doc.ed.ReplaceLiteral(keep.Start, keep.End, "manual")
	candidate, err := a.qa.prepareOneBotFileCandidate(task, agent.FileDraft{Changes: w.Changes()})
	if err != nil {
		t.Fatal(err)
	}
	if len(candidate.Changes) != 2 {
		t.Fatalf("review groups: %d", len(candidate.Changes))
	}
	task.Candidates = []*oneBotCandidate{candidate}
	if err = a.qa.applyOneBotCandidate(task, 0, 0); err != nil {
		t.Fatal(err)
	}
	if a.doc.ed.Doc.PlainText() != "FIRST\nmanual\nlast" {
		t.Fatal(a.doc.ed.Doc.PlainText())
	}
	if err = a.qa.applyOneBotCandidate(task, 0, 1); err != nil {
		t.Fatal(err)
	}
	if a.doc.ed.Doc.PlainText() != "FIRST\nmanual\nLAST" {
		t.Fatal(a.doc.ed.Doc.PlainText())
	}
	a.qa.revertOneBotCandidate(task, candidate)
	if a.doc.ed.Doc.PlainText() != "first\nmanual\nlast" {
		t.Fatal("task recovery lost unrelated edit", a.doc.ed.Doc.PlainText())
	}
}

func TestOneBotFollowUpKeepsEarlierDraftAndUsesNewWholeDocument(t *testing.T) {
	a, _ := newTestApp(t)
	setupOneBot(a, "key")
	editTestTask(t, a)
	task, err := a.qa.captureOneBotTask("document")
	if err != nil {
		t.Fatal(err)
	}
	draft := selectionFileDraft(task, strings.Replace(task.Targets[0].Markdown, "hello", "hi", 1))
	candidate, err := a.qa.prepareOneBotFileCandidate(task, draft)
	if err != nil {
		t.Fatal(err)
	}
	task.Candidates = []*oneBotCandidate{candidate}
	if err = a.qa.applyOneBotCandidate(task, 0, -1); err != nil {
		t.Fatal(err)
	}
	next, err := a.qa.continueOneBotTask(task)
	if err != nil {
		t.Fatal(err)
	}
	if len(next.Targets) != 1 || !next.Targets[0].Whole || !strings.Contains(next.Targets[0].Markdown, "hi world") || strings.Contains(task.Targets[0].Markdown, "hi world") {
		t.Fatal("follow-up did not preserve independent contexts")
	}
}

func TestOneBotFileToolAndCitationUseSameMarkdownLines(t *testing.T) {
	source := "---\ncustom: value\n---\n\n# Title\n- first\n- second\n\n**last**\n"
	d := editor.ImportMarkdown(source)
	page := pageOfDocument("note.md", d)
	if strings.Join(page.Lines, "\n")+"\n" != source {
		t.Fatal("citation view differs from file tool source")
	}
	span, ok := page.Locate(9)
	if !ok || span.Index >= len(d.Blocks) || d.Blocks[span.Index].Text() != "last" {
		t.Fatalf("citation points at wrong block: %+v", span)
	}
}

func TestOneBotContinueAfterNewFileEditsCreatedDocument(t *testing.T) {
	a, _ := newTestApp(t)
	setupOneBot(a, "key")
	task, err := a.qa.captureOneBotTask("new")
	if err != nil {
		t.Fatal(err)
	}
	task.NewPath = "Created.md"
	c, err := a.qa.prepareOneBotFileCandidate(task, agent.FileDraft{Changes: []agent.FileChange{{Path: task.NewPath, After: "created\n", Created: true}}})
	if err != nil {
		t.Fatal(err)
	}
	task.Candidates = []*oneBotCandidate{c}
	if err = a.qa.applyOneBotCandidate(task, 0, -1); err != nil {
		t.Fatal(err)
	}
	next, err := a.qa.continueOneBotTask(task)
	if err != nil {
		t.Fatal(err)
	}
	if next.Scope != "document" || next.NewPath != "" || len(next.Targets) != 1 || next.Targets[0].Path != "Created.md" {
		t.Fatalf("new file follow-up: %+v", next)
	}
}

func TestOneBotContinueAfterSectionEditKeepsSectionScope(t *testing.T) {
	a, _ := newTestApp(t)
	setupOneBot(a, "key")
	editTestTask(t, a)
	a.doc.ed.Engine.ReplaceDocument(editor.ImportMarkdown("# One\n\nold\n\n# Two\n\nkeep\n"))
	a.doc.ed.SetSelection(5, 5)
	task, err := a.qa.captureOneBotTask("section")
	if err != nil {
		t.Fatal(err)
	}
	c, err := a.qa.prepareOneBotFileCandidate(task, selectionFileDraft(task, strings.Replace(task.Targets[0].Markdown, "old", "new", 1)))
	if err != nil {
		t.Fatal(err)
	}
	task.Candidates = []*oneBotCandidate{c}
	if err = a.qa.applyOneBotCandidate(task, 0, -1); err != nil {
		t.Fatal(err)
	}
	next, err := a.qa.continueOneBotTask(task)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(next.Targets[0].Markdown, "new") || strings.Contains(next.Targets[0].Markdown, "keep") {
		t.Fatalf("section escaped: %+v", next.Targets)
	}
}

func TestOneBotClearedChatCannotApplyLateFileTools(t *testing.T) {
	fake := &scripted{}
	a, _ := qaApp(t, fake)
	editTestTask(t, a)
	a.prefs.AI.Direct = true
	args, _ := json.Marshal(map[string]string{"path": a.doc.rel, "oldString": "hello", "newString": "late"})
	fake.steps = []func(agent.Request) agent.Message{call("edit", string(args)), func(agent.Request) agent.Message { a.qa.clearQA(); return agent.Message{Text: "done"} }}
	a.qa.ask(a.state.ActiveSpace().ID, "请修改", nil)
	if a.doc.ed.Doc.PlainText() != "hello world\nkeep this" || len(a.qa.qaSession(a.state.ActiveSpace().ID).turns) != 0 {
		t.Fatal("cleared chat applied late result")
	}
}

func editTestTask(t *testing.T, a *App) *oneBotTask {
	t.Helper()
	d := a.doc
	d.ed.ReadOnly = false
	d.ed.Engine.ReplaceDocument(&model.Document{Format: "arcmd", Version: model.CurrentVersion, Blocks: []*model.Block{model.NewBlock("paragraph", "hello world"), model.NewBlock("paragraph", "keep this")}})
	if err := d.save(); err != nil {
		t.Fatal(err)
	}
	d.ed.SetSelection(0, 5)
	task, err := a.qa.captureOneBotTask("selection")
	if err != nil {
		t.Fatal(err)
	}
	return task
}

type oneBotProviderFunc func(context.Context, agent.Request, func(agent.Delta)) (agent.Response, error)

func (f oneBotProviderFunc) Complete(ctx context.Context, r agent.Request, d func(agent.Delta)) (agent.Response, error) {
	return f(ctx, r, d)
}

func TestOneBotGenerationDirectAndCandidates(t *testing.T) {
	for _, count := range []int{1, 3} {
		t.Run(string(rune('0'+count)), func(t *testing.T) {
			a, _ := newTestApp(t)
			setupOneBot(a, "key")
			task := editTestTask(t, a)
			task.Direct = true
			a.qa.sync = true
			a.qa.provider = func(agent.Settings) agent.Provider {
				return oneBotProviderFunc(func(ctx context.Context, r agent.Request, delta func(agent.Delta)) (agent.Response, error) {
					if len(r.Messages) == 1 {
						data, _ := json.Marshal(map[string]string{"path": task.Targets[0].Path, "oldString": "hello", "newString": "hi"})
						return agent.Response{Message: agent.Message{Calls: []agent.ToolCall{{ID: "edit", Name: "edit", Args: string(data)}}}, FinishReason: "tool_calls"}, nil
					}
					delta(agent.Delta{Text: "已准备修改"})
					return agent.Response{Message: agent.Message{Text: "已准备修改"}, FinishReason: "stop"}, nil
				})
			}
			a.qa.runOneBotEdit(task, "shorten", count, false)
			if task.Running || len(task.Candidates) != count || !task.Candidates[0].Complete {
				t.Fatalf("generation %+v", task)
			}
			want := "hello world\nkeep this"
			if count == 1 {
				want = "hi world\nkeep this"
			}
			if a.doc.ed.Doc.PlainText() != want {
				t.Fatal("incorrect automatic application")
			}
		})
	}
}

func TestOneBotReopenedDraftDoesNotGuessDuplicateBlock(t *testing.T) {
	a, _ := newTestApp(t)
	setupOneBot(a, "key")
	task := editTestTask(t, a)
	data, _ := json.Marshal(task)
	var loaded oneBotTask
	json.Unmarshal(data, &loaded)
	a.doc.ed.Engine.ReplaceDocument(&model.Document{Format: "arcmd", Version: model.CurrentVersion, Blocks: []*model.Block{model.NewBlock("paragraph", "hello world"), model.NewBlock("paragraph", "hello world")}})
	if _, err := a.qa.oneBotTargetDoc(&loaded, &loaded.Targets[0]); !errors.Is(err, model.ErrEditConflict) {
		t.Fatalf("ambiguous original matched: %v", err)
	}
}

func TestOneBotNewFileFailureDoesNotApplyOtherDocument(t *testing.T) {
	a, _ := newTestApp(t)
	setupOneBot(a, "key")
	task := editTestTask(t, a)
	task.NewPath = "taken.md"
	os.WriteFile(filepath.Join(root(a), "taken.md"), []byte("keep"), 0600)
	c, err := a.qa.prepareOneBotFileCandidate(task, agent.FileDraft{Changes: []agent.FileChange{{Path: task.Targets[0].Path, Before: task.Targets[0].Markdown, After: "hi"}, {Path: "taken.md", After: "new", Created: true}}})
	if err != nil {
		t.Fatal(err)
	}
	task.Candidates = []*oneBotCandidate{c}
	if err = a.qa.applyOneBotCandidate(task, 0, -1); err == nil || a.doc.ed.Doc.PlainText() != "hello world\nkeep this" {
		t.Fatal("known creation conflict applied another edit")
	}
}

func TestOneBotContinueUsesAppliedSelection(t *testing.T) {
	a, _ := newTestApp(t)
	setupOneBot(a, "key")
	task := editTestTask(t, a)
	candidate, err := a.qa.prepareOneBotFileCandidate(task, selectionFileDraft(task, "hello again"))
	if err != nil {
		t.Fatal(err)
	}
	task.Candidates = []*oneBotCandidate{candidate}
	if err = a.qa.applyOneBotCandidate(task, 0, -1); err != nil {
		t.Fatal(err)
	}
	next, err := a.qa.continueOneBotTask(task)
	if err != nil || len(next.Targets) != 1 || next.Targets[0].Target.Text != "hello again" || next.ID == task.ID {
		t.Fatalf("continuation: %+v %v", next, err)
	}
}

func TestOneBotChatPreparesDraftWithoutWriting(t *testing.T) {
	fake := &scripted{}
	a, _ := qaApp(t, fake)
	editTestTask(t, a)
	readArgs, _ := json.Marshal(map[string]any{"path": a.doc.rel, "offset": 1, "limit": 2000})
	editArgs, _ := json.Marshal(map[string]string{"path": a.doc.rel, "oldString": "hello", "newString": "changed"})
	fake.steps = []func(agent.Request) agent.Message{call("read", string(readArgs)), call("edit", string(editArgs)), reply("已准备修改，请审阅。")}
	before := a.doc.text()
	a.qa.ask(a.state.ActiveSpace().ID, "请修改第一段", nil)
	turn := a.qa.qaSession(a.state.ActiveSpace().ID).turns[0]
	if turn.edit == nil || a.doc.text() != before {
		t.Fatalf("chat did not prepare a safe draft: %+v", turn)
	}
	if err := a.qa.applyOneBotCandidate(turn.edit, 0, -1); err != nil {
		t.Fatal(err)
	}
	if a.doc.ed.Doc.PlainText() != "changed world\nkeep this" {
		t.Fatal("wrong edit result", a.doc.ed.Doc.PlainText())
	}
}

func TestOneBotReviewAppliesOnlyOnAcceptAndPersistsRecovery(t *testing.T) {
	a, _ := newTestApp(t)
	setupOneBot(a, "key")
	task := editTestTask(t, a)
	proposal := selectionFileDraft(task, "hi")
	candidate, err := a.qa.prepareOneBotFileCandidate(task, proposal)
	if err != nil {
		t.Fatal(err)
	}
	task.Candidates = []*oneBotCandidate{candidate}
	if a.doc.ed.Doc.PlainText() != "hello world\nkeep this" {
		t.Fatal("preview modified document")
	}
	if err = a.qa.applyOneBotCandidate(task, 0, -1); err != nil {
		t.Fatal(err)
	}
	if a.doc.ed.Doc.PlainText() != "hi world\nkeep this" || candidate.Changes[0].Status != "saved" {
		t.Fatalf("not applied/saved: %+v", candidate)
	}
	if _, err = os.Stat(filepath.Join(a.cfg.ConfigDir, "onebot", "tasks", task.ID+".json")); err != nil {
		t.Fatal("recovery record missing", err)
	}
	a.doc.ed.Undo()
	if a.doc.ed.Doc.PlainText() != "hello world\nkeep this" {
		t.Fatal("one undo did not restore original")
	}
}

func TestOneBotStaleSelectionAndDuplicateApplyDoNotOverwrite(t *testing.T) {
	a, _ := newTestApp(t)
	setupOneBot(a, "key")
	task := editTestTask(t, a)
	c, err := a.qa.prepareOneBotFileCandidate(task, selectionFileDraft(task, "hi"))
	if err != nil {
		t.Fatal(err)
	}
	task.Candidates = []*oneBotCandidate{c}
	a.doc.ed.ReplaceText(nil, "mine")
	if err = a.qa.applyOneBotCandidate(task, 0, -1); !errors.Is(err, model.ErrEditConflict) {
		t.Fatalf("stale target accepted: %v", err)
	}
}

func TestOneBotNewDocumentUsesExclusiveCreation(t *testing.T) {
	a, _ := newTestApp(t)
	setupOneBot(a, "key")
	task := editTestTask(t, a)
	task.NewPath = "Created.md"
	c, err := a.qa.prepareOneBotFileCandidate(task, agent.FileDraft{Changes: []agent.FileChange{{Path: "Created.md", After: "# Created\n\ntext", Created: true}}})
	if err != nil {
		t.Fatal(err)
	}
	task.Candidates = []*oneBotCandidate{c}
	if err = a.qa.applyOneBotCandidate(task, 0, -1); err != nil {
		t.Fatal(err)
	}
	if err = a.qa.applyOneBotCandidate(task, 0, -1); err == nil {
		t.Fatal("repeated application accepted")
	}
	raw, err := os.ReadFile(filepath.Join(root(a), "Created.md"))
	if err != nil || string(raw) != "# Created\n\ntext" {
		t.Fatalf("new document: %q %v", raw, err)
	}
}

func selectionFileDraft(task *oneBotTask, after string) agent.FileDraft {
	return agent.FileDraft{Changes: []agent.FileChange{{Path: task.Targets[0].Path, Before: task.Targets[0].Markdown, After: after}}}
}

// The selection bar's OneBot menu runs a preset on exactly the selected
// text: the instruction reaches the model and the edit lands in place.
func TestSelectionBarOneBotPresetEditsSelection(t *testing.T) {
	a, tt := newTestApp(t)
	setupOneBot(a, "key")
	a.prefs.AI.Direct = true
	a.qa.sync = true
	editTestTask(t, a)
	var prompt string
	a.qa.provider = func(agent.Settings) agent.Provider {
		return oneBotProviderFunc(func(ctx context.Context, r agent.Request, delta func(agent.Delta)) (agent.Response, error) {
			if len(r.Messages) == 1 {
				prompt = r.Messages[0].Text
				data, _ := json.Marshal(map[string]string{"path": a.doc.rel, "oldString": "hello", "newString": "hi"})
				return agent.Response{Message: agent.Message{Calls: []agent.ToolCall{{ID: "edit", Name: "edit", Args: string(data)}}}, FinishReason: "tool_calls"}, nil
			}
			return agent.Response{Message: agent.Message{Text: "done"}, FinishReason: "stop"}, nil
		})
	}
	a.qa.input = "unsent draft"
	a.doc.ed.RequestFocus = true
	tt.Frame()
	a.doc.ed.SetSelection(0, 5)
	tt.Frame()
	if err := tt.Click("OneBot 修改选区"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("润色"); err != nil {
		t.Fatal(err, tt.Menu())
	}
	tt.Frame()
	if !strings.Contains(prompt, "润色选中内容") {
		t.Fatalf("preset instruction missing from prompt: %q", prompt)
	}
	if got := a.doc.ed.Doc.PlainText(); got != "hi world\nkeep this" {
		t.Fatalf("selection edit: %q", got)
	}
	if !a.qa.open || a.qa.editScope != "selection" || a.qa.input != "unsent draft" {
		t.Fatalf("OneBot state: open=%v scope=%q input=%q", a.qa.open, a.qa.editScope, a.qa.input)
	}
}

// A model without tool calls only answers: there is no second model pass
// that turns its text into an edit, and the turn says why nothing changed.
func TestOneBotToolessModelOnlyAnswers(t *testing.T) {
	fake := &scripted{}
	a, tt := qaApp(t, fake)
	a.prefs.AI.Connections[0].Models[0].Capabilities.Tools = agent.Unsupported
	editTestTask(t, a)
	fake.steps = []func(agent.Request) agent.Message{reply("第一段改为：changed world")}
	spaceID := a.state.ActiveSpace().ID
	before := a.doc.text()
	a.qa.ask(spaceID, "请修改第一段", nil)
	turn := a.qa.qaSession(spaceID).turns[0]
	if turn.edit != nil || !turn.editUnavailable || !strings.Contains(fake.reqs[0].System, noToolEditSystem) {
		t.Fatalf("toolless turn: edit=%v unavailable=%v", turn.edit, turn.editUnavailable)
	}
	tt.SetSize(1280, 820)
	a.qa.toggleQA()
	tt.Frame()
	tt.Advance(slide)
	qaSettle(t, tt, turn)
	if !tt.HasText("当前模型不支持工具调用，不能直接修改文档") || tt.HasText("应用到文档") {
		t.Fatalf("texts: %q", tt.Texts())
	}
	if len(fake.reqs) != 1 || a.doc.text() != before {
		t.Fatal("a toolless answer reached the document")
	}
}

// A chat turn with writable documents may search past the plain question
// budget and still finish its edit instead of stopping with a progress list.
func TestOneBotChatEditOutlastsQuestionStepBudget(t *testing.T) {
	fake := &scripted{}
	a, _ := qaApp(t, fake)
	editTestTask(t, a)
	readArgs, _ := json.Marshal(map[string]any{"path": a.doc.rel, "offset": 1, "limit": 20})
	editArgs, _ := json.Marshal(map[string]string{"path": a.doc.rel, "oldString": "hello", "newString": "changed"})
	for i := 0; i < agent.DefaultMaxSteps+4; i++ {
		fake.steps = append(fake.steps, call("read", string(readArgs)))
	}
	fake.steps = append(fake.steps, call("edit", string(editArgs)), reply("已修改"))
	a.qa.ask(a.state.ActiveSpace().ID, "检查全文后修改第一段", nil)
	turn := a.qa.qaSession(a.state.ActiveSpace().ID).turns[0]
	if turn.err != nil || turn.edit == nil || len(turn.edit.Candidates) != 1 || len(turn.edit.Candidates[0].Changes) != 1 {
		t.Fatalf("long edit turn did not finish: err=%v edit=%+v", turn.err, turn.edit)
	}
}

// Applying a chat draft after switching to another article must still edit
// the original file: the draft is merged into its latest content by text,
// not bound to the document object or block IDs captured at the question.
func TestOneBotChatDraftAppliesAfterSwitchingArticles(t *testing.T) {
	fake := &scripted{}
	a, _ := qaApp(t, fake)
	editTestTask(t, a)
	rel := a.doc.rel
	if err := os.WriteFile(filepath.Join(root(a), "Other.md"), []byte("other\n"), 0600); err != nil {
		t.Fatal(err)
	}
	editArgs, _ := json.Marshal(map[string]string{"path": rel, "oldString": "hello", "newString": "changed"})
	fake.steps = []func(agent.Request) agent.Message{call("edit", string(editArgs)), reply("已准备修改")}
	a.qa.ask(a.state.ActiveSpace().ID, "请修改第一段", nil)
	turn := a.qa.qaSession(a.state.ActiveSpace().ID).turns[0]
	if turn.edit == nil {
		t.Fatalf("no draft: %+v", turn)
	}
	original := a.doc
	a.open("Other.md")
	a.retireClosedDocuments(original)
	if a.doc.rel != "Other.md" || !original.closed.Load() {
		t.Fatalf("switch did not retire the original document: %s %v", a.doc.rel, original.closed.Load())
	}
	if err := a.qa.applyOneBotCandidate(turn.edit, 0, -1); err != nil {
		t.Fatal(err)
	}
	disk, err := os.ReadFile(filepath.Join(root(a), rel))
	if err != nil || !strings.Contains(string(disk), "changed world") || !strings.Contains(string(disk), "keep this") {
		t.Fatalf("file not edited: %q %v", disk, err)
	}
	if a.doc.rel != "Other.md" {
		t.Fatal("apply navigated away from the current article")
	}
	if st := turn.edit.Candidates[0].Changes[0].Status; st != "saved" {
		t.Fatalf("status %q", st)
	}
	a.qa.revertOneBotCandidate(turn.edit, turn.edit.Candidates[0])
	disk, _ = os.ReadFile(filepath.Join(root(a), rel))
	if ch := turn.edit.Candidates[0].Changes[0]; ch.Status != "reverted" || !strings.Contains(string(disk), "hello world") || a.doc.rel != "Other.md" {
		t.Fatalf("revert in closed file: %q %q %q", ch.Status, ch.Error, disk)
	}
}

// A chat bound to the current file may edit other documents of its space,
// and the turn carries on when the user switches files meanwhile.
func TestOneBotBoundChatEditsOtherDocumentsInBackground(t *testing.T) {
	fake := &scripted{}
	a, _ := qaApp(t, fake)
	editTestTask(t, a)
	rel := a.doc.rel
	spaceID := a.state.ActiveSpace().ID
	if err := os.WriteFile(filepath.Join(root(a), "Other.md"), []byte("old entry\n"), 0600); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.qa.scopeSpace, a.qa.scopeDoc = spaceID, rel
	original := a.doc
	otherArgs, _ := json.Marshal(map[string]string{"path": "Other.md", "oldString": "old entry", "newString": "moved away"})
	selfArgs, _ := json.Marshal(map[string]string{"path": rel, "oldString": "hello", "newString": "changed"})
	fake.steps = []func(agent.Request) agent.Message{
		func(r agent.Request) agent.Message {
			a.open("Other.md")
			a.retireClosedDocuments(original)
			return call("edit", string(otherArgs))(r)
		},
		call("edit", string(selfArgs)),
		reply("已移动条目"),
	}
	a.qa.ask(spaceID, "把条目移出 Other.md", nil)
	turn := a.qa.qaSession(spaceID).turns[0]
	if turn.err != nil || turn.edit == nil || len(turn.edit.Candidates[0].Changes) != 2 {
		t.Fatalf("cross-document draft: err=%v edit=%+v steps=%d", turn.err, turn.edit, len(turn.steps))
	}
	if err := a.qa.applyOneBotCandidate(turn.edit, 0, -1); err != nil {
		t.Fatal(err)
	}
	other, _ := os.ReadFile(filepath.Join(root(a), "Other.md"))
	self, _ := os.ReadFile(filepath.Join(root(a), rel))
	if !strings.Contains(string(other), "moved away") || !strings.Contains(string(self), "changed world") {
		t.Fatalf("files: %q %q", other, self)
	}
}

// Whiteboard tools keep working on the board after the user leaves it; the
// board is saved and released when the turn ends.
func TestOneBotBoardToolsContinueAfterSwitching(t *testing.T) {
	fake := &scripted{}
	a, tt := qaApp(t, fake)
	raw, _ := whiteboard.NewScene().Encode()
	if err := vault.Write(root(a), "Plan.excalidraw", raw); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root(a), "Other.md"), []byte("other\n"), 0600); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Plan.excalidraw")
	for i := 0; i < 50 && (a.doc.board == nil || a.doc.boardLoading); i++ {
		tt.Frame()
		tt.Advance(20 * time.Millisecond)
	}
	board := a.doc
	if board.board == nil || board.ed.ReadOnly {
		t.Fatal("board not loaded")
	}
	args, _ := json.Marshal(map[string]string{"text": "后台卡片"})
	fake.steps = []func(agent.Request) agent.Message{
		func(r agent.Request) agent.Message {
			a.open("Other.md")
			a.retireClosedDocuments(board)
			return call("board_add_card", string(args))(r)
		},
		reply("已添加"),
	}
	a.qa.ask(a.state.ActiveSpace().ID, "添加一张卡片", nil)
	turn := a.qa.qaSession(a.state.ActiveSpace().ID).turns[0]
	if turn.err != nil || len(turn.steps) != 1 || turn.steps[0].failed {
		t.Fatalf("board tool failed after switching: %v %+v", turn.err, turn.steps)
	}
	disk, _ := os.ReadFile(filepath.Join(root(a), "Plan.excalidraw"))
	if !strings.Contains(string(disk), "后台卡片") || !board.closed.Load() || len(a.qa.working) != 0 {
		t.Fatalf("board not saved and released: closed=%v working=%d", board.closed.Load(), len(a.qa.working))
	}
}

// With no editable current document, as on the home page or a locked page,
// a chat still edits the space's documents, named by an absolute path too.
func TestOneBotChatEditsSpaceWithoutEditableDocument(t *testing.T) {
	fake := &scripted{}
	a, _ := qaApp(t, fake)
	full := filepath.Join(root(a), "writing", "Target.md")
	if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte("old entry\n"), 0600); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.doc.ed.ReadOnly = true
	a.doc = nil // the space home page shows no document
	args, _ := json.Marshal(map[string]string{"path": full, "oldString": "old entry", "newString": "moved here"})
	fake.steps = []func(agent.Request) agent.Message{call("edit", string(args)), reply("已迁移")}
	spaceID := a.state.ActiveSpace().ID
	a.qa.ask(spaceID, "迁移到 Target", nil)
	turn := a.qa.qaSession(spaceID).turns[0]
	if turn.err != nil || turn.edit == nil || len(turn.steps) != 1 || turn.steps[0].failed {
		t.Fatalf("no write access: err=%v edit=%v steps=%+v", turn.err, turn.edit, turn.steps)
	}
	if err := a.qa.applyOneBotCandidate(turn.edit, 0, -1); err != nil {
		t.Fatal(err)
	}
	if disk, _ := os.ReadFile(full); !strings.Contains(string(disk), "moved here") {
		t.Fatalf("not written: %q", disk)
	}
}

// Edits made before the step limit stay as a draft to review, never applied
// directly, instead of being lost.
func TestOneBotStepLimitKeepsDraftForReview(t *testing.T) {
	fake := &scripted{}
	a, _ := qaApp(t, fake)
	a.prefs.AI.Direct = true
	editTestTask(t, a)
	editArgs, _ := json.Marshal(map[string]string{"path": a.doc.rel, "oldString": "hello", "newString": "changed"})
	readArgs, _ := json.Marshal(map[string]any{"path": a.doc.rel, "offset": 1, "limit": 5})
	fake.steps = []func(agent.Request) agent.Message{call("edit", string(editArgs))}
	for i := 0; i < agent.EditMaxSteps; i++ {
		fake.steps = append(fake.steps, call("read", string(readArgs)))
	}
	fake.steps = append(fake.steps, reply("未完成"))
	before := a.doc.text()
	a.qa.ask(a.state.ActiveSpace().ID, "全部整理", nil)
	turn := a.qa.qaSession(a.state.ActiveSpace().ID).turns[0]
	if turn.err != nil || turn.edit == nil || turn.edit.Candidates[0].Changes[0].Status != "pending" || a.doc.text() != before {
		t.Fatalf("partial draft: err=%v edit=%+v", turn.err, turn.edit)
	}
}

// Mixing edits to the currently open document with batch file creation inside
// a not-yet-created nested folder succeeds even after switching spaces while
// OneBot worked.
func TestOneBotApplyMixedEditAndNestedCreatesAfterSpaceSwitch(t *testing.T) {
	fake := &scripted{}
	a, _ := qaApp(t, fake)
	a.open("Welcome.md")
	spaceA := a.state.ActiveSpace()
	spaceB := a.state.Add("Other", t.TempDir())

	editArgs, _ := json.Marshal(map[string]string{"path": "Welcome.md", "oldString": "Welcome", "newString": "Updated Welcome"})
	create1, _ := json.Marshal(map[string]string{"path": "02_ASSETS/项目排期管理/任务1.md", "content": "# 任务1\n"})
	create2, _ := json.Marshal(map[string]string{"path": "02_ASSETS/项目排期管理/任务2.md", "content": "# 任务2\n"})
	fake.steps = []func(agent.Request) agent.Message{
		func(r agent.Request) agent.Message {
			a.switchSpace(spaceB.ID)
			return call("edit", string(editArgs))(r)
		},
		call("write", string(create1)),
		call("write", string(create2)),
		reply("已完成全部修改"),
	}

	a.qa.ask(spaceA.ID, "更新当前文档并创建排期文件", nil)
	turn := a.qa.qaSession(spaceA.ID).turns[0]
	if turn.err != nil || turn.edit == nil {
		t.Fatalf("turn failed: err=%v edit=%v", turn.err, turn.edit)
	}
	if err := a.qa.applyOneBotCandidate(turn.edit, 0, -1); err != nil {
		t.Fatalf("apply failed after space switch: %v", err)
	}
	for _, rel := range []string{"02_ASSETS/项目排期管理/任务1.md", "02_ASSETS/项目排期管理/任务2.md"} {
		if _, err := os.Stat(filepath.Join(spaceA.Root, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("created file missing %s: %v", rel, err)
		}
	}
	welcomeDisk, err := os.ReadFile(filepath.Join(spaceA.Root, "Welcome.md"))
	if err != nil || !strings.Contains(string(welcomeDisk), "Updated Welcome") {
		t.Fatalf("open document edit not saved: %q %v", welcomeDisk, err)
	}
}

func TestOneBotRechecksConflictBeforeForce(t *testing.T) {
	a, _ := newTestApp(t)
	setupOneBot(a, "key")
	task := editTestTask(t, a)
	c, err := a.qa.prepareOneBotFileCandidate(task, selectionFileDraft(task, "hi"))
	if err != nil {
		t.Fatal(err)
	}
	task.Candidates = []*oneBotCandidate{c}
	a.doc.ed.ReplaceLiteral(0, 5, "mine")
	if err := a.qa.applyOneBotCandidate(task, 0, 0); !errors.Is(err, model.ErrEditConflict) || task.review == nil {
		t.Fatal("missing conflict", err)
	}
	a.doc.ed.ReplaceLiteral(0, 4, "newer")
	a.qa.resolveOneBotConflict(task, true)
	if task.review == nil || a.doc.ed.Doc.PlainText() != "newer world\nkeep this" {
		t.Fatal("stale choice overwrote newer text")
	}
	a.doc.ed.ReadOnly = true
	a.qa.resolveOneBotConflict(task, true)
	if task.review != nil || task.Error == "" || c.Changes[0].Status != "pending" || a.doc.ed.Doc.PlainText() != "newer world\nkeep this" {
		t.Fatal("force bypassed read-only state")
	}
}

func TestOneBotCombinesStoredTableChanges(t *testing.T) {
	a, _ := newTestApp(t)
	setupOneBot(a, "key")
	editTestTask(t, a)
	original := "# Dates\n\nNotes\n\n| Task | Start |\n| --- | --- |\n| A | June |\n| B | July |\n\nUnchanged\n\nFooter\n"
	a.doc.ed.Engine.ReplaceDocument(editor.ImportMarkdown(original))
	if err := a.doc.save(); err != nil {
		t.Fatal(err)
	}
	task, err := a.qa.captureOneBotTask("document")
	if err != nil {
		t.Fatal(err)
	}
	after := strings.NewReplacer("Dates", "New dates", "June", "May", "July", "June", "Footer", "End").Replace(original)
	c, err := a.qa.prepareOneBotFileCandidate(task, selectionFileDraft(task, after))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Changes) != 3 {
		t.Fatalf("expected three review rows, got %d", len(c.Changes))
	}
	// Older reviews lost the trailing delimiter on the last row in
	// unrelated exports. They are still applicable after an upgrade.
	for _, i := range []int{0, 2} {
		c.Changes[i].FileAfter = strings.Replace(c.Changes[i].FileAfter, "July |", "July ", 1)
	}
	task.Candidates = []*oneBotCandidate{c}
	if err := a.qa.persistOneBotTask(task); err != nil {
		t.Fatal(err)
	}
	task = a.qa.loadOneBotTaskByID(task.ID)
	if task == nil {
		t.Fatal("failed to restore task")
	}
	if err := a.qa.applyOneBotCandidate(task, 0, -1); err != nil {
		t.Fatal(err)
	}
	got := a.doc.text()
	if !strings.Contains(got, "New dates") || !strings.Contains(got, "May") || !strings.Contains(got, "End") {
		t.Fatal(got)
	}
	a.qa.revertOneBotCandidate(task, task.Candidates[0])
	if got := a.doc.text(); got != original {
		t.Fatalf("lost table formatting: %q", got)
	}
}

func TestOneBotResolveTextConflictKeepsOtherLines(t *testing.T) {
	for _, take := range []bool{false, true} {
		a, _ := newTestApp(t)
		setupOneBot(a, "key")
		task := editTestTask(t, a)
		ch := &oneBotChange{Path: "table.csv", Operation: model.EditOperation{Kind: "replace_file"}, FileBefore: "a\nb\nc\n", FileAfter: "a\nbot\nC\n", Status: "pending"}
		task.Candidates = []*oneBotCandidate{{Complete: true, Changes: []*oneBotChange{ch}}}
		current := "A\nmine\nc\n"
		if err := vault.Write(root(a), ch.Path, current); err != nil {
			t.Fatal(err)
		}
		if err := a.qa.applyOneBotCandidate(task, 0, -1); !errors.Is(err, model.ErrEditConflict) || task.review == nil {
			t.Fatal("plain text conflict", err)
		}
		a.qa.resolveOneBotConflict(task, take)
		want := "A\nmine\nC\n"
		if take {
			want = "A\nbot\nC\n"
		}
		read := func() string {
			data, err := os.ReadFile(filepath.Join(root(a), ch.Path))
			if err != nil {
				t.Fatal(err)
			}
			return string(data)
		}
		if read() != want || ch.Status != "saved" {
			t.Fatalf("resolution %v: %q %s", take, read(), task.Error)
		}
		a.qa.revertOneBotCandidate(task, task.Candidates[0])
		if read() != current {
			t.Fatalf("reverted to stale snapshot: %q", read())
		}
	}
}

func TestOneBotDirectConflictsAreReviewedPerFile(t *testing.T) {
	fake := &scripted{}
	a, _ := qaApp(t, fake)
	a.prefs.AI.Direct = true
	editTestTask(t, a)
	if err := vault.Write(root(a), "plan.csv", "before\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	fake.steps = []func(agent.Request) agent.Message{
		call("edit", toolArgs(map[string]string{"path": a.doc.rel, "oldString": "hello", "newString": "hi"})),
		call("edit", toolArgs(map[string]string{"path": "plan.csv", "oldString": "before", "newString": "after"})),
		func(req agent.Request) agent.Message {
			a.doc.ed.ReplaceLiteral(0, 5, "mine")
			if err := vault.Write(root(a), "plan.csv", "local\n"); err != nil {
				t.Fatal(err)
			}
			return reply("已准备修改")(req)
		},
	}
	id := a.state.ActiveSpace().ID
	a.qa.ask(id, "修改两份文件", nil)
	turn := a.qa.qaSession(id).turns[0]
	task := turn.edit
	if turn.err != nil || task == nil || task.review == nil || task.review.conflict.path != a.doc.rel {
		t.Fatalf("direct apply failed to open the first conflict: %v", turn.err)
	}
	a.qa.resolveOneBotConflict(task, true)
	if task.review == nil || task.review.conflict.path != "plan.csv" || a.doc.ed.Doc.PlainText() != "mine world\nkeep this" {
		t.Fatal("second file was not checked before the first write", task.Error)
	}
	a.qa.resolveOneBotConflict(task, false)
	if turn.err != nil || task.Error != "" || task.review != nil || a.doc.ed.Doc.PlainText() != "hi world\nkeep this" {
		t.Fatal("resolution failed", turn.err, task.Error)
	}
	if got, err := os.ReadFile(filepath.Join(root(a), "plan.csv")); err != nil || string(got) != "local\n" {
		t.Fatalf("second file overwritten: %q %v", got, err)
	}
}
