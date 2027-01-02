package editor

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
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
	RunNumber       int
	TargetIDs       []string
	IncludeUpstream bool
	StartedAt       time.Time
	EndedAt         time.Time
	Running         bool
	PillHidden      bool
	Steps           []*boardAIRunStep
	StepIndex       map[string]*boardAIRunStep
	Logs            []boardAIRunLog
}

const (
	runStepsTab = iota
	runLogsTab
	runDataTab
)

const (
	maxBoardAIRunTraces  = 20
	maxVisiblePillTraces = 4
	runPillSingleHeight  = float32(36)
	runPillHeaderHeight  = float32(30)
	runPillItemHeight    = float32(37)
)

// BoardAIRunRecord is the persisted JSON representation of a completed board
// AI run stored in application config (never written into the board file).
type BoardAIRunRecord struct {
	RunNumber       int                    `json:"runNumber"`
	TargetIDs       []string               `json:"targetIds,omitempty"`
	IncludeUpstream bool                   `json:"includeUpstream,omitempty"`
	StartedAt       time.Time              `json:"startedAt"`
	EndedAt         time.Time              `json:"endedAt,omitempty"`
	Steps           []BoardAIRunStepRecord `json:"steps"`
	Logs            []BoardAIRunLogRecord  `json:"logs,omitempty"`
}

// BoardAIRunStepRecord persists one node's outcome within a completed run.
type BoardAIRunStepRecord struct {
	NodeID       string               `json:"nodeId"`
	Title        string               `json:"title"`
	Role         whiteboard.AIRole    `json:"role,omitempty"`
	Model        string               `json:"model,omitempty"`
	Status       string               `json:"status"`
	StartedAt    time.Time            `json:"startedAt,omitempty"`
	EndedAt      time.Time            `json:"endedAt,omitempty"`
	Duration     time.Duration        `json:"duration,omitempty"`
	FirstContent time.Duration        `json:"firstContent,omitempty"`
	Error        string               `json:"error,omitempty"`
	Summary      string               `json:"summary,omitempty"`
	Output       string               `json:"output,omitempty"`
	Files        []string             `json:"files,omitempty"`
	Replies      []BoardAIReplyRecord `json:"replies,omitempty"`
}

// BoardAIReplyRecord persists one model response turn for a step.
type BoardAIReplyRecord struct {
	Reasoning string      `json:"reasoning,omitempty"`
	Text      string      `json:"text,omitempty"`
	Usage     agent.Usage `json:"usage,omitempty"`
	Complete  bool        `json:"complete,omitempty"`
	Tools     []string    `json:"tools,omitempty"`
}

// BoardAIRunLogRecord persists a timestamped log line of a run.
type BoardAIRunLogRecord struct {
	At      time.Time `json:"at"`
	Level   string    `json:"level"`
	NodeID  string    `json:"nodeId,omitempty"`
	Title   string    `json:"title,omitempty"`
	Message string    `json:"message"`
}

func recordTimestamp(startedAt, endedAt time.Time) time.Time {
	if !endedAt.IsZero() {
		return endedAt
	}
	return startedAt
}

// PruneBoardAIRunRecords keeps only the latest maxBoardAIRunTraces (20) completed records.
func PruneBoardAIRunRecords(records []BoardAIRunRecord, _ time.Time) ([]BoardAIRunRecord, bool) {
	if len(records) == 0 {
		return nil, false
	}
	if len(records) > maxBoardAIRunTraces {
		return slices.Clone(records[len(records)-maxBoardAIRunTraces:]), true
	}
	return slices.Clone(records), false
}

func traceToRecord(tr *boardAIRunTrace) BoardAIRunRecord {
	steps := make([]BoardAIRunStepRecord, 0, len(tr.Steps))
	for _, st := range tr.Steps {
		replies := make([]BoardAIReplyRecord, 0, len(st.Replies))
		for _, rep := range st.Replies {
			replies = append(replies, BoardAIReplyRecord{
				Reasoning: rep.Reasoning.String(),
				Text:      rep.Text.String(),
				Usage:     rep.Usage,
				Complete:  rep.Complete,
				Tools:     slices.Clone(rep.Tools),
			})
		}
		steps = append(steps, BoardAIRunStepRecord{
			NodeID:       st.NodeID,
			Title:        st.Title,
			Role:         st.Role,
			Model:        st.Model,
			Status:       st.Status,
			StartedAt:    st.StartedAt,
			EndedAt:      st.EndedAt,
			Duration:     st.Duration,
			FirstContent: st.FirstContent,
			Error:        st.Error,
			Summary:      st.Summary,
			Output:       st.Output,
			Files:        slices.Clone(st.Files),
			Replies:      replies,
		})
	}
	logs := make([]BoardAIRunLogRecord, 0, len(tr.Logs))
	for _, entry := range tr.Logs {
		logs = append(logs, BoardAIRunLogRecord{
			At:      entry.At,
			Level:   entry.Level,
			NodeID:  entry.NodeID,
			Title:   entry.Title,
			Message: entry.Message,
		})
	}
	return BoardAIRunRecord{
		RunNumber:       tr.RunNumber,
		TargetIDs:       slices.Clone(tr.TargetIDs),
		IncludeUpstream: tr.IncludeUpstream,
		StartedAt:       tr.StartedAt,
		EndedAt:         tr.EndedAt,
		Steps:           steps,
		Logs:            logs,
	}
}

