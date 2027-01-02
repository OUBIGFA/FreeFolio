package editor

import (
	"maps"
	"slices"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

// Text fields of AI nodes resize by a grip in their bottom-right corner.
// A card's own field keeps its size in the node (Params.TextHeight) or in
// the card's size, as one undo step a drag; a settings field keeps its
// height for the session.

// aiPanelTextMin and aiPanelTextMax bound a settings text field's height.
const (
	aiPanelTextMin = 40
	aiPanelTextMax = 900
)

// Split the available writing space in forms with several text fields.
func aiSettingsTextHeight(c *ui.Context, preferred float32) float32 {
	_, height := c.Size()
	return min(preferred, max(76, (height-270)*.38))
}

// aiTextGrip is the grip of the text field its parent box holds, drawn in
// the box's bottom-right corner. It reports the pointer's move since the
// last frame in the box's local axes, or a keyboard step, whether the
// user asked for the default size again (double click or Enter), and
// whether the pointer holds the grip.
func aiTextGrip(grip ui.Element, theme *ui.Theme, sideways bool) (dx, dy float32, reset, held bool) {
	label := i18n.T("调整输入框大小")
	cursor := ui.CursorResizeNS
	if sideways {
		cursor = ui.CursorResizeNWSE
	}
	grip.Absolute().Right(1).Bottom(1).Size(16, 16).Focusable().Role(ui.RoleSplitter).
		Label(label).Tooltip(label).Cursor(cursor)
	dx, dy, held = grip.Dragged()
	if !sideways {
		dx = 0
	}
	switch {
	case grip.DoubleClicked() || grip.Shortcut(0, ui.KeyEnter):
		reset = true
	case grip.Shortcut(0, ui.KeyUp):
		dy = -12
	case grip.Shortcut(0, ui.KeyDown):
		dy = 12
	case sideways && grip.Shortcut(0, ui.KeyLeft):
		dx = -12
	case sideways && grip.Shortcut(0, ui.KeyRight):
		dx = 12
	}
	ink := theme.TextMuted.Alpha(0.6)
	if held || grip.FocusVisible() || grip.Hovered() {
		ink = theme.Accent
	}
	grip.Draw(func(p *ui.Painter, r ui.Rect) {
		x, y := r.X+r.W-3, r.Y+r.H-3
		p.Line(x-8, y, x, y-8, 1.25, ink)
		p.Line(x-4, y, x, y-4, 1.25, ink)
	})
	return dx, dy, reset, held
}

// aiPanelTextArea is a settings text field of preferred height that the
// user can make taller or shorter by its grip. Its height lasts for the
// session, by key; the caller styles the returned field.
func (b *Board) aiPanelTextArea(c *ui.Context, key string, value *string, preferred float32, theme *ui.Theme) ui.Element {
	s := b.aiState()
	_, height := c.Size()
	// Clamp only the displayed height. Keep the user's choice across resizes.
	limit := max(aiPanelTextMin, height-156)
	if key != "board-ai-text" && key != "board-ai-extra" {
		limit = max(aiPanelTextMin, height-272)
		if height < 600 {
			limit = max(aiPanelTextMin, height-188)
		}
	}
	h := min(preferred, limit)
	saved, custom := s.fieldHeights[key]
	if custom {
		h = min(saved, limit)
	}
	var area ui.Element
	box := ui.Box(c.Key(key + "-box")).WidthPercent(100).MinWidth(0).Height(h).MinHeight(aiPanelTextMin).Radius(8)
	if !custom {
		box.Grow(1)
	}
	ins := aiInspectorColors(theme)
	box.Background(ins.fieldBg).Padding(10, 12, 14, 14).Children(func() {
		area = ui.TextAreaBase(c.Key(key), value).Fill().MinWidth(0).MinHeight(0).
			FontSize(15).LineHeight(1.5).TextColor(ins.chrome.text).FocusRing(false).Padding(0, 12, 0, 0).Clip()
		if area.Focused() {
			box.Border(1, ins.chrome.activeInk)
		} else {
			box.Border(1, ins.fieldBorder)
		}
		_, dy, reset, _ := aiTextGrip(ui.Box(c.Key(key+"-grip")), theme, false)
		switch {
		case reset:
			delete(s.fieldHeights, key)
			c.After(0)
		case dy != 0:
			if actual := box.LayoutBounds().H; actual > 0 {
				h = actual
			}
			if s.fieldHeights == nil {
				s.fieldHeights = map[string]float32{}
			}
			s.fieldHeights[key] = min(max(h+dy, aiPanelTextMin), aiPanelTextMax, limit)
			c.After(0)
		}
	})
	return area
}

// aiCardTextGrip lets the grip of a card's text field resize it. With
// field set, dragging changes the field's height and the card's by as
// much, so the result keeps its room; otherwise the field is the card's
// body and the drag resizes the card. The drag is one undo step.
func (b *Board) aiCardTextGrip(c *ui.Context, o BoardOptions, id string, field bool) {
	sideways := !field
	dx, dy, reset, held := aiTextGrip(ui.Box(c.Key("ai-text-grip-"+id)), o.Theme, sideways)
	s := b.aiState()
	if held {
		s.gripping = id
	}
	switch {
	case reset && field:
		b.updateAINode(o, id, func(n *whiteboard.AINode) {
			old := aiPromptHeightFor(n)
			n.Params.TextHeight = 0
			if e := b.Scene.ElementByID(id); e != nil {
				e.H = max(e.H+float64(aiPromptHeight-old), aiMinHeight(n))
			}
		})
	case dx != 0 || dy != 0:
		b.resizeAICard(o, id, float64(dx), float64(dy), field)
	}
	if !held && s.gripping == id {
		s.gripping = ""
		b.flushAIEdit()
	}
}

// aiExpandedPromptGrip resizes the text node editor that opens over a card
// zoomed out, for the session: the card keeps its size on the board.
func (b *Board) aiExpandedPromptGrip(c *ui.Context, o BoardOptions, id string, rect ui.Rect) {
	grip := ui.Box(c.Key("ai-expanded-grip-" + id)).KeepFocus()
	dx, dy, reset, _ := aiTextGrip(grip, o.Theme, true)
	s := b.aiState()
	switch {
	case reset:
		delete(s.promptSizes, id)
		c.After(0)
	case dx != 0 || dy != 0:
		if s.promptSizes == nil {
			s.promptSizes = map[string]ui.Point{}
		}
		s.promptSizes[id] = ui.Point{X: max(rect.W+dx, 200), Y: max(rect.H+dy, 120)}
		c.After(0)
	}
}

// resizeAICard applies a step of a text grip's drag: dw and dh grow the
// card and, with field set, dh the height of its text field.
func (b *Board) resizeAICard(o BoardOptions, id string, dw, dh float64, field bool) {
	e := b.Scene.ElementByID(id)
	n := b.aiNode(e)
	if n == nil || b.ReadOnly || e.Locked {
		return
	}
	s := b.aiState()
	if s.before == nil {
		s.before = b.Scene.Clone()
	}
	if field {
		old := float64(aiPromptHeightFor(n))
		next := *n
		next.Outputs = slices.Clone(n.Outputs)
		next.Params.Native = maps.Clone(n.Params.Native)
		next.Params.TextHeight = min(max(old+dh, aiTextMinHeight), aiTextMaxHeight)
		dh = next.Params.TextHeight - old
		if err := whiteboard.SetAINode(e, &next); err != nil {
			b.err = err
			return
		}
		n = &next
	}
	e.W = max(e.W+dw, aiCardMinWidth)
	e.H = max(e.H+dh, aiMinHeight(n))
	whiteboard.Touch(e)
	b.changed(o)
}
