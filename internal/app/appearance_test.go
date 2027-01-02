package app

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"github.com/OUBIGFA/FreeFolio/internal/space"
)

// Measure the painted face, including its outer pixels. A downward shadow
// can make a geometrically centered segment look low inside its track.
func TestSegmentPaintCentered(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, scale := range []float32{1, 1.25, 1.5} {
			t.Run(fmt.Sprintf("dark=%t/scale=%g", dark, scale), func(t *testing.T) {
				selected := 0
				var track ui.Rect
				tt := ui.NewTester(func(c *ui.Context) {
					ui.Row(c).Padding(12).Children(func() {
						track = segmentedChoice(c, &selected, "系统", "衬线", "楷体", "等宽").Bounds()
					})
				}, 340, 80)
				tt.SetDark(dark)
				tt.SetScale(scale)
				for i, name := range []string{"系统", "衬线", "楷体", "等宽"} {
					if i == 0 {
						if err := tt.Click(name); err != nil {
							t.Fatal(err)
						}
					} else {
						tt.Key(0, ui.KeyRight)
					}
					tt.Frame()
					if selected != i {
						t.Fatalf("selected %d, want %d", selected, i)
					}
					img := tt.Image()
					r, ok := tt.Find(name)
					if !ok {
						t.Fatal(name)
					}
					px := float64(img.Bounds().Dx()) / 340
					x := int(float64(r.X-4) * px) // in the segment's padding, clear of the glyphs
					top := int(math.Round(float64(track.Y) * px))
					bottom := int(math.Round(float64(track.Y+track.H)*px)) - 1
					at := func(y int) color.NRGBA { return color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA) }
					face := at((top + bottom) / 2)
					if face == at(top+1) {
						t.Fatal("selected face blends into its track")
					}
					first, last := top, bottom
					for first < bottom && at(first) != face {
						first++
					}
					for last > top && at(last) != face {
						last--
					}
					above, below := first-top, bottom-last
					if above < 2 || below < 2 || above-below > 1 || below-above > 1 {
						t.Fatalf("%s: upper and lower insets %d, %d pixels", name, above, below)
					}
				}
			})
		}
	}
}

func TestSidebarPositionAndSettingsExit(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.SetTitleBar(windowsTitleBar)
	for _, side := range []string{"右侧", "左侧", "右侧"} {
		a.openSettings(tabAppearance)
		tt.Frame()
		if err := tt.Click(side); err != nil {
			t.Fatal(err)
		}
		back, ok := tt.Find("返回")
		if !ok || back.X > 200 || back.Y > 80 {
			t.Fatalf("settings back is outside the rail head: %+v", back)
		}
		if err := tt.Click("返回"); err != nil || a.settingsOpen {
			t.Fatalf("exit failed: %v", err)
		}
		settle(tt)
		collapse, ok := tt.Find("收起侧边栏")
		wantLeft := side == "左侧"
		if !ok || (collapse.X < 600) != wantLeft {
			t.Fatalf("sidebar on %s: collapse at %+v", side, collapse)
		}
		if search, ok := tt.Find("搜索或打开文档"); !ok || search.Y < 680 {
			t.Fatalf("sidebar on %s: search not in bottom bar: %+v", side, search)
		}
		next, err := New(a.cfg)
		if err != nil || next.prefs.SidebarLeft != wantLeft {
			t.Fatalf("sidebar position after reopening: %v", err)
		}
		a.toggleSidebar()
		tt.Frame()
		edge := float32(1197)
		if wantLeft {
			edge = 3
		}
		tt.Move(1200-edge, 400)
		if a.peek {
			t.Fatal("sidebar peeked from the opposite edge")
		}
		tt.Move(edge, 400)
		if !a.peek {
			t.Fatal("sidebar failed to peek from the chosen edge")
		}
		a.toggleSidebar()
		tt.Move(600, 400)
	}
	tt.SetSize(640, 420)
	a.openSettings(tabAppearance)
	tt.Frame()
	back, ok := tt.Find("返回")
	if !ok || back.Y < 0 || back.Y+back.H > 80 {
		t.Fatalf("minimum window exit: %+v", back)
	}
}

