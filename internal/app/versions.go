package app

import (
	"fmt"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/database"
	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/history"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
	"github.com/egoist/mygo"
)

// Version history (package history): saving a document takes a version of
// it, at most one per ten minutes of editing, and the first save of a
// session keeps the version the document had before. The history window
// lists them, shows what each differs from the document now, and brings one
// back as one step of the editor's history.

// versionsHost is all the history window asks of the window around it: the
// open document, saving, background work, notices and the shared chrome.
// The window works through this narrow interface rather than App, so it can
// change without touching App and is a template for splitting App further.
type versionsHost interface {
	activeDocument() *document
	autosaveEnabled() bool
	flush() bool
	backgroundResult(work func() func())
	boardChanged(d *document)
	notify(format string, args ...any)
	imageResourceFor(d *document, url string) editor.ImageResource
	retireClosedDocuments(candidates ...*document)
	titleBar(c *ui.Context) ui.TitleBar
	paperIsDark() bool
	preferences() *prefs.Prefs
	currentLook() spaceLook
	interfaceFont() string
	window() *mygo.Window
}

// versionsPanel is the history window: its state and behavior.
type versionsPanel struct {
	host versionsHost

	dbText string

	loading   bool
	preview   *editor.Editor
	marks     map[string]bool
	showDiff  bool
	showMarks bool
	board     *editor.Board
	open      bool
	err       error
	versions  []history.Version
	sel       int
	// for is the document the versions are of; shown the version whose
	// difference diff holds.
	for_           *document
	shown          string
	doc            *model.Document
	diff           []history.Line
	added          int
	gone           int
	milestonesOnly bool
	reveal         bool
	creating       bool
	createLabel    string
	createFocused  bool
	renamingFile   string
	renameLabel    string
	renameFocused  bool
}

// recordVersion takes a version of the document as just written; before
// its first write this session, the version it had on disk is kept.
func (d *document) recordVersion(before string) {
	if d.historyOff {
		return
	}
	root := d.space.Root
	if !d.historyStarted && before != "" {
		d.historyStarted = true
		at := time.Now().Add(-time.Second)
		if info, err := os.Stat(d.fullPath()); err == nil && info.ModTime().Before(at) {
			at = info.ModTime()
		}
		_ = history.Record(root, d.rel, before, at, true)
	}
	d.historyStarted = true
	_ = history.Record(root, d.rel, d.diskText, time.Now(), false)
}

// fullPath is the document's file.
func (d *document) fullPath() string {
	p, _ := resolveFile(d.space, d.rel)
	return p
}

// shownPath is fullPath for display, as the title bar's tooltip, which
// every frame asks for (keptPath).
func (d *document) shownPath() string {
	p, _ := d.shown.resolve(d.space, d.rel)
	return p
}

// show opens the history of the open document.
func (v *versionsPanel) show() {
	d := v.host.activeDocument()
	if d == nil || d.loadErr != nil || d.isPDF() || d.isMDZ() {
		v.host.notify("这篇文档还没有版本历史")
		return
	}
	if v.host.autosaveEnabled() {
		v.host.flush()
	}
	*v = versionsPanel{host: v.host, open: true, for_: d, showMarks: true}
	v.loading = true
	root, rel := d.space.Root, d.rel
	v.host.backgroundResult(func() func() {
		versions, err := history.List(root, rel)
		return func() {
			if !v.open || v.for_ != d {
				return
			}
			v.loading = false
			v.versions, v.err = versions, err
			if err == nil && len(versions) > 0 {
				v.selectVersion(0)
			}
		}
	})
}

