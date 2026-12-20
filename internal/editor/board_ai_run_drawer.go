package editor

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
	"github.com/egoist/mygo/ui"
)

type boardAIRunStep struct {
	NodeID       string
	Title        string
	Role         whiteboard.AIRole
	Model        string
	Status       string
	Progress     string
	StartedAt    time.Time
	EndedAt      time.Time
	Duration     time.Duration
	Error        string
	Summary      string
	Output       string
	Files        []string
	Replies      []*boardAIReply
	FirstContent time.Duration
}

type boardAIReply struct {
	Reasoning, Text strings.Builder
	Usage           agent.Usage
	Complete        bool
	Tools           []string
}

type boardAIRunLog struct {
	At      time.Time
	Level   string
	NodeID  string
	Title   string
	Message string
}

type boardAIRunTrace struct {
	RunNumber int
	StartedAt time.Time
	EndedAt   time.Time
	Running   bool
	Steps     []*boardAIRunStep
	StepIndex map[string]*boardAIRunStep
	Logs      []boardAIRunLog
}

const (
	runStepsTab = iota
	runLogsTab
	runDataTab
)

func (tr *boardAIRunTrace) detailStep(selected string) *boardAIRunStep {
	if step := tr.StepIndex[selected]; step != nil {
		return step
	}
	var last, withReply *boardAIRunStep
	for _, step := range tr.Steps {
		if tr.Running && step.Status == "running" || !tr.Running && step.Error != "" {
			return step
		}
		if len(step.Replies) != 0 {
			withReply = step
		}
		last = step
	}
	if withReply != nil {
		return withReply
	}
	return last
}

func newBoardAIRunTrace(scene *whiteboard.Scene, runNumber int, order []string) *boardAIRunTrace {
	now := time.Now()
	tr := &boardAIRunTrace{
		RunNumber: runNumber,
		StartedAt: now,
		Running:   true,
		Steps:     make([]*boardAIRunStep, 0, len(order)),
		StepIndex: make(map[string]*boardAIRunStep, len(order)),
	}
	for _, id := range order {
		e := scene.ElementByID(id)
		n := whiteboard.AINodeOf(e)
		title := id
		var role whiteboard.AIRole
		var model string
		if n != nil {
			role = n.Role
			model = n.Model
			title = cmpOr(n.Title, i18n.T(aiNodeRoleName(n)))
		}
		st := &boardAIRunStep{
			NodeID: id,
			Title:  title,
			Role:   role,
			Model:  model,
			Status: "queued",
		}
		tr.Steps = append(tr.Steps, st)
		tr.StepIndex[id] = st
	}
	tr.appendLog("info", "", "", fmt.Sprintf(i18n.T("开始运行 %d 个节点"), len(order)))
	return tr
}

func (tr *boardAIRunTrace) appendLog(level, nodeID, title, message string) {
	if tr == nil || message == "" {
		return
	}
	tr.Logs = append(tr.Logs, boardAIRunLog{
		At:      time.Now(),
		Level:   level,
		NodeID:  nodeID,
		Title:   title,
		Message: message,
	})
}

func (tr *boardAIRunTrace) markRunning(id string) {
	if tr == nil {
		return
	}
	st := tr.StepIndex[id]
	if st == nil {
		return
	}
	st.Status = "running"
	if st.StartedAt.IsZero() {
		st.StartedAt = time.Now()
	}
	tr.appendLog("info", id, st.Title, i18n.T("开始运行"))
}

func (tr *boardAIRunTrace) markProgress(id, progress string) {
	if tr == nil || progress == "" {
		return
	}
	if st := tr.StepIndex[id]; st != nil && st.Progress != progress {
		st.Progress = progress
		if _, percent := parseAIProgressFraction(progress); !percent {
			tr.appendLog("info", id, st.Title, progress)
		}
	}
}

