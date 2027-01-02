// Package mermaid parses and lays out a core subset of Mermaid diagrams
// (flowchart/graph, sequenceDiagram, stateDiagram/stateDiagram-v2, timeline,
// erDiagram, sankey, pie, quadrantChart, xychart, gitGraph, mindmap, gantt,
// classDiagram, journey, C4, radar, kanban, and packet)
// and ECharts options into pure vector primitives without any UI toolkit dependency.
package mermaid

import (
	"errors"
	"fmt"
	"strings"
)

// ErrUnsupportedDiagram is returned when ParseAndLayout encounters a diagram
// keyword that the native Mermaid renderer does not support yet.
var ErrUnsupportedDiagram = errors.New("unsupported diagram")

// MeasureFunc measures the rendered width and height (in DIPs) of text at the
// given font size and weight.
type MeasureFunc func(text string, size float32, bold bool) (w, h float32)

// Role identifies the semantic purpose of a primitive so callers can apply
// light/dark theme tokens consistently.
type Role uint8

const (
	RoleNode Role = iota
	RoleSubgraph
	RoleActor
	RoleNote
	RoleFragment
	RoleActivation
	RoleEdgeLabel
	RoleEdge
	// RoleChartBack and RoleChart are chart marks drawn in their exact Fill
	// and Stroke colors: the background first, then the data.
	RoleChartBack
	RoleChart
	// RoleTask is a Gantt bar, its Tone one of the Tone constants;
	// RoleSection a section's band, Tone 0 or 1 alternating.
	RoleTask
	RoleSection
	// RoleGrid is an axis or grid line, drawn thin in the caption color.
	RoleGrid
)

// Tones of a Gantt task.
const (
	ToneNormal uint8 = iota
	ToneDone
	ToneActive
	ToneCrit
	ToneMilestone
)

// ShapeKind identifies a vector node/container shape.
type ShapeKind uint8

const (
	ShapeRect ShapeKind = iota
	ShapeRound
	ShapeStadium
	ShapeSubroutine
	ShapeCylinder
	ShapeCircle
	ShapeDiamond
	ShapeHexagon
	ShapeParallelogram
	ShapeActor
	ShapePentagon
	// ShapePolygon fills Points, as pie slices and chart areas are drawn.
	ShapePolygon
	ShapeStartState
	ShapeEndState
	ShapeBar
	ShapeEntity
)

// EdgeKind selects solid, dashed, or thick stroke styling.
type EdgeKind uint8

const (
	EdgeSolid EdgeKind = iota
	EdgeDashed
	EdgeThick
)

// MarkerKind selects endpoint markers for paths.
type MarkerKind uint8

const (
	MarkerNone MarkerKind = iota
	MarkerArrow
	MarkerOpenArrow
	MarkerCircle
	MarkerCross
	MarkerEROne
	MarkerERZeroOne
	MarkerEROneMany
	MarkerERZeroMany
)

// ShapeOp describes a vector shape in diagram coordinates.
type ShapeOp struct {
	Kind   ShapeKind
	Role   Role
	X      float32
	Y      float32
	W      float32
	H      float32
	Radius float32
	Dashed bool
	Fill   [4]uint8 // Optional RGBA tint (Fill[3] > 0); zero uses theme role colors.
	// Stroke is a chart mark's outline; zero draws none.
	Stroke   [4]uint8
	Tone     uint8
	Points   [][2]float32
	DividerY float32 // Divider offset for a titled state box.
}

// PathOp describes an open polyline or smooth curve with optional endpoints.
type PathOp struct {
	Points      [][2]float32
	Smooth      bool
	Style       EdgeKind
	StartMarker MarkerKind
	EndMarker   MarkerKind
	Role        Role
	// From and To are the shapes a flowchart edge connects, as 1-based
	// indices into Diagram.Shapes; 0 means unknown.
	From, To int
	// Color and Width, when Color[3] > 0, draw a chart line exactly.
	Color [4]uint8
	Width float32
}

// LabelOp describes a positioned multi-line or single-line text label.
type LabelOp struct {
	Text  string
	X     float32
	Y     float32
	W     float32
	H     float32
	Size  float32
	Bold  bool
	Align int // 0 center, -1 left, 1 right
	Role  Role
	Pill  bool
	// Ink is the color of a flowchart label; zero leaves it to the role.
	Ink Ink
	// Shape and Path are 1-based indices of the shape or edge a flowchart
	// label belongs to; 0 means none.
	Shape, Path int
	// Badge marks a key of an ER attribute. The box behind it is in Ops.
	Badge bool
	// Color, when Color[3] > 0, is the label's exact color.
	Color [4]uint8
}

// LabelWeight keeps the strokes of small node and axis labels separated.
// Larger titles can use the semibold face.
func LabelWeight(size float32, bold bool) int {
	if bold && size >= 14 {
		return 600
	}
	return 400
}

