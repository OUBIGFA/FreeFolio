package app

import (
	"fmt"
	"path"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

// Native OneBot composer enhancements adapted from OpenTV's AgentPanel
// (nexu-io/opentv, Apache-2.0): queued follow-ups while running, slash
// commands popover, and @ context mention picker for documents, whiteboard
// nodes, and other spaces.

func oneBotBoardElementLabel(scene *whiteboard.Scene, e *whiteboard.Element) string {
	if e == nil {
		return ""
	}
	if n := whiteboard.AINodeOf(e); n != nil {
		if strings.TrimSpace(n.Title) != "" {
			return n.Title
		}
		return string(n.Role) + " (" + e.ID + ")"
	}
	if scene != nil {
		if text := strings.Join(strings.Fields(scene.ElementText(e)), " "); text != "" {
			if r := []rune(text); len(r) > 20 {
				return string(r[:20]) + "…"
			}
			return text
		}
	}
	if e.IsFrame() && e.Name != "" {
		return e.Name
	}
	return e.ID
}

// oneBotMidRunChoicePanel prompts the user to choose whether a message sent
// while OneBot is running should be inserted (steered) into the active turn
// or queued for after the current turn finishes.
func (ob *qaState) oneBotMidRunChoicePanel(c *ui.Context, s *qaSession) {
	if !ob.pendingMidRunOpen || ob.pendingMidRun == nil {
		return
	}
	if s != nil && ob.pendingMidRun.spaceID != "" && ob.pendingMidRun.spaceID != s.spaceID {
		return
	}
	if s == nil || (!s.running() && !s.compacting) {
		// The active turn already finished before the user picked: send now.
		msg := *ob.pendingMidRun
		ob.pendingMidRun = nil
		ob.pendingMidRunOpen = false
		if s != nil {
			ob.sendQuestion(s.spaceID, msg)
		}
		return
	}
	t := c.Theme()
	msg := *ob.pendingMidRun
	preview := strings.TrimSpace(msg.text)
	if preview == "" && len(msg.badges) > 0 {
		preview = msg.badges[0].Name
	}
	ui.Column(c.Key("qa-midrun-choice")).Radius(controlRadius).Background(t.Surface).Border(1, t.Accent.Alpha(0.45)).Padding(10, 12).Gap(8).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, i18n.T("当前任务正在执行，如何发送这条内容")).FontSize(12).FontWeight(600).TextColor(t.Text).Grow(1).MinWidth(0).SingleLine()
			if qaQuietIconAction(c, "midrun-cancel", iconX, i18n.T("取消"), i18n.T("放回输入框"), false, false).Clicked() {
				ob.pendingMidRun = nil
				ob.pendingMidRunOpen = false
				if ob.input == "" {
					ob.input = msg.text
				} else if msg.text != "" {
					ob.input = msg.text + "\n" + ob.input
				}
				ob.quotes = append(msg.quotes, ob.quotes...)
				ob.focusInput = true
			}
		})
		if preview != "" {
			ui.Text(c, preview).FontSize(12).TextColor(t.TextMuted).MaxLines(2)
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
			if chrome.PrimaryButton(c.Key("midrun-steer"), i18n.T("插入当前对话")).FontSize(12).Tooltip(i18n.T("在下一步直接插入执行中的对话，不中断当前进度")).Clicked() {
				ob.pendingMidRun = nil
				ob.pendingMidRunOpen = false
				ob.steerMidRunMessage(s, msg)
			}
			if chrome.Button(c.Key("midrun-queue"), i18n.T("加入队列")).FontSize(12).Tooltip(i18n.T("等当前任务完成后自动发送")).Clicked() {
				ob.pendingMidRun = nil
				ob.pendingMidRunOpen = false
				ob.queueMidRunMessage(s, msg)
			}
		})
	})
}

