package app

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
)

// sourceHost is what Markdown source mode needs from the window.
type sourceHost interface {
	activateDocument(d *document) bool
	activeDocument() *document
	conflictBarFor(c *ui.Context, d *document)
	editorOptionsFor(c *ui.Context, width float32, focus bool, d *document) editor.Options
	exportMarkdown()
	inWindow(d *document) bool
	modalOrOverlayBlocksEsc() bool
	preferences() *prefs.Prefs
	pressed(c *ui.Context, id string) bool
	savePrefs()
	withKey(tip, id string) string
}

// sourceFeature is Markdown source mode: its find bar, split preview and
// editor body.
type sourceFeature struct {
	host sourceHost
}

const sourcePreviewDebounce = 120 * time.Millisecond

func (sm *sourceFeature) toggleButton(c *ui.Context, d *document) {
	icon := iconEye
	if d.source {
		icon = iconEyeOff
	}
	src := iconButton(c, "source-mode", icon, i18n.T("Markdown 源码"), sm.host.withKey(i18n.T("富文本 ⇄ Markdown 源码"), "source"), false).Checked(d.source)
	if d.source {
		src.Background(navigationFill(c.Theme())).TextColor(c.Theme().Accent)
	}
	if src.Clicked() {
		d.toggleMode()
	}
}

// sourceFindState holds the inline find & replace state of Markdown source mode.
type sourceFindState struct {
	open        bool
	replace     bool
	query       string
	with        string
	matches     [][2]int // rune offsets [start, end) into d.preview
	current     int
	cacheText   string
	cacheQuery  string
	focusQuery  bool
	jumpPending bool
	replaceOne  bool
	replaceAll  bool
}

func (f *sourceFindState) refresh(text string) {
	if f.cacheText == text && f.cacheQuery == f.query {
		return
	}
	f.cacheText = text
	f.cacheQuery = f.query
	f.matches = findSourceMatches(text, f.query)
	if len(f.matches) == 0 {
		f.current = 0
		return
	}
	if f.current < 0 || f.current >= len(f.matches) {
		f.current = 0
	}
}

func (f *sourceFindState) step(delta int) {
	if len(f.matches) == 0 {
		return
	}
	n := len(f.matches)
	f.current = (f.current + delta%n + n) % n
	f.jumpPending = true
}

func findSourceMatches(text, query string) [][2]int {
	if query == "" || text == "" {
		return nil
	}
	q := []rune(strings.Map(unicode.ToLower, query))
	if len(q) == 0 {
		return nil
	}
	// KMP over lowercased runes so repeated prefixes stay O(n).
	fail := make([]int, len(q))
	for i, j := 1, 0; i < len(q); i++ {
		for j > 0 && q[i] != q[j] {
			j = fail[j-1]
		}
		if q[i] == q[j] {
			j++
		}
		fail[i] = j
	}
	var out [][2]int
	matched := 0
	runeIdx := 0
	for _, r := range text {
		lr := unicode.ToLower(r)
		for matched > 0 && lr != q[matched] {
			matched = fail[matched-1]
		}
		if lr == q[matched] {
			matched++
		}
		if matched == len(q) {
			out = append(out, [2]int{runeIdx - len(q) + 1, runeIdx + 1})
			matched = 0
		}
		runeIdx++
	}
	return out
}

func (sm *sourceFeature) openSourceFind(d *document, replace bool) {
	if d == nil {
		return
	}
	f := &d.sourceFind
	if d.ed != nil && d.ed.ReadOnly {
		replace = false
		f.replace = false
	}
	if sel := runeSlice(d.preview, d.sourceSelStart, d.sourceSelEnd); sel != "" && !strings.ContainsAny(sel, "\n\r") && utf8.RuneCountInString(sel) <= 80 {
		f.query = sel
	}
	f.open = true
	f.replace = replace || (f.replace && f.open)
	f.focusQuery = true
	f.cacheQuery = ""
	f.refresh(d.preview)
	if len(f.matches) > 0 {
		// Jump to first match at or after caret.
		f.current = 0
		for i, m := range f.matches {
			if m[0] >= d.sourceCaret {
				f.current = i
				break
			}
		}
		f.jumpPending = true
	}
}

func (sm *sourceFeature) closeSourceFind(d *document) {
	if d == nil {
		return
	}
	d.sourceFind.open = false
	d.sourceFocusPending = true
}

func (sm *sourceFeature) toggleSourceSplit(d *document) {
	if d == nil || !d.source {
		return
	}
	d.sourceSplit = !d.sourceSplit
	d.splitInitialized = true
	if p := sm.host.preferences(); p != nil {
		p.SourceSplit = d.sourceSplit
		sm.host.savePrefs()
	}
	if !d.sourceSplit {
		d.releaseSourcePreview()
	}
}

