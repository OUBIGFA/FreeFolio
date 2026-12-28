package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/egoist/mygo"
)

func (s *stickyFeature) show() { s.showFor(s.host.spaces().ActiveSpace()) }

func stickyShelfBounds(area mygo.Rectangle, folded bool) mygo.Rectangle {
	width, height := 920, 228
	if folded {
		width, height = 264, 44
	}
	width = min(width, max(1, area.Width-24))
	return mygo.Rectangle{X: area.X + (area.Width-width)/2, Y: area.Y, Width: width, Height: min(area.Height, height)}
}

func (s *stickyFeature) showFor(sp *space.Space) {
	if sp == nil || sp.IsExternal() {
		s.host.notify("请先选择一个空间再新建便签")
		return
	}
	if r := s.shelf; r != nil {
		if r.spaceID != sp.ID {
			r.cards = nil
			r.spaceID = sp.ID
			r.selected = 0
		}
		r.fold(false)
		s.load(r)
		r.win.Focus()
		return
	}
	r := &stickyShelf{spaceID: sp.ID, pinned: true}
	s.shelf = r
	opts := stickyWindowOptions(i18n.T("空间便签"), 920, 228)
	opts.DisableResize = true
	if s.host.window() != nil {
		bounds := stickyShelfBounds(mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint()).WorkArea, false)
		opts.Width, opts.Height = bounds.Width, bounds.Height
		opts.Position = &mygo.Point{X: bounds.X, Y: bounds.Y}
	}
	r.win = s.host.makeWindowWith(opts, func(c *ui.Context) { s.shelfView(c, r) }, func() bool {
		if s.shelf == r {
			s.shelf = nil
		}
		return true
	})
	r.win.SetAlwaysOnTop(true)
	if win, ok := r.win.(*mygo.Window); ok {
		win.OnFocus(func() {
			if s.shelf == r && !r.folded {
				s.load(r)
			}
		})
	}
	s.load(r)
}

func (r *stickyShelf) fold(folded bool) {
	r.folded = folded
	r.peek = false
	r.hoverStart = time.Time{}
	if win, ok := r.win.(*mygo.Window); ok {
		area := mygo.Screen.DisplayMatching(win.Bounds()).WorkArea
		win.SetBounds(stickyShelfBounds(area, folded))
		windowUpdate(win)(func() {})
	}
}

// Keep cards on a shallow arc. A short rail shows fewer neighbors instead
// of clipping the first or last card or reducing its text size.
func stickyCardSlot(width float32, offset float32, strip bool) (ui.Rect, float32, bool) {
	const step = 176
	if offset < -2 || offset > 2 {
		return ui.Rect{}, 0, false
	}
	d := offset
	rect := ui.Rect{X: (width-152)/2 + d*step, Y: 14, W: 152, H: 122}
	angle := float32(0)
	if !strip {
		rect.Y += d * d * 5
		angle = d * 4
	}
	return rect, angle, rect.X >= 18 && rect.X+rect.W <= width-18
}

