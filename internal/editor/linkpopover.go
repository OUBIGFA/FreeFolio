package editor

import (
	"fmt"
	"net/url"
	"path"
	"runtime"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

type linkSpan struct {
	url        string
	start, end int
}

func linkSpansInLeaf(leaf document.Leaf) []linkSpan {
	if leaf.Block == nil || literalBlock(leaf.Block.Kind) {
		return nil
	}
	var out []linkSpan
	at := leaf.Start
	for _, run := range leaf.Block.Runs {
		n := document.Len(run.Text)
		if link := run.Style.Link; link != "" && n > 0 {
			if k := len(out) - 1; k >= 0 && out[k].end == at && out[k].url == link {
				out[k].end = at + n
			} else {
				out = append(out, linkSpan{url: link, start: at, end: at + n})
			}
		}
		at += n
	}
	return out
}

func (e *Editor) linkSpanAt(at int) (linkSpan, bool) {
	leaf := e.Engine.LeafAt(at)
	for _, s := range linkSpansInLeaf(leaf) {
		if s.start < at && at < s.end || (s.end-s.start == 1 && at == s.start) {
			return s, true
		}
	}
	return linkSpan{}, false
}

func (e *Editor) pointInTextRange(x, y float32, start, end int) bool {
	if start >= end {
		return false
	}
	r := e.rowAt(start)
	if r == nil || r.leaf.Block == nil || r.layout == nil || start < r.leaf.Start || end > r.leaf.End {
		return false
	}
	px, py := x-r.x, e.headerSourceY(x, y)-r.y
	if _, _, _, _, scrollX, noWrap := e.codeScrollFor(*r); noWrap {
		px += scrollX
	}
	for _, rect := range r.layout.SelectionRects(ui.TextInputRange{Start: start - r.leaf.Start, End: end - r.leaf.Start}) {
		if px >= rect.X && px <= rect.X+rect.W && py >= rect.Y && py <= rect.Y+rect.H {
			return true
		}
	}
	return false
}

func (e *Editor) linkAtPoint(x, y float32, strictInterior bool) (linkSpan, bool) {
	at, ok := e.IndexForPoint(ui.Point{X: x, Y: y})
	if !ok {
		return linkSpan{}, false
	}
	leaf := e.Engine.LeafAt(at)
	for _, s := range linkSpansInLeaf(leaf) {
		if !e.pointInTextRange(x, y, s.start, s.end) {
			continue
		}
		if strictInterior && s.end-s.start >= 2 && (at <= s.start || at >= s.end) {
			continue
		}
		return s, true
	}
	return linkSpan{}, false
}

func (e *Editor) openLinkSpan(span linkSpan) {
	if e.ReadOnly || span.url == "" {
		return
	}
	e.UnmarkText()
	e.sync()
	r := ui.TextInputRange{Start: span.start, End: span.end}
	e.linkRange = r
	e.SetSelection(r.Start, r.End)
	e.linkText = e.slice(r.Start, r.End)
	e.initLinkView(span.url)
	e.linkOpen, e.linkOpened = true, false
	e.linkRevision = e.Revision()
	e.linkHover = linkHoverState{scroll: e.Scroll.Y}
}

func (e *Editor) EditLink() {
	if e.ReadOnly {
		return
	}
	e.UnmarkText()
	e.sync()
	r := e.Selection().Range
	if r.Start == r.End {
		if span, ok := e.linkSpanAt(r.Start); ok {
			e.openLinkSpan(span)
			return
		}
	}
	e.linkRange = r
	e.SetSelection(r.Start, r.End)
	e.linkText = e.slice(r.Start, r.End)
	e.initLinkView(e.CurrentStyle().Link)
	e.linkOpen, e.linkOpened = true, false
	e.linkRevision = e.Revision()
}

func (e *Editor) applyLink(remove bool) {
	if e.ReadOnly || e.Revision() != e.linkRevision {
		e.linkOpen = false
		return
	}
	r := e.linkRange
	label := e.linkText
	address := e.linkDestination()
	var display document.LinkDisplay
	if !remove && webURL(address) {
		switch e.linkMode {
		case 0:
			if label != address {
				display.Label = label
			}
			label = address
		case 2:
			display.Card = true
			display.Summary = strings.Join(strings.Fields(e.linkSummary), " ")
		}
	}
	if label == "" {
		label = address
	}
	if !remove && !safeHTMLURL(address) {
		return
	}
	e.Engine.Edit(func() {
		e.SetSelection(r.Start, r.End)
		if !remove && label != e.slice(r.Start, r.End) {
			e.Engine.Replace(r.Start, r.End, label)
			e.SetSelection(r.Start, r.Start+document.Len(label))
		}
		if remove {
			address = ""
		}
		e.Engine.SetLinkView(address, display)
	})
	e.sync()
	e.linkOpen = false
	e.RequestFocus = true
}

// placeFloatingCard positions a floating preview or popover cleanly below its
// anchor rect, flipping above when room below runs out so the hovered link is
// never covered.
func placeFloatingCard(anchor ui.Rect, cardW, estH, winW, winH float32) (x, y float32) {
	const margin = float32(12)
	const gap = float32(8)
	x = max(margin, min(winW-cardW-margin, anchor.X))
	y = anchor.Y + anchor.H + gap
	if y+estH > winH-margin {
		above := anchor.Y - estH - gap
		if above >= margin {
			y = above
		} else {
			y = max(margin, winH-estH-margin)
		}
	}
	return x, y
}

func linkOpenHint() string {
	if runtime.GOOS == "darwin" {
		return i18n.T("⌘+点击打开")
	}
	return i18n.T("Ctrl+点击打开")
}

// linkQuietAction renders a compact 26 DIP action button inside link popovers
// and hover cards with consistent hover, accent, and danger feedback.
func (e *Editor) linkQuietAction(c *ui.Context, key string, icon *ui.SVG, label string, accent, danger, disabled bool) ui.Element {
	t := c.Theme()
	b := ui.Row(c.Key(key)).Height(26).Padding(0, 8).Gap(6).Radius(8).AlignItems(ui.Center).
		KeepFocus().Focusable().Role(ui.RoleButton).Label(label).Disabled(disabled)
	ink := t.TextMuted
	switch {
	case disabled:
		ink = t.Text.Alpha(0.28)
	case accent:
		ink = t.Accent
		b.Cursor(ui.CursorPointer).Background(t.Accent.Alpha(0.10))
		if b.Hovered() {
			b.Background(t.Accent.Alpha(0.18))
		}
	case danger:
		b.Cursor(ui.CursorPointer)
		if b.Hovered() {
			ink = t.Danger
			b.Background(t.Danger.Alpha(0.10))
		}
	default:
		b.Cursor(ui.CursorPointer)
		if b.Hovered() {
			ink = t.Text
			b.Background(e.page.Hover)
		}
	}
	b.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).FontSize(13).TextColor(ink).Shrink(0)
		}
		if label != "" {
			txt := ui.Text(c, label).FontSize(12).TextColor(ink).NoWrap()
			if accent {
				txt.FontWeight(600)
			}
		}
	})
	return b
}

