package mermaid

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

type gitCommitKind uint8

const (
	gitCommitNormal gitCommitKind = iota
	gitCommitReverse
	gitCommitHighlight
	gitCommitMerge
	gitCommitCherry
)

type gitBranch struct {
	name      string
	order     float64
	createIdx int
	head      int // index into commits slice, -1 if no commits yet
	tone      uint8
	lane      int
}

type gitCommit struct {
	idx        int
	id         string
	displayID  string
	tag        string
	branch     int // index into branches slice
	kind       gitCommitKind
	parents    []int // 0, 1, or 2 parent commit indices
	cherryFrom int   // source commit index for cherry-pick, or -1
	x, y       float32
	idW, idH   float32
	tagW, tagH float32
}

const (
	gitPadX       float32 = 24
	gitPadY       float32 = 22
	gitTitleSize  float32 = 15
	gitBranchSize float32 = 11.5
	gitIDSize     float32 = 11
	gitTagSize    float32 = 10.5
	gitDotR       float32 = 7.2
	gitLaneStep   float32 = 64
	gitMinColStep float32 = 68
	gitMaxLabelW  float32 = 112
)

func layoutGitGraph(cleanLines []string, lineNos []int, fmTitle, mainBranch string, measure MeasureFunc) (Diagram, error) {
	if len(cleanLines) < 2 {
		return Diagram{}, errors.New("gitGraph diagram has no commits")
	}

	// Parse optional orientation on header (gitGraph, gitGraph LR:, gitGraph TB:, gitGraph BT:).
	headFields := strings.Fields(cleanLines[0])
	orient := "LR"
	if len(headFields) > 1 {
		tok := strings.ToUpper(strings.TrimSuffix(headFields[1], ":"))
		switch tok {
		case "LR", "TB", "BT":
			orient = tok
		}
	}

	mainBranch = strings.TrimSpace(mainBranch)
	if mainBranch == "" {
		mainBranch = "main"
	}
	branches := []*gitBranch{
		{name: mainBranch, order: 0, createIdx: 0, head: -1},
	}
	branchIdx := map[string]int{mainBranch: 0}
	curBranch := 0

	var commits []*gitCommit
	commitByID := make(map[string]int)
	title := strings.TrimSpace(fmTitle)

	for i, raw := range cleanLines[1:] {
		lineNo := i + 2
		if i+1 < len(lineNos) {
			lineNo = lineNos[i+1]
		}
		t := strings.TrimSpace(raw)
		if t == "" {
			continue
		}
		lower := strings.ToLower(t)
		if strings.HasPrefix(lower, "acctitle") || strings.HasPrefix(lower, "accdescr") {
			continue
		}
		if strings.HasPrefix(lower, "title") && (len(t) == 5 || t[5] == ' ' || t[5] == '\t' || t[5] == ':') {
			rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(t[5:]), ":"))
			if cand := unquoteMermaidText(rest); cand != "" {
				title = cand
			}
			continue
		}

		cmd, rest := splitFirstWord(t)
		switch strings.ToLower(cmd) {
		case "commit":
			// Support optional positional commit message: `commit "message" id: "..."`.
			attrText := stripLeadingQuotedMessage(rest)
			attrs, err := parseGitAttrs(attrText)
			if err != nil {
				return Diagram{}, fmt.Errorf("line %d: %w", lineNo, err)
			}
			kind := gitCommitNormal
			if typ, ok := attrs["type"]; ok {
				var okKind bool
				kind, okKind = parseGitCommitType(typ)
				if !okKind {
					return Diagram{}, fmt.Errorf("line %d: unknown commit type %q", lineNo, typ)
				}
			}
			id := attrs["id"]
			if id != "" {
				if _, dup := commitByID[id]; dup {
					return Diagram{}, fmt.Errorf("line %d: duplicate commit id %q", lineNo, id)
				}
			}
			b := branches[curBranch]
			var parents []int
			if b.head >= 0 {
				parents = []int{b.head}
			}
			c := &gitCommit{
				idx:        len(commits),
				id:         id,
				displayID:  id,
				tag:        attrs["tag"],
				branch:     curBranch,
				kind:       kind,
				parents:    parents,
				cherryFrom: -1,
			}
			commits = append(commits, c)
			if id != "" {
				commitByID[id] = c.idx
			}
			b.head = c.idx

		case "branch":
			name, attrRest := splitGitBranchName(rest)
			if name == "" {
				return Diagram{}, fmt.Errorf("line %d: branch name is required", lineNo)
			}
			if _, exists := branchIdx[name]; exists {
				return Diagram{}, fmt.Errorf("line %d: branch %q already exists", lineNo, name)
			}
			attrs, err := parseGitAttrs(attrRest)
			if err != nil {
				return Diagram{}, fmt.Errorf("line %d: %w", lineNo, err)
			}
			orderVal := float64(len(branches))
			if ordStr, ok := attrs["order"]; ok {
				v, err := strconv.ParseFloat(ordStr, 64)
				if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
					return Diagram{}, fmt.Errorf("line %d: invalid branch order %q", lineNo, ordStr)
				}
				orderVal = v
			}
			nb := &gitBranch{
				name:      name,
				order:     orderVal,
				createIdx: len(branches),
				head:      branches[curBranch].head,
			}
			branchIdx[name] = len(branches)
			branches = append(branches, nb)
			curBranch = len(branches) - 1

		case "checkout", "switch":
			name, _ := splitGitBranchName(rest)
			if name == "" {
				return Diagram{}, fmt.Errorf("line %d: branch name is required for %s", lineNo, cmd)
			}
			bi, ok := branchIdx[name]
			if !ok {
				return Diagram{}, fmt.Errorf("line %d: unknown branch %q", lineNo, name)
			}
			curBranch = bi

		case "merge":
			srcName, attrRest := splitGitBranchName(rest)
			if srcName == "" {
				return Diagram{}, fmt.Errorf("line %d: source branch is required for merge", lineNo)
			}
			srcBI, ok := branchIdx[srcName]
			if !ok {
				return Diagram{}, fmt.Errorf("line %d: unknown branch %q", lineNo, srcName)
			}
			if srcBI == curBranch {
				return Diagram{}, fmt.Errorf("line %d: cannot merge branch %q into itself", lineNo, srcName)
			}
			srcHead := branches[srcBI].head
			if srcHead < 0 {
				return Diagram{}, fmt.Errorf("line %d: branch %q has no commits to merge", lineNo, srcName)
			}
			attrs, err := parseGitAttrs(attrRest)
			if err != nil {
				return Diagram{}, fmt.Errorf("line %d: %w", lineNo, err)
			}
			kind := gitCommitMerge
			if typ, ok := attrs["type"]; ok {
				parsed, okKind := parseGitCommitType(typ)
				if !okKind {
					return Diagram{}, fmt.Errorf("line %d: unknown commit type %q", lineNo, typ)
				}
				if parsed != gitCommitNormal {
					kind = parsed
				}
			}
			id := attrs["id"]
			if id != "" {
				if _, dup := commitByID[id]; dup {
					return Diagram{}, fmt.Errorf("line %d: duplicate commit id %q", lineNo, id)
				}
			}
			dstB := branches[curBranch]
			var parents []int
			if dstB.head >= 0 {
				parents = append(parents, dstB.head)
			}
			if srcHead != dstB.head {
				parents = append(parents, srcHead)
			}
			c := &gitCommit{
				idx:        len(commits),
				id:         id,
				displayID:  id,
				tag:        attrs["tag"],
				branch:     curBranch,
				kind:       kind,
				parents:    parents,
				cherryFrom: -1,
			}
			commits = append(commits, c)
			if id != "" {
				commitByID[id] = c.idx
			}
			dstB.head = c.idx

		case "cherry-pick":
			attrs, err := parseGitAttrs(rest)
			if err != nil {
				return Diagram{}, fmt.Errorf("line %d: %w", lineNo, err)
			}
			srcID := attrs["id"]
			if srcID == "" {
				return Diagram{}, fmt.Errorf("line %d: cherry-pick requires id", lineNo)
			}
			srcIdx, ok := commitByID[srcID]
			if !ok {
				return Diagram{}, fmt.Errorf("line %d: unknown commit id %q for cherry-pick", lineNo, srcID)
			}
			b := branches[curBranch]
			var parents []int
			if b.head >= 0 {
				parents = []int{b.head}
			}
			tag := attrs["tag"]
			dispID := "cp:" + srcID
			c := &gitCommit{
				idx:        len(commits),
				displayID:  dispID,
				tag:        tag,
				branch:     curBranch,
				kind:       gitCommitCherry,
				parents:    parents,
				cherryFrom: srcIdx,
			}
			commits = append(commits, c)
			b.head = c.idx

		default:
			return Diagram{}, fmt.Errorf("line %d: unsupported gitGraph command %q", lineNo, cmd)
		}
	}

	if len(commits) == 0 {
		return Diagram{}, errors.New("gitGraph diagram has no commits")
	}

	// Assign branch tones (using chartToneOrder, putting red on hotfix-like names if unused or sequential order).
	for i, b := range branches {
		b.tone = chartToneAt(i)
	}

	// Order lanes stably by (order, createIdx).
	ordered := slices.Clone(branches)
	slices.SortStableFunc(ordered, func(a, b *gitBranch) int {
		if a.order != b.order {
			if a.order < b.order {
				return -1
			}
			return 1
		}
		return a.createIdx - b.createIdx
	})
	for li, b := range ordered {
		b.lane = li
	}

	// Measure commit labels and tags, using middle truncation on overly long
	// names so distinguishing suffixes (like -v2, -v3, -v4) remain visible.
	for _, c := range commits {
		if c.displayID != "" {
			c.displayID = truncateMiddleChartText(c.displayID, gitIDSize, false, gitMaxLabelW, measure)
			c.idW, c.idH = measure(c.displayID, gitIDSize, false)
		}
		if c.tag != "" {
			c.tag = truncateMiddleChartText(c.tag, gitTagSize, true, gitMaxLabelW, measure)
			c.tagW, c.tagH = measure(c.tag, gitTagSize, true)
		}
	}

	if orient == "TB" || orient == "BT" {
		return buildGitGraphVertical(title, ordered, branches, commits, orient == "BT", measure), nil
	}
	return buildGitGraphHorizontal(title, ordered, branches, commits, measure), nil
}

