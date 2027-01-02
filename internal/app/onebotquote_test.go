package app

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func TestOneBotBoardSelectionAddsTextAndPicture(t *testing.T) {
	model := &scripted{steps: []func(agent.Request) agent.Message{reply("收到")}}
	a, tt := qaApp(t, model)
	tt.SetSize(1320, 820)
	a.newWhiteboard("")
	tt.Frame()
	d := a.doc
	b := d.board
	text := whiteboard.NewAINode(whiteboard.AIPrompt, 30, 40)
	node := whiteboard.AINodeOf(text)
	node.Instruction = "雨后的街道\n保留湿润的反光"
	node.Outputs = []whiteboard.AIOutput{{Kind: "text", Text: "old prompt"}}
	if err := whiteboard.SetAINode(text, node); err != nil {
		t.Fatal(err)
	}
	_, data := pngFile(t, "sample.png")
	pic := whiteboard.NewAINode(whiteboard.AIImageInput, 500, 40)
	pic.FileID = "photo"
	url := "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
	b.Scene.Files[pic.FileID] = &whiteboard.FileData{ID: pic.FileID, MIMEType: "image/png", DataURL: url}
	b.Scene.Elements = append(b.Scene.Elements, text, pic)
	b.Selected = map[string]bool{text.ID: true, pic.ID: true}
	a.qa.input = "帮我润色"
	tt.Frame()
	rect, ok := tt.Find("手绘白板")
	if !ok {
		t.Fatal("missing board")
	}
	tt.RightClickAt(rect.X+rect.W-70, rect.Y+rect.H-100)
	if err := tt.ChooseMenuItem("添加到 OneBot"); err != nil {
		t.Fatal(err, tt.Menu())
	}
	settle(tt)
	if !a.qa.open || len(a.qa.quotes) != 1 || len(a.qa.attachments) != 1 || a.qa.input != "帮我润色" || len(model.reqs) != 0 {
		t.Fatalf("draft: open=%v quotes=%v images=%d input=%q requests=%d", a.qa.open, a.qa.quotes, len(a.qa.attachments), a.qa.input, len(model.reqs))
	}
	if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
		savePNG(t, filepath.Join(dir, "board-onebot.png"), tt)
	}
	if _, ok := tt.Find("添加到 OneBot"); ok {
		t.Fatal("the selection added another control to the composer")
	}
	rect, _ = tt.Find("手绘白板")
	tt.RightClickAt(rect.X+rect.W-70, rect.Y+rect.H-100)
	if err := tt.ChooseMenuItem("添加到 OneBot"); err != nil {
		t.Fatal(err, tt.Menu())
	}
	settle(tt)
	if len(a.qa.quotes) != 1 || len(a.qa.attachments) != 1 {
		t.Fatal("repeated selection duplicated the references")
	}
	q, item := a.qa.quotes[0], a.qa.attachments[0]
	if q.Text != node.Instruction || q.Path != d.rel || q.Block != text.ID || item.Part.Data != url || item.Thumb == nil || item.Editable {
		t.Fatalf("wrong references: %+v, %+v", q, item.badge())
	}
	b.Selected = nil
	tt.Frame()
	if err := tt.Click("引用：雨后的街道 保留湿润的反光"); err != nil || !b.Selected[text.ID] {
		t.Fatalf("reveal quote: %v %v", err, b.Selected)
	}
	b.Selected = nil
	a.qa.askQA()
	settle(tt)
	if len(model.reqs) != 1 || len(a.qa.quotes)+len(a.qa.attachments) != 0 {
		t.Fatalf("requests %d or uncleared references", len(model.reqs))
	}
	msgs := model.reqs[0].Messages
	user := msgs[len(msgs)-1]
	if !strings.Contains(user.Text, node.Instruction) || !strings.Contains(user.Text, text.ID) ||
		strings.Contains(user.Text, "old prompt") || !strings.Contains(user.Text, "帮我润色") ||
		len(user.Parts) != 1 || user.Parts[0].Type != "image" || user.Parts[0].Data != url {
		t.Fatalf("sent text %q parts %d", user.Text, len(user.Parts))
	}
}