func (e *Editor) linkPopover(c *ui.Context, surface ui.Element) {
	if !e.linkOpen {
		return
	}
	if e.Revision() != e.linkRevision || c.Shortcut(0, ui.KeyEscape) {
		e.linkOpen = false
		e.RequestFocus = true
		return
	}
	r, _, ok := e.BoundsForRange(e.linkRange)
	if !ok {
		e.linkOpen = false
		return
	}
	t := c.Theme()
	b := surface.Bounds()
	w, h := c.Size()
	pw := min(float32(352), w-24)
	anchor := ui.Rect{X: b.X + r.X, Y: b.Y + r.Y, W: r.W, H: r.H}
	x, y := placeFloatingCard(anchor, pw, 328, w, h)
	ui.Overlay(c, func() {
		back := ui.ButtonBase(c.Key("link-outside")).Absolute().Left(0).Top(0).Size(w, h).KeepFocus().Label(i18n.T("关闭链接编辑"))
		if back.Clicked() {
			e.linkOpen = false
			e.RequestFocus = true
		}
		ui.Column(c.Key("edit-link")).Absolute().Left(x).Top(y).Width(pw).Radius(12).Clip().
			Background(e.page.Popover).Border(1, e.page.MathBorder).
			Transition(popoverTransition).Children(func() {
			ui.Row(c.Key("edit-link-head")).Padding(12, 16).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconLink).FontSize(14).TextColor(t.Accent).Shrink(0)
				ui.Text(c, i18n.T("编辑链接")).FontSize(13.5).FontWeight(600).Grow(1).MinWidth(0)
				closeBtn := ui.Box(c.Key("close-link")).Size(24, 24).Radius(8).Center().KeepFocus().Focusable().
					Cursor(ui.CursorPointer).Role(ui.RoleButton).Label(i18n.T("关闭"))
				if closeBtn.Hovered() {
					closeBtn.Background(e.page.Hover)
				}
				closeBtn.Children(func() { ui.Icon(c, iconClose).FontSize(12).TextColor(t.TextMuted) })
				if closeBtn.Clicked() {
					e.linkOpen = false
					e.RequestFocus = true
				}
			})
			ui.Box(c).Height(1).Background(e.page.MathBorder.Alpha(0.7))
			var apply bool
			ui.Column(c.Key("edit-link-body")).Padding(12, 16).Gap(12).Children(func() {
				ui.Column(c).Gap(4).Children(func() {
					ui.Text(c, i18n.T("链接文字")).FontSize(11.5).TextColor(t.TextMuted)
					label := chrome.TextInput(c.Key("link-label"), &e.linkText).Label(i18n.T("链接文字")).Placeholder(i18n.T("链接文字"))
					if label.Submitted() {
						apply = true
					}
				})
				ui.Column(c).Gap(4).Children(func() {
					ui.Text(c, i18n.T("链接地址")).FontSize(11.5).TextColor(t.TextMuted)
					address := chrome.TextInput(c.Key("link-address"), &e.linkURL).Label(i18n.T("链接地址")).Placeholder("https://")
					if !e.linkOpened {
						address.Focus()
						e.linkOpened = true
					}
					if address.Submitted() {
						apply = true
					}
				})
				if webURL(e.linkDestination()) {
					ui.Row(c).Gap(6).Children(func() {
						for i, label := range []string{i18n.T("网址"), i18n.T("标题"), i18n.T("卡片")} {
							b := chrome.Button(c.Key(i), label).AccessSelected(e.linkMode == i)
							if i == e.linkMode {
								b.Background(e.page.TurnActive)
							}
							if b.Clicked() {
								e.linkMode = i
							}
						}
					})
					if e.linkMode == 2 {
						chrome.TextInput(c.Key("link-summary"), &e.linkSummary).Placeholder(i18n.T("摘要"))
					}
				}
				if !safeHTMLURL(e.linkDestination()) {
					ui.Text(c, i18n.T("请输入有效的链接地址")).FontSize(12).TextColor(t.Danger)
				}
			})
			ui.Box(c).Height(1).Background(e.page.MathBorder.Alpha(0.7))
			ui.Row(c.Key("edit-link-foot")).Padding(8, 16).Gap(8).AlignItems(ui.Center).Children(func() {
				if e.linkQuietAction(c, "remove-link", nil, i18n.T("移除链接"), false, true, false).Clicked() {
					e.applyLink(true)
				}
				ui.Spacer(c)
				if e.linkQuietAction(c, "open-link", iconArrowUpRight, i18n.T("打开链接"), false, false, e.linkURL == "" || !safeHTMLURL(e.linkDestination())).Clicked() && e.openLink != nil {
					e.openLink(e.linkDestination())
				}
				if chrome.PrimaryButton(c.Key("apply-link"), i18n.T("应用链接")).Height(28).FontSize(12).Disabled(!safeHTMLURL(e.linkDestination())).Clicked() {
					apply = true
				}
			})
			if apply {
				e.applyLink(false)
			}
		})
	})
}