func TestOneBotPositionSettingPersists(t *testing.T) {
	a, tt := newTestApp(t)
	setupOneBot(a, "key")
	a.qa.open, a.qa.input = true, "unsent draft"
	a.prefs.OneBotWidth = 420
	if a.prefs.OneBotLeft {
		t.Fatal("OneBot should start on the right")
	}
	a.openSettings(tabAI)
	settle(tt)
	if !tt.HasText("OneBot 位置") || !tt.HasText("左侧") || !tt.HasText("右侧") || !tt.HasText("上") || !tt.HasText("下") {
		t.Fatalf("OneBot position setting is missing: %v", tt.Texts())
	}
	if err := tt.Click("左侧"); err != nil {
		t.Fatal(err)
	}
	if !a.prefs.OneBotLeft {
		t.Fatal("left position was not applied")
	}
	a.waitPrefsSave()
	reloaded, err := a.prefStore.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !reloaded.OneBotLeft || reloaded.OneBotWidth != 420 || a.qa.input != "unsent draft" {
		t.Fatal("changing position lost the saved width, side or draft")
	}
	if err := tt.Click("右侧"); err != nil || a.prefs.OneBotLeft {
		t.Fatalf("could not switch back to the right: %v", err)
	}
	for _, choice := range []struct {
		label string
		value string
	}{
		{label: "上", value: "top"},
		{label: "下", value: "bottom"},
	} {
		if err := tt.Click(choice.label); err != nil {
			t.Fatal(err)
		}
		if a.prefs.OneBotPosition != choice.value || a.qa.oneBotPosition() != map[string]int{"top": oneBotTop, "bottom": oneBotBottom}[choice.value] {
			t.Fatalf("could not switch to %s: position=%q", choice.label, a.prefs.OneBotPosition)
		}
		a.waitPrefsSave()
		saved, err := a.prefStore.Load()
		if err != nil || saved.OneBotPosition != choice.value {
			t.Fatalf("position %s was not saved: %q, %v", choice.label, saved.OneBotPosition, err)
		}
	}
}

// The miniature window must keep its brand at the leading edge when the
// selected sidebar position changes, just like the application window.
func TestAppearancePreviewBrandStaysAtWindowStart(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.appearancePreview, 680, 350)
	for _, left := range []bool{false, true, false} {
		a.prefs.SidebarLeft = left
		tt.Frame()
		frame, ok := tt.Find("外观预览")
		if !ok {
			t.Fatal("appearance preview is missing")
		}
		logo, ok := tt.Find("FreeFolio")
		if !ok || logo.X < frame.X || logo.X > frame.X+40 || logo.Y < frame.Y || logo.Y+logo.H > frame.Y+34 {
			t.Errorf("left=%v: preview brand %+v is not at the start of %+v", left, logo, frame)
		}
		count := 0
		for _, text := range tt.Texts() {
			if text == "FreeFolio" {
				count++
			}
		}
		if count != 1 {
			t.Errorf("left=%v: got %d preview brands, want one", left, count)
		}
	}
	// Right sidebar with left OneBot also keeps a single brand at preview top-left.
	a.prefs.SidebarLeft = false
	a.prefs.OneBotLeft = true
	a.qa.open = true
	settle(tt)
	frame, ok := tt.Find("外观预览")
	logo, logoOK := tt.Find("FreeFolio")
	if !ok || !logoOK || logo.X < frame.X || logo.X > frame.X+40 || logo.Y < frame.Y || logo.Y+logo.H > frame.Y+34 {
		t.Fatalf("right sidebar + left OneBot: preview brand %+v is not at top-left of %+v", logo, frame)
	}
}

