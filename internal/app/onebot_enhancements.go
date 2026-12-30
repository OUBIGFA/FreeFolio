package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

// Native OneBot UX integrations for interactive clarification questions,
// multi-step task checklists, full-text conversation history search, and
// opt-in next-turn prompt suggestions.

type oneBotPendingQuestion struct {
	id        string
	runID     uint64
	questions []agent.QuestionPrompt
	selected  [][]string
	custom    []string
	replyCh   chan agent.QuestionAnswer
	replied   bool
}

func (pq *oneBotPendingQuestion) respond(ans agent.QuestionAnswer) {
	if pq == nil || pq.replied {
		return
	}
	pq.replied = true
	select {
	case pq.replyCh <- ans:
	default:
	}
}

func (s *qaSession) cancelPendingQuestion() {
	if s == nil || s.pendingQuestion == nil {
		return
	}
	s.pendingQuestion.respond(agent.QuestionAnswer{Cancelled: true})
	s.pendingQuestion = nil
}

func (s *qaSession) cancelSuggestion() {
	if s == nil {
		return
	}
	s.suggestGen++
	if s.suggestCancel != nil {
		s.suggestCancel()
		s.suggestCancel = nil
	}
	s.suggestion = ""
}

func (ob *qaState) questionTool(ctx context.Context, s *qaSession, runID uint64, deliver func(func())) agent.Tool {
	return agent.QuestionTool(func(toolCtx context.Context, req agent.QuestionRequest) (agent.QuestionAnswer, error) {
		pq := &oneBotPendingQuestion{
			id:        model.NewID(),
			runID:     runID,
			questions: req.Questions,
			selected:  make([][]string, len(req.Questions)),
			custom:    make([]string, len(req.Questions)),
			replyCh:   make(chan agent.QuestionAnswer, 1),
		}
		deliver(func() {
			if ctx.Err() != nil || s.runID != runID {
				pq.respond(agent.QuestionAnswer{Cancelled: true})
				return
			}
			s.cancelPendingQuestion()
			s.pendingQuestion = pq
		})
		defer deliver(func() {
			if s.pendingQuestion == pq {
				s.pendingQuestion = nil
			}
		})
		select {
		case ans := <-pq.replyCh:
			return ans, nil
		case <-toolCtx.Done():
			return agent.QuestionAnswer{Cancelled: true}, toolCtx.Err()
		case <-ctx.Done():
			return agent.QuestionAnswer{Cancelled: true}, ctx.Err()
		}
	})
}

func (ob *qaState) todoTool(ctx context.Context, s *qaSession, runID uint64, deliver func(func())) agent.Tool {
	return agent.TodoTool(func(items []agent.TodoItem) {
		copied := slices.Clone(items)
		deliver(func() {
			if ctx.Err() != nil || s.runID != runID {
				return
			}
			s.todos = copied
		})
	})
}