func traceFromRecord(rec BoardAIRunRecord) *boardAIRunTrace {
	tr := &boardAIRunTrace{
		RunNumber:       rec.RunNumber,
		TargetIDs:       slices.Clone(rec.TargetIDs),
		IncludeUpstream: rec.IncludeUpstream,
		StartedAt:       rec.StartedAt,
		EndedAt:         rec.EndedAt,
		Running:         false,
		PillHidden:      true,
		Steps:           make([]*boardAIRunStep, 0, len(rec.Steps)),
		StepIndex:       make(map[string]*boardAIRunStep, len(rec.Steps)),
		Logs:            make([]boardAIRunLog, 0, len(rec.Logs)),
	}
	for _, sr := range rec.Steps {
		replies := make([]*boardAIReply, 0, len(sr.Replies))
		for _, rr := range sr.Replies {
			rep := &boardAIReply{
				Usage:    rr.Usage,
				Complete: rr.Complete,
				Tools:    slices.Clone(rr.Tools),
			}
			rep.Reasoning.WriteString(rr.Reasoning)
			rep.Text.WriteString(rr.Text)
			replies = append(replies, rep)
		}
		st := &boardAIRunStep{
			NodeID:       sr.NodeID,
			Title:        sr.Title,
			Role:         sr.Role,
			Model:        sr.Model,
			Status:       sr.Status,
			StartedAt:    sr.StartedAt,
			EndedAt:      sr.EndedAt,
			Duration:     sr.Duration,
			FirstContent: sr.FirstContent,
			Error:        sr.Error,
			Summary:      sr.Summary,
			Output:       sr.Output,
			Files:        slices.Clone(sr.Files),
			Replies:      replies,
		}
		tr.Steps = append(tr.Steps, st)
		tr.StepIndex[sr.NodeID] = st
	}
	for _, lr := range rec.Logs {
		tr.Logs = append(tr.Logs, boardAIRunLog{
			At:      lr.At,
			Level:   lr.Level,
			NodeID:  lr.NodeID,
			Title:   lr.Title,
			Message: lr.Message,
		})
	}
	return tr
}

// LoadRunHistory replaces persisted history into the board before live runs,
// keeping historical items hidden from the bottom-right live status bar until
// the user opens the run drawer.
func (b *Board) LoadRunHistory(records []BoardAIRunRecord, now time.Time) {
	s := b.aiState()
	s.runHistoryLoaded = true
	pruned, _ := PruneBoardAIRunRecords(records, now)
	if len(pruned) == 0 {
		return
	}
	existing := map[int]bool{}
	for _, item := range s.runTraces {
		existing[item.RunNumber] = true
	}
	loaded := make([]*boardAIRunTrace, 0, len(pruned)+len(s.runTraces))
	for _, rec := range pruned {
		if rec.RunNumber <= 0 || existing[rec.RunNumber] {
			continue
		}
		if rec.RunNumber > s.runSeq {
			s.runSeq = rec.RunNumber
		}
		loaded = append(loaded, traceFromRecord(rec))
	}
	if len(loaded) == 0 {
		return
	}
	s.runTraces = append(loaded, s.runTraces...)
	if s.runTrace == nil {
		s.runTrace = s.runTraces[len(s.runTraces)-1]
	}
}

// ExportRunHistory returns the latest completed run records for this board.
func (b *Board) ExportRunHistory(now time.Time) []BoardAIRunRecord {
	s := b.aiState()
	s.pruneExpiredRunTraces(now)
	all := s.allRunTraces()
	out := make([]BoardAIRunRecord, 0, len(all))
	for _, item := range all {
		if item.Running {
			continue
		}
		out = append(out, traceToRecord(item))
	}
	pruned, _ := PruneBoardAIRunRecords(out, now)
	return pruned
}

func (b *Board) ensureRunHistoryLoaded(o BoardOptions) {
	s := b.aiState()
	if s.runHistoryLoaded || o.AI == nil || o.AI.LoadRunHistory == nil {
		return
	}
	b.LoadRunHistory(o.AI.LoadRunHistory(), time.Now())
}

func (b *Board) persistRunHistory(o BoardOptions, now time.Time) {
	if o.AI == nil || o.AI.SaveRunHistory == nil {
		return
	}
	o.AI.SaveRunHistory(b.ExportRunHistory(now))
}

