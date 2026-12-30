package mermaid

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

type mmShape uint8

const (
	mmShapeDefault mmShape = iota
	mmShapeSquare
	mmShapeRounded
	mmShapeCircle
	mmShapeHexagon
	mmShapeCloud
	mmShapeBang
)

type mmNode struct {
	label    string
	shape    mmShape
	depth    int
	indent   int
	tone     uint8
	dir      int // +1 right, -1 left, 0 root
	children []*mmNode

	x, y   float32
	w, h   float32
	textW  float32
	textH  float32
	subH   float32
	lineNo int
}

const (
	mmPadX      float32 = 28
	mmPadY      float32 = 24
	mmGapX      float32 = 34
	mmRootGapX  float32 = 42
	mmGapY      float32 = 12
	mmBranchGap float32 = 22
	mmTitleSize float32 = 15
	mmRootSize  float32 = 14.5
	mmL1Size    float32 = 13
	mmLeafSize  float32 = 12
	mmMaxTextW  float32 = 196
)

func layoutMindmap(rawBody string, baseLine int, fmTitle string, measure MeasureFunc) (Diagram, error) {
	rawLines := strings.Split(rawBody, "\n")

	type indLine struct {
		indent int
		text   string
		lineNo int
	}
	var lines []indLine
	headerSeen := false
	for i, raw := range rawLines {
		lineNo := baseLine + i
		noComment := stripLineComment(raw)
		trimmed := strings.TrimSpace(noComment)
		if trimmed == "" {
			continue
		}
		if !headerSeen {
			headerSeen = true
			continue // skip "mindmap" header line
		}
		indent := countLeadingIndent(noComment)
		lines = append(lines, indLine{indent: indent, text: trimmed, lineNo: lineNo})
	}

	if len(lines) == 0 {
		return Diagram{}, errors.New("mindmap diagram has no nodes")
	}

	var root *mmNode
	var stack []*mmNode

	for _, ln := range lines {
		// Ignore Mermaid mindmap decorative metadata lines attached to the previous node.
		lower := strings.ToLower(ln.text)
		if strings.HasPrefix(lower, "::icon(") || strings.HasPrefix(lower, ":::") ||
			strings.HasPrefix(lower, "acctitle") || strings.HasPrefix(lower, "accdescr") {
			continue
		}

		label, shape := parseMindmapNodeText(ln.text)
		if label == "" {
			continue
		}

		if root == nil {
			root = &mmNode{label: label, shape: shape, depth: 0, indent: ln.indent, lineNo: ln.lineNo}
			stack = []*mmNode{root}
			continue
		}

		if ln.indent <= root.indent {
			return Diagram{}, fmt.Errorf("line %d: mindmap can only have one root node", ln.lineNo)
		}

		for len(stack) > 1 && stack[len(stack)-1].indent >= ln.indent {
			stack = stack[:len(stack)-1]
		}
		parent := stack[len(stack)-1]
		nd := &mmNode{
			label:  label,
			shape:  shape,
			depth:  parent.depth + 1,
			indent: ln.indent,
			lineNo: ln.lineNo,
		}
		parent.children = append(parent.children, nd)
		stack = append(stack, nd)
	}

	if root == nil {
		return Diagram{}, errors.New("mindmap diagram has no root node")
	}

	// Assign chromatic branch tones to each top-level child.
	for i, ch := range root.children {
		ch.tone = chartToneAt(i)
	}

	// Measure node labels with automatic line wrapping so long nodes stay compact.
	var measureSubtree func(n *mmNode)
	measureSubtree = func(n *mmNode) {
		size := mmLeafSize
		bold := false
		maxW := mmMaxTextW
		var minW, minH, padX, padY float32 = 60, 28, 22, 12
		switch n.depth {
		case 0:
			size, bold, maxW = mmRootSize, true, 220
			minW, minH, padX, padY = 110, 40, 36, 18
		case 1:
			size, bold, maxW = mmL1Size, true, 200
			minW, minH, padX, padY = 76, 32, 28, 14
		}
		wrapW, balance := mindmapWrapWidth(n.shape, maxW, padX)
		n.label, n.textW, n.textH = wrapMindmapText(n.label, size, bold, wrapW, maxW, balance, measure)

		if n.depth <= 1 || n.shape != mmShapeDefault {
			n.w, n.h = mindmapShapeSize(n.shape, n.textW, n.textH, minW, minH, padX, padY)
		} else {
			n.w = max(float32(36), n.textW+12)
			n.h = max(float32(24), n.textH+8)
		}

		if len(n.children) == 0 {
			n.subH = n.h
			return
		}
		var sum float32
		for _, ch := range n.children {
			measureSubtree(ch)
			sum += ch.subH
		}
		sum += mmGapY * float32(len(n.children)-1)
		n.subH = max(n.h, sum)
	}
	measureSubtree(root)

	// Partition top-level branches: bilateral balanced when >= 3 branches, right-only when <= 2.
	var rightBranches, leftBranches []*mmNode
	if len(root.children) >= 3 {
		// Choose a contiguous split kRight in [1, n-1] that best balances total vertical height
		// while preserving natural top-to-bottom reading order on both sides.
		bestK := (len(root.children) + 1) / 2
		bestDiff := float32(1e9)
		for k := 1; k < len(root.children); k++ {
			rh := mindmapStackHeight(root.children[:k])
			lh := mindmapStackHeight(root.children[k:])
			if diff := abs32(rh - lh); diff < bestDiff {
				bestDiff = diff
				bestK = k
			}
		}
		rightBranches = root.children[:bestK]
		leftBranches = root.children[bestK:]
	} else {
		rightBranches = root.children
	}

	var placeSubtree func(n *mmNode, xAnchor, yTop float32, dir int, tone uint8)
	placeSubtree = func(n *mmNode, xAnchor, yTop float32, dir int, tone uint8) {
		n.dir = dir
		n.tone = tone
		if dir > 0 {
			n.x = xAnchor
		} else {
			n.x = xAnchor - n.w
		}
		n.y = yTop + (n.subH-n.h)/2
		if len(n.children) == 0 {
			return
		}
		var kidsH float32
		for _, ch := range n.children {
			kidsH += ch.subH
		}
		kidsH += mmGapY * float32(len(n.children)-1)
		curY := yTop + (n.subH-kidsH)/2
		nextX := n.x + n.w + mmGapX
		if dir < 0 {
			nextX = n.x - mmGapX
		}
		for _, ch := range n.children {
			placeSubtree(ch, nextX, curY, dir, tone)
			curY += ch.subH + mmGapY
		}
	}

	rightH := mindmapStackHeight(rightBranches)
	leftH := mindmapStackHeight(leftBranches)
	bodyH := max(root.h, max(rightH, leftH))

	root.x = 0
	root.y = (bodyH - root.h) / 2

	ry := (bodyH - rightH) / 2
	for _, br := range rightBranches {
		placeSubtree(br, root.x+root.w+mmRootGapX, ry, 1, br.tone)
		ry += br.subH + mmBranchGap
	}
	ly := (bodyH - leftH) / 2
	for _, br := range leftBranches {
		placeSubtree(br, root.x-mmRootGapX, ly, -1, br.tone)
		ly += br.subH + mmBranchGap
	}

	// Compute tight bounding box and shift into positive coordinates.
	minX, maxX := root.x, root.x+root.w
	minY, maxY := root.y, root.y+root.h
	var walkBounds func(n *mmNode)
	walkBounds = func(n *mmNode) {
		minX = min(minX, n.x)
		maxX = max(maxX, n.x+n.w)
		minY = min(minY, n.y)
		maxY = max(maxY, n.y+n.h)
		for _, ch := range n.children {
			walkBounds(ch)
		}
	}
	walkBounds(root)

	title := strings.TrimSpace(fmTitle)
	var titleW, titleH float32
	topOffset := mmPadY
	if title != "" {
		titleW, titleH = measure(title, mmTitleSize, true)
		topOffset += titleH + 16
	}

	contentW := maxX - minX
	totalW := max(contentW+2*mmPadX, titleW+2*mmPadX)
	totalH := (maxY - minY) + topOffset + mmPadY

	shiftX := (totalW-contentW)/2 - minX
	shiftY := topOffset - minY
	var shiftSubtree func(n *mmNode)
	shiftSubtree = func(n *mmNode) {
		n.x += shiftX
		n.y += shiftY
		for _, ch := range n.children {
			shiftSubtree(ch)
		}
	}
	shiftSubtree(root)

	d := Diagram{
		Kind: "mindmap",
		W:    totalW,
		H:    totalH,
	}

	if title != "" {
		d.Labels = append(d.Labels, LabelOp{
			Text:  title,
			X:     mmPadX,
			Y:     mmPadY,
			W:     totalW - 2*mmPadX,
			H:     titleH,
			Size:  mmTitleSize,
			Bold:  true,
			Align: 0,
			Ink:   Ink{Kind: InkText},
		})
	}

	// 1. Branch curves and leaf underlines.
	var drawLinks func(n *mmNode)
	drawLinks = func(n *mmNode) {
		isUnderline := n.depth >= 2 && n.shape == mmShapeDefault
		if isUnderline {
			d.Ops = append(d.Ops, DrawOp{
				Verbs:  lineVerbs(n.x, n.y+n.h, n.x+n.w, n.y+n.h),
				Stroke: Ink{Kind: InkToneLine, Tone: n.tone},
				Width:  1.4,
			})
		}
		for _, ch := range n.children {
			chUnderline := ch.depth >= 2 && ch.shape == mmShapeDefault
			x0, x1 := n.x+n.w, ch.x
			if ch.dir < 0 {
				x0, x1 = n.x, ch.x+ch.w
			}
			y0 := n.y + n.h/2
			if isUnderline {
				y0 = n.y + n.h
			}
			y1 := ch.y + ch.h/2
			if chUnderline {
				y1 = ch.y + ch.h
			}
			cx := (x0 + x1) / 2
			sw := float32(1.5)
			if n.depth == 0 {
				sw = 2.2
			}
			d.Ops = append(d.Ops, DrawOp{
				Verbs: []PathVerb{
					{Op: 'M', P: [3][2]float32{{x0, y0}}},
					{Op: 'C', P: [3][2]float32{{cx, y0}, {cx, y1}, {x1, y1}}},
				},
				Stroke: Ink{Kind: InkToneSolid, Tone: ch.tone},
				Width:  sw,
				Alpha:  0.74,
			})
			drawLinks(ch)
		}
	}
	drawLinks(root)

	// 2. Node shapes and labels.
	var drawNodes func(n *mmNode)
	drawNodes = func(n *mmNode) {
		switch {
		case n.depth == 0:
			appendMindmapShape(&d, n, Ink{Kind: InkToneSolid, Tone: toneBlue}, Ink{Kind: InkNone}, 0)
			d.Labels = append(d.Labels, LabelOp{
				Text:  n.label,
				X:     n.x,
				Y:     n.y + (n.h-n.textH)/2,
				W:     n.w,
				H:     n.textH,
				Size:  mmRootSize,
				Bold:  true,
				Align: 0,
				Ink:   Ink{Kind: InkOnSolid},
			})
		case n.depth == 1:
			appendMindmapShape(&d, n, Ink{Kind: InkToneFill, Tone: n.tone}, Ink{Kind: InkToneLine, Tone: n.tone}, 1.3)
			d.Labels = append(d.Labels, LabelOp{
				Text:  n.label,
				X:     n.x,
				Y:     n.y + (n.h-n.textH)/2,
				W:     n.w,
				H:     n.textH,
				Size:  mmL1Size,
				Bold:  true,
				Align: 0,
				Ink:   Ink{Kind: InkToneText, Tone: n.tone},
			})
		case n.shape != mmShapeDefault:
			appendMindmapShape(&d, n, Ink{Kind: InkToneFill, Tone: n.tone}, Ink{Kind: InkToneLine, Tone: n.tone}, 1.2)
			d.Labels = append(d.Labels, LabelOp{
				Text:  n.label,
				X:     n.x,
				Y:     n.y + (n.h-n.textH)/2,
				W:     n.w,
				H:     n.textH,
				Size:  mmLeafSize,
				Bold:  false,
				Align: 0,
				Ink:   Ink{Kind: InkToneText, Tone: n.tone},
			})
		default:
			d.Labels = append(d.Labels, LabelOp{
				Text:  n.label,
				X:     n.x,
				Y:     n.y + (n.h-n.textH)/2 - 1,
				W:     n.w,
				H:     n.textH,
				Size:  mmLeafSize,
				Bold:  false,
				Align: 0,
				Ink:   Ink{Kind: InkText},
			})
		}
		for _, ch := range n.children {
			drawNodes(ch)
		}
	}
	drawNodes(root)

	return d, nil
}