// selectVersion reads the version at i and compares it with the document
// as it is.
func (v *versionsPanel) selectVersion(i int) {
	if i < 0 || i >= len(v.versions) || v.for_ == nil {
		return
	}
	v.sel = i
	v.reveal = true
	ver := v.versions[i]
	if v.shown == ver.File {
		return
	}
	v.shown, v.doc, v.diff, v.err = ver.File, nil, nil, nil
	v.board = nil
	v.dbText = ""
	v.preview = nil
	v.loading = true
	d := v.for_
	root, rel := d.space.Root, d.rel
	base := d.ed.Committed().Clone()
	isBoard := d.board != nil
	isDB := d.isDatabase()
	current := base.PlainText()
	if isDB {
		current = extractDatabaseSearchText(d.rel, d.text()).Text
	}
	if isBoard {
		current = d.board.Scene.PlainText()
	}
	v.host.backgroundResult(func() func() {
		text, err := history.Read(root, rel, ver)
		var doc *model.Document
		var scene *whiteboard.Scene
		var diff []history.Line
		var marks map[string]bool
		if err == nil {
			if isDB {
				var db *database.Database
				db, err = database.DecodeDatabaseMarkdown(text)
				if err == nil {
					doc = editor.ImportMarkdown(database.RenderGFMSnapshot(parentDir(rel), db, nil))
					diff = history.Diff(strings.Split(current, "\n"), strings.Split(extractDatabaseSearchText(rel, text).Text, "\n"))
				}
			} else if isBoard {
				scene, err = whiteboard.Decode(text)
				if err == nil {
					doc = model.New()
					diff = history.Diff(strings.Split(current, "\n"), strings.Split(scene.PlainText(), "\n"))
				}
			} else {
				if strings.EqualFold(path.Ext(ver.File), ".arcmd") {
					doc, err = model.Decode(text)
				} else {
					doc = editor.ImportMarkdown(text)
				}
				if err == nil {
					marks = model.ChangedBlocks(base, doc)
					diff = history.Diff(strings.Split(current, "\n"), strings.Split(doc.PlainText(), "\n"))
				}
			}
		}
		return func() {
			if !v.open || v.for_ != d || v.shown != ver.File {
				return
			}
			v.loading = false
			v.err = err
			if err != nil {
				return
			}
			v.doc, v.diff, v.marks = doc, diff, marks
			if isDB {
				v.dbText = text
			}
			if scene != nil {
				v.board = editor.NewBoard(scene)
			} else {
				v.preview = editor.FromDocument(doc)
				v.preview.ReadOnly = true
			}
			v.added, v.gone = 0, 0
			for _, line := range diff {
				if line.Op == history.Added {
					v.added++
				} else if line.Op == history.Removed {
					v.gone++
				}
			}
		}
	})
}

// restoreVersion puts the version shown in place of the document, as one
// step of the editor's history.
func (v *versionsPanel) restoreVersion() {
	doc := v.host.activeDocument()
	if !v.canRestore() || v.for_ != doc {
		return
	}
	if v.board != nil && doc.board != nil {
		doc.board.ReplaceScene(v.board.Scene)
		v.host.boardChanged(doc)
		v.open = false
		return
	}
	at := v.versions[v.sel].Time
	if v.dbText != "" && doc.isDatabase() {
		db, err := database.DecodeDatabaseMarkdown(v.dbText)
		if err == nil {
			err = doc.dbView.Store.RestoreSchema(db)
		}
		if err != nil {
			v.host.notify("恢复数据库版本失败；%v", err)
			return
		}
		doc.dbDirtySnapshot = true
		v.open = false
		v.host.notify("已恢复到 %s 的版本，可用 ⌘Z 撤销", at.Format(time.DateTime))
		return
	}
	if doc.ed.Composing() || doc.sourceComposing {
		return
	}
	oldText := doc.ed.Text()
	anchor, caret := doc.ed.Positions()
	doc.ed.Engine.ReplaceDocument(v.doc)
	mapPos := reloadPositions(oldText, doc.ed.Text(), model.Len)
	doc.ed.SetSelection(mapPos(anchor), mapPos(caret))
	if doc.source {
		before := doc.preview
		doc.refreshSourceFromModel()
		doc.restoreSourceSelection(doc, before)
		doc.sourceFocusPending = true
	} else {
		doc.ed.RequestFocus = true
	}
	v.open = false
	v.host.notify("已恢复到 %s 的版本，可用 ⌘Z 撤销", at.Format(time.DateTime))
}