func (sm *sourceFeature) swapSourceSplit() {
	if sm.host.preferences() == nil {
		return
	}
	sm.host.preferences().SourceSplitSwapped = !sm.host.preferences().SourceSplitSwapped
	sm.host.savePrefs()
}

func (sm *sourceFeature) sourceSplitSwapped() bool {
	return sm.host.preferences() != nil && sm.host.preferences().SourceSplitSwapped
}

func snapSourceSplitFraction(f, total float32) float32 {
	if total <= 0 {
		return f
	}
	if math.Abs(float64((f-0.50)*total)) <= 5 {
		return 0.50
	}
	return f
}

// sourceView renders the editable Markdown source editor for d: conflict bars,
// quiet header strip, optional inline find/replace bar, and either the single
// source pane (default) or a resizable side-by-side rendered preview + source split.
func (sm *sourceFeature) sourceView(c *ui.Context, d *document, cardWidth float32, border workspaceBorder) ui.Element {
	if !d.splitInitialized {
		d.splitInitialized = true
		if p := sm.host.preferences(); p != nil && p.SourceSplit {
			d.sourceSplit = true
		}
	}
	d.ensureSourceInit()
	t := c.Theme()
	pg := pageStyle(t.Dark)
	active := d == sm.host.activeDocument() || sm.host.inWindow(d)

	if active && !sm.host.modalOrOverlayBlocksEsc() {
		switch {
		case sm.host.pressed(c, "find"):
			sm.openSourceFind(d, false)
		case sm.host.pressed(c, "replace"):
			sm.openSourceFind(d, true)
		}
	}

	box := ui.Column(c.Key("source-page:" + d.viewKey())).Grow(1).MinHeight(0)
	box.Children(func() {
		sm.host.conflictBarFor(c, d)
		returnToRich := sm.sourceHeaderBar(c, d, pg, cardWidth)
		if d.sourceFind.open {
			sm.sourceFindBar(c, d, pg)
		}
		border.top = ui.Color{} // The source header sits above the divider.
		sm.sourceWorkspace(c, d, pg, cardWidth, border)
		// Finish the last source frame before releasing its preview.
		if returnToRich {
			d.toggleMode()
		}
	})
	return box
}

func (sm *sourceFeature) sourceHeaderBar(c *ui.Context, d *document, pg editor.Page, cardWidth float32) (returnToRich bool) {
	t := c.Theme()
	line, col := lineColAtRune(d.preview, d.sourceCaret)
	totalLines := 1 + strings.Count(d.preview, "\n")
	totalChars := utf8.RuneCountInString(d.preview)
	compact := cardWidth > 0 && cardWidth < 680

	ui.Row(c.Key("source-header")).Height(40).Padding(0, 20, 0, 24).Gap(8).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(t.Border.Alpha(0.55)).Children(func() {
		ui.Icon(c, iconCode).FontSize(14).TextColor(t.TextMuted)
		ui.Text(c, i18n.T("Markdown 源码")).FontSize(13).FontWeight(500).TextColor(t.Text).NoWrap()
		if d.ed.ReadOnly {
			ui.Box(c).Padding(4, 8).Radius(8).Background(t.Text.Alpha(0.06)).Children(func() {
				ui.Text(c, i18n.T("只读")).FontSize(11).TextColor(t.TextMuted).NoWrap()
			})
		}
		if !compact {
			ui.Box(c).Width(4)
			stats := fmt.Sprintf(i18n.T("第 %d 行 · 第 %d 列 · %d 行 · %d 字"), line, col, totalLines, totalChars)
			ui.Text(c, stats).FontSize(11.5).TextColor(t.TextMuted).SingleLine().Shrink(1).MinWidth(0)
		}
		ui.Spacer(c)

		splitTip := i18n.T("开启分栏预览")
		if d.sourceSplit {
			splitTip = i18n.T("关闭分栏预览")
		}
		if sourceBarToggleBtn(c, "source-split-btn", iconColumns2, i18n.T("分栏预览"), splitTip, d.sourceSplit, compact, pg).Clicked() {
			sm.host.activateDocument(d)
			sm.toggleSourceSplit(d)
		}
		if d.sourceSplit {
			if sourceBarToggleBtn(c, "source-swap-btn", iconArrowLeftRight, i18n.T("对调左右"), i18n.T("对调左右分栏"), false, compact, pg).Clicked() {
				sm.host.activateDocument(d)
				sm.swapSourceSplit()
			}
		}

		findBtn := sourceBarIconBtn(c, "source-find-btn", iconSearch, i18n.T("查找和替换"), sm.host.withKey(i18n.T("查找"), "find"), d.sourceFind.open, pg)
		if findBtn.Clicked() {
			sm.host.activateDocument(d)
			if d.sourceFind.open {
				sm.closeSourceFind(d)
			} else {
				sm.openSourceFind(d, false)
			}
		}

		lockIcon := iconUnlock
		lockLabel := i18n.T("锁定文档（只读）")
		if d.ed.ReadOnly {
			lockIcon = iconLock
			lockLabel = i18n.T("解除只读")
		}
		lockBtn := sourceBarIconBtn(c, "source-lock-btn", lockIcon, lockLabel, lockLabel, d.ed.ReadOnly, pg)
		if lockBtn.Clicked() {
			sm.host.activateDocument(d)
			d.toggleLock(sm.host.preferences(), sm.host.savePrefs)
			if d.ed.ReadOnly {
				d.sourceFind.replace = false
			}
		}

		if sourceBarTextBtn(c, "source-export-btn", i18n.T("导出 Markdown 文件"), "", false, pg).Clicked() {
			sm.host.activateDocument(d)
			sm.host.exportMarkdown()
		}
		if sourceBarTextBtn(c, "source-return-btn", i18n.T("返回富文本"), sm.host.withKey(i18n.T("返回富文本编辑"), "source"), true, pg).Clicked() {
			sm.host.activateDocument(d)
			returnToRich = true
		}
	})
	return returnToRich
}