func (s *boardAIState) pruneExpiredRunTraces(_ time.Time) bool {
	if len(s.runTraces) <= maxBoardAIRunTraces {
		return false
	}
	s.runTraces = s.runTraces[len(s.runTraces)-maxBoardAIRunTraces:]
	if len(s.runTraces) == 0 {
		s.runTrace = nil
		s.runSelectedSeq = 0
	} else {
		s.runTrace = s.runTraces[len(s.runTraces)-1]
	}
	return true
}

func (s *boardAIState) allRunTraces() []*boardAIRunTrace {
	if len(s.runTraces) > 0 {
		return s.runTraces
	}
	if s.runTrace != nil {
		return []*boardAIRunTrace{s.runTrace}
	}
	return nil
}

func (b *Board) hasAIRunTraces() bool {
	return len(b.ai.allRunTraces()) > 0
}

func (s *boardAIState) addRunTrace(trace *boardAIRunTrace) {
	// When no other batch is running, fold previous completed runs into the
	// history drawer so the bottom-right corner stays focused on the new run.
	if len(s.batches) == 0 {
		for _, prev := range s.runTraces {
			if !prev.Running {
				prev.PillHidden = true
			}
		}
	}
	s.runTraces = append(s.runTraces, trace)
	for len(s.runTraces) > maxBoardAIRunTraces {
		drop := -1
		for idx, item := range s.runTraces {
			if !item.Running {
				drop = idx
				break
			}
		}
		if drop < 0 {
			break
		}
		s.runTraces = slices.Delete(s.runTraces, drop, drop+1)
	}
	current := s.selectedRunTrace()
	s.runTrace = trace
	s.runPillDismissed = false
	// Keep the user's current view when they are actively inspecting another
	// still-running task; otherwise focus the newly started run.
	if !s.runDrawerOpen || current == nil || !current.Running {
		s.runSelectedSeq = trace.RunNumber
		s.runDrawerSelected = ""
	}
}

func (s *boardAIState) selectedRunTrace() *boardAIRunTrace {
	all := s.allRunTraces()
	if len(all) == 0 {
		return nil
	}
	if s.runSelectedSeq > 0 {
		for _, item := range all {
			if item.RunNumber == s.runSelectedSeq {
				return item
			}
		}
	}
	for idx := len(all) - 1; idx >= 0; idx-- {
		if all[idx].Running {
			return all[idx]
		}
	}
	return all[len(all)-1]
}

func (s *boardAIState) openRunTrace(seq int) {
	if s.runSelectedSeq != seq {
		s.runSelectedSeq = seq
		s.runDrawerSelected = ""
	}
	s.runDrawerOpen = true
	s.runDrawerTab = runDataTab
}

func (s *boardAIState) visiblePillTraces() []*boardAIRunTrace {
	all := s.allRunTraces()
	if len(all) == 0 {
		return nil
	}
	anyRunning := false
	for _, item := range all {
		if item.Running && len(item.Steps) > 0 {
			anyRunning = true
			break
		}
	}
	if !anyRunning && s.runPillDismissed {
		return nil
	}
	visible := make([]*boardAIRunTrace, 0, len(all))
	for _, item := range all {
		if len(item.Steps) == 0 {
			continue
		}
		if item.Running || !item.PillHidden {
			visible = append(visible, item)
		}
	}
	return visible
}

func (b *Board) aiRunPillHeight() float32 {
	visible := b.ai.visiblePillTraces()
	switch len(visible) {
	case 0:
		return 0
	case 1:
		return runPillSingleHeight
	default:
		rows := min(len(visible), maxVisiblePillTraces)
		return runPillHeaderHeight + float32(rows)*runPillItemHeight + 2
	}
}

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

