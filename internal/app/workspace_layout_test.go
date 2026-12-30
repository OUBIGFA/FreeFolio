package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

func TestOneBotDraftFitsItsContents(t *testing.T) {
	app, tester := qaApp(t, &scripted{steps: []func(agent.Request) agent.Message{reply("收到")}})
	app.qa.toggleQA()
	settle(tester)
	field := func() ui.Rect {
		t.Helper()
		tester.Frame()
		bounds, found := tester.Find("问题")
		if !found {
			t.Fatal("missing draft")
		}
		return bounds
	}
	empty := field()
	if empty.H > 32 {
		t.Errorf("empty draft reserves %.0f pixels", empty.H)
	}
	tester.Type("第一行")
	tester.Key(ui.Shift, ui.KeyEnter)
	tester.Type("第二行")
	if two := field(); app.qa.input != "第一行\n第二行" || two.H < empty.H+10 {
		t.Fatalf("multiline draft %q: one=%v two=%v", app.qa.input, empty, two)
	}
	app.qa.input = strings.Repeat("较长的单行草稿", 16)
	if wrapped := field(); wrapped.H <= empty.H {
		t.Fatalf("wrapped draft did not grow: %v", wrapped)
	}
	app.qa.input = strings.Repeat("换行\n", 40)
	if long := field(); long.H <= empty.H || long.H > 160 {
		t.Fatalf("long draft height %v", long)
	}
	app.qa.input = "发出这条消息"
	field()
	tester.Key(0, ui.KeyEnter)
	if sent := field(); len(app.qa.qaSession(app.state.ActiveSpace().ID).turns) != 1 || app.qa.input != "" || sent != empty {
		t.Fatalf("send did not dock an empty draft: %v, draft %q", sent, app.qa.input)
	}
}