func (v *versionsPanel) createMilestone() {
	d := v.for_
	label := strings.TrimSpace(v.createLabel)
	if d == nil || label == "" {
		return
	}
	if d.dirty() {
		v.host.flush()
	}
	content := d.diskText
	if content == "" {
		committed := d.ed.Committed()
		if strings.EqualFold(path.Ext(d.rel), ".arcmd") {
			content, _ = committed.Encode()
		} else {
			content = editor.ExportMarkdown(committed)
		}
	}
	saved, err := history.SaveMilestone(d.space.Root, d.rel, content, label, time.Now())
	if err != nil {
		v.err = err
		return
	}
	v.creating, v.createLabel, v.createFocused = false, "", false
	v.versions, v.err = history.List(d.space.Root, d.rel)
	v.shown = ""
	for i, ver := range v.versions {
		if ver.File == saved.File {
			v.selectVersion(i)
			break
		}
	}
	v.host.notify("已保存里程碑「%s」", label)
}

func (v *versionsPanel) renameMilestone(file string) {
	if v.for_ == nil || file == "" {
		return
	}
	label := strings.TrimSpace(v.renameLabel)
	v.renamingFile, v.renameLabel, v.renameFocused = "", "", false
	if err := history.SetLabel(v.for_.space.Root, v.for_.rel, file, label); err != nil {
		v.err = err
		return
	}
	v.versions, v.err = history.List(v.for_.space.Root, v.for_.rel)
	if v.err == nil && v.milestonesOnly && label == "" {
		v.toggleMilestonesFilter(true)
	}
}

func (v *versionsPanel) visibleSelection() bool {
	return v.sel >= 0 && v.sel < len(v.versions) && (!v.milestonesOnly || v.versions[v.sel].Label != "")
}

func (v *versionsPanel) canRestore() bool {
	return !v.creating && !v.loading && v.err == nil && v.doc != nil && v.visibleSelection() && v.shown == v.versions[v.sel].File
}

func (v *versionsPanel) toggleMilestonesFilter(only bool) {
	v.milestonesOnly = only
	v.reveal = true
	if !only || len(v.versions) == 0 {
		return
	}
	if v.sel >= 0 && v.sel < len(v.versions) && v.versions[v.sel].Label != "" {
		return
	}
	for i, ver := range v.versions {
		if ver.Label != "" {
			v.selectVersion(i)
			return
		}
	}
}

// view draws the history window.
func (v *versionsPanel) view(c *ui.Context) {
	if v.open && v.for_ != v.host.activeDocument() {
		v.open = false
	}
	if !v.open {
		old := v.for_
		*v = versionsPanel{host: v.host}
		v.host.retireClosedDocuments(old)
		return
	}
	t := spaceTheme(c.Theme(), v.host.currentLook())
	t.Font = v.host.interfaceFont()
	c.SetTheme(t)
	c.Root().Background(t.Background)
	w, _ := c.Size()
	bar := v.host.titleBar(c)
	if c.Shortcut(0, ui.KeyEscape) {
		switch {
		case v.renamingFile != "":
			v.renamingFile, v.renameLabel, v.renameFocused = "", "", false
		case v.creating:
			v.creating, v.createLabel, v.createFocused = false, "", false
		default:
			v.open = false
		}
	}
	// The title and actions stay in place while loading, filtering and comparing.
	ui.Column(c.Key("versions")).Fill().Background(t.Background).Children(func() {
		ui.Row(c.Key("history-header")).Height(max(52, bar.Height)).Shrink(0).Padding(0, 16+bar.Right, 0, 12+bar.Left).Gap(12).AlignItems(ui.Center).DragWindow().Children(func() {
			back := i18n.T("返回当前文档")
			if iconButton(c, "history-return", iconBack, back, back+" (Esc)", false).Clicked() {
				v.open = false
			}
			title := i18n.T("版本历史 · ") + v.for_.title()
			tooltipIfTruncated(ui.Text(c, title).FontSize(16).FontWeight(600).Grow(1).SingleLine().MinWidth(0), title)
			if chrome.Button(c.Key("version-milestone-new"), i18n.T("保存里程碑")).Clicked() {
				v.creating = !v.creating
				v.createLabel, v.createFocused = "", false
			}
			if chrome.PrimaryButton(c.Key("version-restore"), i18n.T("恢复此版本")).Disabled(!v.canRestore()).Clicked() {
				v.restoreVersion()
			}
		})
		if v.creating {
			v.milestoneBar(c)
		}
		ui.Box(c).Height(1).Shrink(0).Background(paneDivider(t))
		rail := min(float32(282), max(float32(212), grid4(w*.24)))
		ui.Row(c.Key("versions-body")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			side := ui.Column(c.Key("history-rail")).Width(rail).Shrink(0).MinHeight(0).Background(noteListSurface(t)).Clip()
			drawPaneDivider(side, paneDivider(t), true)
			side.Children(func() { v.timeline(c) })
			paper := documentTheme(v.host.paperIsDark())
			ui.Column(c.Key("history-page")).Grow(1).MinWidth(0).MinHeight(0).Background(paper.Background).Clip().Children(func() {
				v.comparison(c, w-rail, paper)
			})
		})
	})
	if v.host.window() != nil && hasAppWindowControls() {
		windowButtons(c, v.host.window())
	}
}