func (s *stickyFeature) shelfView(c *ui.Context, r *stickyShelf) {
	t := neutralTheme(s.host.paperIsDark())
	c.SetTheme(t)
	c.Root().Font(s.host.interfaceFont()).Background(t.Background)
	sp := s.host.spaces().Get(r.spaceID)
	if sp == nil {
		if r.win != nil {
			r.win.Close()
		}
		return
	}
	width, _ := c.Size()
	count := len(r.cards)
	if c.Shortcut(0, ui.KeyEscape) {
		if r.folded {
			r.win.Close()
		} else {
			r.fold(true)
		}
		return
	}
	if c.Shortcut(0, ui.KeyN) {
		s.create(sp, "")
	}
	if !r.folded && count > 0 {
		switch {
		case c.Shortcut(0, ui.KeyLeft):
			s.selectCard(r, r.selected-1)
		case c.Shortcut(0, ui.KeyRight):
			s.selectCard(r, r.selected+1)
		case c.Shortcut(0, ui.KeyEnter), c.Shortcut(0, ui.KeyF), c.Shortcut(0, ui.KeySpace):
			s.host.openInWindow(sp, r.cards[r.selected].rel)
		}
	}
	root := ui.Column(c.Key("sticky-shelf")).Fill().Border(1, editorCardBorder(t)).Clip()
	root.HandleInput(func(ev ui.InputEvent) bool {
		if r.folded || len(r.cards) < 2 || ev.Kind != ui.InputScroll || ev.Momentum {
			return false
		}
		delta := ev.DY
		if abs32(ev.DX) > abs32(delta) {
			delta = ev.DX
		}
		if ev.Precise {
			r.wheel += delta
			if abs32(r.wheel) < fileTabWheelStep {
				return true
			}
			delta, r.wheel = r.wheel, 0
		}
		if delta > 0 {
			s.selectCard(r, r.selected+1)
		} else if delta < 0 {
			s.selectCard(r, r.selected-1)
		}
		return true
	})
	// Track hover before the shelf opens, including the pointer that
	// triggered the preview and is still inside the expanded window.
	if !root.Hovered() && r.peek {
		r.fold(true)
	}
	root.Children(func() {
		bar := ui.Row(c.Key("rail")).Height(42).Shrink(0).PaddingX(10).Gap(4).AlignItems(ui.Center).Background(t.Surface).DragWindow()
		overBar := bar.Hovered()
		bar.Children(func() {
			if stickyButton(c, "add", iconPlus, i18n.T("新建便签")) {
				s.create(sp, "")
			}
			ui.Text(c, sp.Name).FontWeight(600).FontSize(13).SingleLine().Grow(1).MinWidth(0)
			if !r.folded {
				if count > 1 {
					if stickyButton(c, "previous", iconBack, i18n.T("上一张便签")) {
						s.selectCard(r, r.selected-1)
					}
					ui.Text(c, fmt.Sprintf("%d / %d", r.selected+1, count)).FontSize(12).TextColor(t.TextMuted).SingleLine()
					if stickyButton(c, "next", iconForward, i18n.T("下一张便签")) {
						s.selectCard(r, r.selected+1)
					}
				}
				ui.Spacer(c)
				layout := i18n.T("平铺便签")
				if s.host.preferences().StickyStrip {
					layout = i18n.T("扇形排列便签")
				}
				if stickyButton(c, "layout", iconPlugins, layout) {
					s.host.preferences().StickyStrip = !s.host.preferences().StickyStrip
					s.host.savePrefsAsync()
				}
				if stickyButton(c, "reload", iconReload, i18n.T("刷新")) {
					s.load(r)
				}
			}
			if viewerPinButton(c, "pin", r.pinned).Clicked() {
				r.pinned = !r.pinned
				r.win.SetAlwaysOnTop(r.pinned)
			}
			if r.folded {
				if stickyButton(c, "unfold", iconChevronDown, i18n.T("展开便签栏")) {
					r.fold(false)
					s.load(r)
				}
			} else if stickyButton(c, "fold", iconChevronUp, i18n.T("收起便签栏")) {
				r.fold(true)
			}
			if stickyButton(c, "close", iconX, i18n.T("关闭窗口")) {
				r.win.Close()
			}
		})
		if r.folded {
			if overBar {
				if r.hoverStart.IsZero() {
					r.hoverStart = c.Now()
				}
				if wait := 500*time.Millisecond - c.Now().Sub(r.hoverStart); wait > 0 {
					c.After(wait)
				} else {
					r.fold(false)
					r.peek = true
					s.load(r)
				}
			} else {
				r.hoverStart = time.Time{}
			}
			return
		}
		ui.Box(c.Key("cards")).Grow(1).MinHeight(0).Center().Children(func() {
			switch {
			case r.err != "":
				ui.Text(c, r.err).TextColor(t.Danger).MaxLines(3).Padding(16)
			case len(r.cards) == 0 && r.loading:
				ui.Text(c, i18n.T("正在读取便签")).TextColor(t.TextMuted)
			case len(r.cards) == 0:
				ui.Text(c, i18n.T("按 N 或点加号，新建第一张便签")).TextColor(t.TextMuted)
			default:
				slots := min(5, len(r.cards), max(1, int((width-38+24)/176)))
				start := max(0, min(len(r.cards)-slots, r.selected-slots/2))
				for i := start; i < start+slots; i++ {
					offset := float32(i-start) - float32(slots-1)/2
					rect, angle, visible := stickyCardSlot(width-2, offset, s.host.preferences().StickyStrip)
					if visible {
						s.card(c, sp, r.cards[i], rect, angle, i == r.selected)
					}
				}
			}
		})
	})
}

func (s *stickyFeature) card(c *ui.Context, sp *space.Space, card stickyCard, rect ui.Rect, angle float32, selected bool) {
	t := c.Theme()
	accent := spaceAccent(sp.Color, t.Dark)
	title := vault.Title(card.rel)
	el := ui.Column(c.Key(card.rel)).Absolute().Left(rect.X).Top(rect.Y).Size(rect.W, rect.H).Rotate(angle).
		Radius(10).Padding(12).Gap(8).Background(t.Surface).Border(1, editorCardBorder(t)).
		Role(ui.RoleButton).Focusable().Label(title).Cursor(ui.CursorPointer).Clip()
	if selected || el.Hovered() || el.Focused() {
		el.Background(t.Surface.Mix(accent, 0.07)).BorderColor(accent)
	}
	el.Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			if s.pinned(sp, card.rel) {
				ui.Icon(c, iconPin).FontSize(12).TextColor(accent).Shrink(0)
			}
			ui.Text(c, title).FontSize(12).FontWeight(600).SingleLine().Grow(1).MinWidth(0).Tooltip(title)
		})
		body := strings.TrimSpace(card.preview)
		if body == "" {
			body = i18n.T("空白便签")
		}
		ui.Text(c, body).FontSize(13).LineHeight(1.4).MaxLines(3).TextColor(t.Text)
	})
	if el.Clicked() {
		s.host.openInWindow(sp, card.rel)
	}
}
