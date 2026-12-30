package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
)

const (
	oneBotConversationVersion  = 1
	oneBotMaxConversationBytes = 32 << 20
)

type oneBotConversation struct {
	AssistantID   string            `json:"assistantId,omitempty"`
	ModelRef      *prefs.AIModelRef `json:"modelRef,omitempty"`
	Version       int               `json:"version"`
	ID            string            `json:"id"`
	SpaceID       string            `json:"space"`
	Title         string            `json:"title"`
	TitleSource   string            `json:"titleSource,omitempty"`
	Pinned        bool              `json:"pinned,omitempty"`
	Preview       string            `json:"preview,omitempty"`
	Created       time.Time         `json:"created"`
	Updated       time.Time         `json:"updated"`
	Source        string            `json:"source,omitempty"`
	ContextStart  int               `json:"contextStart,omitempty"`
	ContextTokens int               `json:"contextTokens,omitempty"`
	CachedTokens  int               `json:"cachedTokens,omitempty"`
	TotalInput    int               `json:"totalInput,omitempty"`
	TotalOutput   int               `json:"totalOutput,omitempty"`
	History       []agent.Message   `json:"history,omitempty"`
	ActiveHistory []agent.Message   `json:"activeHistory,omitempty"`
	Turns         []oneBotSavedTurn `json:"turns"`
}

type oneBotSavedTurn struct {
	PlanOnly        bool                    `json:"planOnly,omitempty"`
	Review          bool                    `json:"review,omitempty"`
	Assistant       *prefs.Assistant        `json:"assistant,omitempty"`
	Model           string                  `json:"model,omitempty"`
	Question        string                  `json:"question"`
	Quotes          []oneBotQuote           `json:"quotes,omitempty"`
	Attachments     []oneBotAttachmentBadge `json:"attachments,omitempty"`
	Start           int                     `json:"start"`
	ContextBreak    bool                    `json:"contextBreak,omitempty"`
	ContextNotice   string                  `json:"contextNotice,omitempty"`
	Reasoning       string                  `json:"reasoning,omitempty"`
	ThinkDurationMS int64                   `json:"thinkDurationMs,omitempty"`
	DurationMS      int64                   `json:"durationMs,omitempty"`
	Steps           []oneBotSavedStep       `json:"steps,omitempty"`
	Answer          string                  `json:"answer,omitempty"`
	FinishReason    string                  `json:"finishReason,omitempty"`
	Stopped         bool                    `json:"stopped,omitempty"`
	Error           string                  `json:"error,omitempty"`
	EditTaskID      string                  `json:"editTaskId,omitempty"`
}

type oneBotSavedStep struct {
	Call       agent.ToolCall `json:"call"`
	Done       bool           `json:"done"`
	Failed     bool           `json:"failed,omitempty"`
	Result     string         `json:"result,omitempty"`
	DurationMS int64          `json:"durationMs,omitempty"`
}

type oneBotConversationSummary struct {
	ID         string
	SpaceID    string
	Title      string
	Preview    string
	SearchText string
	Pinned     bool
	TurnCount  int
	Created    time.Time
	Updated    time.Time
}

var (
	oneBotCiteTagRe = regexp.MustCompile(`\[[^\[\]\n]+#L\d+(?:-\d+)?\]`)
	oneBotMdMarkRe  = regexp.MustCompile("[#*`>_~]+")
)

func isSafeOneBotID(id string) bool {
	if id == "" || len(id) > 128 {
		return false
	}
	for i := range len(id) {
		ch := id[i]
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == '_') {
			return false
		}
	}
	return true
}

func (ob *qaState) clockNow() time.Time {
	if !ob.host.clock().IsZero() {
		return ob.host.clock()
	}
	return time.Now()
}

func (ob *qaState) oneBotConversationDir() string {
	if ob.host.appConfig().ConfigDir == "" {
		return ""
	}
	return filepath.Join(ob.host.appConfig().ConfigDir, "onebot", "conversations")
}

func collapseSingleLine(s string, maxRunes int) string {
	s = strings.Join(strings.Fields(s), " ")
	if maxRunes <= 0 {
		return s
	}
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "…"
}

func oneBotConversationTitle(turns []*qaTurn) string {
	for _, turn := range turns {
		if q := collapseSingleLine(turn.question, 120); q != "" {
			return q
		}
		if len(turn.attachments) > 0 {
			names := make([]string, 0, len(turn.attachments))
			for _, att := range turn.attachments {
				if att.Name != "" {
					names = append(names, att.Name)
				}
			}
			if q := collapseSingleLine(strings.Join(names, ", "), 120); q != "" {
				return q
			}
		}
	}
	return ""
}

func oneBotConversationPreview(turns []*qaTurn) string {
	for i := len(turns) - 1; i >= 0; i-- {
		turn := turns[i]
		raw := strings.TrimSpace(turn.answer)
		if raw == "" && turn.edit != nil && turn.edit.Selected >= 0 && turn.edit.Selected < len(turn.edit.Candidates) {
			raw = strings.TrimSpace(turn.edit.Candidates[turn.edit.Selected].Text)
		}
		if raw == "" {
			continue
		}
		cleaned := oneBotCiteTagRe.ReplaceAllString(raw, "")
		cleaned = oneBotMdMarkRe.ReplaceAllString(cleaned, " ")
		if preview := collapseSingleLine(cleaned, 120); preview != "" {
			return preview
		}
	}
	return ""
}