// oneBotQuestionPanel renders an active clarification prompt card requested by
// the model through the question tool.
func (ob *qaState) oneBotQuestionPanel(c *ui.Context, s *qaSession) {
	if s == nil || s.pendingQuestion == nil {
		return
	}
	pq := s.pendingQuestion
	t := c.Theme()
	ui.Column(c.Key("qa-question-panel-"+pq.id)).Radius(controlRadius).Background(t.Surface).Border(1, t.Accent.Alpha(0.45)).Padding(12, 12).Gap(8).Children(func() {
		ui.Row(c.Key("head")).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, i18n.T("需要确认后再继续")).FontSize(12.5).FontWeight(600).TextColor(t.Text).Grow(1).MinWidth(0).SingleLine()
			if qaQuietIconAction(c, "q-dismiss", iconX, i18n.T("跳过"), i18n.T("跳过提问"), false, false).Clicked() {
				pq.respond(agent.QuestionAnswer{Cancelled: true})
				s.pendingQuestion = nil
			}
		})
		ui.Scroll(c.Key("q-body")).MinHeight(0).MaxHeight(260).PaddingEnd(scrollbarGutter).Children(func() {
			ui.Column(c).Gap(12).Children(func() {
				for qi, q := range pq.questions {
					ui.Column(c.Key(fmt.Sprintf("q-%d", qi))).Gap(8).Children(func() {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
							if q.Header != "" {
								ui.Box(c).Padding(2, 8).Radius(4).Background(t.Accent.Alpha(0.10)).Shrink(0).Children(func() {
									ui.Text(c, q.Header).FontSize(11).FontWeight(600).TextColor(t.Accent).NoWrap()
								})
							}
							ui.Text(c, q.Question).FontSize(12.5).FontWeight(500).TextColor(t.Text).Grow(1).MinWidth(0)
						})
						ui.Column(c).Gap(4).Children(func() {
							for oi, opt := range q.Options {
								chosen := slices.Contains(pq.selected[qi], opt.Label)
								row := ui.Row(c.Key(fmt.Sprintf("opt-%d-%d", qi, oi))).Padding(8, 12).Gap(8).Radius(controlRadius).AlignItems(ui.Center).
									Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Selected(chosen).Label(opt.Label)
								if chosen {
									row.Background(t.Accent.Alpha(0.10)).Border(1, t.Accent.Alpha(0.45))
								} else if row.Hovered() {
									row.Background(hoverFill(t)).Border(1, t.Border.Alpha(0.6))
								} else {
									row.Border(1, t.Border.Alpha(0.5))
								}
								row.Children(func() {
									ui.Box(c).Size(14, 14).Center().Shrink(0).Children(func() {
										if chosen {
											ui.Icon(c, iconCheck).FontSize(12).TextColor(t.Accent)
										} else {
											dotRadius := float32(7)
											if q.Multiple {
												dotRadius = 3
											}
											ui.Box(c).Size(10, 10).Radius(dotRadius).Border(1, t.TextMuted.Alpha(0.55))
										}
									})
									ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
										ui.Text(c, opt.Label).FontSize(12).FontWeight(500).TextColor(t.Text)
										if strings.TrimSpace(opt.Description) != "" {
											ui.Text(c, opt.Description).FontSize(11).TextColor(t.TextMuted)
										}
									})
								})
								if row.Clicked() {
									if q.Multiple {
										if idx := slices.Index(pq.selected[qi], opt.Label); idx >= 0 {
											pq.selected[qi] = append(pq.selected[qi][:idx:idx], pq.selected[qi][idx+1:]...)
										} else {
											pq.selected[qi] = append(pq.selected[qi], opt.Label)
										}
									} else {
										if chosen {
											pq.selected[qi] = nil
										} else {
											pq.selected[qi] = []string{opt.Label}
										}
									}
								}
							}
						})
						chrome.TextInput(c.Key(fmt.Sprintf("custom-%d", qi)), &pq.custom[qi]).WidthPercent(100).Height(28).FontSize(12).
							Placeholder(i18n.T("补充说明或输入自定义回答")).Label(i18n.T("自定义回答"))
					})
				}
			})
		})
		canSubmit := false
		for i := range pq.questions {
			if len(pq.selected[i]) > 0 || strings.TrimSpace(pq.custom[i]) != "" {
				canSubmit = true
				break
			}
		}
		ui.Row(c.Key("actions")).Gap(8).AlignItems(ui.Center).Justify(ui.End).Children(func() {
			if chrome.Button(c.Key("skip"), i18n.T("跳过")).FontSize(12).Clicked() {
				pq.respond(agent.QuestionAnswer{Cancelled: true})
				s.pendingQuestion = nil
			}
			if chrome.PrimaryButton(c.Key("submit"), i18n.T("提交回答")).FontSize(12).Disabled(!canSubmit).Clicked() {
				answers := make([][]string, len(pq.questions))
				for i := range pq.questions {
					answers[i] = append(answers[i], pq.selected[i]...)
					if extra := strings.TrimSpace(pq.custom[i]); extra != "" {
						answers[i] = append(answers[i], extra)
					}
				}
				pq.respond(agent.QuestionAnswer{Answers: answers})
				s.pendingQuestion = nil
			}
		})
	})
}

