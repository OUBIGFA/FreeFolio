package editor

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/pdfedit"
)

type pdfMarkup struct {
	open  bool
	tool  string
	color int
	text  string
	focus bool
	clip  *pdfedit.Mark
	drag  *pdfedit.Mark
	marks []pdfedit.Mark
	count int
}

var pdfMarkColors = []struct {
	name string
	rgb  [3]uint8
}{
	{"黄色", [3]uint8{255, 196, 0}}, {"红色", [3]uint8{219, 48, 56}}, {"蓝色", [3]uint8{33, 100, 220}}, {"绿色", [3]uint8{19, 145, 91}}, {"黑色", [3]uint8{32, 33, 36}},
}

func (v *PDFViewer) Annotating() bool { return v.markup.open }
func (v *PDFViewer) HasMarks() bool   { return v.markup.count != 0 }

// PendingMarks snapshots completed gestures. Strokes are immutable on release.
func (v *PDFViewer) PendingMarks() []pdfedit.Mark {
	return slices.Clone(v.markup.marks[:v.markup.count])
}

func (v *PDFViewer) ToggleMarkup() {
	if v.markup.open {
		v.stopMarkup()
		return
	}
	v.markup.open = true
	if v.markup.tool == "" {
		v.markup.tool = pdfedit.Highlight
	}
	v.RequestFocus = true
}

func (v *PDFViewer) stopMarkup() {
	v.markup.drag = nil
	v.markup.open = false
	v.RequestFocus = true
}

// RestoreReadingState keeps the viewport and tool choices across an atomic
// rewrite. A rename also carries pending gestures to the new path.
func (v *PDFViewer) RestoreReadingState(old *PDFViewer, keepMarks bool) {
	v.FitMode, v.Zoom, v.ExtraRotate, v.TwoPage = old.FitMode, old.Zoom, old.ExtraRotate, old.TwoPage
	v.SidebarOpen, v.SidebarTab = old.SidebarOpen, old.SidebarTab
	v.CurrentPage = min(old.CurrentPage, max(0, v.PageCount()-1))
	v.Scroll.X, v.Scroll.Y = old.Scroll.X, old.Scroll.Y
	v.markup = old.markup
	v.markup.drag = nil
	if !keepMarks {
		v.markup.marks = nil
		v.markup.count = 0
	}
}