func (tr *boardAIRunTrace) recordEvent(step *boardAIRunStep, event agent.Event) {
	var reply *boardAIReply
	if len(step.Replies) != 0 {
		reply = step.Replies[len(step.Replies)-1]
	}
	switch event.Kind {
	case agent.TextDelta, agent.ReasoningDelta, agent.StepDone:
		if step.FirstContent == 0 {
			step.FirstContent = time.Since(step.StartedAt)
		}
		if reply == nil || reply.Complete {
			reply = &boardAIReply{}
			step.Replies = append(step.Replies, reply)
		}
		switch event.Kind {
		case agent.ReasoningDelta:
			reply.Reasoning.WriteString(event.Text)
		case agent.TextDelta:
			reply.Text.WriteString(event.Text)
		case agent.StepDone:
			reply.Complete, reply.Usage = true, event.Usage
			if event.Message.Reasoning != "" && event.Message.Reasoning != reply.Reasoning.String() {
				reply.Reasoning.Reset()
				reply.Reasoning.WriteString(event.Message.Reasoning)
			}
			if event.Message.Text != "" && event.Message.Text != reply.Text.String() {
				reply.Text.Reset()
				reply.Text.WriteString(event.Message.Text)
			}
		}
	case agent.ToolStart:
		tr.appendLog("info", step.NodeID, step.Title, i18n.T("工具调用")+" · "+event.Call.Name)
	case agent.ToolDone:
		level, status := "info", i18n.T("已完成")
		if event.IsError {
			level, status = "error", i18n.T("失败")
		}
		tr.appendLog(level, step.NodeID, step.Title, event.Call.Name+" · "+status)
		if reply != nil {
			reply.Tools = append(reply.Tools, event.Call.Name+" · "+status+"\n"+event.Result)
		}
	case agent.Retrying:
		tr.appendLog("warn", step.NodeID, step.Title, i18n.T("正在重试"))
	}
}

func (tr *boardAIRunTrace) markFinished(scene *whiteboard.Scene, id string, run *boardAIRun, result *boardAIResult) {
	if tr == nil {
		return
	}
	st := tr.StepIndex[id]
	if st == nil {
		return
	}
	now := time.Now()
	st.EndedAt = now
	if !st.StartedAt.IsZero() {
		st.Duration = now.Sub(st.StartedAt)
	}
	st.Progress = ""
	if run != nil {
		st.Status = run.status
		if run.err != nil {
			st.Error = run.err.Error()
		}
	}
	if result != nil && (st.Status == "done" || st.Status == "cached") {
		st.Output = result.text
		if len(st.Replies) > 0 && strings.TrimSpace(st.Replies[len(st.Replies)-1].Text.String()) == strings.TrimSpace(st.Output) {
			st.Output = ""
		}
		for _, media := range result.media {
			if media.Output.Path != "" {
				st.Files = append(st.Files, media.Output.Path)
			}
			if media.Output.Kind == "3d" {
				st.Output = media.Output.Text
				if media.BobReport != "" && media.BobReport != st.Output {
					st.Output = strings.TrimSpace(st.Output + "\n" + media.BobReport)
				}
			}
		}
	}
	switch st.Status {
	case "error":
		tr.appendLog("error", id, st.Title, st.Error)
	case "blocked":
		st.Summary = i18n.T("上游节点失败，未运行")
		tr.appendLog("warn", id, st.Title, st.Summary)
	case "stopped":
		st.Summary = i18n.T("已停止")
		tr.appendLog("warn", id, st.Title, st.Summary)
	case "cached":
		st.Summary = i18n.T("输入未变化，沿用上次结果")
		tr.appendLog("info", id, st.Title, st.Summary)
	case "done":
		st.Summary = i18n.T("已完成")
		if e := scene.ElementByID(id); e != nil {
			if n := whiteboard.AINodeOf(e); n != nil {
				if out := n.Output(); out != nil {
					switch out.Kind {
					case "text":
						r := []rune(strings.TrimSpace(out.Text))
						if len(r) > 60 {
							st.Summary = string(r[:60]) + "…"
						} else if len(r) > 0 {
							st.Summary = string(r)
						}
					case "image":
						if batch := n.BatchImages(); len(batch) > 1 {
							st.Summary = fmt.Sprintf(i18n.T("生成 %d 张图片"), len(batch))
						} else {
							st.Summary = i18n.T("已生成图片")
						}
					case "video":
						st.Summary = i18n.T("已生成视频")
					case "audio":
						st.Summary = i18n.T("已生成音频")
					case "3d":
						st.Summary = i18n.T("已生成 3D 模型")
					case "cad":
						st.Summary = i18n.T("已生成 CAD 文件")
					case "svg":
						st.Summary = i18n.T("已生成矢量图")
					}
				}
			}
		}
		tr.appendLog("info", id, st.Title, st.Summary)
	}
}

