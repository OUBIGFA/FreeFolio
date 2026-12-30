package dbview

import (
	"fmt"
	"math"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/database"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

type cellOutcome struct {
	clicked bool
	tabDir  int // 1 for Tab, -1 for Shift+Tab
}

func rectInset(r ui.Rect, d float32) ui.Rect {
	return ui.Rect{X: r.X + d, Y: r.Y + d, W: max(0, r.W-2*d), H: max(0, r.H-2*d)}
}

func isInlineTextProp(pt database.PropertyType) bool {
	switch pt {
	case database.PropTitle, database.PropText, database.PropNumber,
		database.PropURL, database.PropEmail, database.PropPhone:
		return true
	}
	return false
}

func isPopoverProp(pt database.PropertyType) bool {
	switch pt {
	case database.PropSelect, database.PropMultiSelect, database.PropStatus,
		database.PropDate, database.PropPerson, database.PropFiles, database.PropRelation:
		return true
	}
	return false
}

func cellView(
	c *ui.Context,
	st *State,
	rec *database.Record,
	prop database.Property,
	focused bool,
	wrap bool,
	leftAlign bool,
	opts Options,
	pal Palette,
) cellOutcome {
	return cellViewStyled(c, st, rec, prop, focused, wrap, leftAlign, 34, nil, opts, pal)
}

func tableCellView(
	c *ui.Context,
	st *State,
	rec *database.Record,
	prop database.Property,
	focused bool,
	wrap bool,
	leftAlign bool,
	minH float32,
	be beTableColors,
	opts Options,
	pal Palette,
) cellOutcome {
	return cellViewStyled(c, st, rec, prop, focused, wrap, leftAlign, minH, &be, opts, pal)
}

func cellViewStyled(
	c *ui.Context,
	st *State,
	rec *database.Record,
	prop database.Property,
	focused bool,
	wrap bool,
	leftAlign bool,
	minH float32,
	be *beTableColors,
	opts Options,
	pal Palette,
) cellOutcome {
	var out cellOutcome
	if rec == nil {
		return out
	}

	inTable := be != nil
	editingInline := st.Editing && st.EditRecordID == rec.ID && st.EditPropID == prop.ID
	popoverHere := st.EditPopoverOpen && st.ActivePopoverRecordID == rec.ID && st.ActivePopoverPropID == prop.ID

	padY, padX := float32(5), float32(8)
	fontSize := float32(13)
	if inTable {
		padY, padX = 6, 12
		if prop.Type == database.PropDate || prop.Type == database.PropCreatedTime || prop.Type == database.PropEditedTime {
			padX = 8
		}
		fontSize = 13.5
	}

	box := ui.Row(c.Key("c:"+rec.ID+":"+prop.ID)).
		Grow(1).MinWidth(0).MinHeight(minH).Padding(padY, padX).Gap(8).AlignItems(ui.Center)

	if focused && !editingInline {
		ringCol := pal.Accent
		rad := float32(4)
		insets := float32(0)
		if inTable {
			ringCol = be.primary
			rad = 6
			insets = 1
		}
		box.DrawOver(func(p *ui.Painter, r ui.Rect) {
			p.Stroke(rectInset(r, insets), ringCol, rad, 1.5)
		})
	}

	if inTable && st.tableCellHandles != nil {
		st.tableCellHandles[tableCellKey{recordID: rec.ID, propID: prop.ID}] = box
		if p := st.imeCompose; p.active() && p.recordID == rec.ID && p.propID == prop.ID && !editingInline {
			box.Children(func() { ui.Text(c, p.prefix+p.marked+p.suffix).FontSize(fontSize).TextColor(pal.Text).SingleLine() })
			return out
		}
	}
	val := rec.ValueFor(prop)

	if editingInline && !opts.ReadOnly {
		box.Children(func() {
			inH, inPadX, inRad := float32(26), float32(6), float32(4)
			inBg, inBorder := pal.Paper, pal.Accent
			if inTable {
				inH, inPadX, inRad = 32, 8, 6
				inBg, inBorder = be.headerBg, be.primary
			}
			in := chrome.TextInput(c.Key("in"), &st.EditText).Grow(1).MinWidth(0).Height(inH).Padding(4, inPadX).
				TextColor(pal.Text).Background(inBg).Radius(inRad).Border(1, inBorder).
				AutoFocus().Label(prop.Name)
			if st.EditFocusPending {
				in.Focus()
				if st.EditCaretEnd {
					n := ui.UTF16Len(st.EditText[:st.tableIME.start])
					in.SetTextSelection(n, n)
					st.EditCaretEnd = false
				}
				st.clearTableIME()
				st.EditFocusPending = false
			}
			switch {
			case in.Shortcut(0, ui.KeyEscape):
				st.CancelEdit()
				if inTable {
					st.gridInput.tableArea.Focus()
				}
			case in.Shortcut(ui.Shift, ui.KeyTab):
				st.CommitTextEdit(opts)
				out.tabDir = -1
			case in.Shortcut(0, ui.KeyTab):
				st.CommitTextEdit(opts)
				out.tabDir = 1
			case in.Submitted():
				st.CommitTextEdit(opts)
				if inTable && !st.Editing {
					st.gridInput.tableArea.Focus()
				}
			case st.EditWasFocused && !in.Focused():
				st.CommitTextEdit(opts)
			}
			st.EditWasFocused = in.Focused()
		})
		return out
	}

	readOnlyProp := opts.ReadOnly ||
		prop.Type == database.PropCreatedTime ||
		prop.Type == database.PropEditedTime ||
		prop.Type == database.PropUniqueID ||
		prop.Type == database.PropRollup ||
		prop.Type == database.PropFormula

	if !readOnlyProp && prop.Type != database.PropCheckbox {
		box.Cursor(ui.CursorPointer)
	}

	box.Children(func() {
		switch prop.Type {
		case database.PropCheckbox:
			checked := val.Kind == database.ValBool && val.Bool
			var cb ui.Element
			if inTable {
				cb = renderBeuiCheckbox(c, "chk", &checked, false, 18, 5, readOnlyProp, prop.Name, *be)
			} else {
				cb = ui.CheckboxBase(c.Key("chk"), &checked).Size(18, 18).Radius(8).Center().
					Disabled(readOnlyProp).Label(prop.Name)
				if !readOnlyProp {
					cb.Cursor(ui.CursorPointer)
				}
				cb.Draw(func(p *ui.Painter, r ui.Rect) {
					if checked {
						p.Fill(r, pal.Accent, 4)
						p.Icon(iconCheck, rectInset(r, 3), pal.AccentText)
					} else {
						p.Stroke(r, pal.BorderStrong, 4, 1.3)
					}
				})
			}
			if cb.Changed() && !readOnlyProp {
				st.setCellAndNotify(rec.ID, prop.ID, database.BoolValue(checked), opts)
			}

		case database.PropNumber:
			renderNumberCellSized(c, prop, val, leftAlign, fontSize, pal)

		case database.PropSelect:
			if !val.IsEmpty() {
				opt := findOption(prop, val.Text)
				if inTable {
					renderBeuiPill(c, val.Text, opt.Color, nil, pal)
				} else {
					renderTagPill(c, val.Text, opt.Color, false, pal)
				}
			}

		case database.PropStatus:
			if !val.IsEmpty() {
				opt := findOption(prop, val.Text)
				if inTable {
					renderBeuiPill(c, val.Text, opt.Color, nil, pal)
				} else {
					renderTagPill(c, val.Text, opt.Color, true, pal)
				}
			}

		case database.PropMultiSelect, database.PropPerson, database.PropFiles, database.PropRelation:
			if len(val.List) > 0 {
				renderTagListCellStyled(c, prop, relationDisplayLabels(st, prop, val.List), wrap, inTable, pal)
			}

		case database.PropDate, database.PropCreatedTime, database.PropEditedTime:
			if !val.IsEmpty() {
				text := database.FormatValue(prop, val)
				if inTable && prop.Type == database.PropDate && val.Kind == database.ValDate &&
					len(val.Date.Start) >= 10 && len(val.Date.End) >= 10 && val.Date.Start[:4] == val.Date.End[:4] && !val.Date.IncludeTime {
					text = val.Date.Start[:10] + " → " + val.Date.End[5:10]
				}
				dateSize := fontSize
				if inTable {
					dateSize = 12
				}
				el := ui.Text(c, text).FontSize(dateSize).TextColor(pal.TextMuted).MinWidth(0)
				if !wrap {
					el.SingleLine()
				}
			}

		case database.PropURL:
			if !val.IsEmpty() {
				u := val.Text
				el := ui.Text(c, u).FontSize(fontSize).TextColor(pal.Accent).MinWidth(0).Grow(1)
				if !wrap {
					el.SingleLine()
				}
				if !box.Hovered() && !focused {
					ui.Box(c.Key("open-url-space")).Size(22, 22).Shrink(0)
				} else {
					btn := ui.Box(c.Key("open-url")).Size(22, 22).Shrink(0).Radius(8).Center().Cursor(ui.CursorPointer).
						Role(ui.RoleButton).Label(i18n.T("打开链接")).Tooltip(u)
					if btn.Hovered() {
						btn.Background(pal.Surface)
					}
					btn.Children(func() { ui.Icon(c, iconExternal).FontSize(12).TextColor(pal.TextMuted) })
					if btn.Clicked() {
						if opts.OnOpenURL != nil {
							opts.OnOpenURL(u)
						}
						return
					}
				}
			}

		case database.PropUniqueID:
			if !val.IsEmpty() {
				rad := float32(5)
				padX := float32(6)
				if inTable {
					rad, padX = 999, 8
				}
				ui.Box(c).Padding(4, padX).Radius(rad).Background(pal.Surface).Children(func() {
					ui.Text(c, val.Text).FontSize(11.5).FontWeight(500).TextColor(pal.TextMuted).SingleLine()
				})
			}

		case database.PropFormula, database.PropRollup:
			if val.Kind == database.ValError {
				ui.Text(c, val.Error).FontSize(12).TextColor(pal.Danger).SingleLine()
			} else if val.Kind == database.ValStringList && len(val.List) > 0 {
				renderTagListCellStyled(c, prop, val.List, wrap, inTable, pal)
			} else if val.Kind == database.ValNumber && prop.Number != nil && (prop.Number.ShowAs == "bar" || prop.Number.ShowAs == "ring") {
				renderNumberCellSized(c, prop, val, leftAlign, fontSize, pal)
			} else if !val.IsEmpty() {
				txt := database.FormatValue(prop, val)
				el := ui.Text(c, txt).FontSize(fontSize).TextColor(pal.TextMuted).MinWidth(0)
				if !wrap {
					el.SingleLine()
				}
			}

		default: // PropText, PropEmail, PropPhone, PropTitle
			if !val.IsEmpty() {
				txt := database.FormatValue(prop, val)
				el := ui.Text(c, txt).FontSize(fontSize).TextColor(pal.Text).MinWidth(0)
				if inTable && prop.Type == database.PropTitle {
					el.FontWeight(500)
				}
				if !wrap {
					el.SingleLine()
				}
			}
		}
	})

	if box.Clicked() {
		out.clicked = true
		if !readOnlyProp && prop.Type != database.PropCheckbox {
			if isInlineTextProp(prop.Type) {
				initial := ""
				if prop.Type == database.PropNumber && val.Kind == database.ValNumber {
					initial = database.FormatValue(database.Property{Type: database.PropText}, val)
				} else if !val.IsEmpty() {
					initial = val.PlainString()
				}
				st.StartEditCell(rec.ID, prop.ID, initial)
			} else if isPopoverProp(prop.Type) {
				st.OpenCellPopover(rec, prop, opts.Now)
			}
		}
	}

	if popoverHere && !readOnlyProp && isPopoverProp(prop.Type) {
		cellPopover(c, box, st, rec, prop, opts, pal)
	}
	return out
}

func renderNumberCell(c *ui.Context, prop database.Property, val database.Value, leftAlign bool, pal Palette) {
	renderNumberCellSized(c, prop, val, leftAlign, 13, pal)
}

func renderNumberCellSized(c *ui.Context, prop database.Property, val database.Value, leftAlign bool, fontSize float32, pal Palette) {
	if val.IsEmpty() {
		return
	}
	txt := database.FormatValue(prop, val)
	cfg := prop.Number
	if cfg == nil || (cfg.ShowAs != "bar" && cfg.ShowAs != "ring") {
		if !leftAlign {
			ui.Spacer(c)
		}
		ui.Text(c, txt).FontSize(fontSize).TextColor(pal.Text).SingleLine()
		return
	}

	denom := cfg.DivideBy
	if denom <= 0 {
		denom = 100
		if strings.EqualFold(cfg.Format, "percent") {
			denom = 1
		}
	}
	ratio := float32(math.Min(1, math.Max(0, val.Number/denom)))
	barColor := pal.Accent
	if cfg.BarColor != "" && cfg.BarColor != "default" {
		barColor = StatusDotColor(pal.Dark, cfg.BarColor)
	}

	if cfg.ShowAs == "ring" {
		if cfg.ShowNumber || cfg.Format != "" {
			ui.Text(c, txt).FontSize(12.5).TextColor(pal.Text).SingleLine()
		}
		ring := ui.Box(c).Size(18, 18).Shrink(0)
		ring.Draw(func(p *ui.Painter, r ui.Rect) {
			cx, cy := r.X+r.W/2, r.Y+r.H/2
			rad := float32(6.5)
			track := (&ui.Path{}).Circle(cx, cy, rad)
			p.StrokePath(track, 2.4, pal.BorderStrong)
			if ratio > 0 {
				arc := (&ui.Path{}).Circle(cx, cy, rad).Trim(0, ratio).Cap(ui.RoundCap)
				p.Transform(ui.Rotation(-90), cx, cy, func() {
					p.StrokePath(arc, 2.4, barColor)
				})
			}
		})
		return
	}

	// Bar visualization.
	ui.Row(c).Grow(1).MinWidth(0).Gap(12).AlignItems(ui.Center).Children(func() {
		if cfg.ShowNumber || cfg.Format != "" {
			ui.Text(c, txt).FontSize(12.5).TextColor(pal.Text).SingleLine()
		}
		bar := ui.Box(c).Grow(1).MinWidth(36).Height(6).Radius(8)
		bar.Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, pal.Surface, 3)
			if ratio > 0 {
				fw := max(4, r.W*ratio)
				p.Fill(ui.Rect{X: r.X, Y: r.Y, W: min(r.W, fw), H: r.H}, barColor, 3)
			}
		})
	})
}