func (sm *sourceFeature) syncSourcePreview(c *ui.Context, d *document) {
	if !d.sourceSplit {
		return
	}
	now := c.Now()
	updated := false
	if d.sourcePreviewEd == nil {
		doc := editor.ImportMarkdown(d.preview)
		ed := editor.FromOwnedDocument(doc)
		ed.SetReadOnly(true)
		d.sourcePreviewEd = ed
		d.sourcePreviewText = d.preview
		d.sourcePreviewDirty = false
		d.sourcePreviewAt = time.Time{}
		updated = true
	} else if d.preview != d.sourcePreviewText {
		if !d.sourcePreviewDirty {
			d.sourcePreviewDirty = true
			d.sourcePreviewAt = now
		}
		if wait := sourcePreviewDebounce - now.Sub(d.sourcePreviewAt); wait > 0 {
			c.After(wait)
		} else {
			prevScroll := d.sourcePreviewEd.Scroll
			nextDoc := editor.ImportMarkdown(d.preview)
			d.sourcePreviewEd.SetReadOnly(false)
			d.sourcePreviewEd.Engine.ReplaceDocument(nextDoc)
			d.sourcePreviewEd.SetReadOnly(true)
			d.sourcePreviewEd.Scroll = prevScroll
			d.sourcePreviewText = d.preview
			d.sourcePreviewDirty = false
			d.sourcePreviewAt = time.Time{}
			updated = true
		}
	} else {
		d.sourcePreviewDirty = false
	}

	if updated {
		// The preview's blocks moved: map them again and bring the preview
		// to the place the source shows.
		d.sourceSync.lines = nil
		d.sourceSync.lead = true
	}
}

func (sm *sourceFeature) sourcePreviewOptions(c *ui.Context, d *document, width float32) editor.Options {
	opts := sm.host.editorOptionsFor(c, width, false, d)
	opts.Width = width
	opts.Outline = false
	opts.SetOutline = nil
	opts.Footer = nil
	opts.Typewriter = false
	opts.Bookmarks = nil
	opts.ToggleBookmark = nil
	opts.LabelBookmark = nil
	return opts
}