func (tr *boardAIRunTrace) finishAll(stopped bool) {
	if tr == nil || !tr.Running {
		return
	}
	tr.Running = false
	tr.EndedAt = time.Now()
	done, failed, stopCount := tr.counts()
	switch {
	case stopped || stopCount > 0:
		tr.appendLog("warn", "", "", i18n.T("运行已停止"))
	case failed > 0:
		tr.appendLog("error", "", "", fmt.Sprintf(i18n.T("运行结束：完成 %d，失败 %d"), done, failed))
	default:
		tr.appendLog("info", "", "", fmt.Sprintf(i18n.T("全部完成（%d 个节点）"), done))
	}
}

func (tr *boardAIRunTrace) counts() (finished, failed, stopped int) {
	if tr == nil {
		return 0, 0, 0
	}
	for _, st := range tr.Steps {
		switch st.Status {
		case "done", "cached":
			finished++
		case "error":
			finished++
			failed++
		case "blocked", "stopped":
			finished++
			stopped++
		}
	}
	return finished, failed, stopped
}

func (tr *boardAIRunTrace) elapsed(now time.Time) time.Duration {
	if tr == nil {
		return 0
	}
	if !tr.Running && !tr.EndedAt.IsZero() {
		return max(0, tr.EndedAt.Sub(tr.StartedAt))
	}
	return max(0, now.Sub(tr.StartedAt))
}

func formatRunDuration(d time.Duration) string {
	if d <= 0 {
		return ""
	}
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1fs", d.Seconds())
}

// parseAIProgressFraction extracts a [0, 1] fraction from progress strings
// such as "45%" or "3/10".
func parseAIProgressFraction(progress string) (float32, bool) {
	s := strings.TrimSpace(progress)
	if s == "" {
		return 0, false
	}
	if idx := strings.IndexByte(s, '%'); idx > 0 {
		j := idx - 1
		for j >= 0 && (s[j] >= '0' && s[j] <= '9' || s[j] == '.') {
			j--
		}
		if v, err := strconv.ParseFloat(s[j+1:idx], 64); err == nil {
			return float32(min(1, max(0, v/100))), true
		}
	}
	if slash := strings.IndexByte(s, '/'); slash > 0 {
		left, right := strings.TrimSpace(s[:slash]), strings.TrimSpace(s[slash+1:])
		if a, errA := strconv.ParseFloat(left, 64); errA == nil {
			if b, errB := strconv.ParseFloat(right, 64); errB == nil && b > 0 {
				return float32(min(1, max(0, a/b))), true
			}
		}
	}
	return 0, false
}

func (b *Board) paintCompactRunSpinner(p *ui.Painter, box ui.Rect, col ui.Color) {
	cx := float64(box.X) + float64(box.W)/2
	cy := float64(box.Y) + float64(box.H)/2
	if b.reduceMotion {
		p.Fill(ui.Rect{X: float32(cx) - 3, Y: float32(cy) - 3, W: 6, H: 6}, col, 3)
		return
	}
	tSec := float64(p.Now().UnixNano()) / 1e9
	start := math.Mod(tSec*5.2, 2*math.Pi)
	sweep := 1.45 * math.Pi
	const segs = 16
	var path ui.Path
	path.Cap(ui.RoundCap)
	r := float64(min(box.W, box.H)-3) / 2
	for i := 0; i <= segs; i++ {
		ang := start + sweep*(float64(i)/segs)
		x := float32(cx + r*math.Cos(ang))
		y := float32(cy + r*math.Sin(ang))
		if i == 0 {
			path.MoveTo(x, y)
		} else {
			path.LineTo(x, y)
		}
	}
	p.StrokePath(&path, 1.75, col)
	p.AnimationFrame()
}