// linkHoverState tracks the hover preview card for regular unidirectional Markdown links.
type linkHoverState struct {
	left       time.Time
	span       linkSpan
	since      time.Time
	open, over bool
	scroll     float32
	at         ui.Rect
	cardH      float32
	copiedAt   time.Time
}

func describeLinkTarget(raw string) (title string, icon *ui.SVG) {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "#") {
		return strings.TrimPrefix(trimmed, "#"), iconLink
	}
	if u, err := url.Parse(trimmed); err == nil {
		switch strings.ToLower(u.Scheme) {
		case "http", "https":
			if host := strings.TrimPrefix(u.Host, "www."); host != "" {
				return host, iconLink
			}
		case "mailto":
			if u.Opaque != "" {
				return u.Opaque, iconLink
			}
		}
	}
	if base := path.Base(strings.ReplaceAll(trimmed, "\\", "/")); base != "" && base != "." && base != "/" {
		return base, iconFileText
	}
	return trimmed, iconLink
}

// linkHoverPreview shows a compact, actionable floating preview card when
// resting the pointer on a unidirectional Markdown link ([label](url)).
func (e *Editor) linkHoverPreview(c *ui.Context, surface ui.Element) {
	hover := &e.linkHover
	if e.dragging || e.dragID != "" || e.linkOpen || e.printing || e.wikiHover.open || hover.scroll != e.Scroll.Y || hover.open && c.Shortcut(0, ui.KeyEscape) {
		*hover = linkHoverState{scroll: e.Scroll.Y}
		return
	}
	var span linkSpan
	var ok bool
	if e.pointerInside && surface.Hovered() {
		span, ok = e.linkAtPoint(e.pointer.X, e.pointer.Y, false)
	}
	if !ok && hover.open {
		if hover.over {
			hover.left = time.Time{}
			span, ok = hover.span, true
		} else {
			if hover.left.IsZero() {
				hover.left = c.Now()
			}
			if c.Now().Sub(hover.left) < 140*time.Millisecond {
				span, ok = hover.span, true
				c.After(140*time.Millisecond - c.Now().Sub(hover.left))
			}
		}
	} else {
		hover.left = time.Time{}
	}
	if !ok || span != hover.span {
		*hover = linkHoverState{span: span, since: c.Now(), scroll: e.Scroll.Y}
	}
	if !ok || span.url == "" {
		return
	}
	const openDelay = 350 * time.Millisecond
	if !hover.open {
		if c.Now().Sub(hover.since) < openDelay {
			c.After(openDelay - c.Now().Sub(hover.since))
			return
		}
		hover.at, _, _ = e.BoundsForRange(ui.TextInputRange{Start: span.start, End: span.end})
		hover.open = true
	}
	t := c.Theme()
	w, h := c.Size()
	pw := min(float32(328), w-24)
	estH := hover.cardH
	if estH <= 0 {
		estH = 116
	}
	b := surface.Bounds()
	anchor := ui.Rect{X: b.X + hover.at.X, Y: b.Y + hover.at.Y, W: hover.at.W, H: hover.at.H}
	x, y := placeFloatingCard(anchor, pw, estH, w, h)
	title, kindIcon := describeLinkTarget(span.url)
	canOpen := e.openLink != nil && safeHTMLURL(span.url)
	copied := !hover.copiedAt.IsZero() && c.Now().Sub(hover.copiedAt) < 1500*time.Millisecond
	if copied {
		c.After(1500*time.Millisecond - c.Now().Sub(hover.copiedAt))
	}

	ui.Overlay(c, func() {
		panel := ui.Column(c.Key("link-hover-preview")).Absolute().Left(x).Top(y).Width(pw).Radius(12).Clip().
			Background(e.page.Popover).Border(1, e.page.MathBorder).
			Transition(popoverTransition).KeepFocus().Label(i18n.T("链接预览"))
		hover.over = panel.Hovered()
		panel.Draw(func(_ *ui.Painter, r ui.Rect) {
			hover.cardH = r.H
		})
		panel.Children(func() {
			ui.Column(c.Key("link-head")).Padding(12, 16).Gap(4).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, kindIcon).FontSize(14).TextColor(t.Accent).Shrink(0)
					ui.Text(c, title).FontSize(13.5).FontWeight(600).SingleLine().Grow(1).MinWidth(0)
					if canOpen {
						if e.linkQuietAction(c, "hover-open-link", iconArrowUpRight, i18n.T("打开链接"), true, false, false).Clicked() {
							e.openLink(span.url)
							*hover = linkHoverState{scroll: e.Scroll.Y}
						}
					}
				})
				if r := e.rowAt(span.start); r != nil {
					for _, run := range r.leaf.Block.Runs {
						if v := run.Style.Web.Display(); run.Style.Link == span.url && v.Card && v.Summary != "" {
							ui.Text(c, v.Summary).FontSize(13).MaxLines(3)
							break
						}
					}
				}
				ui.Text(c, span.url).FontSize(12).LineHeight(1.45).TextColor(t.TextMuted).MaxLines(2)
			})
			ui.Box(c).Height(1).Background(e.page.MathBorder.Alpha(0.7))
			ui.Row(c.Key("link-foot")).Padding(8, 12).Gap(4).AlignItems(ui.Center).
				Background(t.Text.Alpha(0.02)).Children(func() {
				copyIcon, copyLabel := iconCopy, i18n.T("复制链接")
				if copied {
					copyIcon, copyLabel = iconCheck, i18n.T("已复制")
				}
				if e.linkQuietAction(c, "hover-copy-link", copyIcon, copyLabel, copied, false, false).Clicked() {
					c.Services().WriteClipboard(span.url)
					hover.copiedAt = c.Now()
				}
				if !e.ReadOnly {
					if e.linkQuietAction(c, "hover-edit-link", iconPencil, i18n.T("编辑"), false, false, false).Clicked() {
						e.openLinkSpan(span)
					}
				}
				ui.Spacer(c)
				if canOpen {
					ui.Text(c, linkOpenHint()).FontSize(11).TextColor(t.TextMuted).NoWrap().Shrink(0)
				}
			})
		})
	})
}