func sanitizeOneBotHistoryMessages(msgs []agent.Message) []agent.Message {
	if len(msgs) == 0 {
		return nil
	}
	out := make([]agent.Message, len(msgs))
	for i, m := range msgs {
		copied := m
		if len(m.Calls) > 0 {
			copied.Calls = append([]agent.ToolCall(nil), m.Calls...)
		}
		if len(m.Parts) > 0 {
			var parts []agent.ContentPart
			for _, p := range m.Parts {
				// Drop large inline binary payloads so saved history files stay
				// compact and remain valid when replayed in follow-up turns.
				if p.Data != "" {
					continue
				}
				parts = append(parts, p)
			}
			copied.Parts = parts
		}
		out[i] = copied
	}
	return out
}

func sortOneBotSummaries(list []oneBotConversationSummary) {
	slices.SortFunc(list, func(x, y oneBotConversationSummary) int {
		if x.Pinned != y.Pinned {
			if x.Pinned {
				return -1
			}
			return 1
		}
		if cmp := y.Updated.Compare(x.Updated); cmp != 0 {
			return cmp
		}
		if cmp := y.Created.Compare(x.Created); cmp != 0 {
			return cmp
		}
		return strings.Compare(y.ID, x.ID)
	})
}

func (ob *qaState) upsertOneBotHistorySummary(sum oneBotConversationSummary) {
	for i := range ob.history {
		if ob.history[i].ID == sum.ID {
			ob.history[i] = sum
			sortOneBotSummaries(ob.history)
			return
		}
	}
	ob.history = append(ob.history, sum)
	sortOneBotSummaries(ob.history)
}

func (ob *qaState) saveOneBotConversation(spaceID string, s *qaSession) {
	if s == nil || s.deleted || len(s.turns) == 0 || spaceID == "" {
		return
	}
	dir := ob.oneBotConversationDir()
	if dir == "" {
		return
	}
	now := ob.clockNow()
	if s.id == "" {
		s.id = model.NewID()
		s.created = now
	}
	if s.created.IsZero() {
		s.created = now
	}
	s.spaceID = spaceID
	s.updated = now

	savedTurns := make([]oneBotSavedTurn, len(s.turns))
	for i, turn := range s.turns {
		st := oneBotSavedTurn{
			PlanOnly:        turn.planOnly,
			Review:          turn.review,
			Assistant:       turn.assistant,
			Model:           turn.model,
			Question:        turn.question,
			Quotes:          append([]oneBotQuote(nil), turn.quotes...),
			Attachments:     append([]oneBotAttachmentBadge(nil), turn.attachments...),
			Start:           turn.start,
			ContextBreak:    turn.contextBreakAfter,
			ContextNotice:   turn.contextNotice,
			Reasoning:       turn.reasoning,
			ThinkDurationMS: turn.thinkDuration.Milliseconds(),
			DurationMS:      turn.duration.Milliseconds(),
			Answer:          turn.answer,
			FinishReason:    turn.finishReason,
			Stopped:         turn.stopped,
		}
		if turn.err != nil {
			st.Error = turn.err.Error()
		}
		if turn.edit != nil && isSafeOneBotID(turn.edit.ID) {
			st.EditTaskID = turn.edit.ID
		}
		if len(turn.steps) > 0 {
			st.Steps = make([]oneBotSavedStep, len(turn.steps))
			for j, step := range turn.steps {
				st.Steps[j] = oneBotSavedStep{
					Call:       step.call,
					Done:       step.done,
					Failed:     step.failed,
					Result:     step.result,
					DurationMS: step.duration.Milliseconds(),
				}
			}
		}
		savedTurns[i] = st
	}

	title := s.title
	if title == "" {
		title = oneBotConversationTitle(s.turns)
	}
	conv := oneBotConversation{
		AssistantID:   s.assistantID,
		ModelRef:      s.modelRef,
		Version:       oneBotConversationVersion,
		ID:            s.id,
		SpaceID:       spaceID,
		Title:         title,
		TitleSource:   s.titleSource,
		Pinned:        s.pinned,
		Preview:       oneBotConversationPreview(s.turns),
		Created:       s.created,
		Updated:       s.updated,
		Source:        s.source,
		ContextStart:  s.contextStart,
		ContextTokens: s.contextTokens,
		CachedTokens:  s.cachedTokens,
		TotalInput:    s.totalInput,
		TotalOutput:   s.totalOutput,
		History:       sanitizeOneBotHistoryMessages(s.history),
		ActiveHistory: sanitizeOneBotHistoryMessages(s.activeHistory),
		Turns:         savedTurns,
	}
	data, err := json.MarshalIndent(conv, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return
	}
	if err := fsutil.WriteFileAtomic(filepath.Join(dir, s.id+".json"), data, 0600); err != nil {
		return
	}
	ob.upsertOneBotHistorySummary(oneBotConversationSummary{
		ID:         conv.ID,
		SpaceID:    conv.SpaceID,
		Title:      conv.Title,
		Preview:    conv.Preview,
		SearchText: buildOneBotSearchText(conv.Turns),
		Pinned:     conv.Pinned,
		TurnCount:  len(conv.Turns),
		Created:    conv.Created,
		Updated:    conv.Updated,
	})
}

