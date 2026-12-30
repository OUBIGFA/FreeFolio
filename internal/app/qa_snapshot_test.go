package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
)

// StreamingPlayground's default production rate and chunk sizes, with a
// deterministic clock instead of network requests or sleeps.
func TestQAStreamingSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to render Lobe-style streaming")
	for _, mode := range []string{"light", "dark", "narrow"} {
		t.Run(mode, func(t *testing.T) {
			a, tt := newTestApp(t)
			if mode == "dark" {
				tt.SetDark(true)
			}
			if mode == "narrow" {
				tt.SetSize(640, 500)
			}
			a.qa.toggleQA()
			tt.Frame()
			qaAdvance(tt, 500*time.Millisecond)
			s := a.qa.qaSession(a.state.ActiveSpace().ID)
			turn := &qaTurn{question: "介绍一下这种流式阅读效果", running: true}
			s.turns = []*qaTurn{turn}
			s.cancel = func() {}
			tt.Frame()
			content := []rune("## 平滑的流式回答\n\n文字会**逐字淡入**，已经显示的内容保持稳定。中文、English 和 emoji 👻 都跟随同一节奏，不会一整块突然跳出来。\n\n> 让每一段内容自然地接上，阅读时不打断视线。\n\n- 支持 **粗体**、*斜体*与 `inline code`\n- 保留可点击的文档引用 [计划.md#L5]\n\n```go\nfmt.Println(\"Hello, world!\")\n```\n\n| 特性 | 表现 |\n| --- | --- |\n| 淡入 | 180ms |\n| 缓冲 | balanced |\n")
			pos := 0
			for frame := 0; frame < 360; frame++ {
				if frame%4 == 0 && pos < len(content) {
					next := min(len(content), pos+5)
					turn.apply(agent.Event{Kind: agent.TextDelta, Text: string(content[pos:next])})
					pos = next
				}
				tt.Advance(16 * time.Millisecond)
				if frame == 40 || frame == 80 || frame == 112 || frame == 184 {
					savePNG(t, filepath.Join(dir, fmt.Sprintf("qa-stream-%s-%03d.png", mode, frame)), tt)
				}
			}
			turn.running = false
			s.cancel = nil
			tt.Frame()
			savePNG(t, filepath.Join(dir, "qa-stream-"+mode+"-complete.png"), tt)
		})
	}
}

// Regression for real providers that batch the full response, including the
// done event, before one frame. This uses the Agent/provider completion path.
func TestQABatchedCompletionSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to inspect completed-response animation")
	answer := "## 快速返回，也会逐字显示\n\n模型已经一次性返回完整回答，但界面还会把**剩余文字逐字淡入**。网络请求结束不会再突然展开整段文字。\n\n- 新字符依次出现，已经显示的文字保持稳定。\n- 引用、列表和代码会随内容自然展开。\n\n完成后才展示来源，并恢复发送按钮 [计划.md#L5]。"
	for _, mode := range []string{"light", "dark", "narrow"} {
		t.Run(mode, func(t *testing.T) {
			a, tt := qaApp(t, &scripted{steps: []func(agent.Request) agent.Message{reply(answer)}})
			if mode == "dark" {
				tt.SetDark(true)
			}
			if mode == "narrow" {
				tt.SetSize(640, 500)
			}
			a.qa.toggleQA()
			tt.Frame()
			qaAdvance(tt, 500*time.Millisecond)
			a.qa.input = "快速返回的回答也要有动画"
			a.qa.askQA()
			tt.Frame()
			elapsed := time.Duration(0)
			for _, ms := range []int{0, 160, 320, 640, 960} {
				next := time.Duration(ms) * time.Millisecond
				qaAdvance(tt, next-elapsed)
				elapsed = next
				savePNG(t, filepath.Join(dir, fmt.Sprintf("qa-batched-%s-%04d.png", mode, ms)), tt)
			}
			qaSettle(t, tt, a.qa.qaSession(a.state.ActiveSpace().ID).turns[0])
			savePNG(t, filepath.Join(dir, "qa-batched-"+mode+"-complete.png"), tt)
		})
	}
}

func TestQAWindowResizeSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to render native window resizing")
	a, tt := newTestApp(t)
	a.doc.ed = editor.New(qaResizeDocument())
	s := a.qa.qaSession(a.state.ActiveSpace().ID)
	s.turns = []*qaTurn{{question: "这篇长文章主要讲什么？", answer: "这篇文章介绍**生成式人工智能**的基本原理与实践。\n\n- 阅读时可以调整窗口大小。\n- 正文应实时换行，问答保持独立滚动。"}}
	a.qa.toggleQA()
	tt.Frame()
	tt.Advance(slide)
	a.doc.ed.Scroll.Y = 100000
	tt.Frame()
	tt.SetSize(1120, 760)
	tt.Advance(40 * time.Millisecond)
	savePNG(t, filepath.Join(dir, "qa-window-resizing.png"), tt)
	tt.Advance(slide)
	savePNG(t, filepath.Join(dir, "qa-window-resized.png"), tt)
}

func TestQASnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to render the question panel")
	for _, name := range []string{"empty", "empty-narrow", "empty-dark", "composer-resized", "composer-resized-dark", "unset", "answer", "answer-dark", "answer-narrow", "answer-right", "polished", "polished-dark", "polished-narrow", "citations-hover", "citations-open", "citations-open-dark", "steps", "steps-dark", "steps-hits", "error", "running", "running-dark", "running-narrow", "loader", "loader-dark", "loader-narrow", "thinking", "settings", "settings-empty", "settings-models", "settings-models-narrow", "settings-models-dark", "settings-models-en"} {
		t.Run(name, func(t *testing.T) {
			replyText := "发布**延期到 12 月 2 日**，主要有两个原因 [发布计划.md#L5]：\n\n- 支付联调需要排查回调 [发布计划.md#L7]，目前已在周报确认修复 [项目/周报.md#L5]\n- 证书审批还在走流程 [发布计划.md#L11]\n\n目前唯一的阻塞是证书，`payments` 模块已经修好。"
			if strings.HasPrefix(name, "citations-") {
				replyText = "发布**延期到 12 月 2 日**，主要有两个原因 [发布计划.md#L5]：\n\n- 支付联调已确认修复 [发布计划.md#L7], [项目/周报.md#L5]\n- 证书审批还在走流程 [发布计划.md#L11]\n\n目前唯一的阻塞是证书，`payments` 模块已经修好。"
			}
			model := &scripted{steps: []func(agent.Request) agent.Message{
				call(agent.ToolSearch, `{"query":"发布延期 阻塞 证书"}`),
				call(agent.ToolGrep, `{"pattern":"延期"}`),
				call(agent.ToolRead, `{"path":"发布计划.md","start_line":1,"end_line":12}`),
				reply(replyText),
			}}
			a, tt := qaApp(t, model)
			if strings.HasSuffix(name, "-dark") {
				tt.SetDark(true)
			}
			if strings.HasSuffix(name, "-narrow") {
				tt.SetSize(640, 500)
			}
			if name == "answer-right" {
				tt.SetTitleBar(ui.TitleBar{Height: 46, Right: 138})
			}
			if strings.HasSuffix(name, "-en") {
				i18n.SetLanguage("en")
				t.Cleanup(func() { i18n.SetLanguage("zh-Hans") })
			}
			os.WriteFile(filepath.Join(root(a), "发布计划.md"), []byte("# 发布计划\n\n## 决定\n\n发布延期到 12 月 2 日。\n\n支付联调还没完成。\n\n## 风险与阻塞\n\n证书审批还在走流程。\n"), 0o644)
			os.MkdirAll(filepath.Join(root(a), "项目"), 0o755)
			os.WriteFile(filepath.Join(root(a), "项目/周报.md"), []byte("# 周报\n\n## 进展\n\npayments 支付回调已联调通过。\n"), 0o644)
			if name == "unset" {
				a.prefs.AI.Current().Model = ""
			}
			if name == "composer-resized" || name == "composer-resized-dark" {
				a.prefs.OneBotComposerHeight = 160
				a.qa.input = "第一行草稿内容\n第二行草稿内容"
			}
			a.qa.toggleQA()
			tt.Frame()
			tt.Advance(slide)
			sp := a.state.ActiveSpace().ID
			switch name {
			case "answer", "answer-dark", "answer-narrow", "answer-right", "citations-hover", "citations-open", "citations-open-dark", "steps", "steps-dark", "steps-hits":
				a.qa.input = "为什么发布延期了？现在还卡在哪？"
				a.qa.askQA()
				if strings.HasPrefix(name, "steps") {
					a.qa.qaSession(sp).turns[0].expanded = true
				}
			case "polished", "polished-dark", "polished-narrow":
				s := a.qa.qaSession(sp)
				t1 := &qaTurn{
					model:             "test-model",
					question:          "请简要总结之前的背景问题",
					answer:            "先前讨论完成了需求范围确认，下文开启新主题。",
					contextBreakAfter: true,
				}
				t2 := &qaTurn{
					model:    "gemini-2.5-pro",
					question: "这篇文章的核心结构与代码示例是什么？",
					answer:   "## 1. 核心维度概览\n\n核心结论基于已梳理文档 [发布计划.md#L5]。\n\n---\n\n> 保持段落、引用与分隔线的视觉层次清晰，不要出现厚重色块。\n\n---\n\n```go\nfunc RenderRule() {\n\tprintln(\"hairline\")\n}\n```",
				}
				t1.stream.sync(t1.answer, tt.Now())
				t2.stream.sync(t2.answer, tt.Now())
				s.turns = []*qaTurn{t1, t2}
				s.contextStart = 2
			case "error":
				s := a.qa.qaSession(sp)
				s.turns = append(s.turns, &qaTurn{question: "总结一下本周的笔记", err: &agent.APIError{Status: 401, Message: "Incorrect API key provided"}})
			case "running", "running-dark", "running-narrow":
				s := a.qa.qaSession(sp)
				s.cancel = func() {}
				s.turns = append(s.turns, &qaTurn{question: "有哪些未完成的任务？", running: true, steps: []*qaStep{
					{call: agent.ToolCall{Name: agent.ToolSearch, Args: `{"query":"未完成 任务 待办"}`}, done: true, result: "4 relevant passages in 3 documents."},
					{call: agent.ToolCall{Name: agent.ToolGrep, Args: `{"pattern":"- [ ]"}`}, done: true, result: "12 matches in 4 documents."},
					{call: agent.ToolCall{Name: agent.ToolRead, Args: `{"path":"项目/周报.md","start_line":20,"end_line":60}`}},
				}})
			case "loader", "loader-dark", "loader-narrow", "thinking":
				s := a.qa.qaSession(sp)
				s.cancel = func() {}
				s.turns = append(s.turns, &qaTurn{question: "这个空间里有哪些还没完成的任务", running: true, thinking: name == "thinking"})
			case "settings":
				a.openSettings(tabAI)
			case "settings-empty":
				a.prefs.AI = prefs.AI{}
				a.qa.keys = nil
				a.openSettings(tabAI)
			case "settings-models", "settings-models-narrow", "settings-models-dark", "settings-models-en":
				setupOneBot(a, "sk-test")
				a.prefs.AI.Current().Vendor = "deepseek"
				a.prefs.AI.Current().BaseURL = "https://api.deepseek.com"
				a.qa.listModels = func(agent.Settings) ([]agent.ModelInfo, error) {
					return []agent.ModelInfo{{ID: "deepseek-flash"}, {ID: "deepseek-v4-pro"}}, nil
				}
				a.openSettings(tabAI)
				tt.Frame()
				tt.Click(i18n.T("获取模型"))
				tt.Frame()
				tt.Click(i18n.T("选择模型"))
			}
			tt.Frame()
			tt.Advance(slide)
			tt.Frame()
			if name == "composer-resized" || name == "composer-resized-dark" {
				if grip, ok := tt.AccessByRole(ui.RoleSplitter, "调整输入框高度"); ok {
					tt.Move(grip.Bounds.X+grip.Bounds.W/2, grip.Bounds.Y+grip.Bounds.H/2)
					tt.Frame()
					tt.Advance(resizeGripFade)
					tt.Frame()
				}
			}
			if strings.HasPrefix(name, "answer") || strings.HasPrefix(name, "steps") || strings.HasPrefix(name, "citations-") {
				qaSettle(t, tt, a.qa.qaSession(sp).turns[0])
				if strings.HasPrefix(name, "steps") {
					turn := a.qa.qaSession(sp).turns[0]
					turn.expanded = true
					if name == "steps-hits" && len(turn.steps) > 0 {
						turn.steps[0].open = true
					}
					tt.Frame()
					tt.Advance(220 * time.Millisecond)
					tt.Frame()
				}
				if name == "citations-open" || name == "citations-open-dark" {
					if err := tt.Click("4 个来源"); err != nil {
						t.Fatal(err)
					}
					tt.Frame()
					tt.Advance(240 * time.Millisecond)
					tt.Frame()
				}
				if name == "citations-hover" {
					r, ok := tt.Find("来源：发布计划, 周报")
					if !ok {
						t.Fatalf("multi-source chip not found: %q", tt.Texts())
					}
					tt.Move(r.X+r.W/2, r.Y+r.H/2)
					tt.Advance(220 * time.Millisecond)
					tt.Frame()
				}
			}
			savePNG(t, filepath.Join(dir, "qa-"+name+".png"), tt)
		})
	}
}

