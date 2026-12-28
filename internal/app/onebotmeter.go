package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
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
		deliver = func(f func()) { windowUpdate(ob.host.window())(f) }
	}
	run := func() {
		totalEst := agent.EstimateTokens("", nil, msgs)
		keepRecent := min(agent.DefaultKeepRecentTokens, max(64, totalEst/5))
		compacted, change, err := agent.CompactHistory(context.Background(), provider, "", nil, msgs, agent.CompactionConfig{
			KeepRecentTokens: keepRecent,
			ContextWindow:    settings.Capabilities.Context,
			MaxOutputTokens:  effectiveMaxOutput(settings),
		}, false)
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
			ob.sendNextQueued(s)
		})
	}
	if ob.sync || ob.host.window() == nil {
		run()
		return
	}
	go run()
}

type contextBreakdown struct {
	conversation int
	tools        int
	attachments  int
	total        int
}

func estimateContextBreakdown(msgs []agent.Message) contextBreakdown {
	var bd contextBreakdown
	for _, m := range msgs {
		if m.Role == agent.ToolRole {
			tok := agent.EstimateMessageTokens(m)
			bd.tools += tok
			bd.total += tok
			continue
		}
		convTok := agent.EstimateMessageTokens(agent.Message{Role: m.Role, Text: m.Text, Reasoning: m.Reasoning})
		var callTok, attTok int
		if len(m.Calls) > 0 {
			callTok = agent.EstimateMessageTokens(agent.Message{Role: m.Role, Calls: m.Calls})
		}
		if len(m.Parts) > 0 {
			attTok = agent.EstimateMessageTokens(agent.Message{Role: m.Role, Parts: m.Parts})
		}
		bd.conversation += convTok
		bd.tools += callTok
		bd.attachments += attTok
		bd.total += convTok + callTok + attTok
	}
	return bd
}

