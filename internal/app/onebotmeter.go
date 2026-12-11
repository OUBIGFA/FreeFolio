package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/egoist/mygo/ui"
)

func formatTokenCount(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fK", float64(n)/1_000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

func (s *qaSession) activeMessages() []agent.Message {
	if s == nil {
		return nil
	}
	if len(s.activeHistory) > 0 {
		return s.activeHistory
	}
	start := min(max(s.contextStart, 0), len(s.history))
	return s.history[start:]
}

func (s *qaSession) refreshEstimatedTokens() {
	if s == nil {
		return
	}
	if len(s.turns) == 0 || (len(s.turns) > 0 && s.turns[len(s.turns)-1].contextBreakAfter) {
		s.contextTokens = 0
		s.cachedTokens = 0
		return
	}
	msgs := s.activeMessages()
	if len(msgs) == 0 {
		s.contextTokens = 0
		s.cachedTokens = 0
		return
	}
	s.contextTokens = agent.EstimateTokens("", nil, msgs)
	s.cachedTokens = 0
}

func (ob *qaState) activeModelContextWindow() int {
	conn := ob.host.preferences().AI.Current()
	if conn == nil {
		return 0
	}
	if m := conn.CurrentModel(); m != nil && m.Enabled {
		return m.Capabilities.Context
	}
	return 0
}

func (ob *qaState) compactOneBotContext(spaceID string) {
	s := ob.qaSession(spaceID)
	if s == nil || s.running() || s.compacting || activeContextTurns(s) < 2 {
		return
	}
	if err := ob.qaReady(); err != nil {
		ob.host.notify("%s", i18n.T("无法压缩上下文：")+qaErrorText(err))
		return
	}
	settings := ob.qaSettings()
	var provider agent.Provider = settings.NewProvider()
	if ob.provider != nil {
		provider = ob.provider(settings)
	}
	msgs := append([]agent.Message(nil), s.activeMessages()...)
	agent.RepairToolPairs(&msgs)
	s.compacting = true
	deliver := func(f func()) { f() }
	if !ob.sync && ob.host.window() != nil {
		deliver = func(f func()) { ob.host.window().Update(f) }
	}
	run := func() {
		totalEst := agent.EstimateTokens("", nil, msgs)
		keepRecent := min(agent.DefaultKeepRecentTokens, max(64, totalEst/5))
		compacted, change, err := agent.CompactHistory(context.Background(), provider, "", nil, msgs, agent.CompactionConfig{KeepRecentTokens: keepRecent}, false)
		deliver(func() {
			s.compacting = false
			if err != nil {
				ob.host.notify("%s", i18n.T("无法压缩上下文：")+qaErrorText(err))
				return
			}
			ob.archiveOneBotCompaction(s.id, change.Archive)
			s.activeHistory = compacted
			s.contextTokens = change.TokensAfter
			s.cachedTokens = 0
			if n := len(s.turns); n > 0 {
				s.turns[n-1].contextNotice = fmt.Sprintf(i18n.T("已压缩上下文 · %s → %s tokens"), formatTokenCount(change.TokensBefore), formatTokenCount(change.TokensAfter))
			}
			ob.saveOneBotConversation(spaceID, s)
			ob.host.notify("%s", i18n.T("已压缩上下文"))
		})
	}
	if ob.sync || ob.host.window() == nil {
		run()
		return
	}
	go run()
}

// oneBotContextMeter renders the compact context occupancy pill and menu in the composer toolbar.
// Adapted from Freehand's meter accounting in pure Go using native MyGo primitives.
func (ob *qaState) oneBotContextMeter(c *ui.Context, s *qaSession, busy, ctxCleared bool) {
	if s == nil || len(s.turns) == 0 {
		return
	}
	t := c.Theme()
	turns := activeContextTurns(s)
	tokens := s.contextTokens
	if tokens == 0 && turns > 0 {
		tokens = agent.EstimateTokens("", nil, s.activeMessages())
	}
	ctxWindow := ob.activeModelContextWindow()

	var lines []string
	if turns == 0 {
		lines = append(lines, i18n.T("新上下文"))
	} else {
		lines = append(lines, fmt.Sprintf(i18n.T("%d 轮上下文"), turns))
	}
	pct := 0
	if tokens > 0 {
		if ctxWindow > 0 {
			pct = min(100, max(1, (tokens*100)/ctxWindow))
			lines = append(lines, fmt.Sprintf(i18n.T("上下文占用 %d%%（%s / %s tokens）"), pct, formatTokenCount(tokens), formatTokenCount(ctxWindow)))
		} else {
			lines = append(lines, fmt.Sprintf(i18n.T("上下文约 %s tokens"), formatTokenCount(tokens)))
		}
	}
	if s.cachedTokens > 0 && s.contextTokens > 0 {
		rate := min(100, (s.cachedTokens*100)/s.contextTokens)
		lines = append(lines, fmt.Sprintf(i18n.T("缓存命中 %s（%d%%）"), formatTokenCount(s.cachedTokens), rate))
	}
	if s.totalInput > 0 || s.totalOutput > 0 {
		lines = append(lines, fmt.Sprintf(i18n.T("累计输入 %s · 输出 %s"), formatTokenCount(s.totalInput), formatTokenCount(s.totalOutput)))
	}

	pill := ui.Row(c.Key("onebot-context-meter")).Height(26).Padding(0, 8).Gap(6).Radius(controlRadius).
		AlignItems(ui.Center).Cursor(ui.CursorPointer).Focusable().Role(ui.RoleMenuButton).
		Label(i18n.T("当前上下文")).Tooltip(strings.Join(lines, "\n"))
	ink := t.TextMuted.Alpha(0.78)
	if pill.Hovered() {
		pill.Background(hoverFill(t))
		ink = t.Text
	}
	pill.Children(func() {
		switch {
		case s.compacting:
			ui.Text(c, i18n.T("正在压缩上下文")).FontSize(11).TextColor(ink).NoWrap()
		case turns > 0 && ctxWindow > 0 && tokens > 0:
			fillColor := t.Accent
			if pct >= 90 {
				fillColor = t.Danger
			} else if pct >= 75 {
				fillColor = t.Warning
			}
			const trackW float32 = 32
			fillW := max(2, float32(pct)*trackW/100)
			ui.Row(c.Key("meter-track")).Size(trackW, 4).Radius(2).Background(t.Text.Alpha(0.12)).AlignItems(ui.Center).Shrink(0).Children(func() {
				ui.Box(c.Key("meter-fill")).Size(fillW, 4).Radius(2).Background(fillColor).Shrink(0)
			})
			ui.Text(c, fmt.Sprintf("%d%%", pct)).FontSize(11).TextColor(ink).NoWrap()
		case turns > 0:
			ui.Text(c, fmt.Sprintf(i18n.T("%d 轮上下文"), turns)).FontSize(11).TextColor(ink).NoWrap()
		default:
			ui.Text(c, i18n.T("新上下文")).FontSize(11).TextColor(ink).NoWrap()
		}
	})
	pill.Menu(func(m *ui.Menu) {
		if m.Item(i18n.T("压缩上下文")).Disabled(busy || s.compacting || turns < 2).Chosen() {
			ob.compactOneBotContext(s.spaceID)
		}
		if m.Item(i18n.T("清除上下文")).Disabled(busy || s.compacting || ctxCleared).Chosen() {
			ob.clearOneBotContext(s.spaceID)
		}
	})
}