func appendMindmapShape(d *Diagram, n *mmNode, fill, stroke Ink, width float32) {
	switch n.shape {
	case mmShapeHexagon:
		dx := min(float32(10), n.w*0.18)
		verbs := []PathVerb{
			{Op: 'M', P: [3][2]float32{{n.x + dx, n.y}}},
			{Op: 'L', P: [3][2]float32{{n.x + n.w - dx, n.y}}},
			{Op: 'L', P: [3][2]float32{{n.x + n.w, n.y + n.h/2}}},
			{Op: 'L', P: [3][2]float32{{n.x + n.w - dx, n.y + n.h}}},
			{Op: 'L', P: [3][2]float32{{n.x + dx, n.y + n.h}}},
			{Op: 'L', P: [3][2]float32{{n.x, n.y + n.h/2}}},
			{Op: 'Z'},
		}
		d.Ops = append(d.Ops, DrawOp{Verbs: verbs, Fill: fill, Stroke: stroke, Width: width})
	case mmShapeSquare:
		d.Ops = append(d.Ops, DrawOp{X: n.x, Y: n.y, W: n.w, H: n.h, Radius: 4, Fill: fill, Stroke: stroke, Width: width})
	case mmShapeCircle:
		d.Ops = append(d.Ops, DrawOp{Verbs: ellipseVerbs(n.x+n.w/2, n.y+n.h/2, n.w/2, n.h/2), Fill: fill, Stroke: stroke, Width: width})
	case mmShapeCloud:
		d.Ops = append(d.Ops, DrawOp{Verbs: mindmapScallopVerbs(n.x, n.y, n.w, n.h, true), Fill: fill, Stroke: stroke, Width: width})
	case mmShapeBang:
		d.Ops = append(d.Ops, DrawOp{Verbs: mindmapScallopVerbs(n.x, n.y, n.w, n.h, false), Fill: fill, Stroke: stroke, Width: width})
	case mmShapeRounded:
		d.Ops = append(d.Ops, DrawOp{X: n.x, Y: n.y, W: n.w, H: n.h, Radius: min(12, n.h/2), Fill: fill, Stroke: stroke, Width: width})
	default:
		rad := float32(9)
		if n.depth == 0 {
			rad = n.h / 2
		}
		d.Ops = append(d.Ops, DrawOp{X: n.x, Y: n.y, W: n.w, H: n.h, Radius: rad, Fill: fill, Stroke: stroke, Width: width})
	}
}