func relationDisplayLabels(st *State, prop database.Property, refs []string) []string {
	if prop.Type != database.PropRelation || len(refs) == 0 {
		return refs
	}
	isSelf := prop.Relation == nil || strings.TrimSpace(prop.Relation.TargetDB) == ""
	var recs []*database.Record
	if isSelf && st != nil && st.Store != nil {
		recs = st.Store.Records()
	}
	out := make([]string, len(refs))
	for i, ref := range refs {
		label := ref
		if recs != nil {
			if matched := database.MatchRelationRecord(recs, ref); matched != nil && matched.Title != "" {
				if matched.Icon != "" {
					label = matched.Icon + " " + matched.Title
				} else {
					label = matched.Title
				}
				out[i] = label
				continue
			}
		}
		trimmed := strings.TrimSpace(ref)
		if slash := strings.LastIndex(trimmed, "/"); slash >= 0 && slash+1 < len(trimmed) {
			trimmed = trimmed[slash+1:]
		}
		trimmed = strings.TrimSuffix(trimmed, ".md")
		if trimmed != "" {
			label = trimmed
		}
		out[i] = label
	}
	return out
}

func renderTagPill(c *ui.Context, name, colorName string, withDot bool, pal Palette) {
	renderStyledPill(c, name, colorName, withDot, nil, pal)
}