func TestOneBotWelcomeCenteredAboveDockedDraft(t *testing.T) {
	app, tester := newTestApp(t)
	setupOneBot(app, "key")
	app.showSpaceHome()
	app.qa.toggleQA()
	settle(tester)
	bounds := func(label string) ui.Rect {
		t.Helper()
		rect, found := tester.Find(label)
		if !found || rect.H == 0 || rect.W == 0 {
			t.Fatalf("missing %q: %v", label, rect)
		}
		return rect
	}
	draft := bounds("问题")
	send := bounds("发送 (Enter)")
	panel := bounds("调整 OneBot 宽度")
	if inset := panel.Y + panel.H - send.Y - send.H; inset < 0 || inset > 40 {
		t.Errorf("composer is not docked to the panel bottom: inset %.0f", inset)
	}
	checkWelcome := func(composerTop float32) {
		t.Helper()
		welcome, found := tester.AccessByRole(ui.RoleGroup, "新对话")
		if !found {
			t.Fatal("missing new conversation group")
		}
		above := welcome.Bounds.Y - panel.Y
		below := composerTop - welcome.Bounds.Y - welcome.Bounds.H
		// The tolerances follow the chrome's 1.5x spacing.
		if above < 24 || below < 24 || above-below > 32 || below-above > 32 {
			t.Errorf("welcome is not centered above the composer: above=%.0f below=%.0f", above, below)
		}
		for _, label := range []string{"向「Personal」提问", qaExamples[0], "提问时，读到的文档片段会发送给你设置的模型服务"} {
			text := bounds(label)
			if offset := (text.X + text.W/2) - (draft.X + draft.W/2); offset < -2 || offset > 2 {
				t.Errorf("%q is off center by %.0f", label, offset)
			}
		}
	}
	checkWelcome(draft.Y)
	app.qa.attachments = []oneBotAttachmentItem{{Part: agent.ContentPart{Name: "参考.md"}, Kind: "text"}}
	tester.Frame()
	chip := bounds("移除附件：参考.md")
	if chip.Y+chip.H > draft.Y || bounds("问题") != draft || bounds("发送 (Enter)") != send {
		t.Fatalf("attachment did not expand above the docked draft: chip=%v draft=%v", chip, bounds("问题"))
	}
	checkWelcome(chip.Y)
	if err := tester.Click("移除附件：参考.md"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if tester.HasText("移除附件：参考.md") || bounds("问题") != draft {
		t.Fatal("removing the last attachment moved the draft or left its chip behind")
	}
	checkWelcome(draft.Y)
}

func TestOneBotPresetRowsStayUnfilled(t *testing.T) {
	app, tester := qaApp(t, &scripted{steps: []func(agent.Request) agent.Message{reply("收到")}})
	app.showSpaceHome()
	app.qa.toggleQA()
	settle(tester)
	for _, question := range qaExamples {
		row, found := tester.Find(question)
		if !found || row.W < 16 || row.H < 16 {
			t.Fatalf("missing preset %q: %v", question, row)
		}
		sampleX, sampleY := int(row.X)+4, int(row.Y+row.H/2)
		for _, hovered := range []bool{false, true} {
			if hovered {
				tester.Move(row.X+row.W/2, row.Y+row.H/2)
				tester.Frame()
			}
			frame := tester.Image()
			if frame.RGBAAt(sampleX, sampleY) != frame.RGBAAt(int(row.X)-2, sampleY) {
				t.Errorf("preset %q has a filled background, hovered=%v", question, hovered)
			}
		}
	}
	if err := tester.Click(qaExamples[0]); err != nil {
		t.Fatal(err)
	}
	turns := app.qa.qaSession(app.state.ActiveSpace().ID).turns
	if len(turns) != 1 || turns[0].question != qaExamples[0] {
		t.Fatal("clicking a preset did not send that question")
	}
}

func TestNarrowSettingsUseFullWidthForContent(t *testing.T) {
	app, tester := newTestApp(t)
	tester.SetSize(640, 420)
	app.openSettings(tabGeneral)
	settle(tester)
	if err := tester.Click("选择设置页面"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if err := tester.Click("写作"); err != nil {
		t.Fatalf("%v: %v", err, tester.Texts())
	}
	tester.Frame()
	first, ok := tester.Find("默认复制纯文本")
	if !ok || first.X > 95 || first.X+first.W < 640-95 {
		t.Fatalf("first switch does not span the narrow page: %v", first)
	}
	// The switch now owns its caption, so Find reports only the part
	// inside the scroll viewport. Check the lower group after scrolling.
	scrollIntoView(tester, "打字机滚动", 640, 420)
	label, found := tester.Find("打字机滚动")
	if app.settingsTab != tabWriting || !found || label.X > 95 {
		t.Fatalf("page %q still reserves a navigation rail: %v", app.settingsTab, label)
	}
	before := app.prefs.Typewriter
	tester.ClickAt(label.X+label.W-8, label.Y+label.H/2)
	tester.Frame()
	if app.prefs.Typewriter == before {
		t.Fatal("the trailing part of the settings row did not toggle its switch")
	}
	tester.SetSize(1120, 760)
	settle(tester)
	if _, found := tester.Find("选择设置页面"); found || !tester.HasText("快捷键") || app.settingsTab != tabWriting {
		t.Fatal("wide navigation did not return to the same page")
	}
}

func TestWorkspaceHomeResumesOnlyItsOwnDocuments(t *testing.T) {
	app, tester := newTestApp(t)
	app.prefs.ShowRecentDocuments = true
	app.open("Journal/Ideas.md")
	app.open("Welcome.md")
	app.closeShownDoc()
	other := app.state.Add("Other", t.TempDir())
	app.history = append(app.history, place{space: other.ID, rel: "Private.md"}, place{space: app.state.ActiveSpace().ID, rel: "Gone.md"})
	settle(tester)
	if !tester.HasText("最近打开") || tester.HasText("继续打开：Private.md") || tester.HasText("继续打开：Gone.md") {
		t.Fatal("home must show only recent documents of this space")
	}
	if err := tester.Click("继续打开：Journal/Ideas.md"); err != nil {
		t.Fatal(err)
	}
	if app.doc == nil || app.doc.rel != "Journal/Ideas.md" {
		t.Fatal("recent document was not opened")
	}
}

func TestWorkspaceHomeRecentHierarchyAndAlignment(t *testing.T) {
	app, tester := newTestApp(t)
	app.prefs.ShowRecentDocuments = true
	app.open("Journal/Ideas.md")
	app.open("Welcome.md")
	app.closeShownDoc()
	settle(tester)

	newDocBtn, ok := tester.Find("新建文档")
	if !ok {
		t.Fatal("missing primary home button")
	}
	paletteBtn, ok := tester.Find("命令栏")
	if !ok {
		t.Fatal("missing palette home button")
	}
	heading, ok := tester.Find("最近打开")
	if !ok {
		t.Fatal("missing recent heading")
	}
	firstRow, ok := tester.Find("继续打开：Welcome.md")
	if !ok {
		t.Fatal("missing first recent row")
	}

	btnCenter := (newDocBtn.X + paletteBtn.X + paletteBtn.W) / 2
	rowCenter := firstRow.X + firstRow.W/2
	if diff := btnCenter - rowCenter; diff < -2 || diff > 2 {
		t.Errorf("hero buttons are not centered over the recent list: heroCenter=%.1f rowCenter=%.1f", btnCenter, rowCenter)
	}
	clearBtn, hasClear := tester.Find("清空最近打开")
	nested, hasNested := tester.Find("继续打开：Journal/Ideas.md")
	if !hasClear || !hasNested {
		t.Fatal("missing clear action or recent row with a folder")
	}
	// Compare visible ink, not the padded hit areas of the buttons.
	frame := tester.Image()
	x0, x1 := int(heading.X), int(clearBtn.X+clearBtn.W)
	inkEdges := func(r ui.Rect) (int, int) {
		left, right := x1, x0
		bg := frame.RGBAAt((x0+x1)/2, int(r.Y)+2)
		for y := int(r.Y) + 2; y < int(r.Y+r.H)-2; y++ {
			for x := x0; x < x1; x++ {
				if frame.RGBAAt(x, y) != bg {
					left, right = min(left, x), max(right, x)
				}
			}
		}
		return left, right
	}
	left, right := inkEdges(clearBtn)
	icon, folder := inkEdges(nested)
	if left >= right || icon >= folder || absInt(icon-left) > 2 || absInt(folder-right) > 2 {
		t.Errorf("recent icon and folder [%d,%d] do not align with the header [%d,%d]", icon, folder, left, right)
	}
	heroToRecent := heading.Y - (newDocBtn.Y + newDocBtn.H)
	headingToRow := firstRow.Y - (heading.Y + heading.H)
	if heroToRecent < 40 {
		t.Errorf("hero and recent section are too close: gap=%.1f", heroToRecent)
	}
	if headingToRow < 8 || headingToRow > 20 {
		t.Errorf("heading and recent list gap out of range: gap=%.1f", headingToRow)
	}
	if heroToRecent < headingToRow*2.5 {
		t.Errorf("recent heading is not visually grouped with its list: heroToRecent=%.1f headingToRow=%.1f", heroToRecent, headingToRow)
	}
}

func TestWorkspaceHomeClearRecentsStaysQuiet(t *testing.T) {
	app, tester := newTestApp(t)
	app.prefs.ShowRecentDocuments = true
	app.open("Journal/Ideas.md")
	app.open("Welcome.md")
	app.closeShownDoc()
	settle(tester)

	clearBtn, ok := tester.Find("清空最近打开")
	if !ok || clearBtn.W < 16 || clearBtn.H < 16 {
		t.Fatalf("missing clear-recents button: %v", clearBtn)
	}
	frame := tester.Image()
	bg := frame.RGBAAt(int(clearBtn.X)-4, int(clearBtn.Y+clearBtn.H/2))
	if inside := frame.RGBAAt(int(clearBtn.X)+2, int(clearBtn.Y)+2); inside != bg {
		t.Fatalf("clear-recents button has a filled background at rest: inside=%v bg=%v", inside, bg)
	}
	if err := tester.Click("清空最近打开"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if tester.HasText("清空最近打开") {
		t.Fatal("clearing recents did not hide the empty recent list")
	}
}

func TestWorkspaceHomeRecentLimitTenAndOverflow(t *testing.T) {
	app, tester := newTestApp(t)
	app.prefs.ShowRecentDocuments = true
	app.state.ClearRecent(app.state.ActiveSpace().ID)
	for i := 1; i <= 12; i++ {
		rel := fmt.Sprintf("Notes/Item %02d.md", i)
		if err := vault.Write(root(app), rel, "# Item\n"); err != nil {
			t.Fatal(err)
		}
	}
	app.refreshTree()

	// Exactly 10 eligible files: all 10 shown without overflow ellipsis.
	for i := 1; i <= 10; i++ {
		app.open(fmt.Sprintf("Notes/Item %02d.md", i))
	}
	app.closeShownDoc()
	tester.SetSize(1200, 1100)
	settle(tester)
	for i := 1; i <= 10; i++ {
		label := fmt.Sprintf("继续打开：Notes/Item %02d.md", i)
		if _, ok := tester.Find(label); !ok {
			t.Fatalf("missing recent row %q when 10 files exist", label)
		}
	}
	if _, overflow := tester.Find("还有其他最近打开的文件"); overflow {
		t.Fatal("unexpected overflow ellipsis when only 10 files exist")
	}

	// 12 eligible files: only the 10 newest appear, plus the overflow ellipsis.
	app.open("Notes/Item 11.md")
	app.open("Notes/Item 12.md")
	app.closeShownDoc()
	settle(tester)
	for i := 3; i <= 12; i++ {
		label := fmt.Sprintf("继续打开：Notes/Item %02d.md", i)
		if _, ok := tester.Find(label); !ok {
			t.Fatalf("missing recent row %q among newest 10", label)
		}
	}
	for i := 1; i <= 2; i++ {
		label := fmt.Sprintf("继续打开：Notes/Item %02d.md", i)
		if _, ok := tester.Find(label); ok {
			t.Fatalf("stale recent row %q should be truncated past 10", label)
		}
	}
	if _, overflow := tester.Find("还有其他最近打开的文件"); !overflow {
		t.Fatal("missing overflow ellipsis when more than 10 recent files exist")
	}
}

func TestWorkspaceHomeRecentHoverHidesAdjacentSeparators(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%t", dark), func(t *testing.T) {
			app, tester := newTestApp(t)
			app.prefs.ShowRecentDocuments = true
			for i := 1; i <= 11; i++ {
				rel := fmt.Sprintf("Notes/Hover %02d.md", i)
				if err := vault.Write(root(app), rel, "# Hover\n"); err != nil {
					t.Fatal(err)
				}
			}
			app.refreshTree()
			for i := 1; i <= 11; i++ {
				app.open(fmt.Sprintf("Notes/Hover %02d.md", i))
			}
			app.closeShownDoc()
			tester.SetDark(dark)
			tester.SetSize(1200, 1200)
			tester.Move(10, 10)
			settle(tester)

			rows := make([]ui.Rect, 10)
			for i := range 10 {
				label := fmt.Sprintf("继续打开：Notes/Hover %02d.md", 11-i)
				r, ok := tester.Find(label)
				if !ok {
					t.Fatalf("missing recent row %q", label)
				}
				rows[i] = r
			}
			moreRow, ok := tester.Find("还有其他最近打开的文件")
			if !ok {
				t.Fatal("missing overflow ellipsis row")
			}

			// Resting rows blend into the home page in both themes.
			restImg := tester.Image()
			sampleX := int(rows[0].X + rows[0].W/2)
			surface := restImg.RGBAAt(sampleX, int(rows[0].Y)-8)
			if got := restImg.RGBAAt(sampleX, int(rows[0].Y+rows[0].H/2)); got != surface {
				t.Errorf("recent list has a separate fill: row=%v page=%v", got, surface)
			}

			sepY := func(i int) int {
				// Separator sits in the 1px gap immediately above row i+1 (or moreRow for i==9).
				return int(rows[i].Y + rows[i].H)
			}
			// At rest, all separators between rows (0..8) and before ellipsis (9) are visible.
			for i := range 10 {
				got := restImg.RGBAAt(sampleX, sepY(i))
				if got == surface {
					t.Fatalf("separator %d is invisible at rest: got=%v surface=%v (moreRow=%+v)", i, got, surface, moreRow)
				}
			}

			checkHover := func(hoverIdx int, hidden ...int) {
				tester.Move(rows[hoverIdx].X+rows[hoverIdx].W/2, rows[hoverIdx].Y+rows[hoverIdx].H/2)
				tester.Frame()
				img := tester.Image()
				if img.RGBAAt(sampleX, int(rows[hoverIdx].Y+rows[hoverIdx].H/2)) == surface {
					t.Fatalf("hovering row %d did not highlight it", hoverIdx)
				}
				for i := range 10 {
					r, ok := tester.Find(fmt.Sprintf("继续打开：Notes/Hover %02d.md", 11-i))
					if !ok || r.Y != rows[i].Y {
						t.Fatalf("hovering row %d shifted row %d: was %v now %v", hoverIdx, i, rows[i].Y, r.Y)
					}
					got := img.RGBAAt(sampleX, sepY(i))
					wantHidden := slices.Contains(hidden, i)
					if wantHidden && got != surface {
						t.Fatalf("hovering row %d did not hide separator %d: got=%v surface=%v", hoverIdx, i, got, surface)
					}
					if !wantHidden && got == surface {
						t.Fatalf("hovering row %d unexpectedly hid separator %d: got=%v", hoverIdx, i, got)
					}
				}
			}
			checkHover(0, 0)
			checkHover(1, 0, 1)
			checkHover(9, 8, 9)
		})
	}
}