func newBoardAIRunTrace(scene *whiteboard.Scene, runNumber int, order, targetIDs []string, includeUpstream bool) *boardAIRunTrace {
	now := time.Now()
	tr := &boardAIRunTrace{
		RunNumber:       runNumber,
		TargetIDs:       slices.Clone(targetIDs),
		IncludeUpstream: includeUpstream,
		StartedAt:       now,
		Running:         true,
		Steps:           make([]*boardAIRunStep, 0, len(order)),
		StepIndex:       make(map[string]*boardAIRunStep, len(order)),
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

func (tr *boardAIRunTrace) shortTitle() string {
	if tr == nil || len(tr.Steps) == 0 {
		return ""
	}
	if len(tr.Steps) == 1 {
		return tr.Steps[0].Title
	}
	title := tr.Steps[len(tr.Steps)-1].Title
	for _, step := range tr.Steps {
		if step.Status == "running" {
			title = step.Title
			break
		}
	}
	return fmt.Sprintf(i18n.T("%s 等 %d 项"), title, len(tr.Steps))
}

func (tr *boardAIRunTrace) statusSummary(st boardChrome, theme *ui.Theme) (headline string, dotCol, trackCol ui.Color) {
	finished, failed, stopped := tr.counts()
	headline = fmt.Sprintf(i18n.T("已完成 %d 个节点"), finished)
	if len(tr.Steps) == 1 && finished == 1 && failed == 0 && stopped == 0 {
		headline = tr.Steps[0].Title
		if tr.Steps[0].Summary != "" {
			headline += " · " + tr.Steps[0].Summary
		}
	}
	dotCol, trackCol = st.activeInk, st.activeInk
	switch {
	case tr.Running:
		var active *boardAIRunStep
		runningCount := 0
		for _, step := range tr.Steps {
			if step.Status == "running" {
				if active == nil {
					active = step
				}
				runningCount++
			}
		}
		if active != nil {
			headline = active.Title
			if active.Progress != "" {
				headline += " · " + active.Progress
			}
			if runningCount > 1 {
				headline += fmt.Sprintf(" (+%d)", runningCount-1)
			}
		} else if len(tr.Steps) == 1 {
			headline = tr.Steps[0].Title + " · " + i18n.T("排队中")
		} else {
			headline = i18n.T("正在运行工作流")
		}
	case failed > 0:
		if len(tr.Steps) == 1 {
			headline = tr.Steps[0].Title + " · " + i18n.T("失败")
		} else {
			headline = fmt.Sprintf(i18n.T("失败 %d 个节点"), failed)
		}
		dotCol, trackCol = st.danger, st.danger
	case stopped > 0:
		if len(tr.Steps) == 1 {
			headline = tr.Steps[0].Title + " · " + i18n.T("已停止")
		} else {
			headline = i18n.T("工作流已停止")
		}
		dotCol, trackCol = st.muted, st.muted
	default:
		dotCol, trackCol = theme.Success, theme.Success
	}
	return headline, dotCol, trackCol
}

func (tr *boardAIRunTrace) progressFraction() float32 {
	if tr == nil || len(tr.Steps) == 0 {
		return 0
	}
	finished, _, _ := tr.counts()
	total := float32(len(tr.Steps))
	progress := float32(finished)
	if tr.Running {
		for _, step := range tr.Steps {
			if step.Status == "running" {
				if stepFrac, ok := parseAIProgressFraction(step.Progress); ok {
					progress += stepFrac
				}
			}
		}
	}
	frac := min(float32(1), progress/total)
	if tr.Running && frac < 0.08 {
		frac = 0.08
	}
	return frac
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

func (b *Board) aiRunStatusPill(c *ui.Context, o BoardOptions, width float32, singleRow bool) {
	s := b.aiState()
	s.pruneExpiredRunTraces(c.Now())
	visible := s.visiblePillTraces()
	if len(visible) == 0 {
		return
	}
	st := boardChromeFor(o.Theme)
	all := s.allRunTraces()
	runningCount := 0
	failedRuns := 0
	for _, item := range visible {
		if item.Running {
			runningCount++
		} else if _, failed, _ := item.counts(); failed > 0 {
			failedRuns++
		}
	}
	if runningCount > 0 && !b.reduceMotion {
		c.After(80 * time.Millisecond)
	}

	ink := o.Theme.Success
	summary := fmt.Sprintf(i18n.T("已完成 %d 个任务"), len(visible))
	switch {
	case runningCount == len(visible):
		ink = st.activeInk
		summary = fmt.Sprintf(i18n.T("正在运行 %d 个任务"), runningCount)
	case runningCount > 0:
		ink = st.activeInk
		summary = fmt.Sprintf(i18n.T("%d 个运行中 · 共 %d 个任务"), runningCount, len(visible))
	case failedRuns > 0:
		ink = st.danger
		summary = fmt.Sprintf(i18n.T("%d 个任务结束 · %d 个失败"), len(visible), failedRuns)
	}
	// Keep the status and its details reachable beside the node toolbar.
	if width < 252 {
		if len(visible) == 1 {
			summary, ink, _ = visible[0].statusSummary(st, o.Theme)
		}
		pill := boardDockSurface(ui.Row(c.Key("board-ai-status-pill")).Padding(4).Shrink(0).MaxWidth(width), st).Role(ui.RoleStatus)
		pill.Children(func() {
			label := i18n.T("运行详情")
			details := ui.ButtonBase(c.Key("pill-details")).Height(26).MinWidth(26).Center().Focusable().Radius(6).Label(label).Description(summary).Tooltip(label + " · " + summary)
			if width >= 108 {
				details.PaddingX(8).Gap(6).MaxWidth(width - 10)
			}
			if details.Hovered() || details.FocusVisible() || s.runDrawerOpen {
				details.Background(st.hover)
			}
			details.Children(func() {
				if runningCount > 0 {
					ui.Box(c).Size(16, 16).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
						b.paintCompactRunSpinner(p, r, st.activeInk)
					})
				} else if failedRuns > 0 {
					ui.Icon(c, iconWarn).FontSize(15).TextColor(ink).Shrink(0)
				} else {
					ui.Box(c).Size(8, 8).Radius(4).Background(ink).Shrink(0)
				}
				if width >= 108 {
					ui.Text(c, summary).FontSize(12).TextColor(st.text).SingleLine().MinWidth(0)
				}
			})
			if details.Clicked() {
				s.runDrawerOpen = !s.runDrawerOpen
				s.runDrawerTab = runDataTab
			}
		})
		return
	}

	if len(visible) == 1 {
		tr := visible[0]
		total := len(tr.Steps)
		finished, _, _ := tr.counts()
		headline, dotCol, trackCol := tr.statusSummary(st, o.Theme)
		elapsed := formatRunDuration(tr.elapsed(c.Now()))
		meta := fmt.Sprintf("%d/%d", finished, total)
		if elapsed != "" {
			meta += " · " + elapsed
		}
		frac := tr.progressFraction()
		pill := boardDockSurface(ui.Column(c.Key("board-ai-status-pill")).MinWidth(0).Shrink(1).
			Clip().MaxWidth(min(380, width)), st).Role(ui.RoleStatus)
		pill.Children(func() {
			ui.Row(c.Key("pill-row")).Height(34).Padding(0, 12).Gap(8).AlignItems(ui.Center).Children(func() {
				if tr.Running {
					ui.Box(c.Key("pill-spin")).Size(16, 16).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
						b.paintCompactRunSpinner(p, r, st.activeInk)
					})
				} else {
					ui.Box(c.Key("pill-dot")).Size(7, 7).Radius(999).Background(dotCol).Shrink(0)
				}
				if len(all) > 1 {
					ui.Text(c, fmt.Sprintf("#%d", tr.RunNumber)).FontSize(11.5).FontFeatures("tnum").TextColor(st.muted).NoWrap().Shrink(0)
				}
				ui.Text(c, headline).FontSize(12.5).FontWeight(500).TextColor(st.text).SingleLine().Shrink(1).MinWidth(0)
				if width >= 360 {
					ui.Text(c, meta).FontSize(11.5).FontFeatures("tnum").TextColor(st.muted).NoWrap().Shrink(0)
				}
				if boardFlatButton(c, "pill-details", i18n.T("运行详情"), s.runDrawerOpen, st).Height(24).PaddingX(8).Clicked() {
					if s.runDrawerOpen && s.selectedRunTrace() == tr {
						s.runDrawerOpen = false
					} else {
						s.openRunTrace(tr.RunNumber)
					}
				}
				if tr.Running {
					if boardFlatButton(c, "pill-stop", i18n.T("停止"), false, st).Height(24).PaddingX(8).Clicked() {
						b.StopAIRun(tr.RunNumber)
					}
				} else {
					if boardIconButton(c, "pill-close", "close", i18n.T("关闭"), false).Size(24, 24).Clicked() {
						tr.PillHidden = true
						s.runPillDismissed = true
					}
				}
			})
			ui.Box(c.Key("pill-track")).Height(2).WidthPercent(100).Background(st.divider.Alpha(0.35)).Children(func() {
				ui.Box(c.Key("pill-fill")).Height(2).WidthPercent(frac * 100).Background(trackCol)
			})
		})
		return
	}

	selected := s.selectedRunTrace()
	cardW := min(float32(400), width)
	rowsVisible := min(len(visible), maxVisiblePillTraces)
	listH := float32(rowsVisible) * runPillItemHeight

	panel := boardSurface(ui.Column(c.Key("board-ai-status-pill")).Width(cardW).MinWidth(0).Shrink(1).Clip(), st).
		Role(ui.RoleStatus).Label(i18n.T("运行状态"))
	panel.Children(func() {
		ui.Row(c.Key("pill-multi-head")).Height(runPillHeaderHeight).Padding(0, 10).Gap(8).AlignItems(ui.Center).Children(func() {
			if runningCount > 0 {
				ui.Box(c.Key("pill-head-spin")).Size(14, 14).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
					b.paintCompactRunSpinner(p, r, st.activeInk)
				})
			} else {
				ui.Box(c.Key("pill-head-dot")).Size(7, 7).Radius(999).Background(ink).Shrink(0)
			}
			ui.Text(c, summary).FontSize(12).FontWeight(600).TextColor(st.text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
			if boardFlatButton(c, "pill-details", i18n.T("运行详情"), s.runDrawerOpen, st).Height(24).PaddingX(8).Clicked() {
				s.runDrawerOpen = !s.runDrawerOpen
				if s.runDrawerOpen {
					s.runDrawerTab = runDataTab
				}
			}
			if runningCount > 0 {
				if boardFlatButton(c, "pill-stop-all", i18n.T("全部停止"), false, st).Height(24).PaddingX(8).Clicked() {
					b.StopAI()
				}
			} else {
				if boardIconButton(c, "pill-close-all", "close", i18n.T("关闭"), false).Size(24, 24).Clicked() {
					for _, item := range visible {
						item.PillHidden = true
					}
					s.runPillDismissed = true
				}
			}
		})
		if singleRow {
			return
		}
		renderRows := func() {
			ui.Column(c.Key("pill-multi-rows")).WidthPercent(100).Children(func() {
				for _, item := range visible {
					b.aiRunPillRow(c, o, st, item, selected, cardW)
				}
			})
		}
		if len(visible) > maxVisiblePillTraces {
			ui.Scroll(c.Key("pill-multi-scroll")).Height(listH).WidthPercent(100).Children(renderRows)
		} else {
			renderRows()
		}
	})
}