func TestWorkspaceToolbarPositionSetting(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1440, 1020)
	a.openSettings(tabAppearance)
	settle(tt)
	if a.prefs.WorkspaceToolbarTop {
		t.Fatal("new workspace toolbar should start at the bottom")
	}
	for _, top := range []bool{true, false} {
		row, ok := tt.Find("工作区工具栏位置")
		if !ok {
			t.Fatal("missing toolbar position setting")
		}
		name := "底部"
		if top {
			name = "顶部"
		}
		for _, el := range tt.AccessAll() {
			if el.Name == name && !el.Offscreen && math.Abs(float64(el.Bounds.Y+el.Bounds.H/2-row.Y-row.H/2)) < 12 {
				tt.ClickAt(el.Bounds.X+el.Bounds.W/2, el.Bounds.Y+el.Bounds.H/2)
				break
			}
		}
		settle(tt)
		a.waitPrefsSave()
		p, err := a.prefStore.Load()
		if err != nil || p.WorkspaceToolbarTop != top || p.SidebarEdge != "" {
			t.Fatalf("top=%t: position not saved independently: %v", top, err)
		}
		preview, ok := tt.Find("外观预览")
		settings, hasSettings := tt.Find("新建便签")
		if !ok || !hasSettings || settings.Y < preview.Y || settings.Y > preview.Y+preview.H || (settings.Y < preview.Y+32) != top {
			t.Fatalf("top=%t: preview=%v sticky action=%v", top, preview, settings)
		}
		if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
			savePNG(t, filepath.Join(dir, fmt.Sprintf("appearance-toolbar-top-%t.png", top)), tt)
		}
	}
}

func TestWorkspaceToolbarNarrowAppearance(t *testing.T) {
	a, tt := newTestApp(t)
	defer i18n.SetLanguage("zh-Hans")
	a.prefs.Language = "en"
	a.applyLanguage()
	tt.SetSize(640, 420)
	tt.SetDark(true)
	tt.SetScale(1.25)
	a.prefs.WorkspaceToolbarTop = true
	a.openSettings(tabAppearance)
	settle(tt)
	label := i18n.T("工作区工具栏位置")
	scrollIntoView(tt, label, 640, 420)
	r, ok := tt.Find(label)
	if !ok || r.Y < 0 || r.Y+r.H > 420 || r.X+r.W > 640 {
		t.Fatalf("narrow toolbar setting: %v", r)
	}
	if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
		savePNG(t, filepath.Join(dir, "appearance-narrow-en.png"), tt)
	}
}

func TestAppearancePreviewFollowsOpenOneBot(t *testing.T) {
	a, _ := newTestApp(t)
	a.prefs.SidebarLeft = true
	tt := ui.NewTester(a.appearancePreview, 680, 350)
	if tt.HasText("OneBot") {
		t.Fatal("closed OneBot took space in the preview")
	}
	a.qa.open = true
	for _, edge := range []string{"", "top", "bottom"} {
		a.prefs.SidebarEdge = edge
		for _, left := range []bool{false, true} {
			a.prefs.OneBotLeft = left
			settle(tt)
			chat, ok := tt.Find("OneBot")
			frame, found := tt.Find("外观预览")
			pageStart := frame.X
			if edge == "" {
				pageStart += 136 // The miniature sidebar stays on the left.
			}
			center := (pageStart + frame.X + frame.W) / 2
			if !ok || !found || chat.X < pageStart || left && chat.X+chat.W > center || !left && chat.X < center {
				t.Fatalf("edge=%q left=%v: OneBot %+v frame %+v", edge, left, chat, frame)
			}
		}
	}
}

func TestAppearancePreviewUsesSpaceOneBotInFileMode(t *testing.T) {
	a, _ := newTestApp(t)
	a.qa.setOneBotOpen(true)
	if !a.openSystemFile(externalFile(t, "Outside.md", "# Outside")) {
		t.Fatal("open file")
	}
	tt := ui.NewTester(a.appearancePreview, 680, 350)
	settle(tt)
	if a.qa.open || !tt.HasText("OneBot") {
		t.Fatal("preview did not retain the space layout")
	}
}