const qaFormulaExample = "变量 $x^2$ 与 $y$。\n\n$$\n\\frac{a+b}{2}\n$$\n\n> 保留引用\n\n| 月份 | 产量 | 成本 | 运费 | 总计 |\n|---|---|---|---|---|\n| 五月 | 42 | 30 | 10 | 40 |\n"

func TestQAMathAndQuotedTable(t *testing.T) {
	var v qaTurnView
	v.parse(qaFormulaExample, false)
	if len(v.blocks) != 5 || v.blocks[2].kind != qaQuote || !v.blocks[3].header || len(v.blocks[4].cells) != 5 {
		t.Fatalf("blocks: %+v", v.blocks)
	}
	header, body := v.blocks[3].table, v.blocks[4].table
	body.scroll.X = 93
	body.sync()
	header.sync()
	if header.scroll.X != 93 {
		t.Fatal("table heading did not follow horizontal scroll")
	}
	var text string
	for _, b := range v.blocks[:2] {
		for _, r := range b.runs {
			text += r.text
		}
	}
	if !strings.Contains(text, "$x^2$") || !strings.Contains(text, "$$\\frac{a+b}{2}$$") {
		t.Fatal(text)
	}
}

func TestAdoptionWritingSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to render writing tools")
	for _, name := range []string{"paper", "night", "narrow"} {
		a, tt := newTestApp(t)
		tt.SetSize(1250, 770)
		if name == "night" {
			tt.SetDark(true)
		}
		if name == "narrow" {
			tt.SetSize(810, 625)
			i18n.SetLanguage("en")
			t.Cleanup(func() { i18n.SetLanguage("zh-Hans") })
		}
		a.doc.ed = editor.New("# 读书笔记\n\n## 本月的学习计划\n\n记录 Project 进度与公式 $x^2$，按周整理。\n\n| 时间 | 主题 | 进度 |\n|---|---|---|\n| 周一 | 读书 | 3 章 |\n| 周二 | 练习 | 6 题 |\n")
		a.prefs.VisualSpacing = true
		a.qa.toggleQA()
		tt.Frame()
		tt.Advance(slide)
		s := a.qa.qaSession(a.state.ActiveSpace().ID)
		turn := &qaTurn{question: "说明计算方法", answer: qaFormulaExample}
		turn.stream.sync(turn.answer, tt.Now())
		s.turns = []*qaTurn{turn}
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		savePNG(t, filepath.Join(dir, "writing-"+name+".png"), tt)
	}
}