// WikiPreview is a local note excerpt supplied by the host after the hover
// delay. Missing notes have a visible empty state and never cause a write.
type WikiPreview struct {
	Title, Location, Text string
	Updated               string
	Tags                  []string
	Backlinks             int
	Missing               bool
}
type wikiHoverState struct {
	left       time.Time
	name       string
	since      time.Time
	open, over bool
	scroll     float32
	at         ui.Rect
	cardH      float32
	preview    WikiPreview
}

func (e *Editor) wikiPreview(c *ui.Context, surface ui.Element, load func(string) WikiPreview) {
	hover := &e.wikiHover
	if load == nil || e.dragging || e.dragID != "" || e.linkOpen || e.printing || hover.scroll != e.Scroll.Y || hover.open && c.Shortcut(0, ui.KeyEscape) {
		*hover = wikiHoverState{scroll: e.Scroll.Y}
		return
	}
	name := ""
	at := 0
	if e.pointerInside && surface.Hovered() {
		at, _ = e.IndexForPoint(e.pointer)
		name = e.wikiAtPoint(e.pointer.X, e.pointer.Y)
	}
	if name == "" && hover.open {
		if hover.over {
			hover.left = time.Time{}
			name = hover.name
		} else {
			if hover.left.IsZero() {
				hover.left = c.Now()
			}
			if c.Now().Sub(hover.left) < 140*time.Millisecond {
				name = hover.name
				c.After(140*time.Millisecond - c.Now().Sub(hover.left))
			}
		}
	} else {
		hover.left = time.Time{}
	}
	if name != hover.name {
		*hover = wikiHoverState{name: name, since: c.Now(), scroll: e.Scroll.Y}
	}
	if name == "" {
		return
	}
	if !hover.open {
		if c.Now().Sub(hover.since) < 450*time.Millisecond {
			c.After(450*time.Millisecond - c.Now().Sub(hover.since))
			return
		}
		hover.preview = load(name)
		hover.at, _, _ = e.BoundsForRange(ui.TextInputRange{Start: at, End: at})
		hover.open = true
	}
	t := c.Theme()
	w, h := c.Size()
	pw := min(float32(344), w-24)
	estH := hover.cardH
	if estH <= 0 {
		estH = 216
	}
	b := surface.Bounds()
	anchor := ui.Rect{X: b.X + hover.at.X, Y: b.Y + hover.at.Y, W: hover.at.W, H: hover.at.H}
	x, y := placeFloatingCard(anchor, pw, estH, w, h)
	ui.Overlay(c, func() {
		panel := ui.Column(c.Key("wiki-preview")).Absolute().Left(x).Top(y).Width(pw).MaxHeight(264).Radius(12).Clip().
			Background(e.page.Popover).Border(1, e.page.MathBorder).
			Transition(popoverTransition).KeepFocus().Label(i18n.T("双链预览"))
		hover.over = panel.Hovered()
		panel.Draw(func(_ *ui.Painter, r ui.Rect) {
			hover.cardH = r.H
		})
		panel.Children(func() {
			p := hover.preview
			ui.Column(c.Key("wiki-head")).Padding(12, 16).Gap(4).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					icCol := t.Accent
					if p.Missing {
						icCol = t.TextMuted
					}
					ui.Icon(c, iconLink).FontSize(14).TextColor(icCol).Shrink(0)
					ui.Text(c, p.Title).FontSize(14).FontWeight(600).SingleLine().Grow(1).MinWidth(0)
					if !p.Missing && e.openWiki != nil {
						if e.linkQuietAction(c, "wiki-open", iconArrowUpRight, i18n.T("打开笔记"), true, false, false).Clicked() {
							e.openWiki(name)
							*hover = wikiHoverState{scroll: e.Scroll.Y}
						}
					} else if p.Missing && e.openWiki != nil && !e.ReadOnly {
						if e.linkQuietAction(c, "wiki-create", iconPlus, i18n.T("创建笔记"), true, false, false).Clicked() {
							e.openWiki(name)
							*hover = wikiHoverState{scroll: e.Scroll.Y}
						}
					}
				})
				meta := strings.TrimSpace(p.Location)
				if p.Updated != "" {
					if meta != "" {
						meta += " · " + p.Updated
					} else {
						meta = p.Updated
					}
				}
				if meta != "" {
					ui.Text(c, meta).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
				}
			})
			ui.Box(c).Height(1).Background(e.page.MathBorder.Alpha(0.7))
			text := p.Text
			mutedBody := false
			if p.Missing {
				text = i18n.T("尚未创建这篇笔记")
				mutedBody = true
			} else if strings.TrimSpace(text) == "" {
				text = i18n.T("这篇笔记还是空的")
				mutedBody = true
			}
			bodyInk := t.Text.Alpha(0.88)
			if mutedBody {
				bodyInk = t.TextMuted
			}
			ui.Column(c.Key("wiki-body")).Padding(12, 16).Children(func() {
				ui.Text(c, text).FontSize(13).LineHeight(1.55).TextColor(bodyInk).MaxLines(5)
			})
			if !p.Missing && (len(p.Tags) > 0 || p.Backlinks > 0 || e.openWiki != nil) {
				ui.Box(c).Height(1).Background(e.page.MathBorder.Alpha(0.55))
				ui.Row(c.Key("wiki-foot")).Padding(8, 16).Gap(8).AlignItems(ui.Center).
					Background(t.Text.Alpha(0.02)).Children(func() {
					for i, tag := range p.Tags {
						if i >= 3 {
							break
						}
						ui.Box(c.Key("tag:"+tag)).Padding(2, 6).Radius(6).Background(e.page.TagFill).Shrink(0).Children(func() {
							ui.Text(c, "#"+tag).FontSize(11).TextColor(t.Accent).NoWrap()
						})
					}
					if len(p.Tags) == 0 && p.Backlinks > 0 {
						ui.Text(c, fmt.Sprintf(i18n.T("%d 处反链"), p.Backlinks)).FontSize(11).FontFeatures("tnum").TextColor(t.TextMuted).NoWrap()
					}
					ui.Spacer(c)
					if e.openWiki != nil {
						ui.Text(c, linkOpenHint()).FontSize(11).TextColor(t.TextMuted).NoWrap().Shrink(0)
					}
				})
			}
		})
	})
}