// oneBotTodoPanel renders the collapsible multi-step checklist populated by todowrite.
func (ob *qaState) oneBotTodoPanel(c *ui.Context, s *qaSession) {
	if s == nil || len(s.todos) == 0 {
		return
	}
	t := c.Theme()
	completed := 0
	activeText := ""
	for _, it := range s.todos {
		if it.Status == "completed" {
			completed++
		}
		if activeText == "" && it.Status == "in_progress" {
			activeText = it.Content
		}
	}
	ui.Column(c.Key("qa-todo-panel")).Radius(controlRadius).Background(t.Surface).Border(1, t.Border).Padding(8, 12).Gap(8).Children(func() {
		ui.Row(c.Key("todo-bar")).Gap(8).AlignItems(ui.Center).Children(func() {
			head := ui.Row(c.Key("todo-head")).Gap(8).Grow(1).MinWidth(0).AlignItems(ui.Center).Cursor(ui.CursorPointer).
				Focusable().Role(ui.RoleButton).Label(i18n.T("任务进度"))
			head.Children(func() {
				rot := float32(0)
				if ob.todoOpen {
					rot = 90
				}
				ui.Box(c.Key("todo-chev")).Size(14, 14).Center().Shrink(0).
					AnimatePose(ui.Pose{Rotate: rot}, chrome.DisclosureMotion).Children(func() {
					ui.Icon(c, iconChevronRight).FontSize(11).TextColor(t.TextMuted)
				})
				ui.Text(c, fmt.Sprintf(i18n.T("任务进度 (%d/%d)"), completed, len(s.todos))).FontSize(12).FontWeight(500).TextColor(t.Text).NoWrap().Shrink(0)
				if !ob.todoOpen && activeText != "" {
					ui.Text(c, activeText).FontSize(11.5).TextColor(t.TextMuted).SingleLine().Grow(1).MinWidth(0)
				} else {
					ui.Spacer(c)
				}
			})
			if head.Clicked() {
				ob.todoOpen = !ob.todoOpen
			}
			if !s.running() && qaQuietIconAction(c, "todo-clear", iconX, i18n.T("清除"), i18n.T("清除任务清单"), false, false).Clicked() {
				s.todos = nil
			}
		})
		if !ob.todoOpen || len(s.todos) == 0 {
			return
		}
		ui.Column(c.Key("todo-items")).Gap(4).Children(func() {
			for i, item := range s.todos {
				ui.Row(c.Key(fmt.Sprintf("todo-%d", i))).Padding(3, 4).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(14, 14).Center().Shrink(0).Children(func() {
						switch item.Status {
						case "completed":
							ui.Icon(c, iconCheck).FontSize(12).TextColor(t.Success)
						case "in_progress":
							ui.Box(c).Size(8, 8).Radius(4).Background(t.Accent)
						case "cancelled":
							ui.Icon(c, iconX).FontSize(11).TextColor(t.TextMuted.Alpha(0.6))
						default:
							ui.Box(c).Size(8, 8).Radius(4).Border(1, t.TextMuted.Alpha(0.55))
						}
					})
					ink := t.Text.Alpha(0.9)
					weight := 400
					switch item.Status {
					case "in_progress":
						ink = t.Text
						weight = 500
					case "completed", "cancelled":
						ink = t.TextMuted
					}
					ui.Text(c, item.Content).FontSize(12).FontWeight(weight).TextColor(ink).Grow(1).MinWidth(0)
				})
			}
		})
	})
}

// buildOneBotSearchText flattens all turn questions and answers into a bounded
// plain-text corpus for fast full-text history filtering without frame-time I/O.
func buildOneBotSearchText(turns []oneBotSavedTurn) string {
	const maxSearchBytes = 64 << 10
	var b strings.Builder
	for _, t := range turns {
		if q := strings.TrimSpace(t.Question); q != "" {
			if b.Len() > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(q)
		}
		if a := strings.TrimSpace(t.Answer); a != "" {
			if b.Len() > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(a)
		}
		if b.Len() >= maxSearchBytes {
			break
		}
	}
	s := b.String()
	if len(s) > maxSearchBytes {
		s = string(trimUTF8Bytes([]byte(s), maxSearchBytes))
	}
	return s
}

// extractHistoryMatchSnippet finds a readable single-line excerpt around the
// first query hit inside searchText so users can see why a history item matched.
func extractHistoryMatchSnippet(searchText, query string) string {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" || searchText == "" {
		return ""
	}
	terms := strings.Fields(q)
	if len(terms) == 0 {
		return ""
	}
	lower := strings.ToLower(searchText)
	pos := strings.Index(lower, q)
	if pos < 0 {
		for _, term := range terms {
			if idx := strings.Index(lower, term); idx >= 0 {
				pos = idx
				break
			}
		}
	}
	if pos < 0 {
		return ""
	}
	// Map byte offset in lower back onto rune boundaries safely using original text.
	orig := searchText
	if len(orig) != len(lower) {
		orig = lower
	}
	start := max(0, pos-40)
	for start > 0 && !utf8RuneStartByte(orig[start]) {
		start--
	}
	end := min(len(orig), pos+120)
	for end < len(orig) && !utf8RuneStartByte(orig[end]) {
		end++
	}
	snip := collapseSingleLine(orig[start:end], 90)
	if start > 0 {
		snip = "…" + snip
	}
	if end < len(orig) && !strings.HasSuffix(snip, "…") {
		snip += "…"
	}
	return snip
}

func utf8RuneStartByte(b byte) bool {
	return b&0xc0 != 0x80
}

func matchAllQueryTerms(haystack, query string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true
	}
	lower := strings.ToLower(haystack)
	if strings.Contains(lower, q) {
		return true
	}
	for _, term := range strings.Fields(q) {
		if !strings.Contains(lower, term) {
			return false
		}
	}
	return true
}