func ellipseVerbs(cx, cy, rx, ry float32) []PathVerb {
	const k float32 = 0.55228475
	kx, ky := rx*k, ry*k
	return []PathVerb{
		{Op: 'M', P: [3][2]float32{{cx + rx, cy}}},
		{Op: 'C', P: [3][2]float32{{cx + rx, cy + ky}, {cx + kx, cy + ry}, {cx, cy + ry}}},
		{Op: 'C', P: [3][2]float32{{cx - kx, cy + ry}, {cx - rx, cy + ky}, {cx - rx, cy}}},
		{Op: 'C', P: [3][2]float32{{cx - rx, cy - ky}, {cx - kx, cy - ry}, {cx, cy - ry}}},
		{Op: 'C', P: [3][2]float32{{cx + kx, cy - ry}, {cx + rx, cy - ky}, {cx + rx, cy}}},
		{Op: 'Z'},
	}
}

// mindmapShapeSize computes an enclosing box large enough that all 4 corners
// of textW x textH stay strictly inside curved/indented contours (ellipse, cloud,
// bang) for both single-line and multi-line labels.
func mindmapShapeSize(shape mmShape, textW, textH, minW, minH, padX, padY float32) (float32, float32) {
	switch shape {
	case mmShapeHexagon:
		return max(minW, textW+padX+12), max(minH, textH+padY)
	case mmShapeCircle:
		// Minimum ellipse enclosing W x H needs >= sqrt(2)*W x sqrt(2)*H.
		return max(minW, textW*1.44+20), max(minH, textH*1.48+16)
	case mmShapeCloud:
		// Innermost cloud valleys sit at radius 0.88; scale accordingly so text never touches valleys.
		return max(minW, textW*1.64+24), max(minH, textH*1.68+20)
	case mmShapeBang:
		// Inward bang cusps reach ~0.82 radius; scale so all 4 text corners clear cusps cleanly.
		return max(minW, textW*1.74+28), max(minH, textH*1.78+24)
	default:
		return max(minW, textW+padX), max(minH, textH+padY)
	}
}