func (v *versionsPanel) milestoneBar(c *ui.Context) {
	t := c.Theme()
	ui.Row(c.Key("version-milestone-bar")).Padding(4, 16, 12, 16).AlignItems(ui.Center).Gap(8).Children(func() {
		in := chrome.TextInput(c.Key("version-milestone-input"), &v.createLabel).
			Placeholder(i18n.T("里程碑名称（如：定稿 v1）")).
			Label(i18n.T("里程碑名称（如：定稿 v1）")).
			Background(field(t)).Grow(1).MinWidth(0)
		if !v.createFocused {
			in.Focus()
		}
		if in.Focused() {
			v.createFocused = true
		}
		if in.Submitted() {
			v.createMilestone()
		}
		saveBtn := chrome.PrimaryButton(c.Key("version-milestone-save"), i18n.T("保存")).
			Disabled(strings.TrimSpace(v.createLabel) == "")
		if saveBtn.Clicked() {
			v.createMilestone()
		}
		if chrome.Button(c.Key("version-milestone-cancel"), i18n.T("取消")).Clicked() {
			v.creating, v.createLabel, v.createFocused = false, "", false
		}
	})
}

func (v *versionsPanel) timeline(c *ui.Context) {
	t := c.Theme()
	mode := 0
	if v.milestonesOnly {
		mode = 1
	}
	ui.Row(c.Key("version-filter")).Height(56).Shrink(0).PaddingX(16).AlignItems(ui.Center).Children(func() {
		segmentedChoice(c.Key("filter"), &mode, i18n.T("全部"), i18n.T("里程碑")).Grow(1)
		if only := mode == 1; only != v.milestonesOnly {
			v.toggleMilestonesFilter(only)
		}
	})
	if len(v.versions) == 0 {
		return
	}
	ui.Scroll(c.Key("version-list")).Grow(1).MinHeight(0).Padding(4, scrollbarGutter+chrome.ChoiceGap, 16, 16).Gap(chrome.ChoiceGap).Children(func() {
		now := time.Now()
		day := ""
		for i, ver := range v.versions {
			if v.milestonesOnly && ver.Label == "" {
				continue
			}
			if label := dayLabel(ver.Time, now); label != day {
				top := float32(12)
				if day == "" {
					top = 0
				}
				day = label
				ui.Text(c.Key("day:"+label), label).FontSize(12).FontWeight(500).TextColor(t.TextMuted).Padding(top, 10, 4, 10).SingleLine()
			}
			if v.renamingFile == ver.File {
				v.renameField(c, ver.File)
				continue
			}
			v.timelineRow(c, i, ver, now)
		}
	})
}

func (v *versionsPanel) renameField(c *ui.Context, file string) {
	ui.Row(c.Key("version-rename-row:" + file)).Height(56).PaddingX(8).AlignItems(ui.Center).Children(func() {
		in := chrome.TextInput(c.Key("version-rename:"+file), &v.renameLabel).Placeholder(i18n.T("里程碑名称（如：定稿 v1）")).Label(i18n.T("命名里程碑")).Background(field(c.Theme())).Grow(1).MinWidth(0)
		if !v.renameFocused {
			in.Focus()
		}
		left := v.renameFocused && !in.Focused()
		if in.Focused() {
			v.renameFocused = true
		}
		if in.Submitted() || left {
			v.renameMilestone(file)
		}
	})
}