func TestAppearancePreviewFollowsTopAndBottomOneBot(t *testing.T) {
	a, _ := newTestApp(t)
	a.prefs.SidebarLeft = true
	a.prefs.SidebarEdge = ""
	a.qa.open = true
	tt := ui.NewTester(a.appearancePreview, 680, 350)
	for _, edge := range []string{"", "top", "bottom"} {
		a.prefs.SidebarEdge = edge
		for _, position := range []struct {
			value int
			label string
		}{
			{value: oneBotTop, label: "top"},
			{value: oneBotBottom, label: "bottom"},
		} {
			a.prefs.OneBotPosition = []string{"left", "right", "top", "bottom"}[position.value]
			settle(tt)
			frame, frameOK := tt.Find("外观预览")
			chat, chatOK := tt.Find("OneBot")
			if !frameOK || !chatOK {
				t.Fatalf("edge=%q %s: preview is missing frame or OneBot", edge, position.label)
			}
			center := frame.Y + frame.H/2
			if position.value == oneBotTop && chat.Y+chat.H > center || position.value == oneBotBottom && chat.Y < center {
				t.Fatalf("edge=%q %s: OneBot is on the wrong edge: chat=%+v frame=%+v", edge, position.label, chat, frame)
			}
		}
	}
}

func TestAppearancePreviewTitleCentersOverPage(t *testing.T) {
	a, _ := newTestApp(t)
	a.navigation.three = false
	tt := ui.NewTester(a.appearancePreview, 680, 350)
	for _, edge := range []string{"", "top", "bottom"} {
		a.prefs.SidebarEdge = edge
		for _, left := range []bool{false, true} {
			a.prefs.SidebarLeft, a.prefs.OneBotLeft = left, left
			a.qa.open = edge != ""
			settle(tt)
			checkEditorTitle(t, tt, "自由美好.md", 34)
		}
	}
}

func TestAppearancePreviewMatchesAllSidebarModesAndThreePane(t *testing.T) {
	for _, tc := range []struct {
		name  string
		left  bool
		edge  string
		three bool
	}{
		{name: "left-2pane", left: true},
		{name: "left-3pane", left: true, three: true},
		{name: "right-2pane", left: false},
		{name: "right-3pane", left: false, three: true},
		{name: "top-bar", left: true, edge: "top"},
		{name: "bottom-bar", left: true, edge: "bottom"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := newTestApp(t)
			a.prefs.SidebarLeft = tc.left
			a.prefs.SidebarEdge = tc.edge
			a.navigation.three = tc.three
			tt := ui.NewTester(a.appearancePreview, 680, 350)
			tt.Frame()
			tt.Frame()
			frame, ok := tt.Find("外观预览")
			if !ok {
				t.Fatal("missing appearance preview")
			}
			search, searchOK := tt.Find("搜索")
			sticky, stickyOK := tt.Find("新建便签")
			if !searchOK || !stickyOK || sticky.W < 10 || sticky.X < search.X+search.W+4 || sticky.X+sticky.W > frame.X+frame.W-8 ||
				math.Abs(float64(sticky.Y+sticky.H/2-search.Y-search.H/2)) > 2 {
				t.Fatalf("preview sticky icon %+v should follow search %+v inside %+v", sticky, search, frame)
			}
			logo, ok := tt.Find("FreeFolio")
			if !ok || logo.X < frame.X || logo.X > frame.X+40 || logo.Y < frame.Y || logo.Y+logo.H > frame.Y+34 {
				t.Fatalf("brand %+v not at preview start of %+v", logo, frame)
			}
			if tc.three {
				if !tt.HasText("笔记列表") {
					t.Fatal("3-pane preview missing note-list column")
				}
			}
			if tc.edge == "" {
				img := tt.Image()
				y := int(frame.Y + 150)
				dock := 1 + 136
				if tc.three {
					dock += 96
				}
				x, step := int(frame.X)+dock-1, 1
				if !tc.left {
					x, step = int(frame.X+frame.W)-dock, -1
				}
				checkPaneSeam(t, img, x, y, step)
				if tc.three && img.RGBAAt(x-step*workspaceGutter, y) == img.RGBAAt(x-step*(100+workspaceGutter), y) {
					t.Fatal("preview note column lost its distinct background")
				}
			}
		})
	}
}