func (b *Board) aiRunStatusPill(c *ui.Context, o BoardOptions, winW float32) bool {
	s := b.aiState()
	tr := s.runTrace
	if o.AI == nil || tr == nil || (!tr.Running && s.runPillDismissed) {
		return false
	}
	st := boardChromeFor(o.Theme)
	total := len(tr.Steps)
	if total == 0 {
		return false
	}
	finished, failed, stopped := tr.counts()
	headline := fmt.Sprintf(i18n.T("已完成 %d 个节点"), finished)
	dotCol := st.activeInk
	trackCol := st.activeInk
	switch {
	case tr.Running:
		for _, step := range tr.Steps {
			if step.Status == "running" {
				if step.Progress != "" {
					headline = step.Title + " · " + step.Progress
				} else {
					headline = step.Title
				}
				break
			}
		}
		if headline == "" {
			headline = i18n.T("正在运行工作流")
		}
	case failed > 0:
		headline = fmt.Sprintf(i18n.T("失败 %d 个节点"), failed)
		dotCol, trackCol = st.danger, st.danger
	case stopped > 0:
		headline = i18n.T("工作流已停止")
		dotCol, trackCol = st.muted, st.muted
	default:
		dotCol, trackCol = o.Theme.Success, o.Theme.Success
	}
	elapsed := formatRunDuration(tr.elapsed(c.Now()))
	meta := fmt.Sprintf("%d/%d", finished, total)
	if elapsed != "" {
		meta += " · " + elapsed
	}
	if tr.Running && !b.reduceMotion {
		c.After(80 * time.Millisecond)
	}
	frac := float32(finished) / float32(total)
	if tr.Running && finished == 0 {
		frac = 0.08
	}

	pill := boardSurface(ui.Column(c.Key("board-ai-status-pill")).MinWidth(0).Shrink(1).
		Clip().MaxWidth(min(float32(520), max(float32(0), winW-24))), st).Role(ui.RoleStatus)
	pill.Children(func() {
		ui.Row(c.Key("pill-row")).Height(34).Padding(0, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			if tr.Running {
				ui.Box(c.Key("pill-spin")).Size(16, 16).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
					b.paintCompactRunSpinner(p, r, st.activeInk)
				})
			} else {
				ui.Box(c.Key("pill-dot")).Size(7, 7).Radius(999).Background(dotCol).Shrink(0)
			}
			ui.Text(c, headline).FontSize(12.5).FontWeight(500).TextColor(st.text).SingleLine().Shrink(1).MinWidth(0)
			if winW >= 410 {
				ui.Text(c, meta).FontSize(11.5).FontFeatures("tnum").TextColor(st.muted).NoWrap().Shrink(0)
			}
			if boardFlatButton(c, "pill-details", i18n.T("运行详情"), s.runDrawerOpen, st).Height(24).PaddingX(8).Clicked() {
				s.runDrawerOpen = !s.runDrawerOpen
				if s.runDrawerOpen {
					s.runDrawerTab = runDataTab
					s.runDrawerSelected = ""
				}
			}
			if tr.Running {
				if boardFlatButton(c, "pill-stop", i18n.T("停止"), false, st).Height(24).PaddingX(8).Clicked() {
					b.StopAI()
				}
			} else {
				if boardIconButton(c, "pill-close", "close", i18n.T("关闭"), false).Size(24, 24).Clicked() {
					s.runPillDismissed = true
				}
			}
		})
		ui.Box(c.Key("pill-track")).Height(2).WidthPercent(100).Background(st.divider.Alpha(0.35)).Children(func() {
			ui.Box(c.Key("pill-fill")).Height(2).WidthPercent(frac * 100).Background(trackCol)
		})
	})
	return true
}