func (v *versionsPanel) timelineRow(c *ui.Context, i int, ver history.Version, now time.Time) {
	t := c.Theme()
	on := i == v.sel
	wrap := ui.Row(c.Key("version-row:" + ver.File)).MinHeight(56).Radius(controlRadius).PaddingX(10).AlignItems(ui.Center).Gap(8)
	if on && v.reveal {
		wrap.ScrollIntoView()
		v.reveal = false
	}
	lit := wrap.Hovered() || wrap.FocusWithin()
	if on {
		wrap.Background(navigationFill(t))
	} else if lit {
		wrap.Background(hoverFill(t))
	}
	rename := func() { v.renamingFile, v.renameLabel, v.renameFocused = ver.File, ver.Label, false }
	chrome.ContextMenu(c, wrap, func(m *ui.Menu) {
		if m.Item(i18n.T("命名里程碑")).Chosen() {
			rename()
		}
	})
	wrap.Children(func() {
		stamp := ver.Time.Format(time.DateTime)
		row := ui.ButtonBase(c.Key("version:" + ver.File)).Grow(1).MinWidth(0).MinHeight(56).Justify(ui.Start).Label(i18n.T("版本 ") + stamp).AccessSelected(on).Cursor(ui.CursorPointer)
		row.Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					col := t.Text
					if on {
						col = t.Accent
					}
					ui.Text(c, ver.Time.Format(time.TimeOnly)).FontFeatures("tnum").FontSize(13).FontWeight(600).TextColor(col).SingleLine()
					if ver.Label != "" {
						ui.Icon(c, iconStar).FontSize(13).TextColor(t.Accent).Shrink(0)
					}
				})
				note := ver.Label
				if note == "" {
					note = strings.TrimSpace(ago(ver.Time, now))
					if ver.Kept {
						note = i18n.T("打开时的版本")
					}
				}
				desc := ui.Text(c, note).FontSize(12).TextColor(t.TextMuted).SingleLine().MinWidth(0)
				if ver.Label != "" {
					desc.FontWeight(500).TextColor(t.Text)
				}
				tooltipIfTruncated(desc, note)
			})
		})
		if row.Clicked() {
			v.selectVersion(i)
		}
		// Reserve the trailing action even when the pointer leaves this row.
		if on || lit {
			edit := ui.ButtonBase(c.Key("version-rename-btn:"+ver.File)).Size(24, 24).Center().Radius(controlRadius).Shrink(0).Cursor(ui.CursorPointer).Tooltip(i18n.T("命名里程碑"))
			if on {
				edit.Label(i18n.T("命名里程碑"))
			} else {
				edit.Label(i18n.T("命名里程碑") + " " + stamp)
			}
			if edit.Hovered() {
				edit.Background(hoverFill(t))
			}
			edit.Children(func() { ui.Icon(c, iconPencil).FontSize(14).TextColor(t.TextMuted) })
			if edit.Clicked() {
				rename()
			}
		} else {
			ui.Box(c).Size(24, 24).Shrink(0)
		}
	})
}