func checkPaneSeam(t *testing.T, img *image.RGBA, x, y, step int) {
	t.Helper()
	side, line, paper := img.RGBAAt(x-workspaceGutter*step, y), img.RGBAAt(x, y), img.RGBAAt(x+step, y)
	for i := range workspaceGutter {
		if img.RGBAAt(x-i*step, y) != line {
			t.Fatalf("uneven gutter at %d", x-i*step)
		}
	}
	if line == side || line == paper || paper != img.RGBAAt(x+step*12, y) {
		t.Fatalf("expected a single continuous gutter at x=%d: side=%v line=%v paper=%v interior=%v", x, side, line, paper, img.RGBAAt(x+step*12, y))
	}
}

// A second translucent stroke on the same pixels changes the color without
// changing the width. Compare with the unbroken parts of the same dividers.
func TestWorkspaceDividerContinuity(t *testing.T) {
	for _, tc := range []struct {
		name, position           string
		left, three, dark, split bool
		scale                    float32
	}{
		{"left-chat", "left", false, false, false, false, 1},
		{"right-chat", "right", true, true, true, false, 1.25},
		{"split", "left", false, false, true, true, 1.5},
		{"top-chat", "top", true, false, false, false, 1.25},
		{"bottom-chat", "bottom", false, true, true, false, 1},
		{"closed", "", true, false, false, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			if tc.split {
				a.openSplit(a.state.ActiveSpace(), "Journal/Ideas.md", false, false)
			}
			a.prefs.SidebarLeft, a.prefs.NoteListHidden = tc.left, !tc.three
			a.prefs.OneBotPosition, a.prefs.OneBotWidth = tc.position, 321
			a.qa.open = tc.position != ""
			tt.SetSize(1840, 820)
			tt.SetDark(tc.dark)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.SetScale(tc.scale)
			settle(tt)
			bar, ok := tt.Find("工作区工具栏")
			if !ok || bar.Y < 600 || a.navigation.three != tc.three {
				t.Fatalf("unexpected layout: bar=%v three=%v", bar, a.navigation.three)
			}
			px := func(dip float32) int { return int(math.Round(float64(dip * tc.scale))) }
			width := px(workspaceGutter)
			dock := a.sidebarW()
			if tc.three {
				dock += a.navigation.width
			}
			x := px(1840 - dock)
			if tc.left {
				x = px(dock) - width
			}
			img := tt.Image()
			footer := px(bar.Y)
			if tc.split {
				grip, ok := tt.Find("调整分屏 1 大小")
				if !ok {
					t.Fatal("missing split divider")
				}
				x, y := px(grip.X+grip.W/2), px(grip.Y)
				if img.RGBAAt(x, y) != img.RGBAAt(x+width, y) {
					t.Error("split divider overpainted the top edge")
				}
			}
			for i := 0; i < width; i++ {
				side := img.RGBAAt(x+i, px(18))
				if got := img.RGBAAt(x+i, px(410)); got != side {
					t.Errorf("dock line at x=%d changed from %v to %v below the toolbar", x+i, side, got)
				}
				line := img.RGBAAt(px(20), footer+i)
				if line == img.RGBAAt(px(20), footer+width+1) {
					t.Fatal("missing footer line")
				}
				for col := 0; col < img.Bounds().Dx(); col++ {
					if got := img.RGBAAt(col, footer+i); got != line {
						t.Fatalf("footer at (%d,%d)=%v, want one continuous stroke %v", col, footer+i, got, line)
					}
				}
			}
		})
	}
}