func (v *PDFViewer) markupBar(c *ui.Context, root ui.Element, opts PDFOptions, t *ui.Theme, pg Page) {
	s := &v.markup
	ui.Column(c.Key("pdf-markup")).Shrink(0).Background(t.Background).Gap(4).Padding(4, 8).Children(func() {
		ui.Row(c.Key("pdf-mark-tools")).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
			ui.Row(c.Key("tools")).Gap(4).Children(func() {
				tool := func(kind string, icon *ui.SVG, name string) {
					if pdfIconBtnActive(c, "pdf-mark-"+kind, icon, name, opts.Saving, s.tool == kind, pg, t).Label(name).Clicked() {
						if s.tool == pdfedit.Highlight && s.color == 0 && kind != pdfedit.Highlight {
							s.color = 1
						}
						if kind == pdfedit.Highlight && s.tool != kind {
							s.color = 0
						}
						s.tool, s.focus = kind, kind == pdfedit.FreeText
					}
				}
				tool(pdfedit.Highlight, iconHighlighter, i18n.T("区域高亮"))
				tool(pdfedit.Underline, iconUnderline, i18n.T("下划线"))
				tool(pdfedit.StrikeOut, iconStrike, i18n.T("删除线"))
				tool(pdfedit.Square, boardIcon("rectangle"), i18n.T("矩形"))
				tool(pdfedit.Ink, boardIcon("freedraw"), i18n.T("画笔"))
				tool(pdfedit.FreeText, boardIcon("text"), i18n.T("添加文字"))
				if opts.Excerpt != nil {
					tool("excerpt", iconFileDoc, i18n.T("框选摘录"))
				}
			})
			ui.Row(c.Key("colors")).Gap(4).Children(func() {
				for i, col := range pdfMarkColors {
					name := i18n.T(col.name)
					b := ui.ButtonBase(c.Key(fmt.Sprintf("pdf-mark-color-%d", i))).Size(24, 28).Radius(6).Center().Label(name).Tooltip(name).Cursor(ui.CursorPointer)
					if b.Hovered() {
						b.Background(pg.Hover)
					}
					b.Children(func() {
						swatch := ui.Box(c).Size(14, 14).Radius(7).Background(ui.RGB(col.rgb[0], col.rgb[1], col.rgb[2])).Border(1, t.Text.Alpha(.24))
						if i == s.color {
							swatch.Size(18, 18).Radius(9).Border(2, t.Text)
						}
					})
					if b.Clicked() {
						s.color = i
					}
				}
			})
			ui.Row(c.Key("actions")).Gap(4).AlignItems(ui.Center).Children(func() {
				undo := pdfIconBtn(c, "pdf-mark-undo", boardIcon("undo"), i18n.T("撤销批注"), s.count == 0 || opts.Saving, pg, t).Label(i18n.T("撤销批注"))
				redo := pdfIconBtn(c, "pdf-mark-redo", boardIcon("redo"), i18n.T("重做批注"), s.count == len(s.marks) || opts.Saving, pg, t).Label(i18n.T("重做批注"))
				if !opts.Saving && s.count > 0 && (undo.Clicked() || root.Shortcut(ui.Cmd, ui.KeyZ)) {
					s.count--
				}
				if !opts.Saving && s.count < len(s.marks) && (redo.Clicked() || root.Shortcut(ui.Cmd|ui.Shift, ui.KeyZ) || root.Shortcut(ui.Cmd, ui.KeyY)) {
					s.count++
				}
				label := i18n.T("保存批注")
				if opts.Saving {
					label = i18n.T("正在处理")
				}
				if chrome.PrimaryButton(c.Key("pdf-mark-save"), label).Disabled(!v.HasMarks() || opts.Saving).Clicked() {
					opts.SaveMarks()
				}
				if pdfIconBtn(c, "pdf-mark-close", iconClose, i18n.T("收起批注工具"), false, pg, t).Label(i18n.T("收起批注工具")).Clicked() {
					v.stopMarkup()
				}
			})
		})
		if s.tool == pdfedit.FreeText {
			input := chrome.TextInput(c.Key("pdf-mark-text"), &s.text).Label(i18n.T("批注文字")).Placeholder(i18n.T("输入文字后，在页面上拖出文字框"))
			if s.focus {
				input.Focus()
				s.focus = false
			}
		}
		if opts.MarkError != "" {
			ui.Text(c, opts.MarkError).FontSize(12).TextColor(t.Danger)
		}
	})
}

func (v *PDFViewer) markupInput(ev ui.InputEvent) bool {
	s := &v.markup
	switch ev.Kind {
	case ui.InputPointerDown:
		if ev.Button != 0 || !s.open {
			return false
		}
		for _, sl := range v.slots {
			r := sl.rect
			if ev.X < r.X || ev.Y < r.Y || ev.X > r.X+r.W || ev.Y > r.Y+r.H {
				continue
			}
			if s.tool == pdfedit.FreeText && strings.TrimSpace(s.text) == "" {
				s.focus = true
				return true
			}
			p := pdfedit.Point{X: float64((ev.X - r.X) / r.W), Y: float64((ev.Y - r.Y) / r.H)}
			s.drag = &pdfedit.Mark{Page: sl.page + 1, Kind: s.tool, Turn: v.ExtraRotate, Points: []pdfedit.Point{p}, Color: pdfMarkColors[s.color].rgb}
			if s.tool != pdfedit.Ink {
				s.drag.Points = append(s.drag.Points, p)
			}
			if s.tool == pdfedit.FreeText {
				s.drag.Text = s.text
			}
			v.RequestFocus = true
			return true
		}
	case ui.InputPointerMove, ui.InputPointerUp:
		m := s.drag
		if m == nil {
			return false
		}
		if ev.Canceled || m.Turn != v.ExtraRotate || m.Page > len(v.slots) {
			s.drag = nil
			return true
		}
		r := v.slots[m.Page-1].rect
		p := pdfedit.Point{X: float64(min(1, max(0, (ev.X-r.X)/r.W))), Y: float64(min(1, max(0, (ev.Y-r.Y)/r.H)))}
		start := m.Points[0]
		if m.Kind == pdfedit.Ink {
			last := m.Points[len(m.Points)-1]
			if math.Hypot((p.X-last.X)*float64(r.W), (p.Y-last.Y)*float64(r.H)) >= 1 {
				m.Points = append(m.Points, p)
			}
		} else {
			m.Points[1] = p
		}
		if ev.Kind == ui.InputPointerUp {
			s.drag = nil
			if m.Kind == pdfedit.Ink {
				if len(m.Points) < 2 {
					return true
				}
			} else if math.Abs(start.X-p.X)*float64(r.W) < 3 || math.Abs(start.Y-p.Y)*float64(r.H) < 3 {
				return true
			}
			if m.Kind == "excerpt" {
				s.clip = m
				return true
			}
			s.marks = append(s.marks[:s.count], *m)
			s.count++
		}
		return true
	}
	return false
}