func buildGitGraphHorizontal(title string, ordered, branches []*gitBranch, commits []*gitCommit, measure MeasureFunc) Diagram {
	var titleW, titleH float32
	if title != "" {
		titleW, titleH = measure(title, gitTitleSize, true)
	}

	// Measure left branch pill rail width.
	pillWs := make([]float32, len(ordered))
	var maxPillW float32 = 64
	for i, b := range ordered {
		bw, _ := measure(b.name, gitBranchSize, true)
		pw := max(float32(58), bw+26)
		pillWs[i] = pw
		maxPillW = max(maxPillW, pw)
	}
	railRight := gitPadX + maxPillW + 10

	// Compute horizontal positions for commits, guaranteeing zero overlap on same lane
	// or adjacent tag/ID badges.
	colX := make([]float32, len(commits))
	firstHalfW := max(commits[0].idW/2, commits[0].tagW/2+8)
	colX[0] = railRight + max(float32(28), firstHalfW+10)
	for i := 1; i < len(commits); i++ {
		prev, cur := commits[i-1], commits[i]
		step := gitMinColStep
		// Keep consecutive commit labels/tags separated cleanly when on the same lane
		// or close enough vertically to feel cramped.
		prevNeed := max(prev.idW/2, prev.tagW/2+9)
		curNeed := max(cur.idW/2, cur.tagW/2+9)
		if prev.branch == cur.branch {
			step = max(step, prevNeed+curNeed+16)
		} else {
			step = max(step, (prevNeed+curNeed)*0.55+22)
		}
		colX[i] = colX[i-1] + step
	}
	lastHalfW := max(commits[len(commits)-1].idW/2, commits[len(commits)-1].tagW/2+9)
	totalW := colX[len(commits)-1] + max(float32(34), lastHalfW+16) + gitPadX
	if titleW+2*gitPadX > totalW {
		totalW = titleW + 2*gitPadX
	}

	// Reserve headroom above lane 0 if any commit on lane 0 has a tag.
	topPad := float32(18)
	for _, c := range commits {
		if branches[c.branch].lane == 0 && c.tag != "" {
			topPad = 40
			break
		}
	}
	topY := gitPadY + topPad
	if title != "" {
		topY += titleH + 14
	}

	// Lane vertical spacing: increase slightly if any non-top lane has tags so tags never touch the lane above.
	laneStep := gitLaneStep
	for _, c := range commits {
		if branches[c.branch].lane > 0 && c.tag != "" {
			laneStep = max(laneStep, 74)
			break
		}
	}

	laneY := func(lane int) float32 {
		return topY + float32(lane)*laneStep
	}
	for i, c := range commits {
		c.x = colX[i]
		c.y = laneY(branches[c.branch].lane)
	}

	bottomPad := float32(24)
	for _, c := range commits {
		if branches[c.branch].lane == len(ordered)-1 && c.displayID != "" {
			bottomPad = max(bottomPad, 16+c.idH+10)
		}
	}
	totalH := laneY(len(ordered)-1) + bottomPad + gitPadY

	d := Diagram{
		Kind:   "gitgraph",
		W:      totalW,
		H:      totalH,
		Shapes: make([]ShapeOp, len(commits)),
	}

	// Shapes for commit hover hit-testing.
	for i, c := range commits {
		d.Shapes[i] = ShapeOp{
			Kind: ShapeCircle,
			Role: RoleNode,
			X:    c.x - 11,
			Y:    c.y - 11,
			W:    22,
			H:    22,
		}
	}

	// Title.
	if title != "" {
		d.Labels = append(d.Labels, LabelOp{
			Text:  title,
			X:     gitPadX,
			Y:     gitPadY,
			W:     totalW - 2*gitPadX,
			H:     titleH,
			Size:  gitTitleSize,
			Bold:  true,
			Align: 0,
			Ink:   Ink{Kind: InkText},
		})
	}

	// 1. Subtle dashed swimlane guides (Shape=0, Path=0 so they stay crisp during hover).
	for li := range ordered {
		y := laneY(li)
		d.Ops = append(d.Ops, DrawOp{
			Verbs:  lineVerbs(railRight, y, totalW-gitPadX, y),
			Stroke: Ink{Kind: InkCardLine},
			Width:  1.0,
			Alpha:  0.75,
			Dash:   true,
		})
	}

	// 2. Left rail branch pills (Shape=0, Path=0).
	for li, b := range ordered {
		y := laneY(li)
		pw := pillWs[li]
		ph := float32(24)
		px := railRight - 10 - pw
		d.Ops = append(d.Ops,
			DrawOp{
				X:      px,
				Y:      y - ph/2,
				W:      pw,
				H:      ph,
				Radius: ph / 2,
				Fill:   Ink{Kind: InkToneFill, Tone: b.tone},
				Stroke: Ink{Kind: InkToneLine, Tone: b.tone},
				Width:  1.2,
			},
			DrawOp{
				Verbs: circleVerbs(px+10, y, 3.2),
				Fill:  Ink{Kind: InkToneSolid, Tone: b.tone},
			},
		)
		bw, bh := measure(b.name, gitBranchSize, true)
		d.Labels = append(d.Labels, LabelOp{
			Text:  b.name,
			X:     px + 18,
			Y:     y - bh/2,
			W:     bw,
			H:     bh,
			Size:  gitBranchSize,
			Bold:  true,
			Align: -1,
			Ink:   Ink{Kind: InkToneText, Tone: b.tone},
		})
	}

	// 3. Branch lines, merge curves, and cherry-pick dashed links.
	for _, c := range commits {
		for pi, pIdx := range c.parents {
			par := commits[pIdx]
			sameLane := par.branch == c.branch
			edgeTone := branches[c.branch].tone
			if pi == 1 {
				edgeTone = branches[par.branch].tone
			}
			pathID := len(d.Paths) + 1
			d.Paths = append(d.Paths, PathOp{
				Points: [][2]float32{{par.x, par.y}, {c.x, c.y}},
				Role:   RoleEdge,
				From:   par.idx + 1,
				To:     c.idx + 1,
			})
			if sameLane {
				d.Ops = append(d.Ops, DrawOp{
					Verbs:  lineVerbs(par.x, par.y, c.x, c.y),
					Stroke: Ink{Kind: InkToneSolid, Tone: edgeTone},
					Width:  2.6,
					Path:   pathID,
				})
			} else {
				bend := par.x + (c.x-par.x)*0.5
				verbs := []PathVerb{
					{Op: 'M', P: [3][2]float32{{par.x, par.y}}},
					{Op: 'C', P: [3][2]float32{{bend, par.y}, {bend, c.y}, {c.x, c.y}}},
				}
				d.Ops = append(d.Ops, DrawOp{
					Verbs:  verbs,
					Stroke: Ink{Kind: InkToneSolid, Tone: edgeTone},
					Width:  2.3,
					Alpha:  0.90,
					Path:   pathID,
				})
			}
		}
		if c.cherryFrom >= 0 {
			src := commits[c.cherryFrom]
			srcTone := branches[src.branch].tone
			pathID := len(d.Paths) + 1
			d.Paths = append(d.Paths, PathOp{
				Points: [][2]float32{{src.x, src.y}, {c.x, c.y}},
				Role:   RoleEdge,
				From:   src.idx + 1,
				To:     c.idx + 1,
			})
			mx := (src.x + c.x) / 2
			verbs := []PathVerb{
				{Op: 'M', P: [3][2]float32{{src.x, src.y}}},
				{Op: 'C', P: [3][2]float32{{mx, src.y}, {mx, c.y}, {c.x, c.y}}},
			}
			d.Ops = append(d.Ops, DrawOp{
				Verbs:  verbs,
				Stroke: Ink{Kind: InkToneSolid, Tone: srcTone},
				Width:  1.6,
				Alpha:  0.85,
				Dash:   true,
				Path:   pathID,
			})
		}
	}

	// 4. Commit dots, tag pills, and commit ID labels.
	for _, c := range commits {
		tone := branches[c.branch].tone
		appendGitCommitNode(&d, c, tone)

		if c.tag != "" {
			tw := c.tagW + 16
			th := max(float32(20), c.tagH+4)
			tx := clamp32(c.x-tw/2, gitPadX, totalW-gitPadX-tw)
			ty := c.y - gitDotR - 8 - th
			d.Ops = append(d.Ops,
				DrawOp{
					X:      tx,
					Y:      ty,
					W:      tw,
					H:      th,
					Radius: 6,
					Fill:   Ink{Kind: InkToneFill, Tone: tone},
					Stroke: Ink{Kind: InkToneLine, Tone: tone},
					Width:  1.1,
					Shape:  c.idx + 1,
				},
				DrawOp{
					Verbs: []PathVerb{
						{Op: 'M', P: [3][2]float32{{c.x - 4, ty + th}}},
						{Op: 'L', P: [3][2]float32{{c.x, ty + th + 4.5}}},
						{Op: 'L', P: [3][2]float32{{c.x + 4, ty + th}}},
						{Op: 'Z'},
					},
					Fill:  Ink{Kind: InkToneLine, Tone: tone},
					Shape: c.idx + 1,
				},
			)
			d.Labels = append(d.Labels, LabelOp{
				Text:  c.tag,
				X:     tx,
				Y:     ty + (th-c.tagH)/2,
				W:     tw,
				H:     c.tagH,
				Size:  gitTagSize,
				Bold:  true,
				Align: 0,
				Ink:   Ink{Kind: InkToneText, Tone: tone},
				Shape: c.idx + 1,
			})
		}

		if c.displayID != "" {
			ix := clamp32(c.x-c.idW/2, gitPadX, totalW-gitPadX-c.idW)
			iy := c.y + gitDotR + 6
			d.Ops = append(d.Ops, DrawOp{
				X:      ix - 3,
				Y:      iy - 1,
				W:      c.idW + 6,
				H:      c.idH + 2,
				Radius: 4,
				Fill:   Ink{Kind: InkPaper},
				Alpha:  0.90,
				Shape:  c.idx + 1,
			})
			d.Labels = append(d.Labels, LabelOp{
				Text:  c.displayID,
				X:     ix,
				Y:     iy,
				W:     c.idW,
				H:     c.idH,
				Size:  gitIDSize,
				Align: 0,
				Ink:   Ink{Kind: InkMuted},
				Shape: c.idx + 1,
			})
		}
	}

	return d
}