func readOneBotConversationSummaries(dir string) ([]oneBotConversationSummary, error) {
	if dir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []oneBotConversationSummary
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		info, err := entry.Info()
		if err != nil || info.Size() > oneBotMaxConversationBytes {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		var conv oneBotConversation
		if json.Unmarshal(data, &conv) != nil || conv.Version != oneBotConversationVersion || !isSafeOneBotID(conv.ID) || len(conv.Turns) == 0 {
			continue
		}
		updated := conv.Updated
		if updated.IsZero() {
			updated = conv.Created
		}
		out = append(out, oneBotConversationSummary{
			ID:         conv.ID,
			SpaceID:    conv.SpaceID,
			Title:      conv.Title,
			Preview:    conv.Preview,
			SearchText: buildOneBotSearchText(conv.Turns),
			Pinned:     conv.Pinned,
			TurnCount:  len(conv.Turns),
			Created:    conv.Created,
			Updated:    updated,
		})
	}
	sortOneBotSummaries(out)
	return out, nil
}

func (ob *qaState) toggleOneBotHistory() {
	ob.historyOpen = !ob.historyOpen
	ob.historyConfirmClear = false
	if ob.historyOpen {
		ob.editHistoryOpen = false
		ob.editOptionsOpen = false
		ob.loadOneBotConversations()
	}
}

func (ob *qaState) loadOneBotConversations() {
	dir := ob.oneBotConversationDir()
	ob.historyEpoch++
	epoch := ob.historyEpoch
	ob.historyErr = nil
	if dir == "" {
		ob.history = nil
		ob.historyLoaded = true
		ob.historyLoading = false
		return
	}
	if ob.host.window() != nil && !ob.sync {
		ob.historyLoading = true
		win := ob.host.window()
		go func() {
			list, err := readOneBotConversationSummaries(dir)
			windowUpdate(win)(func() {
				if ob.historyEpoch != epoch {
					return
				}
				ob.historyLoading = false
				ob.historyLoaded = true
				ob.historyErr = err
				if err == nil {
					ob.history = list
				}
			})
		}()
		return
	}
	list, err := readOneBotConversationSummaries(dir)
	ob.historyLoading = false
	ob.historyLoaded = true
	ob.historyErr = err
	if err == nil {
		ob.history = list
	}
}