// Diagram holds the measured size and drawing primitives of a parsed diagram.
type Diagram struct {
	Kind   string // "flowchart", "sequence", "state", "timeline", "er", "sankey", "pie", "quadrant", "xychart", "gitgraph", "mindmap", "gantt", "class", "journey", "c4", "radar", "kanban", "packet" or "chart"
	W      float32
	H      float32
	Shapes []ShapeOp
	Paths  []PathOp
	Labels []LabelOp
	// Ops is the finished drawing of a flowchart or ER diagram, in painting
	// order and without its labels. It is empty for the other kinds.
	Ops []DrawOp
}

// ParseAndLayout parses Mermaid source and computes vector coordinates using measure.
func ParseAndLayout(src string, measure MeasureFunc) (Diagram, error) {
	if measure == nil {
		measure = defaultMeasure
	}
	body, fmTitle, baseLine := stripFrontmatterAndDirectivesWithOffset(src)
	cleanLines, lineNos := cleanDiagramLinesWithNumbers(body, baseLine)
	if len(cleanLines) == 0 {
		return Diagram{}, errors.New("empty diagram")
	}
	head := cleanLines[0]
	fields := strings.Fields(head)
	if len(fields) == 0 {
		return Diagram{}, errors.New("empty diagram")
	}
	kw := strings.ToLower(fields[0])
	switch kw {
	case "timeline":
		return layoutTimeline(cleanLines, fmTitle, measure)
	case "erdiagram":
		return layoutERDiagram(cleanLines, fmTitle, measure)
	case "sankey", "sankey-beta":
		return layoutSankey(cleanLines, lineNos, fmTitle, measure)
	case "pie":
		return layoutMermaidPie(splitStatementLines(cleanLines), measure)
	case "quadrantchart":
		return layoutQuadrant(cleanLines, lineNos, fmTitle, measure)
	case "xychart", "xychart-beta":
		return layoutXYChart(cleanLines, lineNos, fmTitle, measure)
	case "gitgraph", "gitgraph:":
		return layoutGitGraph(cleanLines, lineNos, fmTitle, extractGitMainBranch(src), measure)
	case "mindmap":
		return layoutMindmap(body, baseLine, fmTitle, measure)
	case "gantt":
		return layoutGantt(splitStatementLines(cleanLines), measure)
	case "classdiagram", "classdiagram-v2":
		return layoutClassDiagram(cleanLines, lineNos, fmTitle, measure)
	case "journey":
		return layoutJourney(cleanLines, lineNos, fmTitle, measure)
	case "c4context", "c4container", "c4component", "c4dynamic", "c4deployment":
		return layoutC4(cleanLines, lineNos, fmTitle, measure)
	case "radar", "radar-beta", "radar:", "radar-beta:":
		return layoutRadar(cleanLines, lineNos, fmTitle, measure)
	case "kanban":
		return layoutKanban(body, baseLine, fmTitle, measure)
	case "packet", "packet-beta":
		cfg, err := extractPacketConfig(src)
		if err != nil {
			return Diagram{}, err
		}
		return layoutPacket(cleanLines, lineNos, fmTitle, cfg, measure)
	}
	lines := splitStatementLines(cleanLines)
	switch kw {
	case "flowchart", "graph":
		return layoutFlowchart(lines, measure)
	case "sequencediagram":
		return layoutSequence(lines, measure)
	case "statediagram-v2", "statediagram":
		return layoutStateDiagram(lines, measure)
	default:
		return Diagram{}, fmt.Errorf("%w %q", ErrUnsupportedDiagram, fields[0])
	}
}

func defaultMeasure(text string, size float32, _ bool) (float32, float32) {
	lines := strings.Split(text, "\n")
	maxW := float32(0)
	for _, ln := range lines {
		w := float32(0)
		for _, r := range ln {
			if r >= 0x1100 {
				w += size
			} else {
				w += size * 0.56
			}
		}
		maxW = max(maxW, w)
	}
	return maxW, float32(len(lines)) * size * 1.35
}

func preprocessLines(src string) []string {
	body, _ := stripFrontmatterAndDirectives(src)
	return splitStatementLines(cleanDiagramLines(body))
}

func stripFrontmatterAndDirectives(src string) (body string, fmTitle string) {
	body, fmTitle, _ = stripFrontmatterAndDirectivesWithOffset(src)
	return body, fmTitle
}

// stripFrontmatterAndDirectivesWithOffset strips optional leading YAML
// frontmatter and %%{init:...}%% blocks while preserving newline counts so
// caller line numbers stay aligned with the original source.
func stripFrontmatterAndDirectivesWithOffset(src string) (body string, fmTitle string, baseLine int) {
	baseLine = 1
	src = strings.ReplaceAll(src, "\r\n", "\n")
	src = strings.ReplaceAll(src, "\r", "\n")
	if trimmed := strings.TrimLeft(src, " \t\n"); strings.HasPrefix(trimmed, "---\n") {
		leadN := len(src) - len(trimmed)
		rest := trimmed[4:]
		if end := strings.Index(rest, "\n---"); end >= 0 {
			after := rest[end+4:]
			if after == "" || after[0] == '\n' {
				fmTitle = extractFrontmatterTitle(rest[:end])
				consumed := leadN + 4 + end + 4
				if strings.HasPrefix(after, "\n") {
					consumed++
				}
				baseLine += strings.Count(src[:consumed], "\n")
				src = strings.TrimPrefix(after, "\n")
			}
		}
	}
	for {
		start := strings.Index(src, "%%{")
		if start < 0 {
			break
		}
		end := strings.Index(src[start+3:], "}%%")
		if end < 0 {
			break
		}
		removed := src[start : start+3+end+3]
		// Preserve newline count inside multi-line directives so later line numbers stay exact.
		newlines := strings.Repeat("\n", strings.Count(removed, "\n"))
		src = src[:start] + newlines + src[start+3+end+3:]
	}
	return src, fmTitle, baseLine
}