func TestOneBotBoardSelectionKeepsComposerStill(t *testing.T) {
	a, tt := qaApp(t, nil)
	tt.SetSize(1320, 820)
	a.prefs.OneBotPosition = "left"
	a.qa.open = true
	a.newWhiteboard("")
	b := a.doc.board
	pic := whiteboard.NewAINode(whiteboard.AIImageInput, 30, 40)
	text := whiteboard.NewElement(whiteboard.KindText, 420, 50, 100, 36)
	text.Text, text.OriginalText = "参考图", "参考图"
	b.Scene.Elements = append(b.Scene.Elements, pic, text)
	a.qa.input = "未发送"
	settle(tt)
	grip, found := tt.Find("调整输入框高度")
	field, ok := tt.Find("问题")
	if !found || !ok {
		t.Fatal("missing composer")
	}
	for _, selected := range []map[string]bool{{pic.ID: true}, nil, {text.ID: true}, {pic.ID: true, text.ID: true}, nil} {
		b.Selected = selected
		tt.Frame()
		now, _ := tt.Find("调整输入框高度")
		input, _ := tt.Find("问题")
		if now != grip || input != field {
			t.Fatalf("selection %v moved the composer: grip %+v -> %+v, input %+v -> %+v", selected, grip, now, field, input)
		}
		if _, ok := tt.Find("添加到 OneBot"); ok || a.qa.input != "未发送" || len(a.qa.quotes)+len(a.qa.attachments) != 0 {
			t.Fatal("selection changed the draft or displayed an automatic reference")
		}
	}
}

func TestOneBotBoardImagesRespectDraftAndCapacity(t *testing.T) {
	a, _ := qaApp(t, nil)
	a.newWhiteboard("")
	d := a.doc
	_, data := pngFile(t, "photo.png")
	pic := editor.BoardReference{ID: "photo", ReadImage: func() (editor.BoardExportImage, error) {
		return editor.BoardExportImage{Name: "photo.png", Data: data}, nil
	}}
	text := editor.BoardReference{ID: "caption", Text: "图注"}
	changed := editor.BoardReference{ID: "late", ReadImage: func() (editor.BoardExportImage, error) {
		a.qa.clearQA()
		return pic.ReadImage()
	}}
	a.qa.addBoardReferences(d, []editor.BoardReference{text, changed})
	if len(a.qa.attachments)+len(a.qa.quotes) != 0 {
		t.Fatal("late selection entered a new chat")
	}
	broken := editor.BoardReference{ID: "broken", ReadImage: func() (editor.BoardExportImage, error) {
		return editor.BoardExportImage{}, errors.New("missing picture")
	}}
	a.qa.attachments = make([]oneBotAttachmentItem, oneBotMaxAttachments-1)
	a.qa.addBoardReferences(d, []editor.BoardReference{broken, pic, text})
	if len(a.qa.attachments) != oneBotMaxAttachments || a.qa.attachments[oneBotMaxAttachments-1].Part.Name != "photo.png" || len(a.qa.quotes) != 1 {
		t.Fatal("unreadable image blocked the rest of the selection")
	}
	a.qa.addBoardReferences(d, []editor.BoardReference{changed, {ID: "another", Text: "另一段"}})
	if len(a.qa.attachments) != oneBotMaxAttachments || len(a.qa.quotes) != 2 {
		t.Fatal("full draft must still accept text without reading more images")
	}
}

func TestOneBotBoardQuoteReopensAndCentersAfterLoad(t *testing.T) {
	a, tt := qaApp(t, nil)
	sp := a.state.ActiveSpace()
	scene := whiteboard.NewScene()
	e := whiteboard.NewElement(whiteboard.KindText, 4300, 50, 110, 36)
	e.Text, e.OriginalText = "回到这里", "回到这里"
	scene.Elements = append(scene.Elements, e, whiteboard.NewElement(whiteboard.KindRectangle, 0, 0, 50, 50))
	raw, err := scene.Encode()
	if err != nil {
		t.Fatal(err)
	}
	rel, err := vault.CreateFile(sp.Root, "", "设计", ".excalidraw", raw)
	if err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	posted := make(chan func(), 8)
	a.runAsync = func(fn func()) { posted <- fn }
	defer func() { a.runAsync = nil }()
	a.qa.revealOneBotQuote(oneBotQuote{SpaceID: sp.ID, Path: rel, Block: e.ID, Text: e.Text})
	if !a.doc.boardLoading {
		t.Fatal("expected the quoted board to load in the background")
	}
	for a.doc.boardLoading {
		awaitTreeUpdate(t, posted)()
	}
	settle(tt)
	b := a.doc.board
	if b == nil || !b.Selected[e.ID] || b.ViewCenter() != whiteboard.ElementBounds(b.Scene.ElementByID(e.ID)).Center() {
		t.Fatal("reopened board did not center the quoted text")
	}
}