func (b *Board) aiRunDrawer(c *ui.Context, o BoardOptions, winW, winH, bottom float32) {
	s := b.aiState()
	tr := s.runTrace
	if o.AI == nil || tr == nil || !s.runDrawerOpen {
		return
	}
	st := boardChromeFor(o.Theme)
	drawerW := min(float32(600), max(float32(0), winW-24))
	drawerH := min(float32(440), max(float32(0), winH-bottom-58))
	compact := drawerW < 510
	finished, failed, _ := tr.counts()
	total := len(tr.Steps)
	totalDur := tr.elapsed(c.Now())
	if totalDur < 10*time.Millisecond {
		totalDur = 10 * time.Millisecond
	}

	drawer := boardSurface(ui.Column(c.Key("board-ai-run-drawer")).Absolute().Bottom(bottom).Right(12).Width(drawerW).Height(drawerH).Clip(), st).
		Role(ui.RoleRegion).Label(i18n.T("运行记录"))
	drawer.Children(func() {
		tabs := func() {
			boardSegmented(c, "drawer-tabs", &s.runDrawerTab, []string{i18n.T("步骤"), i18n.T("日志"), i18n.T("数据")}, st)
		}
		ui.Row(c.Key("drawer-head")).Height(40).Shrink(0).Padding(0, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			dotCol := o.Theme.Success
			if tr.Running {
				dotCol = st.activeInk
			} else if failed > 0 {
				dotCol = st.danger
			}
			ui.Box(c.Key("hd-dot")).Size(7, 7).Radius(999).Background(dotCol).Shrink(0)
			ui.Text(c, fmt.Sprintf(i18n.T("第 %d 次运行"), tr.RunNumber)).FontSize(13).FontWeight(600).TextColor(st.text).SingleLine().MinWidth(0)
			summary := fmt.Sprintf("%d/%d", finished, total)
			if d := formatRunDuration(tr.elapsed(c.Now())); d != "" {
				summary += " · " + d
			}
			if drawerW >= 360 {
				ui.Text(c, summary).FontSize(11.5).FontFeatures("tnum").TextColor(st.muted).NoWrap()
			}
			ui.Spacer(c)
			if !compact {
				tabs()
			}
			if tr.Running {
				if boardFlatButton(c, "drawer-stop", i18n.T("停止"), false, st).Height(26).PaddingX(8).Clicked() {
					b.StopAI()
				}
			} else if !b.ReadOnly && boardFlatButton(c, "drawer-rerun", i18n.T("重新运行"), false, st).Height(26).PaddingX(8).Clicked() {
				b.RunAI(nil, false, true, o)
			}
			if boardIconButton(c, "drawer-close", "close", i18n.T("关闭"), false).Size(26, 26).Clicked() {
				s.runDrawerOpen = false
			}
		})

		if compact {
			ui.Row(c.Key("compact-tabs")).PaddingX(12).Shrink(0).Children(tabs)
		}
		bodyKey := fmt.Sprintf("drawer-body-%d-%d-%s", tr.RunNumber, s.runDrawerTab, s.runDrawerSelected)
		ui.Scroll(c.Key(bodyKey)).Grow(1).MinHeight(0).Padding(8, 12).PaddingEnd(16).Children(func() {
			switch s.runDrawerTab {
			case runStepsTab:
				ui.Column(c.Key("steps-list")).Gap(4).Children(func() {
					for i, step := range tr.Steps {
						row := ui.Row(c.Key(fmt.Sprintf("step-%d", i))).Height(30).Padding(0, 8).Gap(8).Radius(8).
							AlignItems(ui.Center).Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(step.Title)
						if s.runDrawerSelected == step.NodeID {
							row.Background(st.activeBg)
						} else if row.Hovered() {
							row.Background(st.hover)
						}
						row.Children(func() {
							sDot := st.muted.Alpha(0.5)
							sLabel := i18n.T("排队中")
							barCol := st.muted.Alpha(0.35)
							switch step.Status {
							case "running":
								sDot, barCol = st.activeInk, st.activeInk
								sLabel = i18n.T("生成中")
								if step.Progress != "" {
									sLabel = step.Progress
								}
							case "done":
								sDot, barCol = o.Theme.Success, o.Theme.Success
								sLabel = cmpOr(formatRunDuration(step.Duration), i18n.T("已完成"))
							case "cached":
								sDot = o.Theme.Success.Alpha(0.75)
								sLabel = i18n.T("缓存")
							case "error":
								sDot, barCol = st.danger, st.danger
								sLabel = i18n.T("失败")
							case "blocked":
								sDot = st.danger.Alpha(0.6)
								sLabel = i18n.T("未运行")
							case "stopped":
								sLabel = i18n.T("已停止")
							}
							ui.Box(c.Key("dot")).Size(6, 6).Radius(999).Background(sDot).Shrink(0)
							ui.Text(c, step.Title).FontSize(12.5).FontWeight(500).TextColor(st.text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
							if !compact && step.Model != "" {
								ui.Text(c, step.Model).FontSize(11.5).TextColor(st.muted).SingleLine().MaxWidth(120).Shrink(1).MinWidth(0)
							}
							// Waterfall span bar proportional to step duration within the run.
							barW := min(float32(84), drawerW/8)
							ui.Box(c.Key("wf")).Size(barW, 6).Radius(3).Background(st.surfaceMuted).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
								startFrac := float32(0)
								if !step.StartedAt.IsZero() {
									startFrac = float32(max(0, step.StartedAt.Sub(tr.StartedAt))) / float32(totalDur)
								}
								dur := step.Duration
								if step.Status == "running" && !step.StartedAt.IsZero() {
									dur = c.Now().Sub(step.StartedAt)
								}
								spanFrac := float32(max(0, dur)) / float32(totalDur)
								if step.Status == "cached" || step.Status == "done" {
									spanFrac = max(spanFrac, 0.08)
								}
								x := r.X + min(r.W-4, startFrac*r.W)
								w := min(r.X+r.W-x, max(4, spanFrac*r.W))
								if step.Status != "queued" {
									p.Fill(ui.Rect{X: x, Y: r.Y, W: w, H: r.H}, barCol, 3)
								}
							})
							ui.Text(c, sLabel).FontSize(11.5).FontFeatures("tnum").TextColor(st.muted).SingleLine().MaxWidth(drawerW / 3).MinWidth(52).TextAlign(ui.End)
						})
						if row.Clicked() {
							s.runDrawerSelected = step.NodeID
							s.runDrawerTab = runDataTab
							b.focusAINode(step.NodeID)
						}
					}
				})
			case runLogsTab:
				ui.Column(c.Key("logs-tab")).Gap(6).Children(func() {
					ui.Row(c.Key("log-actions")).Justify(ui.End).Children(func() {
						if boardFlatButton(c, "copy-logs", i18n.T("复制日志"), false, st).Height(24).PaddingX(8).Clicked() {
							var lines []string
							for _, entry := range tr.Logs {
								off := entry.At.Sub(tr.StartedAt).Seconds()
								prefix := fmt.Sprintf("+%.2fs [%s]", max(0, off), entry.Level)
								if entry.Title != "" {
									lines = append(lines, fmt.Sprintf("%s %s: %s", prefix, entry.Title, entry.Message))
								} else {
									lines = append(lines, fmt.Sprintf("%s %s", prefix, entry.Message))
								}
							}
							b.services.WriteClipboard(strings.Join(lines, "\n"))
						}
					})
					for i, entry := range tr.Logs {
						ink := st.text
						switch entry.Level {
						case "error":
							ink = st.danger
						case "warn":
							ink = o.Theme.Warning
						}
						off := max(0, entry.At.Sub(tr.StartedAt).Seconds())
						ui.Row(c.Key(fmt.Sprintf("log-%d", i))).Gap(8).AlignItems(ui.Start).Children(func() {
							ui.Text(c, fmt.Sprintf("+%.2fs", off)).FontSize(11).FontFeatures("tnum").TextColor(st.muted).NoWrap().Shrink(0)
							if entry.Title != "" {
								ui.Text(c, entry.Title).FontSize(12).FontWeight(500).TextColor(st.text).SingleLine().MaxWidth(drawerW / 3).MinWidth(0)
							}
							ui.Text(c, entry.Message).FontSize(12).TextColor(ink).Selectable().Grow(1).MinWidth(0)
						})
					}
				})
			case runDataTab:
				sel := tr.detailStep(s.runDrawerSelected)
				ui.Column(c.Key("data-tab")).Gap(8).Children(func() {
					if len(tr.Steps) > 1 {
						ui.Row(c.Key("data-steps")).Gap(6).Wrap().Children(func() {
							for index, step := range tr.Steps {
								title := fmt.Sprintf("%d · %s", index+1, step.Title)
								if boardFlatButton(c, "data-"+step.NodeID, title, sel == step, st).Height(24).PaddingX(8).MaxWidth(drawerW - 32).Clip().Clicked() {
									s.runDrawerSelected = step.NodeID
								}
							}
						})
					}
					if sel != nil {
						b.aiRunDetail(c, st, sel)
					}
				})
			}
		})
	})
}