// oneBotQueuePanel renders steering (pending mid-turn insert) and queued
// follow-up messages waiting for the current turn, with inline editing,
// insert/immediate send, and removal.
func (ob *qaState) oneBotQueuePanel(c *ui.Context, s *qaSession) {
	if s == nil {
		ob.editingQueueID = ""
		return
	}
	steered := s.snapshotSteering()
	if len(s.queued) == 0 && len(steered) == 0 {
		ob.editingQueueID = ""
		return
	}
	t := c.Theme()
	total := len(steered) + len(s.queued)
	ui.Column(c.Key("qa-queue-panel")).Radius(controlRadius).Background(t.Surface).Border(1, t.Border).Padding(8, 12).Gap(6).Children(func() {
		head := ui.Row(c.Key("queue-head")).Gap(6).AlignItems(ui.Center).Cursor(ui.CursorPointer).
			Focusable().Role(ui.RoleButton).Label(i18n.T("待发送队列"))
		head.Children(func() {
			rot := float32(0)
			if ob.queueOpen {
				rot = 90
			}
			ui.Box(c.Key("q-chev")).Size(14, 14).Center().Shrink(0).
				AnimatePose(ui.Pose{Rotate: rot}, chrome.DisclosureMotion).Children(func() {
				ui.Icon(c, iconChevronRight).FontSize(11).TextColor(t.TextMuted)
			})
			ui.Text(c, fmt.Sprintf(i18n.T("待发送队列 (%d)"), total)).FontSize(12).FontWeight(500).TextColor(t.Text).Grow(1).MinWidth(0).SingleLine()
			badge := i18n.T("依次执行")
			if len(steered) > 0 && len(s.queued) == 0 {
				badge = i18n.T("即将插入")
			} else if len(steered) > 0 {
				badge = fmt.Sprintf(i18n.T("插入 %d · 排队 %d"), len(steered), len(s.queued))
			}
			ui.Text(c, badge).FontSize(11).TextColor(t.TextMuted).NoWrap()
		})
		if head.Clicked() {
			ob.queueOpen = !ob.queueOpen
		}
		if !ob.queueOpen {
			return
		}
		for _, q := range steered {
			label := strings.TrimSpace(q.text)
			if label == "" && len(q.badges) > 0 {
				label = q.badges[0].Name
			}
			ui.Row(c.Key("s-item-"+q.id)).Gap(6).Padding(4, 4).Radius(6).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Padding(2, 6).Radius(4).Background(t.Accent.Alpha(0.12)).Shrink(0).Children(func() {
					ui.Text(c, i18n.T("插入")).FontSize(10.5).FontWeight(600).TextColor(t.Accent).NoWrap()
				})
				ui.Text(c, label).FontSize(12).TextColor(t.Text.Alpha(0.88)).SingleLine().Grow(1).MinWidth(0)
				if qaQuietIconAction(c, "s-del", iconTrash, i18n.T("移除"), i18n.T("取消插入"), false, false).Clicked() {
					s.removeSteering(q.id)
				}
			})
		}
		for idx, q := range s.queued {
			removed := false
			ui.Row(c.Key("q-item-"+q.id)).Gap(6).Padding(4, 4).Radius(6).AlignItems(ui.Center).Children(func() {
				if ob.editingQueueID == q.id {
					in := chrome.TextInput(c.Key("q-edit"), &ob.editingQueueTxt).Grow(1).MinWidth(0).Height(26).FontSize(12).Label(i18n.T("编辑排队消息"))
					if in.Submitted() {
						if trimmed := strings.TrimSpace(ob.editingQueueTxt); trimmed != "" {
							s.queued[idx].text = trimmed
						}
						ob.editingQueueID = ""
					}
					if c.Shortcut(0, ui.KeyEscape) {
						ob.editingQueueID = ""
					}
					if qaQuietIconAction(c, "q-save", iconCheck, i18n.T("保存"), i18n.T("保存"), false, false).Clicked() {
						if trimmed := strings.TrimSpace(ob.editingQueueTxt); trimmed != "" {
							s.queued[idx].text = trimmed
						}
						ob.editingQueueID = ""
					}
					return
				}
				label := strings.TrimSpace(q.text)
				if label == "" && len(q.badges) > 0 {
					label = q.badges[0].Name
				}
				textBtn := ui.Row(c.Key("q-txt")).Grow(1).MinWidth(0).Padding(2, 4).Radius(6).Cursor(ui.CursorPointer).
					Focusable().Role(ui.RoleButton).Label(label)
				if textBtn.Hovered() {
					textBtn.Background(hoverFill(t))
				}
				textBtn.Children(func() {
					ui.Text(c, label).FontSize(12).TextColor(t.Text.Alpha(0.88)).SingleLine().Grow(1).MinWidth(0)
				})
				if textBtn.Clicked() {
					ob.editingQueueID = q.id
					ob.editingQueueTxt = q.text
				}
				if s.cancel != nil && qaQuietIconAction(c, "q-steer", iconArrowUpRight, i18n.T("插入当前对话"), i18n.T("插入正在执行的对话"), false, false).Clicked() {
					s.queued = append(s.queued[:idx:idx], s.queued[idx+1:]...)
					removed = true
					ob.steerMidRunMessage(s, q)
					return
				}
				if qaQuietIconAction(c, "q-now", iconForward, i18n.T("立即发送"), i18n.T("停止当前回复并立即发送"), false, false).Clicked() {
					s.queued = append(s.queued[:idx:idx], s.queued[idx+1:]...)
					removed = true
					ob.stopQA()
					ob.sendQuestion(s.spaceID, q)
					return
				}
				if qaQuietIconAction(c, "q-del", iconTrash, i18n.T("移除"), i18n.T("从队列移除"), false, false).Clicked() {
					s.queued = append(s.queued[:idx:idx], s.queued[idx+1:]...)
					removed = true
				}
			})
			if removed {
				break
			}
		}
	})
}

