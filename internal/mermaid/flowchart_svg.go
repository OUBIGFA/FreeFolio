package mermaid

import (
	"fmt"
	"strings"
)

// TonePalette is one flowchart/chart tone as CSS colors.
type TonePalette struct{ Fill, Line, Text, Solid string }

// ink resolves a flowchart color. A palette without flowchart colors falls back
// to the ones every diagram has.
func (pal Palette) ink(i Ink) string {
	or := func(c, fallback string) string {
		if c == "" {
			return fallback
		}
		return c
	}
	var tone TonePalette
	if i.Tone > 0 && len(pal.Tones) > 0 {
		tone = pal.Tones[(int(i.Tone)-1)%len(pal.Tones)]
	}
	switch i.Kind {
	case InkPaper:
		return pal.Paper
	case InkText:
		return pal.Text
	case InkMuted:
		return pal.Caption
	case InkEdge:
		return or(pal.Edge, pal.Caption)
	case InkCard:
		return or(pal.Card, pal.NodeFill)
	case InkCardLine:
		return or(pal.CardLine, pal.NodeBorder)
	case InkToneFill:
		return or(tone.Fill, pal.ContainerFill)
	case InkToneLine:
		return or(tone.Line, pal.NodeBorder)
	case InkToneText:
		return or(tone.Text, pal.Caption)
	case InkToneSolid:
		return or(tone.Solid, or(tone.Text, pal.Caption))
	case InkOnSolid:
		return "#FFFFFF"
	}
	return "none"
}

// LabelColor is the CSS color of a label.
func (pal Palette) LabelColor(l LabelOp) string {
	switch {
	case l.Ink.Kind != InkNone:
		return pal.ink(l.Ink)
	case l.Role == RoleSubgraph || l.Role == RoleFragment:
		return pal.Caption
	}
	return pal.Text
}

func writeFlowchart(b *strings.Builder, ops []DrawOp, pal Palette) {
	for _, op := range ops {
		if op.Repeat {
			continue
		}
		paint := fmt.Sprintf(`fill="%s"`, pal.ink(op.Fill))
		if op.Alpha > 0 && op.Alpha < 1 && op.Fill.Kind != InkNone {
			paint += fmt.Sprintf(` fill-opacity="%.3f"`, op.Alpha)
		}
		if op.Width > 0 {
			paint += fmt.Sprintf(` stroke="%s" stroke-width="%.2f"`, pal.ink(op.Stroke), op.Width)
			if op.Alpha > 0 && op.Alpha < 1 && op.Stroke.Kind != InkNone {
				paint += fmt.Sprintf(` stroke-opacity="%.3f"`, op.Alpha)
			}
			if op.Dash {
				paint += ` stroke-dasharray="4 3"`
			}
		}
		if op.Verbs == nil {
			fmt.Fprintf(b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" rx="%.2f" %s/>`, op.X, op.Y, op.W, op.H, op.Radius, paint)
			continue
		}
		b.WriteString(`<path d="`)
		for _, v := range op.Verbs {
			b.WriteByte(v.Op)
			points := 1
			switch v.Op {
			case 'C':
				points = 3
			case 'Z':
				points = 0
			}
			for i, p := range v.P[:points] {
				if i > 0 {
					b.WriteByte(' ')
				}
				fmt.Fprintf(b, "%.2f %.2f", p[0], p[1])
			}
		}
		fmt.Fprintf(b, `" %s stroke-linejoin="round"/>`, paint)
	}
}