// oneBotContextMeter renders the compact context occupancy pill and native
// breakdown popover in the composer toolbar.
func (ob *qaState) oneBotContextMeter(c *ui.Context, s *qaSession, busy, ctxCleared bool) {
	if s == nil || len(s.turns) == 0 {
		ob.meterOpen = false
		return
	}
	t := c.Theme()
	turns := activeContextTurns(s)
	bd := estimateContextBreakdown(s.activeMessages())
	tokens := s.contextTokens
	if tokens == 0 && turns > 0 {
		tokens = bd.total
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

	pill := ui.Row(c.Key("onebot-context-meter")).Height(26).Padding(0, 6).Gap(4).Radius(controlRadius).Shrink(0).
		AlignItems(ui.Center).Cursor(ui.CursorPointer).Focusable().Role(ui.RoleMenuButton).
		Label(i18n.T("当前上下文")).Tooltip(strings.Join(lines, "\n"))
	ink := t.TextMuted.Alpha(0.78)
	if ob.meterOpen {
		pill.Background(t.Accent.Alpha(0.12))
		ink = t.Accent
	} else if pill.Hovered() {
		pill.Background(hoverFill(t))
		ink = t.Text
	}
	pill.Children(func() {
		switch {
		case s.compacting:
			ui.Text(c, i18n.T("正在压缩上下文")).FontSize(11).TextColor(ink).NoWrap()
		case turns > 0 && ctxWindow > 0 && tokens > 0:
			const trackW float32 = 34
			convRatio, toolRatio, attRatio := float32(0), float32(0), float32(0)
			if bd.total > 0 {
				usedRatio := min(float32(1), float32(tokens)/float32(ctxWindow))
				convRatio = usedRatio * float32(bd.conversation) / float32(bd.total)
				toolRatio = usedRatio * float32(bd.tools) / float32(bd.total)
				attRatio = usedRatio * float32(bd.attachments) / float32(bd.total)
			}
			convCol := t.Accent
			if pct >= 90 {
				convCol = t.Danger
			} else if pct >= 75 {
				convCol = t.Warning
			}
			ui.Row(c.Key("meter-track")).Size(trackW, 4).Radius(2).Background(t.Text.Alpha(0.12)).Clip().AlignItems(ui.Center).Shrink(0).Children(func() {
				if w := trackW * convRatio; w > 0.5 {
					ui.Box(c.Key("seg-conv")).Size(max(1.5, w), 4).Background(convCol).Shrink(0)
				}
				if w := trackW * toolRatio; w > 0.5 {
					ui.Box(c.Key("seg-tool")).Size(max(1.5, w), 4).Background(t.Warning).Shrink(0)
				}
				if w := trackW * attRatio; w > 0.5 {
					ui.Box(c.Key("seg-att")).Size(max(1.5, w), 4).Background(t.Success).Shrink(0)
				}
			})
			ui.Text(c, fmt.Sprintf("%d%%", pct)).FontSize(11).FontFeatures("tnum").TextColor(ink).NoWrap()
		case turns > 0:
			ui.Text(c, fmt.Sprintf(i18n.T("%d 轮上下文"), turns)).FontSize(11).TextColor(ink).NoWrap()
		default:
			ui.Text(c, i18n.T("新上下文")).FontSize(11).TextColor(ink).NoWrap()
		}
	})
	if pill.Clicked() {
		ob.meterOpen = !ob.meterOpen
		if ob.meterOpen {
			ob.modelPickerOpen = false
		}
	}
	if !ob.meterOpen {
		return
	}
	winW, _ := c.Size()
	ui.Overlay(c.Key("onebot-meter-overlay"), func() {
		back := ui.Box(c.Key("meter-backdrop")).Absolute().Left(0).Top(0).Right(0).Bottom(0).Modal()
		if back.Clicked() || back.OverlayShortcut(0, ui.KeyEscape) {
			ob.meterOpen = false
		}
		back.Children(func() {
			card := ui.Column(c.Key("meter-card")).AttachTo(pill, ui.AnchorBottomRight, ui.AnchorTopRight).Margin(6, 0, 0, 0).
				Width(min(272, max(220, winW-24))).Padding(16).Gap(12).Radius(12).
				Background(t.Surface).Border(1, t.Border).
				Role(ui.RoleDialog).Label(i18n.T("上下文占用"))
			card.Clicked()
			card.Children(func() {
				ui.Row(c.Key("head")).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, i18n.T("上下文占用")).FontSize(13).FontWeight(600).TextColor(t.Text).Grow(1)
					val := fmt.Sprintf("%s tokens", formatTokenCount(tokens))
					if ctxWindow > 0 {
						val = fmt.Sprintf("%s / %s (%d%%)", formatTokenCount(tokens), formatTokenCount(ctxWindow), pct)
					}
					ui.Text(c, val).FontSize(11.5).FontFeatures("tnum").TextColor(t.TextMuted).NoWrap()
				})

				// Stacked 6px composition bar.
				ui.Row(c.Key("bar")).WidthPercent(100).Height(6).Radius(3).Background(t.Text.Alpha(0.08)).Clip().Children(func() {
					denom := max(1, bd.total)
					scale := float32(1)
					if ctxWindow > 0 {
						denom = max(ctxWindow, bd.total)
					} else if bd.total == 0 {
						scale = 0
					}
					if scale > 0 {
						if p := float32(bd.conversation) / float32(denom) * 100; p > 0 {
							ui.Box(c.Key("b-conv")).Height(6).WidthPercent(p).Background(t.Accent)
						}
						if p := float32(bd.tools) / float32(denom) * 100; p > 0 {
							ui.Box(c.Key("b-tool")).Height(6).WidthPercent(p).Background(t.Warning)
						}
						if p := float32(bd.attachments) / float32(denom) * 100; p > 0 {
							ui.Box(c.Key("b-att")).Height(6).WidthPercent(p).Background(t.Success)
						}
					}
				})

				ui.Column(c.Key("breakdown")).Gap(6).Children(func() {
					row := func(key, label string, dot ui.Color, count int) {
						ui.Row(c.Key(key)).AlignItems(ui.Center).Gap(8).Children(func() {
							ui.Box(c.Key("d")).Size(6, 6).Radius(999).Background(dot).Shrink(0)
							ui.Text(c, label).FontSize(12).TextColor(t.TextMuted).Grow(1)
							ui.Text(c, formatTokenCount(count)).FontSize(12).FontFeatures("tnum").TextColor(t.Text).NoWrap()
						})
					}
					row("r-conv", i18n.T("对话正文"), t.Accent, bd.conversation)
					row("r-tool", i18n.T("工具结果"), t.Warning, bd.tools)
					row("r-att", i18n.T("附件内容"), t.Success, bd.attachments)
					if s.cachedTokens > 0 && s.contextTokens > 0 {
						rate := min(100, (s.cachedTokens*100)/s.contextTokens)
						ui.Row(c.Key("r-cache")).AlignItems(ui.Center).Gap(8).Children(func() {
							ui.Text(c, i18n.T("缓存命中")).FontSize(12).TextColor(t.TextMuted).Grow(1)
							ui.Text(c, fmt.Sprintf("%s (%d%%)", formatTokenCount(s.cachedTokens), rate)).FontSize(12).FontFeatures("tnum").TextColor(t.Text).NoWrap()
						})
					}
					if s.totalInput > 0 || s.totalOutput > 0 {
						ui.Row(c.Key("r-io")).AlignItems(ui.Center).Gap(8).Children(func() {
							ui.Text(c, i18n.T("累计输入 / 输出")).FontSize(12).TextColor(t.TextMuted).Grow(1)
							ui.Text(c, fmt.Sprintf("%s / %s", formatTokenCount(s.totalInput), formatTokenCount(s.totalOutput))).FontSize(12).FontFeatures("tnum").TextColor(t.Text).NoWrap()
						})
					}
				})

				ui.Box(c.Key("sep")).Height(1).Background(t.Border.Alpha(0.7))
				ui.Row(c.Key("actions")).Gap(8).Children(func() {
					if chrome.Button(c.Key("compact"), i18n.T("压缩上下文")).Grow(1).Height(28).FontSize(12).Disabled(busy || s.compacting || turns < 2).Clicked() {
						ob.meterOpen = false
						ob.compactOneBotContext(s.spaceID)
					}
					if chrome.Button(c.Key("clear"), i18n.T("清除上下文")).Grow(1).Height(28).FontSize(12).Disabled(busy || s.compacting || ctxCleared).Clicked() {
						ob.meterOpen = false
						ob.clearOneBotContext(s.spaceID)
					}
				})
			})
		})
	})
}