func (sm *sourceFeature) sourceWorkspace(c *ui.Context, d *document, pg editor.Page, cardWidth float32, border workspaceBorder) {
	if !d.sourceSplit {
		sm.sourceEditorBody(c, d, pg, cardWidth)
		return
	}
	sm.syncSourcePreview(c, d)
	d.syncSourceScroll()
	if d.sourceSplitFrac == 0 {
		d.sourceSplitFrac = 0.50
	}
	if d.sourceSplitVFrac == 0 {
		d.sourceSplitVFrac = 0.50
	}
	swapped := sm.sourceSplitSwapped()

	renderPreview := func(w float32) {
		ui.Column(c.Key("source-preview-pane:" + d.viewKey())).Grow(1).MinWidth(0).MinHeight(0).Clip().Children(func() {
			if d.sourcePreviewEd != nil {
				editor.View(c.Key("source-preview:"+d.viewKey()), d.sourcePreviewEd, sm.sourcePreviewOptions(c, d, w))
			}
		})
	}
	renderSource := func(w float32) {
		ui.Column(c.Key("source-editor-pane:" + d.viewKey())).Grow(1).MinWidth(0).MinHeight(0).Clip().Children(func() {
			sm.sourceEditorBody(c, d, pg, w)
		})
	}

	if cardWidth < 560 {
		ws := ui.Column(c.Key("source-split-workspace")).Grow(1).MinWidth(0).MinHeight(0).AlignItems(ui.Stretch).Clip()
		wsH := ws.LayoutBounds().H
		ws.Children(func() {
			topPane := ui.Column(c.Key("source-split-top")).HeightPercent(d.sourceSplitVFrac * 100).MinWidth(0).MinHeight(0).Clip()
			topPane.Children(func() {
				if swapped {
					renderSource(max(1, cardWidth))
				} else {
					renderPreview(max(1, cardWidth))
				}
			})
			divider := ui.Box(c.Key("source-split-divider-v")).Absolute().TopPercent(d.sourceSplitVFrac*100).Translate(0, -4).Height(8).Left(0).Right(0).Focusable().Role(ui.RoleSplitter).
				Label(i18n.T("调整分栏大小")).Tooltip(i18n.T("拖动调整大小；双击均分；方向键微调")).Cursor(ui.CursorResizeNS)
			border.dividerGrip(c, divider, true, false)
			adjustV := func(dy float32) {
				denom := max(float32(200), wsH)
				next := min(float32(.75), max(float32(.25), d.sourceSplitVFrac+dy/denom))
				d.sourceSplitVFrac = snapSourceSplitFraction(next, denom)
				c.After(0)
			}
			if _, dy, held := divider.Dragged(); held && dy != 0 {
				adjustV(dy)
			}
			if divider.Shortcut(0, ui.KeyUp) {
				adjustV(-12)
			}
			if divider.Shortcut(0, ui.KeyDown) {
				adjustV(12)
			}
			if divider.DoubleClicked() {
				d.sourceSplitVFrac = 0.50
				c.After(0)
			}
			botPane := ui.Column(c.Key("source-split-bottom")).Grow(1).MinWidth(0).MinHeight(0).Clip()
			botPane.Children(func() {
				if swapped {
					renderPreview(max(1, cardWidth))
				} else {
					renderSource(max(1, cardWidth))
				}
			})
		})
		return
	}

	avail := max(float32(200), cardWidth)
	minLeft := min(avail/2, max(float32(220), avail*0.25))
	maxLeft := max(minLeft, avail-minLeft)
	leftW := min(maxLeft, max(minLeft, avail*d.sourceSplitFrac))
	rightW := max(float32(1), avail-leftW)

	ui.Row(c.Key("source-split-workspace")).Grow(1).MinWidth(0).MinHeight(0).AlignItems(ui.Stretch).Clip().Children(func() {
		ui.Column(c.Key("source-split-left")).Width(leftW).Shrink(0).MinHeight(0).Clip().Children(func() {
			if swapped {
				renderSource(leftW)
			} else {
				renderPreview(leftW)
			}
		})
		divider := ui.Box(c.Key("source-split-divider-h")).Absolute().Left(leftW - 4).Width(8).Top(0).Bottom(0).Focusable().Role(ui.RoleSplitter).
			Label(i18n.T("调整分栏大小")).Tooltip(i18n.T("拖动调整大小；双击均分；方向键微调")).Cursor(ui.CursorResizeEW)
		border.dividerGrip(c, divider, false, false)
		adjustH := func(dx float32) {
			next := min(float32(.75), max(float32(.25), d.sourceSplitFrac+dx/avail))
			d.sourceSplitFrac = snapSourceSplitFraction(next, avail)
			c.After(0)
		}
		if dx, _, held := divider.Dragged(); held && dx != 0 {
			adjustH(dx)
		}
		if divider.Shortcut(0, ui.KeyLeft) {
			adjustH(-12)
		}
		if divider.Shortcut(0, ui.KeyRight) {
			adjustH(12)
		}
		if divider.DoubleClicked() {
			d.sourceSplitFrac = 0.50
			c.After(0)
		}
		ui.Column(c.Key("source-split-right")).Grow(1).MinWidth(0).MinHeight(0).Clip().Children(func() {
			if swapped {
				renderPreview(rightW)
			} else {
				renderSource(rightW)
			}
		})
	})
}

func sourceBarIconBtn(c *ui.Context, key string, icon *ui.SVG, label, tip string, active bool, pg editor.Page) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Size(26, 26).Radius(8).Center().
		Cursor(ui.CursorPointer).KeepFocus().Label(label).Tooltip(tip)
	ink := t.TextMuted
	switch {
	case active:
		ink = t.Accent
		b.Background(t.Accent.Alpha(0.14))
	case b.Hovered():
		ink = t.Text
		b.Background(pg.Hover)
	}
	b.Children(func() { ui.Icon(c, icon).FontSize(14).TextColor(ink) })
	return b
}