func TestFileBrowserToolbarDivider(t *testing.T) {
	for _, tc := range []struct {
		mode, position string
		dark           bool
		scale          float32
	}{
		{"paper", "right", false, 1},
		{"split", "left", true, 1.25},
		{"paper", "top", false, 1.5},
		{"split", "bottom", true, 1},
		{"empty", "", false, 1.25},
		{"empty", "right", true, 1.5},
	} {
		t.Run(tc.mode+"-"+tc.position, func(t *testing.T) {
			a, tt := newTestApp(t)
			if !a.openSystemFile(externalFile(t, "Outside.md", "# Outside")) {
				t.Fatal("open file")
			}
			switch tc.mode {
			case "split":
				a.addSplitPane()
			case "empty":
				a.prefs.Files.KeepOpen = true
				a.closeFileTab(a.fileTabShown())
			}
			a.prefs.OneBotPosition, a.qa.open = tc.position, tc.position != ""
			bar := windowsTitleBar
			if tc.mode == "split" {
				bar = ui.TitleBar{Height: 46, Left: 78}
			}
			tt.SetTitleBar(bar)
			tt.SetSize(1420, 800)
			tt.SetDark(tc.dark)
			tt.SetScale(tc.scale)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			settle(tt)
			img := tt.Image()
			px := func(dip float32) int { return int(math.Round(float64(dip * tc.scale))) }
			if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
				savePNG(t, filepath.Join(dir, "file-toolbar-"+tc.mode+"-"+tc.position+".png"), tt)
			}
			top, width := px(max(bar.Height, fileBarHeight)), px(workspaceGutter)
			want := color.RGBA{0xe5, 0xe5, 0xea, 0xff}
			if tc.dark {
				want = color.RGBA{0x06, 0x06, 0x07, 0xff}
			}
			for y := top; y < top+width; y++ {
				for x := 0; x < img.Bounds().Dx(); x++ {
					if got := img.RGBAAt(x, y); got != want {
						t.Fatalf("toolbar divider at (%d,%d)=%v want %v", x, y, got, want)
					}
				}
			}
			for _, x := range []int{px(24), img.Bounds().Dx() - px(24)} {
				if img.RGBAAt(x, top-1) == want || img.RGBAAt(x, top+width) == want {
					t.Fatalf("toolbar divider wider than %d pixels at x=%d", width, x)
				}
			}
		})
	}
}

func TestPaneSeamsAcrossWindowModes(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, tc := range []struct {
			name   string
			left   bool
			three  bool
			folded bool
		}{
			{name: "left-2pane", left: true},
			{name: "left-3pane", left: true, three: true},
			{name: "right-2pane", left: false},
			{name: "right-3pane", left: false, three: true},
			{name: "left-rail", left: true, folded: true},
			{name: "right-rail", left: false, folded: true},
		} {
			mode := "light"
			if dark {
				mode = "dark"
			}
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				a, tt := newTestApp(t)
				tt.SetPreferences(ui.Preferences{ReduceMotion: true})
				tt.SetSize(1400, 800)
				a.prefs.Appearance = mode
				a.prefs.SidebarLeft = tc.left
				a.prefs.SidebarEdge = ""
				a.sidebarHidden = tc.folded
				a.prefs.NoteListHidden = !tc.three
				settle(tt)

				img := tt.Image()
				y := 400
				dockW := int(a.sidebarW())
				if tc.folded {
					dockW = navigationRailWidth
				} else if tc.three && a.navigation.three {
					dockW += int(a.navigation.width)
				}
				x, step := dockW-1, 1
				if !tc.left {
					x, step = 1400-dockW, -1
				}
				checkPaneSeam(t, img, x, y, step)
			})
		}
	}
}

func TestAppearanceFontAndPageWidth(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1800, 860)
	tt.Frame()
	standard := a.doc.ed.Padding()
	a.openSettings(tabAppearance)
	tt.Frame()
	scrollIntoView(tt, "宽", 1800, 860)
	if err := tt.Click("宽"); err != nil {
		t.Fatal(err)
	}
	a.fonts.loaded = true
	a.fonts.families = []ui.FontFamily{{Name: "Georgia"}}
	a.fonts.openFontPicker(false)
	tt.Frame()
	if err := tt.Click("Georgia"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("应用字体"); err != nil {
		t.Fatal(err)
	}
	if a.prefs.Page != "wide" || a.prefs.BodyFont != "Georgia" {
		t.Fatal("choices", a.prefs.Page, a.prefs.Font)
	}
	saved, err := (prefs.Store{Path: a.prefStore.Path}).Load()
	if err != nil || saved.Page != "wide" || saved.BodyFont != "Georgia" {
		t.Fatal("saved", saved, err)
	}
	a.settingsOpen = false
	tt.Frame()
	if wide := a.doc.ed.Padding(); wide >= standard {
		t.Fatal("a wide page has narrower margins", wide, standard)
	}
	a.openSettings(tabAppearance)
	tt.Frame()
	// The reset is below the sample: scroll to it.
	scrollIntoView(tt, "恢复默认外观", 1800, 860)
	if err := tt.Click("恢复默认外观"); err != nil {
		t.Fatal(err)
	}
	a.settingsOpen = false
	tt.Frame()
	if a.prefs.Page != "" || a.prefs.Font != "" || a.doc.ed.Padding() != standard {
		t.Fatal("reset")
	}
}