func (b *Board) aiRunDetail(c *ui.Context, st boardChrome, step *boardAIRunStep) {
	meta := []string{step.Title}
	if step.Model != "" {
		meta = append(meta, step.Model)
	}
	if step.FirstContent > 0 {
		meta = append(meta, fmt.Sprintf(i18n.T("首段返回 %s"), formatRunDuration(step.FirstContent)))
	}
	if duration := formatRunDuration(step.Duration); duration != "" {
		meta = append(meta, duration)
	}
	ui.Text(c, strings.Join(meta, " · ")).FontSize(12.5).FontWeight(600).TextColor(st.text)
	if step.Error != "" {
		ui.Text(c, step.Error).FontSize(12).TextColor(st.danger).Selectable()
		if boardFlatButton(c, "data-copy-err", i18n.T("复制完整错误"), false, st).Height(24).PaddingX(8).Clicked() {
			b.services.WriteClipboard(step.Error)
		}
	} else if step.Status == "running" {
		ui.Text(c, cmpOr(step.Progress, i18n.T("生成中"))).FontSize(12).TextColor(st.muted)
	} else if step.Status == "queued" {
		ui.Text(c, i18n.T("排队中")).FontSize(12).TextColor(st.muted)
	} else if step.Status != "done" || len(step.Replies) == 0 && step.Output == "" && len(step.Files) == 0 {
		ui.Text(c, cmpOr(step.Summary, i18n.T("尚无输出数据"))).FontSize(12).TextColor(st.muted)
	}
	section := func(label, body string) {
		if body == "" {
			return
		}
		ui.Column(c).WidthPercent(100).Gap(4).Children(func() {
			boardSectionLabel(c, st, label)
			ui.Text(c, body).FontSize(13).TextColor(st.text).Selectable()
		})
	}
	for index, reply := range step.Replies {
		ui.Column(c.Key(index)).Gap(8).WidthPercent(100).Children(func() {
			if len(step.Replies) > 1 {
				ui.Text(c, fmt.Sprintf(i18n.T("第 %d 轮回复"), index+1)).FontSize(12.5).FontWeight(600).TextColor(st.text)
			}
			if usage := reply.Usage; usage.Input != 0 || usage.Output != 0 {
				ui.Text(c, fmt.Sprintf(i18n.T("用量：输入 %d，输出 %d（Token）"), usage.Input, usage.Output)).FontSize(12).FontFeatures("tnum").TextColor(st.muted)
			}
			section(i18n.T("思考过程"), reply.Reasoning.String())
			section(i18n.T("回复"), reply.Text.String())
			for _, tool := range reply.Tools {
				section(i18n.T("工具结果"), tool)
			}
		})
	}
	section(i18n.T("输出"), step.Output)
	section(i18n.T("输出文件"), strings.Join(step.Files, "\n"))
}