// mindmapScallopVerbs draws a closed scalloped contour whose left/right extrema
// touch x and x+w exactly so branch connectors meet the contour with zero gap.
func mindmapScallopVerbs(x, y, w, h float32, outward bool) []PathVerb {
	const lobes = 10
	cx, cy := x+w/2, y+h/2
	rx, ry := w/2, h/2
	step := 2 * math.Pi / lobes
	var baseR, ctrlR float64
	phase := 0.0
	if outward {
		// Cloud: phase-shift by half a lobe so puff crests sit at 0 and pi, and
		// solve ctrlR so the cubic midpoint B(0.5) hits exactly 1.000 * rx.
		phase = -step / 2
		baseR = 0.88
		ctrlR = (1.0 - 0.25*baseR*math.Cos(step/2)) / (0.75 * math.Cos(step*0.18))
	} else {
		// Bang: crisp outer points touch the box edge (1.00) at 0 and pi; arcs curve inward.
		baseR = 1.00
		ctrlR = 0.78
	}
	ptAt := func(ang, scale float64) [2]float32 {
		return [2]float32{
			cx + float32(math.Cos(ang)*float64(rx)*scale),
			cy + float32(math.Sin(ang)*float64(ry)*scale),
		}
	}
	verbs := make([]PathVerb, 0, lobes+2)
	verbs = append(verbs, PathVerb{Op: 'M', P: [3][2]float32{ptAt(phase, baseR)}})
	for i := range lobes {
		a0 := phase + float64(i)*step
		a1 := phase + float64(i+1)*step
		c1 := ptAt(a0+step*0.32, ctrlR)
		c2 := ptAt(a0+step*0.68, ctrlR)
		end := ptAt(a1, baseR)
		verbs = append(verbs, PathVerb{Op: 'C', P: [3][2]float32{c1, c2, end}})
	}
	verbs = append(verbs, PathVerb{Op: 'Z'})
	return verbs
}