func (ob *qaState) historySearchTool(spaceID, currentConvID string) agent.Tool {
	dir := ob.oneBotConversationDir()
	spaceNames := map[string]string{}
	if ob.host != nil && ob.host.spaces() != nil {
		for _, sp := range ob.host.spaces().Spaces {
			spaceNames[sp.ID] = sp.Name
		}
	}
	return agent.HistorySearchTool(func(_ context.Context, query string, allSpaces bool, limit int) ([]agent.HistorySearchHit, error) {
		return searchOneBotConversationFiles(dir, spaceID, currentConvID, query, allSpaces, limit, spaceNames)
	})
}

func searchOneBotConversationFiles(dir, spaceID, currentConvID, query string, allSpaces bool, limit int, spaceNames map[string]string) ([]agent.HistorySearchHit, error) {
	if dir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	type scoredHit struct {
		updated time.Time
		hit     agent.HistorySearchHit
	}
	var hits []scoredHit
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
		if conv.ID == currentConvID {
			continue
		}
		if !allSpaces && spaceID != "" && conv.SpaceID != spaceID {
			continue
		}
		searchCorpus := conv.Title + "\n" + buildOneBotSearchText(conv.Turns)
		if !matchAllQueryTerms(searchCorpus, query) {
			continue
		}
		var snippets []string
		for _, turn := range conv.Turns {
			if matchAllQueryTerms(turn.Question+"\n"+turn.Answer, query) {
				qSnip := collapseSingleLine(turn.Question, 80)
				aSnip := extractHistoryMatchSnippet(turn.Answer, query)
				if aSnip == "" {
					aSnip = collapseSingleLine(turn.Answer, 100)
				}
				switch {
				case qSnip != "" && aSnip != "":
					snippets = append(snippets, fmt.Sprintf("Q: %s | A: %s", qSnip, aSnip))
				case qSnip != "":
					snippets = append(snippets, "Q: "+qSnip)
				case aSnip != "":
					snippets = append(snippets, "A: "+aSnip)
				}
				if len(snippets) >= 3 {
					break
				}
			}
		}
		if len(snippets) == 0 && conv.Preview != "" {
			snippets = append(snippets, conv.Preview)
		}
		updated := conv.Updated
		if updated.IsZero() {
			updated = conv.Created
		}
		hits = append(hits, scoredHit{
			updated: updated,
			hit: agent.HistorySearchHit{
				ID:        conv.ID,
				Title:     conv.Title,
				SpaceName: spaceNames[conv.SpaceID],
				Updated:   updated.Format("2006-01-02 15:04"),
				Snippets:  snippets,
			},
		})
	}
	slices.SortFunc(hits, func(a, b scoredHit) int {
		if b.updated.After(a.updated) {
			return 1
		}
		if a.updated.After(b.updated) {
			return -1
		}
		return strings.Compare(a.hit.ID, b.hit.ID)
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	out := make([]agent.HistorySearchHit, len(hits))
	for i, h := range hits {
		out[i] = h.hit
	}
	return out, nil
}

// maybeGeneratePromptSuggestion predicts a concise next user prompt in the
// background when the opt-in PromptSuggestions preference is enabled.
func (ob *qaState) maybeGeneratePromptSuggestion(spaceID string, s *qaSession, settings agent.Settings) {
	if s == nil || !ob.host.preferences().AI.PromptSuggestions {
		return
	}
	// Check cancel/compacting rather than s.running(): the answer typewriter
	// reveal may still be finishing right after the model run completes.
	if s.cancel != nil || s.compacting || len(s.queued) > 0 || len(s.turns) == 0 {
		return
	}
	var turns []agent.TitleTurn
	for _, t := range s.turns {
		if strings.TrimSpace(t.question) != "" || strings.TrimSpace(t.answer) != "" {
			turns = append(turns, agent.TitleTurn{Question: t.question, Answer: t.answer})
		}
	}
	if len(turns) == 0 {
		return
	}
	s.cancelSuggestion()
	gen := s.suggestGen
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	s.suggestCancel = cancel
	suggestSettings := agent.SuggestSettings(settings)
	var provider agent.Provider = suggestSettings.NewProvider()
	if ob.provider != nil {
		provider = ob.provider(suggestSettings)
	}
	deliver := func(f func()) { f() }
	if !ob.sync && ob.host.window() != nil {
		deliver = func(f func()) { windowUpdate(ob.host.window())(f) }
	}
	run := func() {
		defer cancel()
		suggestion, err := agent.GenerateSuggestion(ctx, provider, turns)
		if err != nil || suggestion == "" || ctx.Err() != nil {
			return
		}
		deliver(func() {
			if ob.sessions[spaceID] != s || s.suggestGen != gen || s.cancel != nil || s.compacting {
				return
			}
			s.suggestion = suggestion
			s.suggestCancel = nil
		})
	}
	if ob.sync || ob.host.window() == nil {
		run()
		return
	}
	go run()
}