// footnoteAt finds the footnote control under x, y: a definition's return
// mark (back) or a reference mark, which only shows for a defined note. ref
// is the reference's leaf offset and mark its rect, in surface space.
func (e *Editor) footnoteAt(x, y float32) (back bool, ref int, label string, mark ui.Rect, ok bool) {
	// A footnote's return target stays 26 DIP high even with small fonts;
	// include its overhang before applying the original exact hit tests.
	var candidates []int
	for i := range e.rowSpace.between(y-26, y+26) {
		candidates = append(candidates, i)
	}
	for _, i := range candidates {
		r := e.ensureRow(i)
		if r.leaf.Block.Kind == "footnote" && x >= r.rect.X && x < r.x && y >= r.y && y < r.y+max(float32(26), 26*e.zoomFactor()) {
			return true, 0, "", ui.Rect{}, true
		}
		for _, o := range r.layout.objects {
			if o.note == "" {
				continue
			}
			p := o.rect
			p.X += r.x
			p.Y += r.y
			if x >= p.X && x <= p.X+p.W && y >= p.Y && y <= p.Y+p.H {
				return false, r.leaf.Start + o.start, o.note, p, true
			}
		}
	}
	return false, 0, "", ui.Rect{}, false
}

func (e *Editor) overFootnote(x, y float32) bool {
	_, _, _, _, ok := e.footnoteAt(x, y)
	return ok
}

