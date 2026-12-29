package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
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
		if r, ok := tt.Find(label); !ok || r.W < 28 {
			t.Fatalf("%s squeezed: %v found=%v", label, r, ok)
		}
	}
}

func TestOneBotCardMatchesEditorCardHeight(t *testing.T) {
	for _, tc := range []struct {
		name   string
		bar    ui.TitleBar
		left   bool
		height int
	}{
		{"sidebar-right", windowsTitleBar, false, 40},
		{"sidebar-left", ui.TitleBar{Height: 46, Left: 78}, true, 46},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			setupOneBot(a, "key")
			tt.SetTitleBar(tc.bar)
			a.prefs.SidebarLeft = tc.left
			a.qa.open = true
			tt.SetSize(1280, 820)
			settle(tt)
			resizer, ok := tt.Find("调整 OneBot 宽度")
			if !ok {
				t.Fatal("missing OneBot resizer")
			}
			if resizer.Y != float32(tc.height) {
				t.Fatalf("OneBot resizer top = %v, want %v", resizer.Y, tc.height)
			}
			wantHeight := float32(820 - tc.height - int(sidebarBarHeight+2*sidebarBarMargin))
			if resizer.H != wantHeight {
				t.Fatalf("OneBot resizer height = %v, want %v", resizer.H, wantHeight)
			}
			// Visually verify that the top border of the editor card and OneBot card
			// sit on the same row even with a taller native caption.
			img := tt.Image()
			editorX := int(resizer.X) - 40
			oneBotX := int(resizer.X+resizer.W) + 40
			topY := tc.height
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

func TestOneBotTopAndBottomFromHeader(t *testing.T) {
	a, tt := newTestApp(t)
	setupOneBot(a, "key")
	a.qa.open = true
	settle(tt)
	current := oneBotRight
	for _, choice := range []struct {
		label string
		value int
	}{
		{label: "上", value: oneBotTop},
		{label: "下", value: oneBotBottom},
	} {
		if err := tt.Click("OneBot 菜单"); err != nil {
			t.Fatal(err)
		}
		row, ok := tt.Find("OneBot 位置")
		if !ok {
			t.Fatal("missing position submenu")
		}
		tt.Move(row.X+row.W/2, row.Y+row.H/2)
		settle(tt)
		for i, label := range oneBotPositionLabels() {
			item, found := tt.AccessByRole(ui.RoleMenuItemRadio, label)
			if !found || item.Checked != (i == current) {
				t.Fatalf("before switching to %s: %s = %+v", choice.label, label, item)
			}
		}
		if err := tt.Click(choice.label); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		divider, found := tt.Find("调整 OneBot 高度")
		if !found || a.qa.oneBotPosition() != choice.value || tt.Menu() != nil {
			t.Fatalf("switch to %s failed: position=%d divider=%+v", choice.label, a.qa.oneBotPosition(), divider)
		}
		if a.qa.input != "" {
			t.Fatal("switching position changed the draft")
		}
		current = choice.value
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

func TestOneBotPositionCanBeTopOrBottom(t *testing.T) {
	for _, position := range []struct {
		value int
		name  string
	}{
		{value: oneBotTop, name: "top"},
		{value: oneBotBottom, name: "bottom"},
	} {
		t.Run(position.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			setupOneBot(a, "key")
			a.prefs.OneBotPosition = []string{"left", "right", "top", "bottom"}[position.value]
			a.qa.open = true
			tt.SetSize(1280, 820)
			settle(tt)
			divider, ok := tt.Find("调整 OneBot 高度")
			if !ok {
				t.Fatal("missing OneBot height divider")
			}
			if divider.W <= 0 || divider.H != 8 {
				t.Fatalf("unexpected height divider %+v", divider)
			}
			closeButton, ok := tt.Find("关闭 OneBot")
			if !ok {
				t.Fatal("missing OneBot close button")
			}
			if position.value == oneBotTop && closeButton.Y+closeButton.H > divider.Y ||
				position.value == oneBotBottom && closeButton.Y < divider.Y+divider.H {
				t.Fatalf("OneBot is on the wrong edge: position=%s close=%+v divider=%+v", position.name, closeButton, divider)
			}
			before := a.qa.shown
			if err := tt.Click("调整 OneBot 高度"); err != nil {
				t.Fatal(err)
			}
			tt.Key(0, ui.KeyUp)
			settle(tt)
			if position.value == oneBotTop && a.qa.shown != before-10 ||
				position.value == oneBotBottom && a.qa.shown != before+10 {
				t.Fatalf("keyboard resize changed the wrong dimension: position=%s before=%v after=%v", position.name, before, a.qa.shown)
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
			edge := divider.X + divider.W/2
			if !ok || !found || left && (edge != a.qa.shown || closeBtn.X+closeBtn.W > divider.X) ||
				!left && (edge != 1280-a.qa.shown || closeBtn.X < divider.X+divider.W) {
				t.Fatalf("file browser OneBot placement: left=%v divider=%+v close=%+v", left, divider, closeBtn)
			}
		})
	}
}

func TestOneBotTopAndBottomInFileBrowser(t *testing.T) {
	file := filepath.Join(t.TempDir(), "outside.md")
	if err := os.WriteFile(file, []byte("# Outside\n\nText"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, position := range []struct {
		value int
		name  string
	}{
		{value: oneBotTop, name: "top"},
		{value: oneBotBottom, name: "bottom"},
	} {
		t.Run(position.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			setupOneBot(a, "key")
			if !a.openSystemFile(file) {
				t.Fatal("opening file browser document failed")
			}
			a.prefs.OneBotPosition = []string{"left", "right", "top", "bottom"}[position.value]
			a.qa.open = true
			tt.SetSize(1280, 820)
			settle(tt)
			divider, ok := tt.Find("调整 OneBot 高度")
			if !ok {
				t.Fatal("missing OneBot height divider")
			}
			if position.value == oneBotTop && divider.Y < 40 || position.value == oneBotBottom && divider.Y < 40 {
				t.Fatalf("height divider overlaps file chrome: %+v", divider)
			}
		})
	}
}

func TestOneBotConflictReviewChoices(t *testing.T) {
	for _, action := range []string{"强制应用本次修改", "保留当前内容", "取消"} {
		t.Run(action, func(t *testing.T) {
			a, tt := newTestApp(t)
			setupOneBot(a, "key")
			task := editTestTask(t, a)
			a.qa.editTask, a.qa.editMode, a.qa.open = task, true, true
			c, err := a.qa.prepareOneBotFileCandidate(task, selectionFileDraft(task, "hi"))
			if err != nil {
				t.Fatal(err)
			}
			task.Candidates = []*oneBotCandidate{c}
			a.qa.attachOneBotTask(task)
			a.doc.ed.ReplaceLiteral(0, 5, "mine")
			tt.SetSize(880, 720)
			settle(tt)
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatalf("%s: %v, %v", label, err, tt.Texts())
				}
				tt.Frame()
				tt.Frame()
			}
			click("应用修改")
			if task.review == nil || c.Changes[0].Status != "pending" || a.doc.ed.Doc.PlainText() != "mine world\nkeep this" {
				t.Fatal("conflicting apply must pause without writing")
			}
			keep, ok := tt.Find("保留当前内容")
			force, yes := tt.Find("强制应用本次修改")
			if !ok || !yes || force.X+force.W > 880 || force.Y+force.H > 720 || (force.Y < keep.Y+keep.H && force.X < keep.X+keep.W+4) {
				t.Fatalf("missing or overlapping actions: %+v %+v", keep, force)
			}
			if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
				savePNG(t, filepath.Join(dir, "onebot-conflict.png"), tt)
			}
			click("查看冲突内容")
			if !tt.HasText("− mine world") || !tt.HasText("+ hi world") {
				t.Fatalf("review does not show the live and proposed text: %v", tt.Texts())
			}
			if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
				savePNG(t, filepath.Join(dir, "onebot-conflict-open.png"), tt)
				tt.SetDark(true)
				tt.SetSize(760, 660)
				settle(tt)
				savePNG(t, filepath.Join(dir, "onebot-conflict-dark.png"), tt)
			}
			click(action)
			if task.review != nil || task.Error != "" {
				t.Fatalf("stale conflict: %v", task.Error)
			}
			switch action {
			case "强制应用本次修改":
				if c.Changes[0].Status != "saved" || a.doc.ed.Doc.PlainText() != "hi world\nkeep this" {
					t.Fatalf("force failed: %v", c.Changes[0].Status)
				}
				reopened := a.qa.loadOneBotTaskByID(task.ID)
				if reopened == nil {
					t.Fatal("no durable receipt")
				}
				a.qa.revertOneBotCandidate(reopened, reopened.Candidates[0])
			case "保留当前内容":
				if c.Changes[0].Status != "kept" || !tt.HasText("已保留当前内容") {
					t.Fatal("kept edit incorrectly labeled")
				}
			case "取消":
				if c.Changes[0].Status != "pending" || !tt.HasText("应用修改") {
					t.Fatal("cancel discarded work")
				}
				reopened := a.qa.loadOneBotTaskByID(task.ID)
				if reopened == nil || reopened.Error != "" || reopened.Candidates[0].Changes[0].Status != "pending" {
					t.Fatal("cancel must preserve a clean, retryable draft on disk")
				}
			}
			if a.doc.ed.Doc.PlainText() != "mine world\nkeep this" {
				t.Fatal("lost live edits", a.doc.ed.Doc.PlainText())
			}
		})
	}
}

func TestOneBotConflictNarrowEnglish(t *testing.T) {
	a, tt := newTestApp(t)
	setupOneBot(a, "key")
	task := editTestTask(t, a)
	a.qa.editTask, a.qa.editMode, a.qa.open = task, true, true
	c, err := a.qa.prepareOneBotFileCandidate(task, selectionFileDraft(task, "hi"))
	if err != nil {
		t.Fatal(err)
	}
	task.Candidates = []*oneBotCandidate{c}
	a.qa.attachOneBotTask(task)
	a.doc.ed.ReplaceLiteral(0, 5, "mine")
	defer i18n.SetLanguage("zh-Hans")
	i18n.SetLanguage("en")
	tt.SetSize(760, 660)
	settle(tt)
	if err := tt.Click(i18n.T("应用修改")); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	keep, ok := tt.Find(i18n.T("保留当前内容"))
	force, yes := tt.Find(i18n.T("强制应用本次修改"))
	if !ok || !yes || force.X+force.W > 760 || force.Y+force.H > 660 || (force.Y < keep.Y+keep.H && force.X < keep.X+keep.W+4) {
		t.Fatalf("missing or overlapping actions: %+v %+v", keep, force)
	}
	if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
		savePNG(t, filepath.Join(dir, "onebot-conflict-en.png"), tt)
	}
	if err := tt.Click(i18n.T("取消")); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if task.review != nil || !tt.HasText(i18n.T("应用修改")) {
		t.Fatal("cancel did not restore review")
	}
}