func buildGitGraphVertical(title string, ordered, branches []*gitBranch, commits []*gitCommit, bottomToTop bool, measure MeasureFunc) Diagram {
	var titleW, titleH float32
	if title != "" {
		titleW, titleH = measure(title, gitTitleSize, true)
	}

	// Compute column widths per branch lane so pills and right-side labels never overlap.
	colW := make([]float32, len(ordered))
	pillWs := make([]float32, len(ordered))
	for i, b := range ordered {
		bw, _ := measure(b.name, gitBranchSize, true)
		pillWs[i] = max(float32(58), bw+26)
		colW[i] = max(float32(108), pillWs[i]+20)
	}
	for _, c := range commits {
		li := branches[c.branch].lane
		rightNeed := max(c.idW, c.tagW+14)
		if rightNeed > 0 {
			// Lane center sits at curX + pillWs[li]/2; reserve full right-side offset
			// plus badge/label width so tags never clip or collide with the next lane.
			colW[li] = max(colW[li], pillWs[li]/2+gitDotR+10+rightNeed+16)
		}
	}

	laneX := make([]float32, len(ordered))
	curX := gitPadX
	for i := range ordered {
		laneX[i] = curX + pillWs[i]/2
		curX += colW[i]
	}
	totalW := curX + gitPadX
	if titleW+2*gitPadX > totalW {
		totalW = titleW + 2*gitPadX
	}

	topY := gitPadY
	if title != "" {
		topY += titleH + 14
	}
	pillY := topY + 12
	firstCommitY := pillY + 34
	rowStep := float32(50)
	for i, c := range commits {
		row := i
		if bottomToTop {
			row = len(commits) - 1 - i
		}
		c.x = laneX[branches[c.branch].lane]
		c.y = firstCommitY + float32(row)*rowStep
	}
	totalH := firstCommitY + float32(max(0, len(commits)-1))*rowStep + 32 + gitPadY

	d := Diagram{
		Kind:   "gitgraph",
		W:      totalW,
		H:      totalH,
		Shapes: make([]ShapeOp, len(commits)),
	}
	for i, c := range commits {
		d.Shapes[i] = ShapeOp{
			Kind: ShapeCircle,
			Role: RoleNode,
			X:    c.x - 11,
			Y:    c.y - 11,
			W:    22,
			H:    22,
		}
	}

	if title != "" {
		d.Labels = append(d.Labels, LabelOp{
			Text:  title,
			X:     gitPadX,
			Y:     gitPadY,
			W:     totalW - 2*gitPadX,
			H:     titleH,
			Size:  gitTitleSize,
			Bold:  true,
			Align: 0,
			Ink:   Ink{Kind: InkText},
		})
	}

	// Vertical swimlanes & top branch pills.
	for li, b := range ordered {
		x := laneX[li]
		d.Ops = append(d.Ops, DrawOp{
			Verbs:  lineVerbs(x, pillY+14, x, totalH-gitPadY),
			Stroke: Ink{Kind: InkCardLine},
			Width:  1.0,
			Alpha:  0.75,
			Dash:   true,
		})
		pw := pillWs[li]
		ph := float32(24)
		px := x - pw/2
		d.Ops = append(d.Ops,
			DrawOp{
				X:      px,
				Y:      pillY - ph/2,
				W:      pw,
				H:      ph,
				Radius: ph / 2,
				Fill:   Ink{Kind: InkToneFill, Tone: b.tone},
				Stroke: Ink{Kind: InkToneLine, Tone: b.tone},
				Width:  1.2,
			},
			DrawOp{
				Verbs: circleVerbs(px+10, pillY, 3.2),
				Fill:  Ink{Kind: InkToneSolid, Tone: b.tone},
			},
		)
		bw, bh := measure(b.name, gitBranchSize, true)
		d.Labels = append(d.Labels, LabelOp{
			Text:  b.name,
			X:     px + 18,
			Y:     pillY - bh/2,
			W:     bw,
			H:     bh,
			Size:  gitBranchSize,
			Bold:  true,
			Align: -1,
			Ink:   Ink{Kind: InkToneText, Tone: b.tone},
		})
	}

	// Edges.
	for _, c := range commits {
		for pi, pIdx := range c.parents {
			par := commits[pIdx]
			edgeTone := branches[c.branch].tone
			if pi == 1 {
				edgeTone = branches[par.branch].tone
			}
			pathID := len(d.Paths) + 1
			d.Paths = append(d.Paths, PathOp{
				Points: [][2]float32{{par.x, par.y}, {c.x, c.y}},
				Role:   RoleEdge,
				From:   par.idx + 1,
				To:     c.idx + 1,
			})
			if par.branch == c.branch {
				d.Ops = append(d.Ops, DrawOp{
					Verbs:  lineVerbs(par.x, par.y, c.x, c.y),
					Stroke: Ink{Kind: InkToneSolid, Tone: edgeTone},
					Width:  2.6,
					Path:   pathID,
				})
			} else {
				bendY := (par.y + c.y) / 2
				verbs := []PathVerb{
					{Op: 'M', P: [3][2]float32{{par.x, par.y}}},
					{Op: 'C', P: [3][2]float32{{par.x, bendY}, {c.x, bendY}, {c.x, c.y}}},
				}
				d.Ops = append(d.Ops, DrawOp{
					Verbs:  verbs,
					Stroke: Ink{Kind: InkToneSolid, Tone: edgeTone},
					Width:  2.3,
					Alpha:  0.90,
					Path:   pathID,
				})
			}
		}
		if c.cherryFrom >= 0 {
			src := commits[c.cherryFrom]
			srcTone := branches[src.branch].tone
			pathID := len(d.Paths) + 1
			d.Paths = append(d.Paths, PathOp{
				Points: [][2]float32{{src.x, src.y}, {c.x, c.y}},
				Role:   RoleEdge,
				From:   src.idx + 1,
				To:     c.idx + 1,
			})
			my := (src.y + c.y) / 2
			verbs := []PathVerb{
				{Op: 'M', P: [3][2]float32{{src.x, src.y}}},
				{Op: 'C', P: [3][2]float32{{src.x, my}, {c.x, my}, {c.x, c.y}}},
			}
			d.Ops = append(d.Ops, DrawOp{
				Verbs:  verbs,
				Stroke: Ink{Kind: InkToneSolid, Tone: srcTone},
				Width:  1.6,
				Alpha:  0.85,
				Dash:   true,
				Path:   pathID,
			})
		}
	}

	// Nodes and right-side labels.
	for _, c := range commits {
		tone := branches[c.branch].tone
		appendGitCommitNode(&d, c, tone)

		rx := c.x + gitDotR + 10
		if c.tag != "" && c.displayID != "" {
			tw := c.tagW + 14
			th := max(float32(18), c.tagH+3)
			ty := c.y - th - 2
			iy := c.y + 3
			d.Ops = append(d.Ops,
				DrawOp{
					X:      rx,
					Y:      ty,
					W:      tw,
					H:      th,
					Radius: 5,
					Fill:   Ink{Kind: InkToneFill, Tone: tone},
					Stroke: Ink{Kind: InkToneLine, Tone: tone},
					Width:  1.1,
					Shape:  c.idx + 1,
				},
				DrawOp{
					X:      rx - 3,
					Y:      iy - 1,
					W:      c.idW + 6,
					H:      c.idH + 2,
					Radius: 4,
					Fill:   Ink{Kind: InkPaper},
					Alpha:  0.92,
					Shape:  c.idx + 1,
				},
			)
			d.Labels = append(d.Labels,
				LabelOp{
					Text:  c.tag,
					X:     rx,
					Y:     ty + (th-c.tagH)/2,
					W:     tw,
					H:     c.tagH,
					Size:  gitTagSize,
					Bold:  true,
					Align: 0,
					Ink:   Ink{Kind: InkToneText, Tone: tone},
					Shape: c.idx + 1,
				},
				LabelOp{
					Text:  c.displayID,
					X:     rx,
					Y:     iy,
					W:     c.idW,
					H:     c.idH,
					Size:  gitIDSize,
					Align: -1,
					Ink:   Ink{Kind: InkMuted},
					Shape: c.idx + 1,
				},
			)
		} else if c.tag != "" {
			tw := c.tagW + 14
			th := max(float32(18), c.tagH+3)
			ty := c.y - th/2
			d.Ops = append(d.Ops, DrawOp{
				X:      rx,
				Y:      ty,
				W:      tw,
				H:      th,
				Radius: 5,
				Fill:   Ink{Kind: InkToneFill, Tone: tone},
				Stroke: Ink{Kind: InkToneLine, Tone: tone},
				Width:  1.1,
				Shape:  c.idx + 1,
			})
			d.Labels = append(d.Labels, LabelOp{
				Text:  c.tag,
				X:     rx,
				Y:     ty + (th-c.tagH)/2,
				W:     tw,
				H:     c.tagH,
				Size:  gitTagSize,
				Bold:  true,
				Align: 0,
				Ink:   Ink{Kind: InkToneText, Tone: tone},
				Shape: c.idx + 1,
			})
		} else if c.displayID != "" {
			iy := c.y - c.idH/2
			d.Ops = append(d.Ops, DrawOp{
				X:      rx - 3,
				Y:      iy - 1,
				W:      c.idW + 6,
				H:      c.idH + 2,
				Radius: 4,
				Fill:   Ink{Kind: InkPaper},
				Alpha:  0.92,
				Shape:  c.idx + 1,
			})
			d.Labels = append(d.Labels, LabelOp{
				Text:  c.displayID,
				X:     rx,
				Y:     iy,
				W:     c.idW,
				H:     c.idH,
				Size:  gitIDSize,
				Align: -1,
				Ink:   Ink{Kind: InkMuted},
				Shape: c.idx + 1,
			})
		}
	}

	return d
}