func sourceBarToggleBtn(c *ui.Context, key string, icon *ui.SVG, label, tip string, active, compact bool, pg editor.Page) ui.Element {
	if compact {
		return sourceBarIconBtn(c, key, icon, label, tip, active, pg)
	}
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Height(26).PaddingX(12).Gap(8).Radius(8).AlignItems(ui.Center).
		Cursor(ui.CursorPointer).KeepFocus().Label(label)
	ink := t.TextMuted
	switch {
	case active:
		ink = t.Accent
		if b.Hovered() {
			b.Background(t.Accent.Alpha(0.20))
		} else {
			b.Background(t.Accent.Alpha(0.12))
		}
	case b.Hovered():
		ink = t.Text
		b.Background(pg.Hover)
	}
	b.Children(func() {
		ui.Icon(c, icon).FontSize(13.5).TextColor(ink)
		ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(ink).NoWrap()
	})
	return b
}

func sourceBarTextBtn(c *ui.Context, key, label, tip string, accent bool, pg editor.Page) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Height(26).PaddingX(12).Radius(8).Center().
		Cursor(ui.CursorPointer).KeepFocus().Label(label)
	if tip != "" {
		b.Tooltip(tip)
	}
	ink := t.TextMuted
	switch {
	case accent:
		ink = t.Accent
		if b.Hovered() {
			b.Background(t.Accent.Alpha(0.20))
		} else {
			b.Background(t.Accent.Alpha(0.12))
		}
	default:
		if b.Hovered() {
			ink = t.Text
			b.Background(pg.Hover)
		}
	}
	b.Children(func() { ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(ink).NoWrap() })
	return b
}

func (sm *sourceFeature) sourceFindBar(c *ui.Context, d *document, pg editor.Page) {
	t := c.Theme()
	f := &d.sourceFind
	f.refresh(d.preview)

	ui.Column(c.Key("source-find-bar")).Padding(12, 20).Gap(8).
		Background(t.Text.Alpha(0.025)).
		BorderWidth(0, 0, 1, 0).BorderColor(t.Border.Alpha(0.55)).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if d.sourceEditable() {
				chev := iconChevronRight
				if f.replace {
					chev = iconChevronDown
				}
				toggle := sourceBarIconBtn(c, "source-find-replace-toggle", chev, i18n.T("展开替换"), i18n.T("展开替换"), f.replace, pg)
				if toggle.Clicked() {
					f.replace = !f.replace
				}
			}
			in := chrome.TextInput(c.Key("source-find-query"), &f.query).Width(240).Height(28).
				Placeholder(i18n.T("在源码中查找…")).Label(i18n.T("查找")).FontSize(12.5)
			if f.focusQuery {
				in.Focus()
				f.focusQuery = false
			}
			if in.Changed() {
				f.cacheQuery = ""
				f.refresh(d.preview)
				if len(f.matches) > 0 {
					f.current = 0
					f.jumpPending = true
				}
			}
			if in.Shortcut(ui.Shift, ui.KeyEnter) {
				f.step(-1)
			} else if in.Submitted() {
				f.step(1)
			}
			if in.Shortcut(0, ui.KeyEscape) {
				sm.closeSourceFind(d)
			}

			countText := ""
			if f.query != "" {
				if len(f.matches) == 0 {
					countText = i18n.T("无匹配")
				} else {
					countText = fmt.Sprintf("%d / %d", f.current+1, len(f.matches))
				}
			}
			if countText != "" {
				col := t.TextMuted
				if len(f.matches) == 0 {
					col = t.Danger
				}
				ui.Text(c, countText).FontSize(12).TextColor(col).NoWrap().MinWidth(44)
			}

			if sourceBarIconBtn(c, "source-find-prev", iconChevronUp, i18n.T("上一个 (⇧Enter)"), i18n.T("上一个 (⇧Enter)"), false, pg).Clicked() {
				f.step(-1)
			}
			if sourceBarIconBtn(c, "source-find-next", iconChevronDown, i18n.T("下一个 (Enter)"), i18n.T("下一个 (Enter)"), false, pg).Clicked() {
				f.step(1)
			}
			ui.Spacer(c)
			if sourceBarIconBtn(c, "source-find-close", iconX, i18n.T("关闭查找"), i18n.T("关闭查找"), false, pg).Clicked() {
				sm.closeSourceFind(d)
			}
		})
		if f.replace && d.sourceEditable() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Width(26)
				rin := chrome.TextInput(c.Key("source-find-with"), &f.with).Width(240).Height(28).
					Placeholder(i18n.T("替换为…")).Label(i18n.T("替换为")).FontSize(12.5)
				if rin.Submitted() && len(f.matches) > 0 {
					f.replaceOne = true
				}
				if rin.Shortcut(0, ui.KeyEscape) {
					sm.closeSourceFind(d)
				}
				if sourceBarTextBtn(c, "source-replace-one", i18n.T("替换"), "", false, pg).Disabled(len(f.matches) == 0).Clicked() {
					f.replaceOne = true
				}
				if sourceBarTextBtn(c, "source-replace-all", i18n.T("全部替换"), "", false, pg).Disabled(len(f.matches) == 0).Clicked() {
					f.replaceAll = true
				}
			})
		}
	})
}