func renderStyledPill(c *ui.Context, name, colorName string, withDot bool, pillIcon *ui.SVG, pal Palette) {
	bg, fg := TagColors(pal.Dark, colorName)
	pill := ui.Row(c).Padding(4, 12).Radius(8).Background(bg).Gap(8).AlignItems(ui.Center).Shrink(0)
	pill.Children(func() {
		if pillIcon != nil {
			ui.Icon(c, pillIcon).FontSize(11).TextColor(pal.TextMuted)
		} else if withDot {
			dot := StatusDotColor(pal.Dark, colorName)
			ui.Box(c).Size(6, 6).Radius(8).Background(dot).Shrink(0)
		}
		ui.Text(c, name).FontSize(12).FontWeight(500).TextColor(fg).SingleLine()
	})
}

func renderTagListCell(c *ui.Context, prop database.Property, items []string, wrap bool, pal Palette) {
	renderTagListCellStyled(c, prop, items, wrap, false, pal)
}

func renderTagListCellStyled(c *ui.Context, prop database.Property, items []string, wrap, beuiPill bool, pal Palette) {
	maxShow := len(items)
	if !wrap && maxShow > 3 {
		maxShow = 3
	}
	row := ui.Row(c).Gap(8).AlignItems(ui.Center).MinWidth(0)
	if wrap {
		row.Wrap()
	} else {
		row.Grow(1).Clip()
	}
	var pillIcon *ui.SVG
	if prop.Type == database.PropRelation {
		pillIcon = iconPropRelation
	}
	row.Children(func() {
		for i := 0; i < maxShow; i++ {
			item := items[i]
			color := "default"
			if prop.Type == database.PropMultiSelect {
				color = findOption(prop, item).Color
			}
			if beuiPill {
				renderBeuiPill(c, item, color, pillIcon, pal)
			} else {
				renderStyledPill(c, item, color, false, pillIcon, pal)
			}
		}
		if len(items) > maxShow {
			rad := float32(5)
			if beuiPill {
				rad = 999
			}
			ui.Box(c).Padding(4, 12).Radius(rad).Background(pal.Surface).Shrink(0).Children(func() {
				ui.Text(c, fmt.Sprintf("+%d", len(items)-maxShow)).FontSize(11.5).TextColor(pal.TextMuted).SingleLine()
			})
		}
	})
}

func findOption(prop database.Property, val string) database.SelectOption {
	for _, opt := range prop.Options {
		if opt.ID == val || strings.EqualFold(opt.Name, val) {
			return opt
		}
	}
	return database.SelectOption{Name: val, Color: "default"}
}