func TestGrayFolderIconsSettingAndSidebarColor(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1400, 900)
	sp := a.state.ActiveSpace()
	sp.Theme = &space.Theme{Colors: []string{"#E11D48"}}
	tt.Frame()
	if a.prefs.GrayFolderIcons {
		t.Fatal("GrayFolderIcons should default to false")
	}
	light := spaceTheme(ui.LightTheme(), a.look)
	if got := a.sidebarFolderIconColor(light); got != light.Accent {
		t.Fatalf("default folder icon color = %+v, want space accent %+v", got, light.Accent)
	}

	a.openSettings(tabAppearance)
	tt.Frame()
	scrollIntoView(tt, "侧边栏文件夹图标使用浅灰色", 1400, 900)
	sw, ok := tt.AccessByRole(ui.RoleSwitch, "侧边栏文件夹图标使用浅灰色")
	if !ok || sw.Checked {
		t.Fatalf("gray folder switch state: ok=%v checked=%v", ok, sw.Checked)
	}
	tt.ClickAt(sw.Bounds.X+sw.Bounds.W/2, sw.Bounds.Y+sw.Bounds.H/2)
	tt.Frame()
	if !a.prefs.GrayFolderIcons {
		t.Fatal("toggle did not enable GrayFolderIcons")
	}
	saved, err := (prefs.Store{Path: a.prefStore.Path}).Load()
	if err != nil || !saved.GrayFolderIcons {
		t.Fatalf("GrayFolderIcons not persisted: %+v, %v", saved, err)
	}
	gray := a.sidebarFolderIconColor(light)
	if gray == light.Accent {
		t.Fatalf("expected neutral light gray folder icon color, still got accent %+v", gray)
	}
	// Neutral gray has nearly equal RGB channels (no custom accent tint).
	if absInt(int(gray.R)-int(gray.G)) > 16 || absInt(int(gray.G)-int(gray.B)) > 16 {
		t.Fatalf("folder icon color %+v is not neutral gray", gray)
	}

	scrollIntoView(tt, "恢复默认外观", 1400, 900)
	if err := tt.Click("恢复默认外观"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.prefs.GrayFolderIcons {
		t.Fatal("reset appearance did not reset GrayFolderIcons")
	}
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func TestSuggestEmoji(t *testing.T) {
	got := suggestEmoji("smil")
	if len(got) == 0 || got[0].Name != "smile" || got[0].Emoji != "😄" {
		t.Fatal(got)
	}
	if got := suggestEmoji("thumbs"); len(got) == 0 || got[0].Name != "thumbs_up" {
		t.Fatal("catalog names as shortcodes", got)
	}
	if len(suggestEmoji("a")) > 8 {
		t.Fatal("at most eight")
	}
	if shortcode("face with tears of joy") != "face_with_tears_of_joy" || shortcode("OK hand") != "ok_hand" {
		t.Fatal(shortcode("OK hand"))
	}
}

func TestPaperReachesWindowEdge(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.SetSize(1200, 800)
			a.prefs.Appearance = mode
			a.sidebarHidden = true
			for _, left := range []bool{true, false} {
				a.prefs.SidebarLeft = left
				settle(tt)
				img := tt.Image()
				edge, step := 0, 1
				if left {
					edge, step = 1199, -1
				}
				want := documentTheme(mode == "dark").Background
				for i := range 12 {
					got := img.RGBAAt(edge+step*i, 400)
					if got.R != want.R || got.G != want.G || got.B != want.B {
						t.Fatalf("left=%v, paper inset at %d: %v", left, i, got)
					}
				}
			}
		})
	}
}