// sourceEditorBody is the source editor of a pane width wide. Its text
// sits in the column the rich page sets its text in, with the line
// numbers just left of it, so that switching modes or comparing the split
// panes keeps the text where it was.
func (sm *sourceFeature) sourceEditorBody(c *ui.Context, d *document, pg editor.Page, width float32) {
	t := c.Theme()
	fontSize := max(float32(12), sm.host.preferences().ReadingSize()-2)
	const (
		lineHeightMult = float32(1.65)
		padTop         = float32(14)
		padRight       = float32(24)
		padBottom      = float32(40)
		padLeft        = float32(16)
	)
	totalLines := max(1, 1+strings.Count(d.preview, "\n"))
	digits := max(2, len(strconv.Itoa(totalLines)))
	gutterW := float32(digits)*8.5 + 22
	curLine, _ := lineColAtRune(d.preview, d.sourceCaret)
	_, winH := c.Size()
	if winH <= 0 {
		winH = 800
	}
	page := editor.Options{Width: width}
	if p := sm.host.preferences(); p != nil {
		page.Column, page.Zoom = p.Column(), p.Zoom()
	}
	left, right := editor.TextMargins(page)
	// The text area spans the pane, so the wheel scrolls it anywhere, and
	// pads its text into the rich page's column; the gutter floats over the
	// left padding.
	textLeft := max(left, gutterW+padLeft)
	textRight := max(padRight, right)

	ui.Row(c.Key("source-body")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		// Synchronized line-number gutter painted directly from d.sourceLines & d.previewScroll.
		gutter := ui.Box(c.Key("source-gutter")).Absolute().Left(textLeft-padLeft-gutterW).Top(0).Bottom(0).Width(gutterW).
			BorderWidth(0, 1, 0, 0).BorderColor(t.Border.Alpha(0.45)).Clip()
		gutter.Draw(func(p *ui.Painter, b ui.Rect) {
			lines := &d.sourceLines
			count := lines.Count()
			if count <= 0 {
				count = totalLines
			}
			scrollY := d.previewScroll.Y
			first := max(0, lines.At(max(0, scrollY-padTop))-1)
			last := min(count-1, lines.At(max(0, scrollY-padTop+b.H))+1)
			numSize := max(float32(11), fontSize-1.5)
			numFont := ui.Font{Family: "monospace", Size: numSize, LineHeight: lineHeightMult}
			activeFont := ui.Font{Family: "monospace", Size: numSize, Weight: 500, LineHeight: lineHeightMult}
			lineH := fontSize * lineHeightMult
			yOffset := (lineH - numSize*lineHeightMult) * 0.5
			mutedColor := t.TextMuted.Alpha(0.6)
			activeColor := t.Text
			for i := first; i <= last; i++ {
				y := b.Y + padTop + lines.Top(i) - scrollY
				if y+lineH < b.Y || y > b.Y+b.H {
					continue
				}
				fnt := numFont
				col := mutedColor
				if i+1 == curLine {
					fnt = activeFont
					col = activeColor
				}
				tl := ui.ShapeText(strconv.Itoa(i+1), fnt, 0)
				tw, _ := tl.Size()
				x := b.X + b.W - 11 - float32(math.Ceil(float64(tw)))
				p.TextLayout(tl, x, y+yOffset, col)
			}
		})

		ta := ui.TextAreaBase(c.Key("source-editor:"+d.viewKey()), &d.preview).
			Grow(1).MinWidth(0).MinHeight(0).
			Font("monospace").FontSize(fontSize).LineHeight(lineHeightMult).
			TextColor(pg.CodeText).Background(ui.Transparent).Border(0, ui.Transparent).
			Padding(padTop, textRight, padBottom, textLeft).FocusRing(false).
			ReadOnly(!d.sourceEditable()).
			Label(i18n.T("Markdown 源码编辑区"))

		// Changing panes remounts the text area with its caret at EOF.
		// Restore the active end first so the saved scroll takes precedence.
		if (!ta.Mounted() || d.sourceSelectionPending) && !d.previewCaretPending {
			d.sourceSelectionPending = false
			anchor := d.sourceSelStart
			if anchor == d.sourceCaret {
				anchor = d.sourceSelEnd
			}
			ta.SetTextSelection(anchor, d.sourceCaret)
		}
		ta.TrackTextScroll(&d.previewScroll, padTop+padBottom).TrackLines(&d.sourceLines)

		ta.OnTextKey(func(k ui.TextKey) bool {
			if d.ed.ReadOnly {
				return false
			}
			if k.Mods == ui.Alt && (k.Key == ui.KeyUp || k.Key == ui.KeyDown) {
				d.sourceMoveOp = 1
				if k.Key == ui.KeyUp {
					d.sourceMoveOp = -1
				}
				return true
			}
			if k.Key == ui.KeyTab && (k.Mods == 0 || k.Mods == ui.Shift) {
				if k.Mods == ui.Shift {
					d.sourceTabOp = -1
				} else {
					d.sourceTabOp = 1
				}
				return true
			}
			if k.Key == ui.KeyEscape && k.Mods == 0 && d.sourceFind.open {
				d.sourceFind.open = false
				return true
			}
			return false
		})

		if delta := d.sourceMoveOp; delta != 0 {
			d.sourceMoveOp = 0
			start, end := ta.TextSelection()
			if a, b, rep, x, y, ok := applySourceMoveLines(d.preview, start, end, delta); ok && d.sourceEditable() {
				ta.ReplaceText(a, b, rep)
				ta.SetTextSelection(x, y)
			}
		}
		if d.sourceTabOp != 0 && d.sourceEditable() {
			op := d.sourceTabOp
			d.sourceTabOp = 0
			start, end := ta.TextSelection()
			editStart, editEnd, rep, newStart, newEnd, ok := applySourceIndent(d.preview, start, end, op > 0)
			if ok {
				ta.ReplaceText(editStart, editEnd, rep)
				ta.SetTextSelection(newStart, newEnd)
			}
		}

		f := &d.sourceFind
		if f.open {
			f.refresh(d.preview)
			if f.replaceOne && d.sourceEditable() {
				f.replaceOne = false
				if len(f.matches) > 0 && f.current >= 0 && f.current < len(f.matches) {
					m := f.matches[f.current]
					ta.ReplaceText(m[0], m[1], f.with)
					f.refresh(d.preview)
					if len(f.matches) > 0 {
						nextStart := m[0] + utf8.RuneCountInString(f.with)
						f.current = 0
						for i, nm := range f.matches {
							if nm[0] >= nextStart {
								f.current = i
								break
							}
						}
						f.jumpPending = true
					}
				}
			}
			if f.replaceAll && d.sourceEditable() {
				f.replaceAll = false
				if replaced, n := replaceFold(d.preview, f.query, f.with); n > 0 {
					ta.ReplaceText(0, utf8.RuneCountInString(d.preview), replaced)
					f.refresh(d.preview)
				}
			}
			if f.jumpPending {
				f.jumpPending = false
				if len(f.matches) > 0 && f.current >= 0 && f.current < len(f.matches) {
					m := f.matches[f.current]
					ta.SetTextSelection(m[0], m[1])
				}
			}
		}

		d.sourceComposing = ta.Composing()
		d.sourceFocused = ta.Focused()
		d.noteSourceText()

		if d.previewCaretPending {
			d.previewCaretPending = false
			ta.SetTextSelection(d.previewCaret, d.previewCaret)
		} else if d.previewEnteredY < 0 {
			d.previewEnteredY = d.previewScroll.Y
		}
		if d.sourceFocusPending && !d.sourceFind.open {
			d.sourceFocusPending = false
			ta.Focus()
		}

		// Selection writes are queued until mount. An early read returns
		// zero and makes the restored caret look like a user move.
		if ta.Mounted() {
			_, caret := ta.TextAnchorCaret()
			if d.previewEnteredY >= 0 && caret != d.sourceCaret {
				d.sourceCaretMoved = true
			}
			d.sourceCaret = caret
			d.sourceSelStart, d.sourceSelEnd = ta.TextSelection()
		}

		// Submit syntax highlighting only for visible lines (+ margin) so large files stay 120 Hz.
		visTop := max(float32(0), d.previewScroll.Y-padTop)
		firstLine := max(0, d.sourceLines.At(visTop)-12)
		lastLine := d.sourceLines.At(visTop+winH) + 12
		if d.sourceHighlight == nil {
			d.sourceHighlight = &editor.SourceHighlightCache{}
		}
		if ranges := d.sourceHighlight.VisibleRanges(d.preview, pg, firstLine, lastLine); len(ranges) > 0 {
			ta.TextRanges(ranges...)
		}
		if f.open && len(f.matches) > 0 {
			var matchRanges []ui.TextRange
			for i, m := range f.matches {
				match := ui.TextRange{Start: m[0], End: m[1], Color: t.Accent, Weight: 500}
				if i == f.current {
					match.Weight = 600
				}
				matchRanges = append(matchRanges, match)
			}
			ta.TextRanges(matchRanges...)
		}
	})
}