func (v *PDFViewer) paintMarkup(p *ui.Painter, page int, dst ui.Rect) {
	s := &v.markup
	if s.count == 0 && s.drag == nil {
		return
	}
	scale := dst.W / float32(v.Doc.PageInfoRotated(page, v.ExtraRotate).Width)
	paint := func(m pdfedit.Mark) {
		if m.Page != page+1 || len(m.Points) < 2 {
			return
		}
		rect := dst
		cx, cy := rect.X+rect.W/2, rect.Y+rect.H/2
		turn := v.ExtraRotate - m.Turn
		if turn%180 != 0 {
			rect.W, rect.H = rect.H, rect.W
			rect.X, rect.Y = cx-rect.W/2, cy-rect.H/2
		}
		p.Transform(ui.Rotation(float32(turn)), cx, cy, func() { paintPDFMark(p, m, rect, scale) })
	}
	p.Clip(dst, 0, func() {
		for _, m := range s.marks[:s.count] {
			paint(m)
		}
		if s.drag != nil {
			paint(*s.drag)
		}
	})
}

func paintPDFMark(p *ui.Painter, m pdfedit.Mark, r ui.Rect, scale float32) {
	color := ui.RGB(m.Color[0], m.Color[1], m.Color[2])
	point := func(q pdfedit.Point) (float32, float32) { return r.X + float32(q.X)*r.W, r.Y + float32(q.Y)*r.H }
	x, y := point(m.Points[0])
	if m.Kind == pdfedit.Ink {
		var path ui.Path
		path.MoveTo(x, y)
		for _, q := range m.Points[1:] {
			path.LineTo(point(q))
		}
		p.StrokePath(&path, 2*scale, color)
		return
	}
	x2, y2 := point(m.Points[1])
	box := ui.Rect{X: min(x, x2), Y: min(y, y2), W: max(x, x2) - min(x, x2), H: max(y, y2) - min(y, y2)}
	if box.W < 1 || box.H < 1 {
		return
	}
	switch m.Kind {
	case pdfedit.Highlight:
		p.Fill(box, color.Alpha(.42), 0)
	case pdfedit.Square, "excerpt":
		p.Stroke(box, color, 0, 2*scale)
	case pdfedit.Underline, pdfedit.StrikeOut:
		y := box.Y + .9*box.H
		if m.Kind == pdfedit.StrikeOut {
			y = box.Y + .5*box.H
		}
		p.Line(box.X, y, box.X+box.W, y, 1.5*scale, color)
	case pdfedit.FreeText:
		layout := ui.ShapeText(m.Text, ui.Font{Size: 24}, 0)
		w, h := layout.Size()
		factor := min(box.W/max(w, 1), box.H/max(h, 30))
		paintScaledTextLayout(p, layout, box.X, box.Y+(box.H-h*factor)/2, color, 1/factor)
	}
}

func excerptBounds(m *pdfedit.Mark) ui.Rect {
	a, b := m.Points[0], m.Points[1]
	return ui.Rect{X: float32(min(a.X, b.X)), Y: float32(min(a.Y, b.Y)), W: float32(math.Abs(a.X - b.X)), H: float32(math.Abs(a.Y - b.Y))}
}