func appendGitCommitNode(d *Diagram, c *gitCommit, tone uint8) {
	sh := c.idx + 1
	switch c.kind {
	case gitCommitHighlight:
		d.Ops = append(d.Ops,
			DrawOp{
				X:      c.x - 8.5,
				Y:      c.y - 8.5,
				W:      17,
				H:      17,
				Radius: 4.5,
				Fill:   Ink{Kind: InkToneSolid, Tone: tone},
				Stroke: Ink{Kind: InkPaper},
				Width:  2.2,
				Shape:  sh,
			},
			DrawOp{
				Verbs: circleVerbs(c.x, c.y, 2.8),
				Fill:  Ink{Kind: InkOnSolid},
				Shape: sh,
			},
		)
	case gitCommitReverse:
		d.Ops = append(d.Ops,
			DrawOp{
				Verbs:  circleVerbs(c.x, c.y, 8.0),
				Fill:   Ink{Kind: InkPaper},
				Stroke: Ink{Kind: InkToneSolid, Tone: tone},
				Width:  2.2,
				Shape:  sh,
			},
			DrawOp{
				Verbs: []PathVerb{
					{Op: 'M', P: [3][2]float32{{c.x - 3.2, c.y - 3.2}}},
					{Op: 'L', P: [3][2]float32{{c.x + 3.2, c.y + 3.2}}},
					{Op: 'M', P: [3][2]float32{{c.x + 3.2, c.y - 3.2}}},
					{Op: 'L', P: [3][2]float32{{c.x - 3.2, c.y + 3.2}}},
				},
				Stroke: Ink{Kind: InkToneSolid, Tone: tone},
				Width:  1.8,
				Shape:  sh,
			},
		)
	case gitCommitMerge:
		d.Ops = append(d.Ops,
			DrawOp{
				Verbs:  circleVerbs(c.x, c.y, 8.2),
				Fill:   Ink{Kind: InkToneSolid, Tone: tone},
				Stroke: Ink{Kind: InkPaper},
				Width:  2.2,
				Shape:  sh,
			},
			DrawOp{
				Verbs: circleVerbs(c.x, c.y, 3.4),
				Fill:  Ink{Kind: InkPaper},
				Shape: sh,
			},
		)
	case gitCommitCherry:
		d.Ops = append(d.Ops,
			DrawOp{
				Verbs:  circleVerbs(c.x, c.y, 8.0),
				Fill:   Ink{Kind: InkToneFill, Tone: tone},
				Stroke: Ink{Kind: InkToneSolid, Tone: tone},
				Width:  2.2,
				Shape:  sh,
			},
			DrawOp{
				Verbs: circleVerbs(c.x-2.3, c.y+1.4, 2.0),
				Fill:  Ink{Kind: InkToneSolid, Tone: toneRed},
				Shape: sh,
			},
			DrawOp{
				Verbs: circleVerbs(c.x+2.3, c.y+1.4, 2.0),
				Fill:  Ink{Kind: InkToneSolid, Tone: toneRed},
				Shape: sh,
			},
			DrawOp{
				Verbs: []PathVerb{
					{Op: 'M', P: [3][2]float32{{c.x - 2.0, c.y - 0.5}}},
					{Op: 'C', P: [3][2]float32{{c.x - 0.8, c.y - 3.8}, {c.x + 0.8, c.y - 3.8}, {c.x + 2.0, c.y - 0.5}}},
				},
				Stroke: Ink{Kind: InkToneText, Tone: tone},
				Width:  1.2,
				Shape:  sh,
			},
		)
	default:
		d.Ops = append(d.Ops, DrawOp{
			Verbs:  circleVerbs(c.x, c.y, gitDotR),
			Fill:   Ink{Kind: InkToneSolid, Tone: tone},
			Stroke: Ink{Kind: InkPaper},
			Width:  2.2,
			Shape:  sh,
		})
	}
}