func applySourceIndent(text string, start, end int, indent bool) (editStart, editEnd int, rep string, newStart, newEnd int, ok bool) {
	runes := []rune(text)
	n := len(runes)
	start = max(0, min(start, n))
	end = max(0, min(end, n))
	if start > end {
		start, end = end, start
	}
	if indent && start == end {
		return start, end, "  ", start + 2, end + 2, true
	}

	lineStart := start
	for lineStart > 0 && runes[lineStart-1] != '\n' {
		lineStart--
	}
	// If selection ends right at column 0 of a subsequent line, don't include that trailing line.
	endAnchor := end
	if endAnchor > start && endAnchor > 0 && runes[endAnchor-1] == '\n' {
		endAnchor--
	}
	lineEnd := endAnchor
	for lineEnd < n && runes[lineEnd] != '\n' {
		lineEnd++
	}

	segment := string(runes[lineStart:lineEnd])
	lines := strings.Split(segment, "\n")
	changed := false
	firstDelta := 0
	totalDelta := 0
	for i, ln := range lines {
		if indent {
			lines[i] = "  " + ln
			changed = true
			if i == 0 {
				firstDelta = 2
			}
			totalDelta += 2
		} else {
			removed := 0
			switch {
			case strings.HasPrefix(ln, "\t"):
				lines[i] = ln[1:]
				removed = 1
			case strings.HasPrefix(ln, "  "):
				lines[i] = ln[2:]
				removed = 2
			case strings.HasPrefix(ln, " "):
				lines[i] = ln[1:]
				removed = 1
			}
			if removed > 0 {
				changed = true
				if i == 0 {
					firstDelta = -removed
				}
				totalDelta -= removed
			}
		}
	}
	if !changed {
		return 0, 0, "", start, end, false
	}
	rep = strings.Join(lines, "\n")
	newStart = max(lineStart, start+firstDelta)
	newEnd = max(newStart, end+totalDelta)
	return lineStart, lineEnd, rep, newStart, newEnd, true
}