func mindmapStackHeight(nodes []*mmNode) float32 {
	if len(nodes) == 0 {
		return 0
	}
	var sum float32
	for _, n := range nodes {
		sum += n.subH
	}
	sum += mmBranchGap * float32(len(nodes)-1)
	return sum
}

func countLeadingIndent(line string) int {
	n := 0
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case ' ':
			n++
		case '\t':
			n += 4
		default:
			return n
		}
	}
	return n
}

// parseMindmapNodeText extracts Mermaid mindmap shape delimiters (such as
// root((Title)), [Square], (Rounded), {{Hexagon}}, )Cloud(, ))Bang(()
// and normalizes markdown string quotes and <br/> breaks.
func parseMindmapNodeText(s string) (string, mmShape) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", mmShapeDefault
	}
	delims := []struct {
		open, close string
		shape       mmShape
	}{
		{"(((", ")))", mmShapeCircle},
		{"((", "))", mmShapeCircle},
		{"{{", "}}", mmShapeHexagon},
		{"))", "((", mmShapeBang},
		{")", "(", mmShapeCloud},
		{"[", "]", mmShapeSquare},
		{"(", ")", mmShapeRounded},
	}

	shape := mmShapeDefault
	inner := s
	for _, dl := range delims {
		if !strings.HasSuffix(s, dl.close) {
			continue
		}
		// Match either the whole line (`[Square]`) or an identifier prefix (`root((Title))`).
		openIdx := strings.Index(s, dl.open)
		if openIdx < 0 || openIdx+len(dl.open) > len(s)-len(dl.close) {
			continue
		}
		prefix := s[:openIdx]
		if prefix != "" && !isMindmapID(prefix) {
			continue
		}
		inner = s[openIdx+len(dl.open) : len(s)-len(dl.close)]
		shape = dl.shape
		break
	}

	inner = strings.TrimSpace(inner)
	// Strip Mermaid markdown-string wrapper `"... "` if present.
	if len(inner) >= 4 && strings.HasPrefix(inner, `"`+"`") && strings.HasSuffix(inner, "`"+`"`) {
		inner = inner[2 : len(inner)-2]
	} else {
		inner = unquoteMermaidText(inner)
	}
	inner = replaceMermaidBreaks(inner)
	return strings.TrimSpace(inner), shape
}