func (b *Board) aiRunPillRow(c *ui.Context, o BoardOptions, st boardChrome, item, selected *boardAIRunTrace, cardW float32) {
	s := b.aiState()
	finished, _, _ := item.counts()
	total := len(item.Steps)
	headline, dotCol, trackCol := item.statusSummary(st, o.Theme)
	elapsed := formatRunDuration(item.elapsed(c.Now()))
	meta := fmt.Sprintf("%d/%d", finished, total)
	if elapsed != "" {
		meta += " · " + elapsed
	}
	frac := item.progressFraction()
	active := s.runDrawerOpen && selected == item

	ui.Column(c.Key(fmt.Sprintf("pill-item-%d", item.RunNumber))).WidthPercent(100).Children(func() {
		ui.Box(c.Key("div")).Height(1).WidthPercent(100).Background(st.divider)
		row := ui.Row(c.Key("row")).Height(34).Padding(0, 6).Gap(6).AlignItems(ui.Center)
		row.Children(func() {
			main := ui.ButtonBase(c.Key("open")).Grow(1).MinWidth(0).Height(28).Padding(0, 6).Gap(6).Radius(6).
				AlignItems(ui.Center).Cursor(ui.CursorPointer).Focusable().
				Label(fmt.Sprintf(i18n.T("查看第 %d 次运行详情"), item.RunNumber))
			if active {
				main.Background(st.activeBg)
			} else if main.Hovered() {
				main.Background(st.hover)
			}
			main.Children(func() {
				if item.Running {
					ui.Box(c.Key("spin")).Size(14, 14).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
						b.paintCompactRunSpinner(p, r, st.activeInk)
					})
				} else {
					ui.Box(c.Key("dot")).Size(6, 6).Radius(999).Background(dotCol).Shrink(0)
				}
				ui.Text(c, fmt.Sprintf("#%d", item.RunNumber)).FontSize(11.5).FontFeatures("tnum").TextColor(st.muted).NoWrap().Shrink(0)
				ui.Text(c, headline).FontSize(12.5).FontWeight(500).TextColor(st.text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
				if cardW >= 420 {
					ui.Text(c, meta).FontSize(11.5).FontFeatures("tnum").TextColor(st.muted).NoWrap().Shrink(0)
				}
			})
			if main.Clicked() {
				s.openRunTrace(item.RunNumber)
			}
			if item.Running {
				stopBtn := boardFlatButton(c, fmt.Sprintf("stop-%d", item.RunNumber), i18n.T("停止"), false, st).
					Height(24).PaddingX(8).Label(fmt.Sprintf(i18n.T("停止第 %d 次运行"), item.RunNumber))
				if stopBtn.Clicked() {
					b.StopAIRun(item.RunNumber)
				}
			} else {
				closeBtn := boardIconButton(c, fmt.Sprintf("close-%d", item.RunNumber), "close", fmt.Sprintf(i18n.T("关闭第 %d 次运行"), item.RunNumber), false).Size(24, 24)
				if closeBtn.Clicked() {
					item.PillHidden = true
					if len(s.visiblePillTraces()) == 0 {
						s.runPillDismissed = true
					}
				}
			}
		})
		ui.Box(c.Key("track")).Height(2).WidthPercent(100).Background(st.divider.Alpha(0.35)).Children(func() {
			ui.Box(c.Key("fill")).Height(2).WidthPercent(frac * 100).Background(trackCol)
		})
	})
}