func parseGitCommitType(raw string) (gitCommitKind, bool) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "NORMAL":
		return gitCommitNormal, true
	case "REVERSE":
		return gitCommitReverse, true
	case "HIGHLIGHT":
		return gitCommitHighlight, true
	default:
		return gitCommitNormal, false
	}
}

func splitFirstWord(s string) (word, rest string) {
	s = strings.TrimSpace(s)
	for i := 0; i < len(s); i++ {
		if s[i] == ' ' || s[i] == '\t' {
			return s[:i], strings.TrimSpace(s[i+1:])
		}
	}
	return s, ""
}

// splitGitBranchName extracts a quoted or unquoted branch name followed by
// optional trailing key: value attributes.
func splitGitBranchName(s string) (name, rest string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", ""
	}
	if s[0] == '"' || s[0] == '\'' {
		q := s[0]
		for i := 1; i < len(s); i++ {
			if s[i] == q {
				return strings.TrimSpace(s[1:i]), strings.TrimSpace(s[i+1:])
			}
		}
		return strings.TrimSpace(s[1:]), ""
	}
	return splitFirstWord(s)
}

// parseGitAttrs parses Mermaid gitGraph key: value pairs such as
// `id: "init" tag: "v1.0" type: HIGHLIGHT` or `order: 2`.
func parseGitAttrs(s string) (map[string]string, error) {
	out := make(map[string]string)
	i := 0
	n := len(s)
	skipWS := func() {
		for i < n && (s[i] == ' ' || s[i] == '\t' || s[i] == ',') {
			i++
		}
	}
	for {
		skipWS()
		if i >= n {
			break
		}
		kStart := i
		for i < n && s[i] != ':' && s[i] != ' ' && s[i] != '\t' {
			i++
		}
		key := strings.ToLower(strings.TrimSpace(s[kStart:i]))
		skipWS()
		if i >= n || s[i] != ':' {
			return nil, fmt.Errorf("expected ':' after attribute %q", key)
		}
		i++ // consume ':'
		skipWS()
		if i >= n {
			return nil, fmt.Errorf("missing value for attribute %q", key)
		}
		var val string
		if s[i] == '"' || s[i] == '\'' {
			q := s[i]
			i++
			vStart := i
			closed := false
			for i < n {
				if s[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if s[i] == q {
					val = s[vStart:i]
					val = strings.ReplaceAll(val, `\"`, `"`)
					val = strings.ReplaceAll(val, `\'`, `'`)
					i++
					closed = true
					break
				}
				i++
			}
			if !closed {
				return nil, fmt.Errorf("unterminated quoted value for attribute %q", key)
			}
		} else {
			vStart := i
			for i < n && s[i] != ' ' && s[i] != '\t' && s[i] != ',' {
				i++
			}
			val = s[vStart:i]
		}
		switch key {
		case "id", "tag", "type", "order", "parent", "msg":
			out[key] = val
		default:
			return nil, fmt.Errorf("unknown gitGraph attribute %q", key)
		}
	}
	return out, nil
}

// extractGitMainBranch inspects leading YAML frontmatter and %%{init:...}%%
// directives for mainBranchName before directive stripping.
func extractGitMainBranch(src string) string {
	norm := strings.ReplaceAll(strings.ReplaceAll(src, "\r\n", "\n"), "\r", "\n")
	if trimmed := strings.TrimLeft(norm, " \t\n"); strings.HasPrefix(trimmed, "---\n") {
		rest := trimmed[4:]
		if end := strings.Index(rest, "\n---"); end >= 0 {
			for _, ln := range strings.Split(rest[:end], "\n") {
				t := strings.TrimSpace(ln)
				if len(t) >= len("mainBranchName:") && strings.EqualFold(t[:len("mainBranchName:")], "mainBranchName:") {
					val := unquoteMermaidText(strings.TrimSpace(t[len("mainBranchName:"):]))
					if val != "" {
						return val
					}
				}
			}
		}
	}
	rem := norm
	for {
		start := strings.Index(rem, "%%{")
		if start < 0 {
			return ""
		}
		end := strings.Index(rem[start+3:], "}%%")
		if end < 0 {
			return ""
		}
		block := rem[start+3 : start+3+end]
		rem = rem[start+3+end+3:]
		idx := strings.Index(block, "mainBranchName")
		if idx < 0 {
			continue
		}
		after := block[idx+len("mainBranchName"):]
		colon := strings.IndexByte(after, ':')
		if colon < 0 {
			continue
		}
		val := strings.TrimSpace(after[colon+1:])
		if len(val) >= 2 && (val[0] == '"' || val[0] == '\'') {
			q := val[0]
			if closeIdx := strings.IndexByte(val[1:], q); closeIdx >= 0 {
				return strings.TrimSpace(val[1 : 1+closeIdx])
			}
		}
	}
}

func stripLeadingQuotedMessage(s string) string {
	s = strings.TrimSpace(s)
	if len(s) < 2 || (s[0] != '"' && s[0] != '\'') {
		return s
	}
	q := s[0]
	for i := 1; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			continue
		}
		if s[i] == q {
			rest := strings.TrimSpace(s[i+1:])
			// Only consume as a positional message when not followed by ':'.
			if strings.HasPrefix(rest, ":") {
				return s
			}
			return rest
		}
	}
	return s
}

func truncateMiddleChartText(text string, size float32, bold bool, maxW float32, measure MeasureFunc) string {
	if w, _ := measure(text, size, bold); w <= maxW {
		return text
	}
	runes := []rune(text)
	if len(runes) <= 3 {
		return truncateChartText(text, size, maxW, measure)
	}
	tailMax := min(4, len(runes)/3)
	for tailLen := tailMax; tailLen >= 1; tailLen-- {
		tail := string(runes[len(runes)-tailLen:])
		for headLen := len(runes) - tailLen - 1; headLen >= 1; headLen-- {
			cand := string(runes[:headLen]) + "…" + tail
			if w, _ := measure(cand, size, bold); w <= maxW {
				return cand
			}
		}
	}
	return truncateChartText(text, size, maxW, measure)
}

func truncateChartText(text string, size, maxW float32, measure MeasureFunc) string {
	if w, _ := measure(text, size, false); w <= maxW {
		return text
	}
	runes := []rune(text)
	for len(runes) > 1 {
		cand := string(runes[:len(runes)-1]) + "…"
		if w, _ := measure(cand, size, false); w <= maxW {
			return cand
		}
		runes = runes[:len(runes)-1]
	}
	return text
}
