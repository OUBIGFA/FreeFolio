package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/egoist/mygo/ui"
)

func TestOneBotReviewUIKeepsSelectionAfterFocusAndApplies(t *testing.T) {
	a, tt := newTestApp(t)
	setupOneBot(a, "key")
	task := editTestTask(t, a)
	a.qa.editTask = task
	a.qa.editMode = true
	a.qa.open = true
	c, err := a.qa.prepareOneBotFileCandidate(task, selectionFileDraft(task, "hi"))
	if err != nil {
		t.Fatal(err)
	}
	task.Candidates = []*oneBotCandidate{c}
	a.qa.attachOneBotTask(task)
	tt.Frame()
	tt.Advance(slide)
	tt.Frame()
	if !tt.HasText("OneBot") || !tt.HasText("应用修改") || !tt.HasText("1 个文件 · 1 处修改") {
		t.Fatalf("review controls missing: %v", tt.Texts())
	}
	task.ShowDiff = true
	tt.Frame()
	if !tt.HasText("行内对比") {
		t.Fatalf("expected inline diff mode toggle, texts=%v", tt.Texts())
	}
	if err := tt.Click("行内对比"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !task.DiffLineMode || !tt.HasText("逐行对比") {
		t.Fatalf("expected switch to line diff mode, lineMode=%v texts=%v", task.DiffLineMode, tt.Texts())
	}
	if err := tt.Click("逐行对比"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	task.ShowDiff = false
	tt.Frame()
	a.doc.ed.SetSelection(16, 16)
	if err = tt.Click("应用修改"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.doc.ed.Doc.PlainText() != "hi world\nkeep this" || !tt.HasText("已保存 · 1 个文件 · 1 处修改") {
		t.Fatalf("apply at wrong caret: %s", a.doc.ed.Doc.PlainText())
	}
}

func TestOneBotSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to inspect OneBot")
	for _, mode := range []string{"review", "settings", "review-dark", "review-narrow", "review-diff", "alternatives", "review-wide", "review-left"} {
		t.Run(mode, func(t *testing.T) {
			a, tt := newTestApp(t)
			setupOneBot(a, "key")
			tt.SetSize(1280, 850)
			if mode == "settings" {
				a.prefs.AI.Current().Name = "OpenAI"
				a.prefs.AI.Current().Models = []agent.ModelInfo{{ID: "writing-model", Name: "Writing", Enabled: true, Capabilities: agent.Capabilities{Tools: agent.Supported, Context: 128000}}, {ID: "fast-model"}, {ID: "reasoning-model", Enabled: true}}
				a.openSettings(tabAI)
			} else {
				a.doc.ed.ReadOnly = false
				original := "我们的团队将会在下周对目前的计划进行一次重新评估，并根据最新反馈进行相应调整。"
				a.doc.ed.Engine.ReplaceDocument(editor.ImportMarkdown(original + "\n\n评估结果将在周五的例会上讨论，负责人会提前整理用户反馈。\n"))
				a.doc.ed.SetSelection(0, model.Len(original))
				task, err := a.qa.captureOneBotTask("selection")
				if err != nil {
					t.Fatal(err)
				}
				a.qa.editTask = task
				a.qa.editMode = true
				a.qa.open = true
				a.prefs.OneBotLeft = mode == "review-left"
				task.Instruction = "保持原意，让表达更简洁。"
				c, err := a.qa.prepareOneBotFileCandidate(task, selectionFileDraft(task, "团队将于下周根据最新反馈重新评估并调整计划。"))
				if err != nil {
					t.Fatal(err)
				}
				task.Candidates = []*oneBotCandidate{c}
				if mode == "review-diff" {
					task.ShowDiff = true
				}
				if mode == "alternatives" {
					for _, text := range []string{"下周，团队将结合最新反馈评估计划并作调整。", "团队计划下周重新评估方案，纳入最新反馈。"} {
						alternative, err := a.qa.prepareOneBotFileCandidate(task, selectionFileDraft(task, text))
						if err != nil {
							t.Fatal(err)
						}
						task.Candidates = append(task.Candidates, alternative)
					}
				}
				a.qa.attachOneBotTask(task)
				if mode == "review-dark" {
					tt.SetDark(true)
				}
				if mode == "review-wide" {
					a.prefs.OneBotWidth = 560
				}
				if mode == "review-narrow" {
					tt.SetSize(760, 620)
				}
			}
			tt.Frame()
			tt.Advance(slide)
			tt.Frame()
			savePNG(t, filepath.Join(dir, "onebot-"+mode+".png"), tt)
		})
	}
}

// Beside OneBot in a small window the document toolbar drops optional controls
// instead of squeezing the OneBot and more buttons below their hit size.
func TestNarrowToolbarKeepsOneBotButtons(t *testing.T) {
	a, tt := newTestApp(t)
	setupOneBot(a, "key")
	a.qa.open = true
	tt.SetSize(760, 620)
	tt.Frame()
	tt.Advance(slide)
	tt.Frame()
	for _, label := range []string{"更多", "OneBot"} {
		if r, ok := tt.Find(label); !ok || r.W < 29 {
			t.Fatalf("%s squeezed: %v found=%v", label, r, ok)
		}
	}
}

func TestOneBotCardMatchesEditorCardHeight(t *testing.T) {
	for _, left := range []bool{false, true} {
		t.Run(map[bool]string{false: "sidebar-right", true: "sidebar-left"}[left], func(t *testing.T) {
			a, tt := newTestApp(t)
			setupOneBot(a, "key")
			a.prefs.SidebarLeft = left
			a.qa.open = true
			tt.SetSize(1280, 820)
			settle(tt)
			resizer, ok := tt.Find("调整 OneBot 宽度")
			if !ok {
				t.Fatal("missing OneBot resizer")
			}
			// Both the editor card and OneBot card start directly below the 52-DIP top bar.
			if resizer.Y != mainBarHeight {
				t.Fatalf("OneBot resizer top = %v, want %v", resizer.Y, mainBarHeight)
			}
			if resizer.H != 820-mainBarHeight-8 {
				t.Fatalf("OneBot resizer height = %v, want %v", resizer.H, 820-mainBarHeight-8)
			}
			// Visually verify that the top border of the editor card and OneBot card
			// sit on the exact same row (y = mainBarHeight).
			img := tt.Image()
			editorX := int(resizer.X) - 40
			oneBotX := int(resizer.X+resizer.W) + 40
			topY := int(mainBarHeight)
			if img.At(editorX, topY) != img.At(oneBotX, topY) {
				t.Fatalf("top border mismatch at y=%d: editor=%v onebot=%v", topY, img.At(editorX, topY), img.At(oneBotX, topY))
			}
			if img.At(editorX, topY-2) != img.At(oneBotX, topY-2) {
				t.Fatalf("chrome above card mismatch at y=%d: editor=%v onebot=%v", topY-2, img.At(editorX, topY-2), img.At(oneBotX, topY-2))
			}
		})
	}
}

func TestOneBotPositionFromHeader(t *testing.T) {
	a, tt := newTestApp(t)
	a.prefs.OneBotWidth = 420
	a.qa.open, a.qa.input = true, "unsent draft"
	s := a.qa.qaSession(a.state.ActiveSpace().ID)
	s.turns = []*qaTurn{{question: "Where?", answer: "Here"}}
	settle(tt)
	current := "右侧"
	for _, next := range []string{"左侧", "右侧"} {
		if err := tt.Click("OneBot 菜单"); err != nil {
			t.Fatal(err)
		}
		row, ok := tt.Find("OneBot 位置")
		if !ok {
			t.Fatalf("missing position submenu: %v", tt.Menu())
		}
		tt.Move(row.X+row.W/2, row.Y+row.H/2)
		settle(tt)
		for _, label := range []string{"左侧", "右侧"} {
			if item, ok := tt.AccessByRole(ui.RoleMenuItemRadio, label); !ok || item.Checked != (label == current) {
				t.Fatalf("before switching to %s: %s = %+v", next, label, item)
			}
		}
		if err := tt.Click(next); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		left := next == "左侧"
		divider, ok := tt.Find("调整 OneBot 宽度")
		menu, found := tt.Find("OneBot 菜单")
		if !ok || !found || (menu.X < divider.X) != left || tt.Menu() != nil {
			t.Fatalf("switch to %s: menu=%+v divider=%+v", next, menu, divider)
		}
		if a.qa.input != "unsent draft" || !tt.HasText("Here") || a.qa.shown != 420 {
			t.Fatalf("switch to %s lost the draft, conversation or panel width", next)
		}
		saved, err := a.prefStore.Load()
		if err != nil {
			t.Fatal(err)
		}
		if saved.OneBotLeft != left {
			t.Fatalf("position %s was not saved", next)
		}
		current = next
	}
}

func TestOneBotPositionCanBeLeftOrRight(t *testing.T) {
	for _, left := range []bool{false, true} {
		t.Run(map[bool]string{false: "right", true: "left"}[left], func(t *testing.T) {
			a, tt := newTestApp(t)
			setupOneBot(a, "key")
			a.qa.open = true
			a.prefs.OneBotLeft = left
			tt.SetSize(1280, 820)
			settle(tt)
			divider, ok := tt.Find("调整 OneBot 宽度")
			if !ok {
				t.Fatal("missing OneBot divider")
			}
			closeBtn, found := tt.Find("关闭 OneBot")
			if !found || left && closeBtn.X+closeBtn.W > divider.X || !left && closeBtn.X < divider.X+divider.W {
				t.Fatalf("OneBot header on wrong side: left=%v close=%+v divider=%+v", left, closeBtn, divider)
			}
			if divider.W < 8 || divider.H < 700 {
				t.Fatalf("OneBot divider lost its hit area: %+v", divider)
			}
			x, y := divider.X+divider.W/2, divider.Y+divider.H/2
			tt.Press(x, y)
			tt.Move(x+48, y)
			tt.Frame()
			tt.Release(x+48, y)
			settle(tt)
			moved, _ := tt.Find("调整 OneBot 宽度")
			if moved.X != divider.X+48 || left && a.qa.shown != qaWidth+48 || !left && a.qa.shown != qaWidth-48 {
				t.Fatalf("divider did not follow drag: left=%v before=%v after=%v width=%v", left, divider, moved, a.qa.shown)
			}
			tt.Key(0, ui.KeyLeft)
			settle(tt)
			adjusted, _ := tt.Find("调整 OneBot 宽度")
			if adjusted.X != moved.X-10 {
				t.Fatalf("left arrow moved divider from %v to %v", moved, adjusted)
			}
		})
	}
}

func TestOneBotPositionInFileBrowser(t *testing.T) {
	file := filepath.Join(t.TempDir(), "outside.md")
	if err := os.WriteFile(file, []byte("# Outside\n\nText"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, left := range []bool{false, true} {
		t.Run(map[bool]string{false: "right", true: "left"}[left], func(t *testing.T) {
			a, tt := newTestApp(t)
			setupOneBot(a, "key")
			if !a.openSystemFile(file) {
				t.Fatal("opening file browser document failed")
			}
			a.prefs.OneBotLeft, a.qa.open = left, true
			tt.SetSize(1280, 820)
			settle(tt)
			divider, ok := tt.Find("调整 OneBot 宽度")
			closeBtn, found := tt.Find("关闭 OneBot")
			if !ok || !found || left && (divider.X != a.qa.shown || closeBtn.X+closeBtn.W > divider.X) ||
				!left && (divider.X+divider.W != 1280-a.qa.shown || closeBtn.X < divider.X+divider.W) {
				t.Fatalf("file browser OneBot placement: left=%v divider=%+v close=%+v", left, divider, closeBtn)
			}
		})
	}
}