func (v *versionsPanel) comparison(c *ui.Context, w float32, paper *ui.Theme) {
	t := c.Theme()
	if v.loading || v.err != nil || !v.visibleSelection() {
		ui.Column(c.Key("version-state")).Grow(1).MinWidth(0).Padding(24).Gap(12).Center().Children(func() {
			switch {
			case v.loading:
				ui.Text(c, i18n.T("正在读取历史版本")).TextColor(t.TextMuted)
			case v.err != nil:
				label := i18n.T("无法读取这个版本")
				if len(v.versions) == 0 {
					label = i18n.T("读取版本历史失败")
				}
				ui.Text(c, label+" "+v.err.Error()).TextColor(t.Danger)
			case v.milestonesOnly:
				ui.Text(c, i18n.T("还没有命名的里程碑")).TextColor(t.TextMuted)
			default:
				ui.Text(c, i18n.T("还没有历史版本")).FontSize(15).FontWeight(600)
				ui.Text(c, i18n.T("编辑并保存后，FreeFolio 会自动保留版本（每 10 分钟至多一个，最多 100 个），保存在空间文件夹的 .freefolio/history 里")).FontSize(12).TextColor(t.TextMuted).MaxWidth(min(420, w-48)).TextAlign(ui.Center)
			}
		})
		return
	}
	if v.doc == nil {
		return
	}
	ui.Row(c.Key("history-display")).MinHeight(56).Shrink(0).Padding(8, 16).Gap(12).AlignItems(ui.Center).Wrap().Children(func() {
		mode := 0
		if v.showDiff {
			mode = 1
		}
		segmentedChoice(c.Key("history-mode"), &mode, i18n.T("正文预览"), i18n.T("文字差异"))
		v.showDiff = mode == 1
		if v.preview != nil {
			chrome.InlineSwitch(c.Key("history-marks"), &v.showMarks, i18n.T("显示改动")).Disabled(v.showDiff)
		}
	})
	summary := i18n.T("与当前内容相同")
	if v.added > 0 || v.gone > 0 {
		summary = fmt.Sprintf(i18n.T("与当前内容相比：恢复后增加 %d 行、删除 %d 行"), v.added, v.gone)
	}
	ui.Text(c, summary).FontSize(12).TextColor(t.TextMuted).Padding(0, 16, 12, 16)
	ui.Box(c).Height(1).Shrink(0).Background(listDivider(t))
	if !v.showDiff {
		if v.board != nil {
			editor.BoardView(c, v.board, editor.BoardOptions{ReadOnly: true, Theme: paper})
			return
		}
		if v.preview != nil {
			opts := editor.Options{Width: w, Theme: paper, Page: pageStyle(v.host.paperIsDark()), FontSize: v.host.preferences().ReadingSize(), LineHeight: v.host.preferences().ReadingLine(), FontFamily: v.host.preferences().BodyFamily(), Column: v.host.preferences().Column(), CompactMargins: w < 560, LoadImage: func(url string) editor.ImageResource { return v.host.imageResourceFor(v.for_, url) }}
			opts.NoStickyTableHeaders = v.host.preferences().NoStickyTableHeaders
			if v.showMarks {
				opts.HighlightBlocks = v.marks
			}
			editor.View(c.Key("history-preview:"+v.shown), v.preview, opts)
			return
		}
	}
	pg := pageStyle(v.host.paperIsDark())
	ui.Scroll(c.Key("version-diff:"+v.shown)).Grow(1).MinHeight(0).Padding(8, 20, 20, 16).Children(func() {
		ui.Column(c).Gap(4).Children(func() {
			for i, l := range v.diff {
				if l.Op == history.Same && !nearChange(v.diff, i) {
					continue
				}
				row := ui.Row(c.Key(i)).Padding(4, 12).Radius(8).Gap(12)
				sign, color := " ", t.Text
				switch l.Op {
				case history.Added:
					sign, color = "+", t.Text
					row.Background(pg.Callouts["green"].Fill)
				case history.Removed:
					sign, color = "−", t.TextMuted
					row.Background(pg.Callouts["red"].Fill)
				default:
					color = t.TextMuted
				}
				row.Children(func() {
					ui.Text(c, sign).FontSize(13).TextColor(t.TextMuted).Width(10)
					if len(l.Spans) > 0 {
						uiSpans := make([]ui.Span, 0, len(l.Spans))
						for _, sp := range l.Spans {
							us := ui.Span{
								Text:          sp.Text,
								Color:         color,
								Strikethrough: l.Op == history.Removed,
							}
							if sp.Changed {
								us.Background = versionDiffHighlight(v.host.paperIsDark(), l.Op == history.Added)
								us.Radius = 3
								if l.Op == history.Added {
									us.Weight = 500
								}
							}
							uiSpans = append(uiSpans, us)
						}
						ui.RichText(c.Key("diff-rich:"+strconv.Itoa(i)), uiSpans...).FontSize(13).Grow(1).MinWidth(0)
					} else {
						text := l.Text
						if text == "" {
							text = " "
						}
						line := ui.Text(c, text).FontSize(13).TextColor(color).Grow(1).MinWidth(0)
						if l.Op == history.Removed {
							line.Strikethrough()
						}
					}
				})
			}
		})
	})
}

// nearChange reports whether a line is within two lines of a change, the
// context the difference shows around changes.
func nearChange(diff []history.Line, i int) bool {
	for j := max(0, i-2); j <= min(len(diff)-1, i+2); j++ {
		if diff[j].Op != history.Same {
			return true
		}
	}
	return false
}