func lineColAtRune(text string, runeOff int) (line, col int) {
	line, col = 1, 1
	if runeOff <= 0 {
		return line, col
	}
	i := 0
	for _, r := range text {
		if i >= runeOff {
			break
		}
		if r == '\n' {
			line++
			col = 1
		} else {
			col++
		}
		i++
	}
	return line, col
}

func runeSlice(text string, start, end int) string {
	if start >= end || text == "" {
		return ""
	}
	if start < 0 {
		start = 0
	}
	var bStart, bEnd int
	seen := 0
	foundStart := false
	for idx := range text {
		if seen == start {
			bStart = idx
			foundStart = true
		}
		if seen == end {
			bEnd = idx
			return text[bStart:bEnd]
		}
		seen++
	}
	if !foundStart {
		return ""
	}
	return text[bStart:]
}

func applySourceMoveLines(text string, start, end, delta int) (editStart, editEnd int, rep string, newStart, newEnd int, ok bool) {
	if delta == 0 {
		return 0, 0, "", start, end, false
	}
	runes := []rune(text)
	n := len(runes)
	start = max(0, min(start, n))
	end = max(0, min(end, n))
	if start > end {
		start, end = end, start
	}
	lineStart := start
	for lineStart > 0 && runes[lineStart-1] != '\n' {
		lineStart--
	}
	endAnchor := end
	if endAnchor > start && endAnchor > 0 && runes[endAnchor-1] == '\n' {
		endAnchor--
	}
	lineEnd := endAnchor
	for lineEnd < n && runes[lineEnd] != '\n' {
		lineEnd++
	}
	if delta < 0 {
		if lineStart == 0 {
			return 0, 0, "", start, end, false
		}
		prevStart := lineStart - 1
		for prevStart > 0 && runes[prevStart-1] != '\n' {
			prevStart--
		}
		shift := -(lineStart - prevStart)
		rep = string(runes[lineStart:lineEnd]) + "\n" + string(runes[prevStart:lineStart-1])
		return prevStart, lineEnd, rep, start + shift, end + shift, true
	}
	if lineEnd >= n {
		return 0, 0, "", start, end, false
	}
	nextEnd := lineEnd + 1
	for nextEnd < n && runes[nextEnd] != '\n' {
		nextEnd++
	}
	shift := nextEnd - lineEnd
	rep = string(runes[lineEnd+1:nextEnd]) + "\n" + string(runes[lineStart:lineEnd])
	return lineStart, nextEnd, rep, start + shift, min(n, end+shift), true
}