func (e *Editor) inlineClick(x, y float32) bool {
	if e.clickInlineMathPopover(x, y) {
		return true
	}
	back, ref, _, _, ok := e.footnoteAt(x, y)
	switch {
	case !ok:
		return false
	case back:
		return e.ReturnFootnote()
	}
	e.SetSelection(ref, ref)
	return e.FollowFootnote()
}

// footnotePreview shows the note under the pointer's reference mark while
// the pointer stays on it: no delay to open and none to close, since the
// panel sits beside the mark and holds nothing to act on.
func (e *Editor) footnotePreview(c *ui.Context, surface ui.Element) {
	if !e.pointerInside || !surface.Hovered() || e.dragging || e.dragID != "" || e.printing {
		return
	}
	back, _, label, mark, ok := e.footnoteAt(e.pointer.X, e.pointer.Y)
	note, defined := e.notes[label]
	if !ok || back || !defined {
		return
	}
	leaf := e.Engine.LeafAt(note.start)
	if leaf.Block == nil || leaf.Block.ID != note.id {
		return
	}
	text := strings.TrimSpace(strings.ReplaceAll(leaf.Block.Text(), "\u2028", "\n"))
	if text == "" {
		text = i18n.T("这条脚注还是空的")
	}
	w, h := c.Size()
	pw := min(float32(360), w-24)
	b := surface.Bounds()
	anchor := ui.Rect{X: b.X + mark.X, Y: b.Y + mark.Y, W: mark.W, H: mark.H}
	x, y := placeFloatingCard(anchor, pw, 168, w, h)
	ui.Overlay(c, func() {
		ui.Column(c.Key("footnote-preview")).Absolute().Left(x).Top(y).Width(pw).MaxHeight(188).Radius(12).Clip().
			Background(e.page.Popover).Border(1, e.page.MathBorder).
			Label(i18n.T("脚注预览")).Children(func() {
			ui.Row(c.Key("fn-head")).Padding(8, 16).AlignItems(ui.Center).Children(func() {
				ui.Text(c, fmt.Sprintf("%s %d", i18n.T("脚注"), note.number)).FontSize(11.5).FontWeight(600).FontFeatures("tnum").TextColor(c.Theme().TextMuted).MaxLines(1)
			})
			ui.Box(c).Height(1).Background(e.page.MathBorder.Alpha(0.7))
			ui.Column(c.Key("fn-body")).Padding(12, 16).Children(func() {
				ui.Text(c, text).FontSize(13).LineHeight(1.55).TextColor(c.Theme().Text.Alpha(0.88)).MaxLines(6)
			})
		})
	})
}

func (e *Editor) initLinkView(raw string) {
	e.linkMode = 1
	e.linkSummary = ""
	e.linkRaw = raw
	e.linkURL = raw
	if webURL(raw) {
		if s, err := url.PathUnescape(raw); err == nil && !strings.ContainsAny(s, "\r\n\x00") {
			e.linkURL = s
		}
		if raw == e.linkText {
			e.linkMode = 0
		}
		v := e.CurrentStyle().Web.Display()
		if v.Label != "" {
			e.linkText = v.Label
		}
		if v.Card {
			e.linkMode = 2
			e.linkSummary = v.Summary
		}
	}
	e.linkDecoded = e.linkURL
}
func (e *Editor) linkDestination() string {
	if e.linkURL == e.linkDecoded {
		return e.linkRaw
	}
	return strings.TrimSpace(e.linkURL)
}