func (b *Board) aiRunDrawer(c *ui.Context, o BoardOptions, winW, winH, bottom float32) {
	s := b.aiState()
	b.ensureRunHistoryLoaded(o)
	s.pruneExpiredRunTraces(c.Now())
	all := s.allRunTraces()
	tr := s.selectedRunTrace()
	if o.AI == nil || tr == nil || !s.runDrawerOpen {
		return
	}
	if tr.Running && !b.reduceMotion {
		c.After(80 * time.Millisecond)
	}
	st := boardChromeFor(o.Theme)
	drawerW := min(float32(600), max(float32(0), winW-24))
	drawerH := min(float32(460), max(float32(0), winH-bottom-58))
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
			if stamp := formatRunHistoryTime(tr, c.Now()); stamp != "" {
				summary += " · " + stamp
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
					b.StopAIRun(tr.RunNumber)
				}
			} else if !b.ReadOnly && boardFlatButton(c, "drawer-rerun", i18n.T("重新运行"), false, st).Height(26).PaddingX(8).Clicked() {
				b.RunAI(tr.TargetIDs, tr.IncludeUpstream, true, o)
			}
			if boardIconButton(c, "drawer-close", "close", i18n.T("关闭"), false).Size(26, 26).Clicked() {
				s.runDrawerOpen = false
			}
		})

		if compact {
			ui.Row(c.Key("compact-tabs")).Padding(0, 12, 6, 12).Shrink(0).Children(tabs)
		}
		if len(all) > 1 {
			ui.Box(c.Key("runs-div-top")).Height(1).WidthPercent(100).Background(st.divider)
			ordered := make([]*boardAIRunTrace, 0, len(all))
			for idx := len(all) - 1; idx >= 0; idx-- {
				if all[idx].Running {
					ordered = append(ordered, all[idx])
				}
			}
			for idx := len(all) - 1; idx >= 0; idx-- {
				if !all[idx].Running {
					ordered = append(ordered, all[idx])
				}
			}
			visible, overflow, showRetention := splitRunHistoryRow(ordered, tr, drawerW)
			ui.Row(c.Key("drawer-runs")).Height(36).Shrink(0).Padding(6, 12).Gap(6).AlignItems(ui.Center).Children(func() {
				chipTextMaxW := min(float32(180), max(float32(80), drawerW-56))
				for _, item := range visible {
					active := item == tr
					_, itemDot, _ := item.statusSummary(st, o.Theme)
					chipLabel := fmt.Sprintf("#%d · %s", item.RunNumber, item.shortTitle())
					tip := chipLabel
					if stamp := formatRunHistoryTime(item, c.Now()); stamp != "" {
						tip += " · " + stamp
					}
					chip := ui.ButtonBase(c.Key(fmt.Sprintf("run-tab-%d", item.RunNumber))).
						Height(24).Padding(0, 8).Gap(5).Radius(6).AlignItems(ui.Center).
						Cursor(ui.CursorPointer).Focusable().
						Label(fmt.Sprintf(i18n.T("第 %d 次运行"), item.RunNumber)).
						Tooltip(tip)
					if len(overflow) > 0 && len(visible) == 1 {
						chip.MinWidth(0).Shrink(1)
					} else {
						chip.Shrink(0)
					}
					ink := st.text
					weight := 500
					if active {
						chip.Background(st.activeBg)
						ink = st.activeInk
						weight = 600
					} else if chip.Hovered() {
						chip.Background(st.hover)
					}
					chip.Children(func() {
						if item.Running {
							ui.Box(c.Key("spin")).Size(12, 12).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
								b.paintCompactRunSpinner(p, r, st.activeInk)
							})
						} else {
							ui.Box(c.Key("dot")).Size(6, 6).Radius(999).Background(itemDot).Shrink(0)
						}
						ui.Text(c, chipLabel).FontSize(11.5).FontWeight(weight).FontFeatures("tnum").TextColor(ink).SingleLine().MaxWidth(chipTextMaxW)
					})
					if chip.Clicked() && !active {
						s.runSelectedSeq = item.RunNumber
						s.runDrawerSelected = ""
					}
				}
				ui.Spacer(c)
				if len(overflow) > 0 {
					selectedInOverflow := false
					for _, item := range overflow {
						if item == tr {
							selectedInOverflow = true
							break
						}
					}
					moreLabel := fmt.Sprintf(i18n.T("更多 %d"), len(overflow))
					moreBtn := ui.ButtonBase(c.Key("drawer-runs-more")).
						Height(24).Padding(0, 8).Gap(4).Radius(6).AlignItems(ui.Center).Shrink(0).
						Cursor(ui.CursorPointer).Focusable().Role(ui.RoleMenuButton).
						Label(i18n.T("更多运行历史")).
						Tooltip(i18n.T("查看更早的运行记录，历史保留最新 20 个任务"))
					moreInk := st.muted
					moreWeight := 500
					if selectedInOverflow {
						moreBtn.Background(st.activeBg)
						moreInk = st.activeInk
						moreWeight = 600
					} else if moreBtn.Hovered() {
						moreBtn.Background(st.hover)
						moreInk = st.text
					}
					moreBtn.Children(func() {
						ui.Text(c, moreLabel).FontSize(11.5).FontWeight(moreWeight).FontFeatures("tnum").TextColor(moreInk).NoWrap()
						ui.Icon(c, iconChevron).FontSize(12).TextColor(moreInk).Shrink(0)
					})
					chrome.Menu(c, moreBtn, func(m *ui.Menu) {
						for _, item := range overflow {
							itemTitle := fmt.Sprintf("#%d · %s", item.RunNumber, item.shortTitle())
							mi := m.Item(itemTitle).Radio(item == tr)
							if meta := formatRunOverflowSubtitle(item, c.Now()); meta != "" {
								mi.Subtitle(meta)
							}
							if mi.Chosen() && item != tr {
								s.runSelectedSeq = item.RunNumber
								s.runDrawerSelected = ""
							}
						}
						m.Separator()
						m.Item(i18n.T("历史保留最新 20 个任务")).Disabled(true)
					}, ui.PopoverMenuButtonOptions{
						At:   ui.AnchorBottomEnd,
						Self: ui.AnchorTopEnd,
						Panel: func(panel ui.Element) {
							panel.MaxHeight(320)
						},
					})
				} else if showRetention {
					ui.Text(c, i18n.T("历史保留最新 20 个任务")).FontSize(11).TextColor(st.muted).AlignSelf(ui.Center).NoWrap().Shrink(0)
				}
			})
			ui.Box(c.Key("runs-div-bottom")).Height(1).WidthPercent(100).Background(st.divider)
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
	stepDur := step.Duration
	if step.Status == "running" && !step.StartedAt.IsZero() {
		stepDur = c.Now().Sub(step.StartedAt)
	}
	if duration := formatRunDuration(stepDur); duration != "" {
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

func formatRunHistoryTime(tr *boardAIRunTrace, now time.Time) string {
	if tr == nil || tr.Running {
		return ""
	}
	ts := recordTimestamp(tr.StartedAt, tr.EndedAt)
	if ts.IsZero() {
		return ""
	}
	localTS := ts.In(now.Location())
	localNow := now.In(now.Location())
	if localTS.Year() == localNow.Year() && localTS.YearDay() == localNow.YearDay() {
		return ""
	}
	return localTS.Format("01-02 15:04")
}

func splitRunHistoryRow(ordered []*boardAIRunTrace, selected *boardAIRunTrace, drawerW float32) (visible, overflow []*boardAIRunTrace, showRetention bool) {
	if len(ordered) == 0 {
		return nil, nil, false
	}
	const (
		rowPaddingX = float32(24)
		chipGap     = float32(6)
	)
	innerW := max(float32(0), drawerW-rowPaddingX)
	chipTextMaxW := min(float32(180), max(float32(80), drawerW-56))
	widths := make([]float32, len(ordered))
	totalW := float32(0)
	for idx, item := range ordered {
		widths[idx] = measureRunHistoryChipWidth(item, item == selected, chipTextMaxW)
		if idx > 0 {
			totalW += chipGap
		}
		totalW += widths[idx]
	}
	retW, _ := ui.ShapeText(i18n.T("历史保留最新 20 个任务"), ui.Font{Family: "system-ui", Size: 11}, 0).Size()
	if totalW <= innerW {
		return ordered, nil, totalW+chipGap+float32(math.Ceil(float64(retW)))+8 <= innerW
	}
	moreSample := fmt.Sprintf(i18n.T("更多 %d"), len(ordered)-1)
	moreTextW, _ := ui.ShapeText(moreSample, ui.Font{Family: "system-ui", Size: 11.5, Weight: 600}, 0).Size()
	moreW := float32(16) + float32(math.Ceil(float64(moreTextW))) + 4 + 12 + 4
	usedW := widths[0]
	keep := 1
	for idx := 1; idx < len(ordered); idx++ {
		nextW := usedW + chipGap + widths[idx]
		if nextW+chipGap+moreW > innerW {
			break
		}
		usedW = nextW
		keep = idx + 1
	}
	return ordered[:keep], ordered[keep:], false
}

func measureRunHistoryChipWidth(item *boardAIRunTrace, active bool, chipTextMaxW float32) float32 {
	label := fmt.Sprintf("#%d · %s", item.RunNumber, item.shortTitle())
	weight := 500
	if active {
		weight = 600
	}
	tw, _ := ui.ShapeText(label, ui.Font{Family: "system-ui", Size: 11.5, Weight: weight}, 0).Size()
	iconW := float32(6)
	if item.Running {
		iconW = 12
	}
	return 16 + iconW + 5 + min(chipTextMaxW, float32(math.Ceil(float64(tw)))+2)
}

func formatRunOverflowSubtitle(tr *boardAIRunTrace, now time.Time) string {
	if tr == nil {
		return ""
	}
	finished, failed, stopped := tr.counts()
	var parts []string
	switch {
	case tr.Running:
		parts = append(parts, i18n.T("运行中"))
	case failed > 0:
		parts = append(parts, i18n.T("失败"))
	case stopped > 0:
		parts = append(parts, i18n.T("已停止"))
	}
	parts = append(parts, fmt.Sprintf("%d/%d", finished, len(tr.Steps)))
	if dur := formatRunDuration(tr.elapsed(now)); dur != "" {
		parts = append(parts, dur)
	}
	if stamp := formatRunHistoryTime(tr, now); stamp != "" {
		parts = append(parts, stamp)
	}
	return strings.Join(parts, " · ")
}