func isMindmapID(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func replaceMermaidBreaks(s string) string {
	for _, br := range []string{"<br/>", "<br />", "<br>", "<BR/>", "<BR />", "<BR>"} {
		s = strings.ReplaceAll(s, br, "\n")
	}
	return s
}

// mindmapWrapWidth tightens line-wrap width for curved/scalloped shapes
// (ellipse, cloud, bang) so their outer enclosing box stays comparable in width
// to rectangular nodes after mindmapShapeSize adds proportional corner margins.
func mindmapWrapWidth(shape mmShape, maxW, padX float32) (wrapW float32, balance bool) {
	targetOuter := maxW + padX
	switch shape {
	case mmShapeCircle:
		return max(float32(80), (targetOuter-20)/1.44), true
	case mmShapeCloud:
		return max(float32(80), (targetOuter-24)/1.64), true
	case mmShapeBang:
		return max(float32(80), (targetOuter-28)/1.74), true
	default:
		return maxW, false
	}
}

func wrapMindmapText(text string, size float32, bold bool, wrapW, hardMaxW float32, balance bool, measure MeasureFunc) (string, float32, float32) {
	if w, h := measure(text, size, bold); w <= wrapW || wrapW <= 0 {
		return text, w, h
	}
	if hardMaxW < wrapW {
		hardMaxW = wrapW
	}
	var outLines []string
	for _, para := range strings.Split(text, "\n") {
		if pw, _ := measure(para, size, bold); pw <= wrapW {
			outLines = append(outLines, para)
			continue
		}
		// Tokenize so ASCII/Latin words wrap at word boundaries before breaking mid-word,
		// while CJK characters remain individually breakable.
		tokens := tokenizeMindmapWrap(para)
		best := wrapMindmapTokens(tokens, size, bold, wrapW, hardMaxW, measure)
		if balance && len(best) >= 2 {
			// Narrow target width via binary search while preserving line count
			// so centered curved shapes avoid lopsided last-line orphans and stay compact.
			targetLines := len(best)
			bestW, _ := measure(strings.Join(best, "\n"), size, bold)
			lo, hi := wrapW/float32(targetLines), min(wrapW, bestW)
			for range 6 {
				mid := (lo + hi) / 2
				cand := wrapMindmapTokens(tokens, size, bold, mid, hardMaxW, measure)
				if len(cand) <= targetLines {
					cw, _ := measure(strings.Join(cand, "\n"), size, bold)
					if cw < bestW {
						best = cand
						bestW = cw
					}
					hi = mid
				} else {
					lo = mid
				}
			}
		}
		outLines = append(outLines, best...)
	}
	joined := strings.Join(outLines, "\n")
	w, h := measure(joined, size, bold)
	return joined, w, h
}

func wrapMindmapTokens(tokens []string, size float32, bold bool, wrapW, hardMaxW float32, measure MeasureFunc) []string {
	var outLines []string
	var cur string
	flush := func() {
		if t := strings.TrimSpace(cur); t != "" {
			outLines = append(outLines, t)
		}
		cur = ""
	}
	for _, tok := range tokens {
		if tok == " " {
			if cur != "" {
				cur += " "
			}
			continue
		}
		cand := cur + tok
		if cw, _ := measure(strings.TrimSpace(cand), size, bold); cw <= wrapW {
			cur = cand
			continue
		}
		if strings.TrimSpace(cur) != "" {
			flush()
		}
		// Keep a single word intact unless it alone exceeds hardMaxW.
		if tw, _ := measure(tok, size, bold); tw <= hardMaxW {
			cur = tok
			continue
		}
		// Only break inside a single word when it alone exceeds hardMaxW.
		var piece []rune
		for _, r := range []rune(tok) {
			pCand := string(append(piece, r))
			if pw, _ := measure(pCand, size, bold); pw > wrapW && len(piece) > 0 {
				outLines = append(outLines, string(piece))
				piece = []rune{r}
			} else {
				piece = append(piece, r)
			}
		}
		cur = string(piece)
	}
	flush()
	return outLines
}

func isMindmapNoLineStart(r rune) bool {
	switch r {
	case '，', '。', '、', '；', '：', '！', '？',
		'）', '》', '〉', '】', '」', '』', '〕', '］', '｝',
		'”', '’', '…', '—', '·', '・', '％', '℃', '～':
		return true
	}
	return false
}

func isMindmapNoLineEnd(r rune) bool {
	switch r {
	case '（', '《', '〈', '【', '「', '『', '〔', '［', '｛',
		'“', '‘', '￥':
		return true
	}
	return false
}

func tokenizeMindmapWrap(s string) []string {
	var out []string
	var word []rune
	var prefix []rune
	emit := func(tok string) {
		if len(prefix) > 0 {
			tok = string(prefix) + tok
			prefix = nil
		}
		out = append(out, tok)
	}
	flushWord := func() {
		if len(word) > 0 {
			emit(string(word))
			word = nil
		}
	}
	for _, r := range s {
		switch {
		case r == ' ' || r == '\t':
			flushWord()
			if len(prefix) > 0 {
				out = append(out, string(prefix))
				prefix = nil
			}
			if len(out) == 0 || out[len(out)-1] != " " {
				out = append(out, " ")
			}
		case isMindmapNoLineStart(r):
			flushWord()
			if len(prefix) > 0 {
				emit(string(r))
			} else if len(out) > 0 && out[len(out)-1] != " " {
				out[len(out)-1] += string(r)
			} else {
				out = append(out, string(r))
			}
		case isMindmapNoLineEnd(r):
			flushWord()
			prefix = append(prefix, r)
		case r >= 0x2E80:
			// CJK characters can break between characters while respecting
			// attached opening/closing punctuation.
			flushWord()
			emit(string(r))
		default:
			word = append(word, r)
		}
	}
	flushWord()
	if len(prefix) > 0 {
		out = append(out, string(prefix))
	}
	return out
}