func TestOneBotBoardMentionQuotesOutputAndCanRemove(t *testing.T) {
	a, tt := qaApp(t, nil)
	tt.SetSize(1280, 820)
	a.newWhiteboard("")
	e := whiteboard.NewAINode(whiteboard.AIText, 50, 60)
	n := whiteboard.AINodeOf(e)
	n.Title, n.Instruction = "分镜描述", "原始指令"
	n.Outputs = []whiteboard.AIOutput{{Kind: "text", Text: "旧版本"}, {Kind: "text", Text: "当前分镜"}}
	n.Current = 1
	if err := whiteboard.SetAINode(e, n); err != nil {
		t.Fatal(err)
	}
	a.doc.board.Scene.Elements = append(a.doc.board.Scene.Elements, e)
	a.qa.toggleQA()
	settle(tt)
	a.qa.input = "草稿@"
	for _, label := range []string{"引用文档或节点", "白板节点", "分镜描述"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err, tt.Texts())
		}
		tt.Frame()
	}
	if a.qa.mentionOpen || a.qa.input != "草稿" || len(a.qa.quotes) != 1 || a.qa.quotes[0].Text != "当前分镜" {
		t.Fatalf("mention input=%q refs=%v", a.qa.input, a.qa.quotes)
	}
	if err := tt.Click("移除引用：当前分镜"); err != nil || len(a.qa.quotes) != 0 || a.qa.input != "草稿" {
		t.Fatalf("remove: %v %q %v", err, a.qa.input, a.qa.quotes)
	}
}

// "添加到 OneBot" quotes the selection in OneBot's input as obsidian-yolo
// does: a badge until sent, then <user_selected_content> with source line
// numbers before the question, the question itself shown unchanged.
func TestSelectionBarAddToOneBotQuotesSelection(t *testing.T) {
	a, tt := newTestApp(t)
	setupOneBot(a, "key")
	a.qa.sync = true
	d := a.doc
	d.ed.ReadOnly = false
	d.ed.Engine.ReplaceDocument(editor.ImportMarkdown("# Title\n\nhello world\n\nkeep this\n"))
	if err := d.save(); err != nil {
		t.Fatal(err)
	}
	var sent string
	a.qa.provider = func(agent.Settings) agent.Provider {
		return oneBotProviderFunc(func(ctx context.Context, r agent.Request, delta func(agent.Delta)) (agent.Response, error) {
			for _, m := range r.Messages {
				if m.Role == agent.User {
					sent = m.Text
				}
			}
			return agent.Response{Message: agent.Message{Text: "ok"}, FinishReason: "stop"}, nil
		})
	}
	d.ed.RequestFocus = true
	tt.Frame()
	start := d.ed.LeafAtIndex(1).Start
	d.ed.SetSelection(start, start+5)
	tt.Frame()
	if err := tt.Click("OneBot 修改选区"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("添加到 OneBot"); err != nil {
		t.Fatal(err, tt.Menu())
	}
	settle(tt)
	if !a.qa.open || len(a.qa.quotes) != 1 {
		t.Fatalf("OneBot open=%v quotes=%+v", a.qa.open, a.qa.quotes)
	}
	q := a.qa.quotes[0]
	if q.Path != d.rel || q.Text != "hello" || q.From != 3 || q.To != 3 {
		t.Fatalf("quote %+v", q)
	}
	name := q.Path[strings.LastIndex(q.Path, "/")+1:]
	if !tt.HasText("引用：" + name) {
		t.Fatal("quote badge missing", tt.Texts())
	}
	// Adding the same selection again keeps one badge.
	a.qa.addSelectionToOneBot(d)
	if len(a.qa.quotes) != 1 {
		t.Fatal("duplicate quote")
	}
	a.qa.input = "这句话什么意思？"
	a.qa.askQA()
	settle(tt)
	want := `<user_selected_content path="` + d.rel + `" startLine="3" endLine="3">` + "\n```" + d.rel + "\n3|hello\n```\n</user_selected_content>\n\n这句话什么意思？"
	if sent != want {
		t.Fatalf("sent:\n%s\nwant:\n%s", sent, want)
	}
	if len(a.qa.quotes) != 0 {
		t.Fatal("quotes stay after sending")
	}
	turns := a.qa.qaSession(a.state.ActiveSpace().ID).turns
	if last := turns[len(turns)-1]; last.question != "这句话什么意思？" || len(last.quotes) != 1 {
		t.Fatalf("turn %q %+v", last.question, last.quotes)
	}
	if !tt.HasText("引用：" + name) {
		t.Fatal("the sent question lost its quote badge")
	}
}

// The composer's model button names the provider with the model.
func TestOneBotComposerShowsProviderAndModel(t *testing.T) {
	a, tt := newTestApp(t)
	setupOneBot(a, "key")
	a.qa.open = true
	settle(tt)
	if !tt.HasText("Test / test-model") {
		t.Fatal("model button lacks the provider", tt.Texts())
	}
}