type oneBotSlashItem struct {
	cmd   string
	label string
	desc  string
	icon  *ui.SVG
	run   func(c *ui.Context)
}

func (ob *qaState) oneBotSlashPanel(c *ui.Context, s *qaSession) {
	if !ob.slashOpen {
		return
	}
	t := c.Theme()
	sp := ob.qaActiveSpace()
	if sp == nil {
		ob.slashOpen = false
		return
	}
	busy := s.running()
	hasTurns := len(s.turns) > 0
	ctxCleared := !hasTurns || s.turns[len(s.turns)-1].contextBreakAfter
	planLabel := i18n.T("切换规划模式（只读）")
	if ob.agentMode == "plan" {
		planLabel = i18n.T("退出规划模式")
	}
	commands := []oneBotSlashItem{
		{
			cmd:   "/plan",
			label: planLabel,
			desc:  i18n.T("只阅读和规划步骤，不修改文档或白板"),
			icon:  iconListTree,
			run: func(*ui.Context) {
				if ob.agentMode == "plan" {
					ob.agentMode = ""
				} else {
					ob.agentMode = "plan"
				}
				ob.input = ""
				ob.slashOpen = false
				ob.focusInput = true
			},
		},
		{
			cmd:   "/compact",
			label: i18n.T("压缩当前对话上下文"),
			desc:  i18n.T("摘要早期轮次以释放上下文空间"),
			icon:  iconMinimize,
			run: func(*ui.Context) {
				ob.input = ""
				ob.slashOpen = false
				if !busy && activeContextTurns(s) >= 2 {
					ob.compactOneBotContext(sp.ID)
				}
			},
		},
		{
			cmd:   "/clear",
			label: i18n.T("清除上下文"),
			desc:  i18n.T("保留上方记录并从此处开启新上下文"),
			icon:  iconEraser,
			run: func(*ui.Context) {
				ob.input = ""
				ob.slashOpen = false
				if !busy && !ctxCleared {
					ob.clearOneBotContext(sp.ID)
				}
			},
		},
		{
			cmd:   "/new",
			label: i18n.T("新建对话"),
			desc:  i18n.T("归档当前记录并开始空白对话"),
			icon:  iconNewChat,
			run: func(*ui.Context) {
				ob.input = ""
				ob.slashOpen = false
				ob.clearQA()
			},
		},
		{
			cmd:   "/export",
			label: i18n.T("复制完整对话为 Markdown"),
			desc:  i18n.T("将当前对话的问答整理并复制到剪贴板"),
			icon:  iconCopy,
			run: func(c *ui.Context) {
				ob.input = ""
				ob.slashOpen = false
				if hasTurns {
					ob.copyQAText(c, "conv-copy", exportOneBotConversationMarkdown(s))
				}
			},
		},
	}
	if d := ob.host.activeDocument(); d != nil && d.board != nil {
		commands = append(commands, oneBotSlashItem{
			cmd:   "/board",
			label: i18n.T("检查白板并补全下游节点"),
			desc:  i18n.T("读取当前白板元素与连线，给出优化或补全方案"),
			icon:  iconWhiteboard,
			run: func(*ui.Context) {
				ob.input = i18n.T("请先读取当前白板的元素和 AI 节点，分析现有流程并帮我补全缺失的节点与连线")
				ob.slashOpen = false
				ob.focusInput = true
			},
		})
	}
	if ob.customCommandsSpace == sp.ID {
		for _, cc := range ob.customCommands {
			custom := cc
			label := custom.Description
			if label == "" {
				label = custom.Name
			}
			commands = append(commands, oneBotSlashItem{
				cmd:   "/" + custom.Name,
				label: label,
				desc:  custom.Description,
				icon:  iconFile,
				run: func(*ui.Context) {
					ob.input = "/" + custom.Name + " "
					ob.slashOpen = false
					ob.focusInput = true
				},
			})
		}
	}
	filter := ""
	if strings.HasPrefix(ob.input, "/") {
		filter = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(ob.input), "/"))
	}
	var matched []oneBotSlashItem
	for _, cmd := range commands {
		if filter == "" || strings.Contains(strings.ToLower(cmd.cmd+" "+cmd.label), filter) {
			matched = append(matched, cmd)
		}
	}
	if len(matched) == 0 {
		return
	}
	chrome.DropdownPanel(ui.Column(c.Key("qa-slash-panel")), t).Radius(controlRadius).Padding(8).Gap(2).Children(func() {
		ui.Row(c).Padding(2, 6, 4, 6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, i18n.T("快捷指令")).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted).Grow(1)
			if qaQuietIconAction(c, "slash-close", iconX, i18n.T("关闭"), i18n.T("关闭"), false, false).Clicked() {
				ob.slashOpen = false
			}
		})
		for _, item := range matched {
			row := ui.Row(c.Key("slash-"+item.cmd)).Padding(6, 8).Gap(8).Radius(6).AlignItems(ui.Center).
				Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(item.cmd + " " + item.label)
			if row.Hovered() {
				row.Background(hoverFill(t))
			}
			row.Children(func() {
				ui.Icon(c, item.icon).FontSize(13).TextColor(t.TextMuted).Shrink(0)
				ui.Text(c, item.label).FontSize(12.5).TextColor(t.Text).SingleLine().Grow(1).MinWidth(0)
				ui.Text(c, item.cmd).FontSize(11).FontFeatures("tnum").TextColor(t.TextMuted).NoWrap().Shrink(0)
			})
			if row.Clicked() {
				item.run(c)
			}
		}
	})
}