func extractFrontmatterTitle(fm string) string {
	for _, ln := range strings.Split(fm, "\n") {
		t := strings.TrimSpace(ln)
		if len(t) < len("title:") {
			continue
		}
		if strings.EqualFold(t[:len("title:")], "title:") {
			val := strings.TrimSpace(t[len("title:"):])
			if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
				val = val[1 : len(val)-1]
			}
			return strings.TrimSpace(val)
		}
	}
	return ""
}

func cleanDiagramLines(src string) []string {
	lines, _ := cleanDiagramLinesWithNumbers(src, 1)
	return lines
}

func cleanDiagramLinesWithNumbers(src string, baseLine int) ([]string, []int) {
	rawLines := strings.Split(src, "\n")
	var out []string
	var lineNos []int
	for i := 0; i < len(rawLines); i++ {
		startLine := baseLine + i
		// Strip trailing %% comments when not inside quotes.
		clean := strings.TrimSpace(stripLineComment(rawLines[i]))
		if clean == "" {
			continue
		}
		if needsLineContinuation(clean) {
			joined := clean
			foundClose := false
			for j := i + 1; j < len(rawLines); j++ {
				part := strings.TrimSpace(rawLines[j])
				joined += "\n" + part
				if !needsLineContinuation(joined) {
					joined = strings.TrimSpace(stripLineComment(joined))
					i = j
					foundClose = true
					break
				}
			}
			if foundClose {
				clean = joined
			}
		}
		if clean != "" {
			out = append(out, clean)
			lineNos = append(lineNos, startLine)
		}
	}
	return out, lineNos
}

func needsLineContinuation(s string) bool {
	inQuote := false
	inMath := false
	for i := 0; i < len(s); {
		c := s[i]
		if inQuote {
			if c == '\\' && i+1 < len(s) {
				i += 2
				continue
			}
			if c == '"' {
				inQuote = false
			}
			i++
			continue
		}
		if inMath {
			if c == '\\' && i+1 < len(s) {
				i += 2
				continue
			}
			if c == '$' && i+1 < len(s) && s[i+1] == '$' {
				inMath = false
				i += 2
				continue
			}
			i++
			continue
		}
		if c == '"' {
			inQuote = true
			i++
			continue
		}
		if c == '$' && i+1 < len(s) && s[i+1] == '$' {
			if i+2 < len(s) && s[i+2] == '$' {
				for i < len(s) && s[i] == '$' {
					i++
				}
				continue
			}
			inMath = true
			i += 2
			continue
		}
		i++
	}
	return inQuote || inMath
}

func splitStatementLines(cleanLines []string) []string {
	var out []string
	for _, clean := range cleanLines {
		// Split semicolon-separated statements when outside quotes.
		for _, part := range splitSemicolons(clean) {
			p := strings.TrimSpace(part)
			if p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

func stripLineComment(s string) string {
	inQuote := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inQuote != 0 {
			if c == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if c == inQuote {
				inQuote = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			inQuote = c
			continue
		}
		if c == '%' && i+1 < len(s) && s[i+1] == '%' {
			return s[:i]
		}
	}
	return s
}

func splitSemicolons(s string) []string {
	var parts []string
	inQuote := byte(0)
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inQuote != 0 {
			if c == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if c == inQuote {
				inQuote = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			inQuote = c
			continue
		}
		if c == '$' {
			if end := mathSpanEndAt(s, i); end > i {
				i = end - 1
				continue
			}
		}
		switch c {
		case '[', '(', '{':
			depth++
		case ']', ')', '}':
			if depth > 0 {
				depth--
			}
		case ';':
			if depth == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, s[start:])
	return parts
}

func normalizeLabel(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = s[1 : len(s)-1]
	}
	spans := ScanMathSpans(s)
	if len(spans) == 0 {
		return replaceLabelBreaks(s)
	}
	var b strings.Builder
	b.Grow(len(s))
	pos := 0
	for _, sp := range spans {
		if sp.Start > pos {
			b.WriteString(replaceLabelBreaks(s[pos:sp.Start]))
		}
		b.WriteString(s[sp.Start:sp.End])
		pos = sp.End
	}
	if pos < len(s) {
		b.WriteString(replaceLabelBreaks(s[pos:]))
	}
	return b.String()
}

func replaceLabelBreaks(s string) string {
	for _, br := range []string{"<br/>", "<br />", "<br>", "<BR/>", "<BR>", `\n`} {
		s = strings.ReplaceAll(s, br, "\n")
	}
	return s
}