func (ob *qaState) loadOneBotTaskByID(id string) *oneBotTask {
	if !isSafeOneBotID(id) || ob.host.appConfig().ConfigDir == "" {
		return nil
	}
	p := filepath.Join(ob.host.appConfig().ConfigDir, "onebot", "tasks", id+".json")
	info, err := os.Stat(p)
	if err != nil || info.IsDir() || info.Size() > oneBotMaxConversationBytes {
		return nil
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	var task oneBotTask
	if json.Unmarshal(data, &task) != nil || task.Version != 1 {
		return nil
	}
	for _, candidate := range task.Candidates {
		for _, ch := range candidate.Changes {
			ch.Receipt = task.Receipts[ch.Batch]
		}
	}
	return &task
}

func (ob *qaState) openOneBotConversation(spaceID, id string) {
	if !isSafeOneBotID(id) || spaceID == "" {
		return
	}
	cur := ob.qaSession(spaceID)
	if cur.id == id && len(cur.turns) > 0 {
		ob.historyOpen = false
		ob.historyConfirmClear = false
		return
	}
	dir := ob.oneBotConversationDir()
	if dir == "" {
		return
	}
	data, err := os.ReadFile(filepath.Join(dir, id+".json"))
	if err != nil {
		ob.host.notify("%s", i18n.T("无法打开历史对话：")+err.Error())
		if errors.Is(err, os.ErrNotExist) {
			ob.history = slices.DeleteFunc(ob.history, func(s oneBotConversationSummary) bool { return s.ID == id })
		}
		return
	}
	var conv oneBotConversation
	if err := json.Unmarshal(data, &conv); err != nil || conv.Version != oneBotConversationVersion || len(conv.Turns) == 0 {
		ob.host.notify("%s", i18n.T("无法打开历史对话：记录格式无效"))
		return
	}

	// Preserve and stop the current conversation before switching.
	cur.runID++
	cur.cancelPendingQuestion()
	cur.cancelSuggestion()
	if cur.cancel != nil {
		cur.cancel()
		if len(cur.turns) > 0 && cur.turns[len(cur.turns)-1].running {
			cur.turns[len(cur.turns)-1].running = false
			cur.turns[len(cur.turns)-1].stopped = true
		}
	}
	if len(cur.turns) > 0 {
		ob.saveOneBotConversation(spaceID, cur)
	}
	if ob.editTask != nil && (ob.editTask.Running || ob.editTask.Applying) {
		ob.stopOneBotEdit()
	}

	turns := make([]*qaTurn, len(conv.Turns))
	for i, st := range conv.Turns {
		turn := &qaTurn{
			planOnly:          st.PlanOnly,
			review:            st.Review,
			assistant:         st.Assistant,
			model:             st.Model,
			question:          st.Question,
			quotes:            append([]oneBotQuote(nil), st.Quotes...),
			attachments:       append([]oneBotAttachmentBadge(nil), st.Attachments...),
			start:             st.Start,
			contextBreakAfter: st.ContextBreak,
			contextNotice:     st.ContextNotice,
			reasoning:         st.Reasoning,
			thinkDuration:     time.Duration(st.ThinkDurationMS) * time.Millisecond,
			duration:          time.Duration(st.DurationMS) * time.Millisecond,
			answer:            st.Answer,
			finishReason:      st.FinishReason,
			stopped:           st.Stopped,
		}
		if st.Error != "" {
			turn.err = errors.New(st.Error)
		}
		if len(st.Steps) > 0 {
			turn.steps = make([]*qaStep, len(st.Steps))
			for j, step := range st.Steps {
				turn.steps[j] = &qaStep{
					call:     step.Call,
					done:     step.Done,
					failed:   step.Failed,
					result:   step.Result,
					duration: time.Duration(step.DurationMS) * time.Millisecond,
				}
			}
		}
		if st.EditTaskID != "" {
			turn.edit = ob.loadOneBotTaskByID(st.EditTaskID)
		}
		turn.stream.sync(turn.answer, ob.clockNow())
		turns[i] = turn
	}

	loaded := &qaSession{
		assistantID:   conv.AssistantID,
		modelRef:      conv.ModelRef,
		id:            conv.ID,
		title:         conv.Title,
		titleSource:   conv.TitleSource,
		pinned:        conv.Pinned,
		spaceID:       spaceID,
		created:       conv.Created,
		updated:       conv.Updated,
		source:        conv.Source,
		contextStart:  min(max(conv.ContextStart, 0), len(conv.History)),
		contextTokens: conv.ContextTokens,
		cachedTokens:  conv.CachedTokens,
		totalInput:    conv.TotalInput,
		totalOutput:   conv.TotalOutput,
		history:       append([]agent.Message(nil), conv.History...),
		activeHistory: append([]agent.Message(nil), conv.ActiveHistory...),
		turns:         turns,
		list:          ui.ListState{FollowEnd: true, FollowAnimation: &ui.Smooth},
	}
	if loaded.contextStart == 0 {
		recomputeContextStart(loaded)
	}
	if loaded.title != "" && loaded.titleSource == "" {
		if derived := oneBotConversationTitle(turns); derived != "" && loaded.title != derived {
			loaded.titleSource = "manual"
		} else {
			loaded.title = ""
		}
	}
	ob.sessions[spaceID] = loaded
	ob.applyConversationModel(conv.ModelRef)
	ob.cancelInlineRenameConversation()
	ob.editTask = nil
	ob.editMode = false
	ob.editFollow = false
	ob.attachments = nil
	ob.quotes = nil
	ob.historyOpen = false
	ob.historyConfirmClear = false
	ob.focusInput = true
}

func (ob *qaState) archiveOneBotCompaction(sessionID string, msgs []agent.Message) {
	cfgDir := ob.host.appConfig().ConfigDir
	if cfgDir == "" || !isSafeOneBotID(sessionID) || len(msgs) == 0 {
		return
	}
	dir := filepath.Join(cfgDir, "onebot", "compactions")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	payload := struct {
		Version  int             `json:"version"`
		Session  string          `json:"session"`
		Archived time.Time       `json:"archived"`
		Messages []agent.Message `json:"messages"`
	}{
		Version:  1,
		Session:  sessionID,
		Archived: ob.clockNow(),
		Messages: sanitizeOneBotHistoryMessages(msgs),
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return
	}
	name := fmt.Sprintf("%s-%d.json", sessionID, ob.clockNow().UnixNano())
	_ = fsutil.WriteFileAtomic(filepath.Join(dir, name), data, 0o600)
}

func (ob *qaState) deleteOneBotConversation(spaceID, id string) {
	if !isSafeOneBotID(id) {
		return
	}
	ob.cancelConversationRename(id)
	if dir := ob.oneBotConversationDir(); dir != "" {
		if err := os.Remove(filepath.Join(dir, id+".json")); err != nil && !errors.Is(err, os.ErrNotExist) {
			ob.host.notify("%s", i18n.T("无法删除历史记录：")+err.Error())
			return
		}
	}
	if cur := ob.sessions[spaceID]; cur != nil && cur.id == id {
		if cur.cancel != nil {
			cur.cancel()
		}
		cur.deleted = true
		ob.sessions[spaceID] = &qaSession{spaceID: spaceID, list: ui.ListState{FollowEnd: true, FollowAnimation: &ui.Smooth}}
		if sp := ob.qaActiveSpace(); sp != nil && sp.ID == spaceID {
			if ob.editTask != nil && (ob.editTask.Running || ob.editTask.Applying) {
				ob.stopOneBotEdit()
			}
			ob.editTask = nil
			ob.editMode = false
			ob.editFollow = false
			ob.attachments = nil
			ob.quotes = nil
		}
	}
	ob.history = slices.DeleteFunc(ob.history, func(s oneBotConversationSummary) bool { return s.ID == id })
}

func (ob *qaState) clearOneBotConversations(spaceID string) {
	if spaceID == "" {
		return
	}
	dir := ob.oneBotConversationDir()
	seen := map[string]bool{}
	var ids []string
	for _, item := range ob.history {
		if item.SpaceID == spaceID && isSafeOneBotID(item.ID) && !seen[item.ID] {
			seen[item.ID] = true
			ids = append(ids, item.ID)
		}
	}
	if cur := ob.sessions[spaceID]; cur != nil && isSafeOneBotID(cur.id) && !seen[cur.id] {
		seen[cur.id] = true
		ids = append(ids, cur.id)
	}
	deleted := map[string]bool{}
	var firstErr error
	for _, id := range ids {
		ob.cancelConversationRename(id)
		if dir != "" {
			if err := os.Remove(filepath.Join(dir, id+".json")); err != nil && !errors.Is(err, os.ErrNotExist) {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
		}
		deleted[id] = true
	}
	if cur := ob.sessions[spaceID]; cur != nil && (cur.id == "" || deleted[cur.id]) {
		cur.runID++
		cur.cancelPendingQuestion()
		cur.cancelSuggestion()
		if cur.cancel != nil {
			cur.cancel()
		}
		cur.deleted = true
		ob.sessions[spaceID] = &qaSession{spaceID: spaceID, list: ui.ListState{FollowEnd: true, FollowAnimation: &ui.Smooth}}
		if sp := ob.qaActiveSpace(); sp != nil && sp.ID == spaceID {
			if ob.editTask != nil && (ob.editTask.Running || ob.editTask.Applying) {
				ob.stopOneBotEdit()
			}
			ob.editTask = nil
			ob.editMode = false
			ob.editFollow = false
			ob.attachments = nil
			ob.quotes = nil
		}
	}
	ob.history = slices.DeleteFunc(ob.history, func(s oneBotConversationSummary) bool { return deleted[s.ID] })
	ob.historyConfirmClear = false
	ob.historyQuery = ""
	if firstErr != nil {
		ob.host.notify("%s", i18n.T("无法删除历史记录：")+firstErr.Error())
	}
}

func (ob *qaState) deleteOneBotEditTask(id string) {
	if !isSafeOneBotID(id) {
		return
	}
	if ob.host.appConfig().ConfigDir != "" {
		p := filepath.Join(ob.host.appConfig().ConfigDir, "onebot", "tasks", id+".json")
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			ob.host.notify("%s", i18n.T("无法删除历史记录：")+err.Error())
			return
		}
	}
	ob.editHistory = slices.DeleteFunc(ob.editHistory, func(t *oneBotTask) bool { return t.ID == id })
}

func (ob *qaState) togglePinOneBotConversation(spaceID, id string) {
	if !isSafeOneBotID(id) {
		return
	}
	if cur := ob.sessions[spaceID]; cur != nil && cur.id == id {
		cur.pinned = !cur.pinned
		ob.saveOneBotConversation(spaceID, cur)
		return
	}
	dir := ob.oneBotConversationDir()
	if dir == "" {
		return
	}
	p := filepath.Join(dir, id+".json")
	data, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var conv oneBotConversation
	if json.Unmarshal(data, &conv) != nil || conv.Version != oneBotConversationVersion {
		return
	}
	conv.Pinned = !conv.Pinned
	encoded, err := json.MarshalIndent(conv, "", "  ")
	if err != nil {
		return
	}
	if fsutil.WriteFileAtomic(p, encoded, 0o600) != nil {
		return
	}
	for i := range ob.history {
		if ob.history[i].ID == id {
			ob.history[i].Pinned = conv.Pinned
			sortOneBotSummaries(ob.history)
			break
		}
	}
}

func (ob *qaState) oneBotSpaceTitle(spaceID string) string {
	if sp := ob.qaSpaceByID(spaceID); sp != nil && sp.Name != "" {
		return sp.Name
	}
	return ""
}

func (ob *qaState) oneBotHistoryItems(spaceID, query string) (allCount int, filtered []oneBotConversationSummary) {
	q := strings.ToLower(strings.TrimSpace(query))
	allSpaces := ob.historyScope == 1
	for _, item := range ob.history {
		if !allSpaces && item.SpaceID != spaceID {
			continue
		}
		allCount++
		if q == "" {
			filtered = append(filtered, item)
			continue
		}
		title := item.Title
		if title == "" {
			title = i18n.T("未命名对话")
		}
		spName := ob.oneBotSpaceTitle(item.SpaceID)
		corpus := title + "\n" + item.Preview + "\n" + spName + "\n" + item.SearchText
		if matchAllQueryTerms(corpus, q) {
			filtered = append(filtered, item)
		}
	}
	return allCount, filtered
}

func (ob *qaState) oneBotHistoryPanel(c *ui.Context, spaceID string, s *qaSession) {
	t := c.Theme()
	if c.Shortcut(0, ui.KeyEscape) {
		switch {
		case ob.renameEditID != "":
			ob.cancelInlineRenameConversation()
		case ob.historyConfirmClear:
			ob.historyConfirmClear = false
		case ob.historyQuery != "":
			ob.historyQuery = ""
		default:
			ob.historyOpen = false
			return
		}
	}

	total, items := ob.oneBotHistoryItems(spaceID, ob.historyQuery)

	ui.Column(c.Key("qa-history-panel")).Grow(1).MinHeight(0).Children(func() {
		ui.Row(c.Key("qa-history-head")).Padding(12, 16, 12, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			if iconButton(c, "qa-history-back", iconBack, i18n.T("返回对话"), i18n.T("返回对话"), false).Size(26, 26).Clicked() {
				ob.historyOpen = false
				ob.historyConfirmClear = false
			}
			ui.Text(c, i18n.T("历史记录")).FontSize(13).FontWeight(600).NoWrap()
			if total > 0 {
				ui.Box(c.Key("qa-history-count")).Padding(4, 8).Radius(8).Background(t.Text.Alpha(0.06)).Shrink(0).Children(func() {
					ui.Text(c, fmt.Sprint(total)).FontSize(11).FontWeight(500).TextColor(t.TextMuted).NoWrap()
				})
			}
			ui.Spacer(c)
			if len(ob.host.spaces().Spaces) > 1 {
				ui.Row(c.Key("qa-history-scope")).Height(30).Padding(4).Gap(chrome.ChoiceGap).Radius(controlRadius).Background(t.Text.Alpha(0.05)).AlignItems(ui.Center).Children(func() {
					for i, lbl := range []string{i18n.T("本空间"), i18n.T("全部")} {
						active := ob.historyScope == i
						tab := ui.Row(c.Key(i)).Height(22).Padding(0, 8).Radius(controlRadius - 1).AlignItems(ui.Center).
							Cursor(ui.CursorPointer).Focusable().Role(ui.RoleTab).Selected(active).Label(lbl)
						ink := t.TextMuted
						if active {
							tab.Background(t.Surface)
							ink = t.Text
						} else if tab.Hovered() {
							ink = t.Text
						}
						tab.Children(func() { ui.Text(c, lbl).FontSize(11.5).FontWeight(500).TextColor(ink).NoWrap() })
						if tab.Clicked() {
							ob.historyScope = i
							ob.historyConfirmClear = false
						}
					}
				})
			}
			if total > 0 && !ob.historyLoading && ob.historyScope == 0 {
				if ob.historyConfirmClear {
					if quietOneBotAction(c, "qa-history-clear-cancel", i18n.T("取消")).Clicked() {
						ob.historyConfirmClear = false
					}
					confirm := ui.Row(c.Key("qa-history-clear-confirm")).Height(26).Padding(4, 12).Radius(8).AlignItems(ui.Center).
						Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(i18n.T("确认清空"))
					fill := t.Danger.Alpha(0.12)
					if confirm.Hovered() {
						fill = t.Danger.Alpha(0.20)
					}
					confirm.Background(fill).Children(func() {
						ui.Text(c, i18n.T("确认清空")).FontSize(12).FontWeight(600).TextColor(t.Danger).NoWrap()
					})
					if confirm.Clicked() {
						ob.clearOneBotConversations(spaceID)
					}
				} else {
					clr := ui.Row(c.Key("qa-history-clear")).Height(26).Padding(4, 8).Radius(8).AlignItems(ui.Center).
						Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(i18n.T("清空"))
					ink := t.TextMuted
					if clr.Hovered() {
						ink = t.Danger
						clr.Background(t.Danger.Alpha(0.08))
					}
					clr.Children(func() {
						ui.Text(c, i18n.T("清空")).FontSize(12).TextColor(ink).NoWrap()
					})
					if clr.Clicked() {
						ob.historyConfirmClear = true
					}
				}
			}
		})

		if ob.historyLoading {
			ui.Column(c.Key("qa-history-loading")).Grow(1).Center().Gap(16).Padding(32).Children(func() {
				ui.Spinner(c).Size(18, 18)
				ui.Text(c, i18n.T("正在加载历史记录")).FontSize(12.5).TextColor(t.TextMuted)
			})
			return
		}

		if ob.historyErr != nil {
			ui.Column(c.Key("qa-history-error")).Grow(1).Center().Gap(16).Padding(32).Children(func() {
				ui.Column(c).Gap(12).Padding(20, 20).Radius(12).AlignItems(ui.Center).MaxWidth(280).
					Background(t.Danger.Alpha(0.08)).Children(func() {
					ui.Icon(c, iconAlert).FontSize(16).TextColor(t.Danger)
					ui.Text(c, i18n.T("无法读取历史记录：")+ob.historyErr.Error()).FontSize(12).LineHeight(1.45).TextColor(t.Danger).TextAlign(ui.Center)
					if chrome.Button(c.Key("qa-history-retry"), i18n.T("重试")).Clicked() {
						ob.loadOneBotConversations()
					}
				})
			})
			return
		}

		if total == 0 {
			ui.Column(c.Key("qa-history-empty")).Grow(1).Center().Gap(16).Padding(36, 28).Children(func() {
				ui.Box(c.Key("qa-history-empty-badge")).Size(40, 40).Center().Children(func() {
					ui.Icon(c, iconHistory).FontSize(18).TextColor(t.TextMuted)
				})
				ui.Text(c, i18n.T("还没有历史对话")).FontSize(14).FontWeight(600)
			})
			return
		}

		ui.Row(c.Key("qa-history-search-wrap")).Padding(12, 20, 8, 20).Children(func() {
			box := ui.Row(c.Key("qa-history-search-box")).Grow(1).MinWidth(0).Height(32).Padding(0, 12).Gap(8).Radius(8).
				AlignItems(ui.Center).Background(field(t)).Border(1, t.Border.Alpha(0.75))
			if box.FocusWithin() {
				box.Border(1, t.Accent.Alpha(0.45))
			}
			box.Children(func() {
				ui.Icon(c, iconSearch).FontSize(13).TextColor(t.TextMuted).Shrink(0)
				chrome.TextInput(c.Key("qa-history-search"), &ob.historyQuery).Grow(1).MinWidth(0).
					Border(0, t.Border).Background(ui.Color{}).Padding(0).
					Label(i18n.T("搜索历史对话")).Placeholder(i18n.T("搜索历史对话"))
				if ob.historyQuery != "" {
					clr := ui.Box(c.Key("qa-history-search-clear")).Size(20, 20).Radius(8).Center().Shrink(0).
						Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(i18n.T("清除搜索"))
					if clr.Hovered() {
						clr.Background(hoverFill(t))
					}
					clr.Children(func() { ui.Icon(c, iconX).FontSize(11).TextColor(t.TextMuted) })
					if clr.Clicked() {
						ob.historyQuery = ""
					}
				}
			})
		})

		if len(items) == 0 {
			ui.Column(c.Key("qa-history-nomatch")).Grow(1).Center().Gap(12).Padding(32).Children(func() {
				ui.Text(c, i18n.T("没有匹配的历史对话")).FontSize(13).TextColor(t.TextMuted)
				if quietOneBotAction(c, "qa-history-reset-search", i18n.T("清除搜索")).Clicked() {
					ob.historyQuery = ""
				}
			})
			return
		}

		list := ui.List(c.Key("qa-history-list-"+spaceID), &ob.historyList, len(items)).
			Grow(1).MinHeight(0).Padding(8, 16, 20, 16).Label(i18n.T("历史记录")).
			ItemKey(func(i int) any { return items[i].ID })
		list.Rows(func(row ui.ListRow) {
			c := row.Context
			item := items[row.Index]
			isCurrent := s != nil && s.id == item.ID && len(s.turns) > 0
			renaming := ob.isRenamingConversation(item.ID)
			editing := !ob.renameActive && ob.renameEditID == item.ID
			title := item.Title
			if title == "" {
				title = i18n.T("未命名对话")
			}

			ui.Column(c.Key("item-pad")).Padding(0, 0, 8, 0).Children(func() {
				card := ui.Row(c.Key("card")).Gap(8).Padding(8).Radius(panelRadius).AlignItems(ui.Center)
				// The current conversation is an accent tint; the others are
				// flat until the pointer is on them.
				var bg ui.Color
				if isCurrent {
					bg = navigationFill(t)
				} else if card.Hovered() {
					bg = hoverFill(t)
				}
				card.Background(bg).Children(func() {
					if editing {
						ui.Row(c.Key("rename-edit")).Grow(1).MinWidth(0).Gap(8).Padding(4, 4).AlignItems(ui.Center).Children(func() {
							input := chrome.TextInput(c.Key("input"), &ob.renameEditText).Grow(1).MinWidth(0).Height(28).Padding(4, 8).
								Placeholder(i18n.T("输入任务名称")).Label(i18n.T("任务名称"))
							if !ob.renameEditFocused {
								input.Focus()
							}
							left := ob.renameEditFocused && !input.Focused()
							if input.Focused() {
								ob.renameEditFocused = true
							}
							saveBtn := quietOneBotAction(c, "save", i18n.T("保存"))
							cancelBtn := quietOneBotAction(c, "cancel", i18n.T("取消"))
							switch {
							case cancelBtn.Clicked():
								ob.cancelInlineRenameConversation()
								return
							case saveBtn.Clicked(), input.Submitted(), left && !cancelBtn.Focused() && !cancelBtn.Hovered():
								ob.applyManualConversationTitle(spaceID, item.ID, ob.renameEditText)
								ob.cancelInlineRenameConversation()
								return
							}
						})
						return
					}
					body := ui.Column(c.Key("open")).Grow(1).MinWidth(0).Gap(4).Padding(8, 8).Radius(8).
						Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(title)
					if isCurrent {
						// The tint shows it; assistive technology hears it.
						body.Description(i18n.T("当前"))
					}
					body.Children(func() {
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							if item.Pinned {
								ui.Icon(c, iconPin).FontSize(11.5).TextColor(t.Accent).Shrink(0)
							}
							ui.Text(c, title).FontSize(13).FontWeight(500).SingleLine().Grow(1).MinWidth(0)
						})
						preview := item.Preview
						if ob.historyQuery != "" {
							if snip := extractHistoryMatchSnippet(item.SearchText, ob.historyQuery); snip != "" {
								preview = snip
							}
						}
						if preview != "" {
							ui.Text(c, preview).FontSize(11.5).TextColor(t.TextMuted).SingleLine().MinWidth(0)
						}
						meta := fmt.Sprintf(i18n.T("%s · %d 轮对话"), item.Updated.Format(time.DateTime), item.TurnCount)
						if ob.historyScope == 1 {
							if spName := ob.oneBotSpaceTitle(item.SpaceID); spName != "" {
								meta = spName + " · " + meta
							}
						}
						ui.Text(c, meta).FontSize(11).TextColor(t.TextMuted.Alpha(0.8)).SingleLine()
					})
					if body.Clicked() {
						if item.SpaceID != spaceID {
							ob.openOneBotConversation(spaceID, item.ID)
						} else {
							ob.openOneBotConversation(spaceID, item.ID)
						}
					}

					pinTip := i18n.T("置顶对话")
					if item.Pinned {
						pinTip = i18n.T("取消置顶")
					}
					pinBtn := ui.Box(c.Key("pin")).Size(28, 28).Radius(8).Center().Shrink(0).
						Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).
						Label(pinTip + "：" + title).Tooltip(pinTip)
					if !item.Pinned {
						revealOnIntent(card, pinBtn)
					}
					pinInk := t.TextMuted.Alpha(0.65)
					if item.Pinned {
						pinInk = t.Accent
					}
					if pinBtn.Hovered() || pinBtn.FocusVisible() {
						pinBtn.Background(hoverFill(t))
						if !item.Pinned {
							pinInk = t.Text
						}
					}
					pinBtn.Children(func() {
						ui.Icon(c, iconPin).FontSize(13.5).TextColor(pinInk)
					})
					if pinBtn.Clicked() {
						ob.togglePinOneBotConversation(item.SpaceID, item.ID)
					}

					aiBtn := ui.Box(c.Key("ai-rename")).Size(28, 28).Radius(8).Center().Shrink(0).
						Focusable().Role(ui.RoleButton).Disabled(renaming).
						Label(i18n.T("AI 重命名：") + title).Tooltip(i18n.T("用 AI 重命名任务"))
					if !renaming {
						aiBtn.Cursor(ui.CursorPointer)
						revealOnIntent(card, aiBtn)
					}
					aiInk := t.TextMuted.Alpha(0.65)
					if !renaming && (aiBtn.Hovered() || aiBtn.FocusVisible()) {
						aiBtn.Background(hoverFill(t))
						aiInk = t.Text
					}
					aiBtn.Children(func() {
						if renaming {
							ui.Spinner(c).Size(12, 12)
						} else {
							ui.Icon(c, iconSparkles).FontSize(14).TextColor(aiInk)
						}
					})
					if aiBtn.Clicked() {
						ob.renameOneBotConversationWithAI(spaceID, item.ID, true, agent.Settings{})
					}

					editBtn := ui.Box(c.Key("rename")).Size(28, 28).Radius(8).Center().Shrink(0).
						Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).
						Label(i18n.T("重命名：") + title).Tooltip(i18n.T("手动重命名"))
					revealOnIntent(card, editBtn)
					editInk := t.TextMuted.Alpha(0.65)
					if editBtn.Hovered() || editBtn.FocusVisible() {
						editBtn.Background(hoverFill(t))
						editInk = t.Text
					}
					editBtn.Children(func() {
						ui.Icon(c, iconPencil).FontSize(14).TextColor(editInk)
					})
					if editBtn.Clicked() {
						ob.beginInlineRenameConversation(item.ID, title, false)
					}

					del := ui.Box(c.Key("delete")).Size(28, 28).Radius(8).Center().Shrink(0).
						Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).
						Label(i18n.T("删除对话：") + title).Tooltip(i18n.T("删除对话"))
					revealOnIntent(card, del)
					delInk := t.TextMuted.Alpha(0.65)
					if del.Hovered() || del.FocusVisible() {
						del.Background(t.Danger.Alpha(0.12))
						delInk = t.Danger
					}
					del.Children(func() {
						ui.Icon(c, iconTrash).FontSize(14).TextColor(delInk)
					})
					if del.Clicked() {
						ob.deleteOneBotConversation(item.SpaceID, item.ID)
					}
				})
			})
		})
	})
}