// Home recent items must not pop up a redundant hover tooltip when their title
// and folder already fit cleanly; tooltips appear only when text is truncated.
func TestWorkspaceHomeRecentNoRedundantTooltip(t *testing.T) {
	app, tester := newTestApp(t)
	app.prefs.ShowRecentDocuments = true
	shortRel := "Notes/Clear Name.md"
	longRel := "Notes/这是一个非常非常非常非常非常非常非常非常非常非常长的文件标题名称用于验证截断后按需显示悬停提示.md"
	for _, rel := range []string{shortRel, longRel} {
		if err := vault.Write(root(app), rel, "# Doc\n"); err != nil {
			t.Fatal(err)
		}
	}
	app.refreshTree()
	app.open(shortRel)
	app.open(longRel)
	app.closeShownDoc()
	tester.SetSize(1200, 900)
	settle(tester)

	shortRow, ok := tester.Find("继续打开：" + shortRel)
	if !ok {
		t.Fatalf("missing short recent row %q", shortRel)
	}
	tester.Move(shortRow.X+shortRow.W/2, shortRow.Y+shortRow.H/2)
	tester.Frame()
	tester.Advance(2 * time.Second)
	tester.Frame()
	if slices.Contains(tester.Texts(), shortRel) {
		t.Fatalf("unexpected redundant tooltip %q on visible home recent row: %q", shortRel, tester.Texts())
	}

	longRow, ok := tester.Find("继续打开：" + longRel)
	if !ok {
		t.Fatalf("missing long recent row %q", longRel)
	}
	tester.Move(longRow.X+longRow.W/2, longRow.Y+longRow.H/2)
	tester.Frame()
	tester.Advance(2 * time.Second)
	tester.Frame()
	if !slices.Contains(tester.Texts(), longRel) {
		t.Fatalf("expected truncated home recent row to reveal full path tooltip %q, texts=%q", longRel, tester.Texts())
	}
}

func TestWorkspaceHomeSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to render space home")
	for _, tc := range []struct {
		name  string
		dark  bool
		width int
		h     int
		extra int
	}{
		{name: "home-light", width: 1200, h: 760, extra: 9},
		{name: "home-dark", dark: true, width: 1200, h: 760, extra: 9},
		{name: "home-narrow", width: 640, h: 420, extra: 9},
		{name: "home-ten", width: 1200, h: 1000, extra: 7},
		{name: "home-few", width: 1200, h: 760},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, tester := newTestApp(t)
			app.prefs.ShowRecentDocuments = true
			// Cover both the overflow hint and lists that fit without it.
			for i := 1; i <= tc.extra; i++ {
				rel := fmt.Sprintf("Notes/Reading %02d.md", i)
				if err := vault.Write(root(app), rel, "# Reading notes\n"); err != nil {
					t.Fatal(err)
				}
				app.open(rel)
			}
			if err := vault.Write(root(app), "Notes/Weekly/Design Review.md", "# Design Review\n"); err != nil {
				t.Fatal(err)
			}
			app.refreshTree()
			app.open("Notes/Weekly/Design Review.md")
			app.open("Journal/Ideas.md")
			app.open("Welcome.md")
			app.closeShownDoc()
			if tc.dark {
				tester.SetDark(true)
			}
			tester.SetSize(tc.width, tc.h)
			settle(tester)
			tester.Frame()
			savePNG(t, filepath.Join(dir, tc.name+".png"), tester)
			if tc.name == "home-narrow" {
				tester.Scroll(200, 200, 0, 1000)
				tester.Move(10, 10)
				settle(tester)
				savePNG(t, filepath.Join(dir, tc.name+"-scrolled.png"), tester)
			}
		})
	}
}