func (ob *qaState) oneBotMentionPanel(c *ui.Context) {
	if !ob.mentionOpen {
		return
	}
	sp := ob.qaActiveSpace()
	if sp == nil {
		ob.mentionOpen = false
		return
	}
	t := c.Theme()
	hasBoard := ob.host.activeDocument() != nil && ob.host.activeDocument().board != nil
	tabLabels := []string{i18n.T("文档"), i18n.T("其他空间")}
	if hasBoard {
		tabLabels = []string{i18n.T("文档"), i18n.T("白板节点"), i18n.T("其他空间")}
	}
	if ob.mentionTab >= len(tabLabels) {
		ob.mentionTab = 0
	}
	insertMention := func(token string) {
		if strings.HasSuffix(ob.input, "@") {
			ob.input = strings.TrimSuffix(ob.input, "@")
		}
		if ob.input != "" && !strings.HasSuffix(ob.input, " ") && !strings.HasSuffix(ob.input, "\n") {
			ob.input += " "
		}
		ob.input += token + " "
		ob.mentionOpen = false
		ob.focusInput = true
	}
	chrome.DropdownPanel(ui.Column(c.Key("qa-mention-panel")), t).Radius(controlRadius).Padding(8).Gap(6).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Row(c.Key("mention-tabs")).Gap(chrome.ChoiceGap).Padding(4).Radius(controlRadius).Background(t.Text.Alpha(0.05)).AlignItems(ui.Center).Children(func() {
				for i, lbl := range tabLabels {
					active := ob.mentionTab == i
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
						ob.mentionTab = i
					}
				}
			})
			ui.Spacer(c)
			if qaQuietIconAction(c, "mention-close", iconX, i18n.T("关闭"), i18n.T("关闭"), false, false).Clicked() {
				ob.mentionOpen = false
			}
		})
		chrome.TextInput(c.Key("mention-query"), &ob.mentionQuery).WidthPercent(100).Height(26).FontSize(12).
			Placeholder(i18n.T("筛选引用项")).Label(i18n.T("筛选引用项"))
		q := strings.ToLower(strings.TrimSpace(ob.mentionQuery))
		ui.Scroll(c.Key("mention-list")).MinHeight(0).MaxHeight(180).PaddingEnd(scrollbarGutter + chrome.ChoiceGap).Children(func() {
			ui.Column(c).Gap(chrome.ChoiceGap).Children(func() {
				shown := 0
				switch {
				case ob.mentionTab == 0:
					for _, node := range ob.host.docNodes() {
						title := vault.Title(path.Base(node.Path))
						if q != "" && !strings.Contains(strings.ToLower(title+" "+node.Path), q) {
							continue
						}
						shown++
						if shown > 30 {
							break
						}
						row := ui.Row(c.Key("doc-"+node.Path)).Padding(6, 8).Gap(8).Radius(6).AlignItems(ui.Center).
							Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(i18n.T("引用：") + title)
						if row.Hovered() {
							row.Background(hoverFill(t))
						}
						row.Children(func() {
							ui.Icon(c, iconFile).FontSize(12.5).TextColor(t.TextMuted).Shrink(0)
							ui.Text(c, title).FontSize(12.5).TextColor(t.Text).SingleLine().Grow(1).MinWidth(0)
							if dir := path.Dir(node.Path); dir != "." {
								ui.Text(c, dir).FontSize(11).TextColor(t.TextMuted).SingleLine().MaxWidth(100)
							}
						})
						if row.Clicked() {
							ob.addOneBotSpaceRefs(sp.ID, []string{node.Path})
							if strings.HasSuffix(ob.input, "@") {
								ob.input = strings.TrimSuffix(ob.input, "@")
							}
							ob.mentionOpen = false
							ob.focusInput = true
						}
					}
				case hasBoard && ob.mentionTab == 1:
					b := ob.host.activeDocument().board
					for _, e := range b.Scene.Elements {
						if e == nil || e.IsDeleted || e.IsLinear() || (e.Kind == whiteboard.KindText && e.ContainerID != "") {
							continue
						}
						lbl := oneBotBoardElementLabel(b.Scene, e)
						if q != "" && !strings.Contains(strings.ToLower(lbl+" "+e.ID), q) {
							continue
						}
						shown++
						if shown > 30 {
							break
						}
						row := ui.Row(c.Key("node-"+e.ID)).Padding(6, 8).Gap(8).Radius(6).AlignItems(ui.Center).
							Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(lbl)
						if row.Hovered() {
							row.Background(hoverFill(t))
						}
						row.Children(func() {
							ui.Icon(c, iconWhiteboard).FontSize(12.5).TextColor(t.TextMuted).Shrink(0)
							ui.Text(c, lbl).FontSize(12.5).TextColor(t.Text).SingleLine().Grow(1).MinWidth(0)
							ui.Text(c, e.ID).FontSize(11).FontFeatures("tnum").TextColor(t.TextMuted).NoWrap()
						})
						if row.Clicked() {
							if refs := b.OneBotReferences([]string{e.ID}); len(refs) != 0 {
								ob.input = strings.TrimSuffix(ob.input, "@")
								ob.mentionOpen = false
								ob.addBoardReferences(ob.host.activeDocument(), refs)
							} else {
								insertMention("@node:" + e.ID)
							}
						}
					}
				default:
					for _, ref := range ob.referenceSpaces(sp.ID) {
						if q != "" && !strings.Contains(strings.ToLower(ref.label), q) {
							continue
						}
						shown++
						row := ui.Row(c.Key("sp-"+ref.id)).Padding(6, 8).Gap(8).Radius(6).AlignItems(ui.Center).
							Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(ref.label)
						if row.Hovered() {
							row.Background(hoverFill(t))
						}
						row.Children(func() {
							ui.Icon(c, iconFolder).FontSize(12.5).TextColor(t.TextMuted).Shrink(0)
							ui.Text(c, ref.label).FontSize(12.5).TextColor(t.Text).SingleLine().Grow(1).MinWidth(0)
						})
						if row.Clicked() {
							insertMention("@空间「" + ref.label + "」")
						}
					}
				}
				if shown == 0 {
					ui.Text(c, i18n.T("没有匹配的引用项")).FontSize(12).TextColor(t.TextMuted).Padding(8, 6)
				}
			})
		})
	})
}