func TestWorkspaceSearchExposesCurrentResult(t *testing.T) {
	app, tester := newTestApp(t)
	app.openPalette()
	app.palette.query = "Welcome"
	settle(tester)
	results := app.results()
	if len(results) == 0 {
		t.Fatal("expected a document result")
	}
	if _, found := tester.AccessByRole(ui.RoleListBox, "搜索结果"); !found {
		t.Fatal("search results are not exposed as a list")
	}
	if option, found := tester.AccessByRole(ui.RoleOption, results[0].title); !found || !option.Selected {
		t.Fatal("current result has no option role")
	}
}

func TestOneBotAttachmentListLeavesRoomForDraft(t *testing.T) {
	app, tester := newTestApp(t)
	setupOneBot(app, "key")
	tester.SetSize(640, 420)
	app.prefs.OneBotWidth = 280
	app.qa.toggleQA()
	for index := range oneBotMaxAttachments {
		app.qa.attachments = append(app.qa.attachments, oneBotAttachmentItem{Part: agent.ContentPart{Name: fmt.Sprintf("一个较长的附件名称-%02d.md", index)}})
	}
	settle(tester)
	field, found := tester.Find("问题")
	send, canSend := tester.Find("发送 (Enter)")
	if !found || field.H < 20 || !canSend || send.H < 24 || send.Y+send.H > 420 {
		t.Fatalf("attachments pushed the draft or send button off-screen: field=%v send=%v", field, send)
	}
	splitter, found := tester.Find("调整 OneBot 宽度")
	if !found {
		t.Fatal("missing OneBot panel")
	}
	hint, visible := tester.Find("提问时，读到的文档片段会发送给你设置的模型服务")
	if !visible || hint.H < 12 || hint.Y < splitter.Y || hint.Y+hint.H > field.Y {
		t.Fatalf("welcome header notice is not visible above attachments: %v", hint)
	}
	tester.Scroll(field.X+field.W/2, splitter.Y+36, 0, 360)
	tester.Frame()
	lastPreset := fileQAExamples[len(fileQAExamples)-1]
	preset, visible := tester.Find(lastPreset)
	if !visible || preset.H < 12 || preset.Y < splitter.Y || preset.Y+preset.H > field.Y {
		t.Fatalf("welcome cannot scroll to its final preset %q: %v", lastPreset, preset)
	}
	if after, found := tester.Find("发送 (Enter)"); !found || after != send {
		t.Fatalf("scrolling welcome moved the composer: %v to %v", send, after)
	}
}
