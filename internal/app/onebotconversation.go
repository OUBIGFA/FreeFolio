package app

import (
	"fmt"
	"path"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/egoist/mygo/transfer"
)

// The composer/review hierarchy follows OpenCode's MIT-licensed desktop
// composer and session-review: one message timeline, one input, a quiet model
// selector, and expandable changes attached to assistant messages. See the
// pinned source record in third_party/opencode/README.md.
func (ob *qaState) oneBotHeaderMenu(c *ui.Context) {
	sp := ob.qaActiveSpace()
	var sess *qaSession
	if sp != nil {
		sess = ob.qaSession(sp.ID)
	}
	hasTurns := sess != nil && len(sess.turns) > 0
	busy := sess != nil && sess.running()
	renaming := sess != nil && ob.isRenamingConversation(sess.id)
	alreadyCleared := !hasTurns || sess.turns[len(sess.turns)-1].contextBreakAfter
	chrome.Menu(c, iconButton(c, "onebot-menu", iconEllipsis, i18n.T("OneBot 菜单"), i18n.T("更多"), false).Role(ui.RoleMenuButton), func(m *ui.Menu) {
		p := ob.host.preferences()
		m.Submenu(i18n.T("回答字号"), func(sub *ui.Menu) {
			for _, size := range []int{12, 14, 16, 18, 20, 24} {
				if sub.Item(fmt.Sprint(size)).Radio(p.AnswerSize == size || size == 14 && p.AnswerSize == 0).Chosen() {
					p.AnswerSize = size
					ob.host.savePrefs()
				}
			}
		})
		m.Submenu(i18n.T("OneBot 位置"), func(sub *ui.Menu) {
			position := ob.oneBotPosition()
			for i, label := range oneBotPositionLabels() {
				if sub.Item(label).Radio(position == i).Chosen() {
					ob.setOneBotPosition(i)
				}
			}
		})
		if m.Item(i18n.T("自动跟随回答滚动")).Checked(!p.NoFollowAnswer).Chosen() {
			p.NoFollowAnswer = !p.NoFollowAnswer
			ob.host.savePrefs()
		}
		if m.Item(i18n.T("按 Ctrl+Enter 发送")).Checked(p.SendWithCtrl).Chosen() {
			p.SendWithCtrl = !p.SendWithCtrl
			ob.host.savePrefs()
		}
		if m.Item(i18n.T("OneBot 设置")).Chosen() {
			ob.host.openSettings(tabAI)
		}
		if m.Item(i18n.T("编辑记录")).Chosen() {
			ob.loadOneBotHistory()
			ob.historyOpen = false
			ob.editHistoryOpen = true
		}
		m.Separator()
		if m.Item(i18n.T("AI 重命名任务")).Disabled(!hasTurns || busy || renaming).Chosen() && sp != nil && sess != nil {
			if sess.id == "" {
				ob.saveOneBotConversation(sp.ID, sess)
			}
			ob.renameOneBotConversationWithAI(sp.ID, sess.id, true, agent.Settings{})
		}
		if m.Item(i18n.T("重命名任务")).Disabled(!hasTurns).Chosen() && sp != nil && sess != nil {
			if sess.id == "" {
				ob.saveOneBotConversation(sp.ID, sess)
			}
			curTitle := sess.title
			if curTitle == "" {
				curTitle = oneBotConversationTitle(sess.turns)
			}
			ob.historyOpen = false
			ob.beginInlineRenameConversation(sess.id, curTitle, true)
		}
		m.Separator()
		if m.Item(i18n.T("压缩上下文")).Disabled(busy || sess == nil || sess.compacting || activeContextTurns(sess) < 2).Chosen() && sp != nil {
			ob.compactOneBotContext(sp.ID)
		}
		if m.Item(i18n.T("清除上下文")).Disabled(busy || alreadyCleared).Chosen() && sp != nil {
			ob.clearOneBotContext(sp.ID)
		}
		if m.Item(i18n.T("复制完整对话")).Disabled(!hasTurns).Chosen() {
			ob.copyQAText(c, "conv-copy", exportOneBotConversationMarkdown(sess))
		}
		m.Separator()
		if m.Item(i18n.T("仅做规划（只读）")).Checked(ob.agentMode == "plan").Chosen() {
			if ob.agentMode == "plan" {
				ob.agentMode = ""
			} else {
				ob.agentMode = "plan"
			}
		}
		if m.Item(i18n.T("直接修改")).Checked(ob.host.preferences().AI.Direct).Chosen() {
			ob.host.preferences().AI.Direct = !ob.host.preferences().AI.Direct
			ob.host.savePrefs()
		}
		if m.Item(i18n.T("清除编辑上下文")).Chosen() {
			ob.editMode = false
			ob.editTask = nil
			ob.editFollow = false
		}
	})
}

func quietOneBotAction(c *ui.Context, key, label string) ui.Element {
	e := ui.Row(c.Key(key)).Height(26).Padding(4, 8).AlignItems(ui.Center).Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(label)
	ink := c.Theme().TextMuted
	if e.Hovered() {
		ink = c.Theme().Text
		e.Background(c.Theme().Text.Alpha(0.04)).Radius(8)
	}
	e.Children(func() { ui.Text(c, label).FontSize(12).TextColor(ink).NoWrap() })
	return e
}

// oneBotApplyButton is the one emphasised action in a review row: accent text
// on a faint accent tint, so it reads as the next step without a heavy fill.
func oneBotApplyButton(c *ui.Context, key, label string) ui.Element {
	t := c.Theme()
	e := ui.Row(c.Key(key)).Height(26).Padding(4, 12).Radius(8).AlignItems(ui.Center).Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(label)
	fill := t.Accent.Alpha(0.1)
	if e.Hovered() {
		fill = t.Accent.Alpha(0.18)
	}
	e.Background(fill).Children(func() { ui.Text(c, label).FontSize(12).FontWeight(600).TextColor(t.Accent).NoWrap() })
	return e
}

func (ob *qaState) oneBotComposer(c *ui.Context, s *qaSession) {
	send := func() {
		if !ob.editMode && len(ob.attachments) == 0 && len(ob.quotes) == 0 && strings.TrimSpace(ob.input) == "/export" {
			ob.input = ""
			ob.slashOpen = false
			ob.copyQAText(c, "conv-copy", exportOneBotConversationMarkdown(s))
			return
		}
		ob.askQA()
	}
	t := c.Theme()
	if ob.editHistoryOpen {
		ui.Column(c.Key("history-drawer")).Background(t.Text.Alpha(0.024)).Children(func() {
			ui.Row(c.Key("history-head")).Padding(12, 20, 8, 20).AlignItems(ui.Center).Children(func() {
				ui.Text(c, i18n.T("编辑记录与恢复")).FontSize(12.5).FontWeight(600).Grow(1)
				if quietOneBotAction(c, "close-history", i18n.T("关闭记录")).Clicked() {
					ob.editHistoryOpen = false
				}
			})
			ui.Scroll(c.Key("history-popover")).Height(200).Padding(8, 20, 16, 20).Children(func() { ob.oneBotHistoryView(c) })
		})
	}
	if ob.editOptionsOpen {
		ui.Column(c.Key("edit-options")).Background(t.Text.Alpha(0.024)).Padding(16, 20).Gap(12).Children(func() {
			ob.oneBotScopeView(c)
			ui.Row(c).Justify(ui.End).Children(func() {
				if quietOneBotAction(c, "close-options", i18n.T("完成")).Clicked() {
					ob.editOptionsOpen = false
				}
			})
		})
	}
	ui.Column(c.Key("composer-margin")).Padding(12, 16, 16, 16).Gap(8).Shrink(0).Children(func() {
		ob.host.chatGPT().chatGPTUsageView(c)
		ob.oneBotQuestionPanel(c, s)
		ob.oneBotTodoPanel(c, s)
		ob.oneBotMidRunChoicePanel(c, s)
		ob.oneBotQueuePanel(c, s)
		ob.oneBotSlashPanel(c, s)
		ob.oneBotMentionPanel(c)
		const border = 1
		composer := ui.Column(c.Key("composer")).Radius(dialogRadius).Border(border, t.Border).Background(field(t)).Padding(10, 12, 8, 12).Gap(8)
		if ob.dropHover {
			composer.BorderColor(t.Accent).Background(t.Accent.Alpha(0.08).Over(field(t)))
		} else if composer.FocusWithin() {
			composer.BorderColor(t.Accent.Alpha(0.8))
		}
		composer.Children(func() {
			docRel := ""
			if !ob.editMode {
				docRel = ob.activeScopeDoc(ob.qaActiveSpace())
			}
			hasEditContext := ob.editMode && ob.editTask != nil && len(ob.editTask.Targets) > 0
			d := ob.host.activeDocument()
			var boardIDs []string
			if d != nil && d.board != nil {
				boardIDs = d.board.SelectedIDs()
			}
			hasModeChip := ob.agentMode == "plan" || ob.host.preferences().AI.Direct
			hasRefs := hasModeChip || docRel != "" || hasEditContext || len(boardIDs) > 0 || len(ob.quotes) > 0 || len(ob.attachments) > 0
			resizeHint := i18n.T("拖动调整高度；双击恢复默认；方向键微调")
			// Absolute offsets start inside the border. Center the hit area on the outer edge.
			grip := ui.Box(c.Key("composer-resizer")).Absolute().Left(dialogRadius - border).Right(dialogRadius - border).
				Top(-oneBotComposerGripHeight/2 - border).Height(oneBotComposerGripHeight).
				Cursor(ui.CursorResizeNS).Focusable().Role(ui.RoleSplitter).
				Label(i18n.T("调整输入框高度")).Description(resizeHint).Tooltip(resizeHint)
			if grip.Hovered() || grip.Pressed() || grip.FocusVisible() {
				grip.Center().Children(func() {
					ui.Box(c.Key("grip-mark")).IgnoreInput(true).Size(36, 3).Radius(2).Background(t.Accent.Alpha(0.85))
				})
			}
			ob.resizeOneBotComposer(c, grip, hasRefs)
			if ob.dropHover {
				ui.Row(c.Key("drop-hint")).Gap(8).Padding(8, 12).Radius(8).AlignItems(ui.Center).
					Background(t.Accent.Alpha(0.10)).Children(func() {
					ui.Icon(c, iconPlus).FontSize(13).TextColor(t.Accent)
					ui.Text(c, i18n.T("松开以引用到 OneBot（支持多文件、图片）")).FontSize(12).FontWeight(500).TextColor(t.Accent)
				})
			}
			if hasRefs {
				_, height := c.Size()
				ui.Scroll(c.Key("draft-references")).MinHeight(0).MaxHeight(min(108, height/5)).PaddingEnd(scrollbarGutter).Children(func() {
					ui.Row(c.Key("draft-ref-row")).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
						if ob.agentMode == "plan" {
							ui.Row(c.Key("mode-plan-chip")).Height(24).Padding(0, 4, 0, 8).Gap(6).Radius(8).AlignItems(ui.Center).
								Background(t.Accent.Alpha(0.10)).Children(func() {
								ui.Text(c, i18n.T("规划模式")).FontSize(11.5).FontWeight(500).TextColor(t.Accent).NoWrap()
								x := ui.Row(c.Key("clear-plan-mode")).Size(20, 20).Radius(6).Center().Cursor(ui.CursorPointer).
									Focusable().Role(ui.RoleButton).Label(i18n.T("退出规划模式")).Tooltip(i18n.T("退出规划模式"))
								if x.Hovered() {
									x.Background(hoverFill(t))
								}
								x.Children(func() { ui.Icon(c, iconX).FontSize(11).TextColor(t.Accent) })
								if x.Clicked() {
									ob.agentMode = ""
								}
							})
						}
						if len(boardIDs) > 0 {
							chipLabel := fmt.Sprintf(i18n.T("已选 %d 个白板元素"), len(boardIDs))
							if len(boardIDs) == 1 {
								chipLabel = oneBotBoardElementLabel(d.board.Scene, d.board.Scene.ElementByID(boardIDs[0]))
							}
							chip := ui.Row(c.Key("board-sel-chip")).Height(24).Padding(0, 8).Gap(6).Radius(8).AlignItems(ui.Center).
								Background(t.Text.Alpha(0.05)).Focusable().Role(ui.RoleButton).Cursor(ui.CursorPointer).
								Label(i18n.T("添加到 OneBot")).Description(chipLabel).Tooltip(i18n.T("添加到 OneBot"))
							if chip.Hovered() {
								chip.Background(hoverFill(t))
							}
							chip.Children(func() {
								ui.Icon(c, iconWhiteboard).FontSize(12).TextColor(t.Accent).Shrink(0)
								tooltipIfTruncated(ui.Text(c, chipLabel).FontSize(11.5).FontWeight(500).TextColor(t.Text.Alpha(0.88)).SingleLine().MaxWidth(160), chipLabel)
								ui.Icon(c, iconPlus).FontSize(12).TextColor(t.TextMuted).Shrink(0)
							})
							if chip.Clicked() {
								if refs := d.board.OneBotReferences(boardIDs); len(refs) > 0 {
									ob.addBoardReferences(d, refs)
								} else {
									ob.host.notify("%s", i18n.T("请选择有文字或图片的白板元素"))
								}
							}
						}
						if docRel != "" {
							docTitle := vault.Title(path.Base(docRel))
							ui.Row(c.Key("scope-doc")).Height(24).Padding(0, 4, 0, 8).Gap(6).Radius(8).AlignItems(ui.Center).
								Background(t.Text.Alpha(0.05)).Children(func() {
								ui.Icon(c, iconFile).FontSize(12).TextColor(t.Accent).Shrink(0)
								docText := ui.Text(c, docTitle).FontSize(11.5).FontWeight(500).TextColor(t.Text.Alpha(0.88)).SingleLine().MaxWidth(180)
								if path.Dir(docRel) != "." || docText.Truncated() {
									docText.Tooltip(docRel)
								}
								x := ui.Row(c.Key("clear-scope-doc")).Size(20, 20).Radius(6).Center().Cursor(ui.CursorPointer).
									Focusable().Role(ui.RoleButton).Label(i18n.T("切换到整个空间")).Tooltip(i18n.T("切换到整个空间"))
								if x.Hovered() {
									x.Background(hoverFill(t))
								}
								x.Children(func() { ui.Icon(c, iconX).FontSize(11).TextColor(t.TextMuted) })
								if x.Clicked() {
									ob.scopeSpace, ob.scopeDoc = "", ""
								}
							})
						}
						if task := ob.editTask; hasEditContext {
							label := task.Targets[0].Path
							if len(task.Targets) > 1 {
								label += fmt.Sprintf(" · %s", oneBotScopeLabel(task.Scope))
							} else {
								excerpt := []rune(strings.TrimSpace(task.Targets[0].Target.Text))
								if len(excerpt) > 36 {
									excerpt = append(excerpt[:36], '…')
								}
								label += " · " + string(excerpt)
							}
							ui.Row(c.Key("selection-context")).Height(24).Padding(0, 4, 0, 8).Gap(6).Radius(8).AlignItems(ui.Center).
								Background(t.Accent.Alpha(0.09)).Children(func() {
								ui.Icon(c, iconPencil).FontSize(12).TextColor(t.Accent).Shrink(0)
								tooltipIfTruncated(ui.Text(c, label).FontSize(11.5).FontWeight(500).TextColor(t.Text.Alpha(0.88)).SingleLine().MaxWidth(240), label)
								x := ui.Row(c.Key("clear-context")).Size(20, 20).Radius(6).Center().Cursor(ui.CursorPointer).
									Focusable().Role(ui.RoleButton).Label(i18n.T("清除编辑上下文")).Tooltip(i18n.T("清除编辑上下文"))
								if x.Hovered() {
									x.Background(hoverFill(t))
								}
								x.Children(func() { ui.Icon(c, iconX).FontSize(11).TextColor(t.TextMuted) })
								if x.Clicked() {
									ob.editMode = false
									ob.editTask = nil
									ob.editFollow = false
								}
							})
						}
						for i, q := range ob.quotes {
							idx := i
							if ob.oneBotQuoteChip(c, fmt.Sprintf("q-%d", i), q, func() {
								ob.quotes = append(ob.quotes[:idx:idx], ob.quotes[idx+1:]...)
							}) {
								break
							}
						}
						for i, item := range ob.attachments {
							idx := i
							if ob.oneBotAttachmentChip(c, fmt.Sprintf("a-%d", i), item.badge(), func() {
								ob.attachments = append(ob.attachments[:idx:idx], ob.attachments[idx+1:]...)
							}) {
								break
							}
						}
					})
				})
			}
			svc := c.Services()
			placeholder := i18n.T("发送消息，输入 / 指令或 @ 引用，或拖入附件")
			if ob.input == "" && !ob.editMode && s != nil && s.suggestion != "" && s.cancel == nil && !s.compacting {
				placeholder = fmt.Sprintf(i18n.T("%s（按 Tab 填入）"), s.suggestion)
			}
			in := ui.TextAreaBase(c.Key("qa-question"), &ob.input).FontSize(14).Padding(4, 0).Label(i18n.T("问题")).Placeholder(placeholder).OnTextKey(func(key ui.TextKey) bool {
				if key.Key == ui.KeyTab && key.Mods == 0 && !ob.editMode && key.Text() == "" && s != nil && s.suggestion != "" && s.cancel == nil && !s.compacting {
					ob.input = s.suggestion
					s.suggestion = ""
					key.SetText(ob.input)
					return true
				}
				if key.Key == ui.KeyEscape && (ob.slashOpen || ob.mentionOpen) {
					ob.slashOpen = false
					ob.mentionOpen = false
					return true
				}
				sendMods := ui.Modifiers(0)
				if ob.host.preferences().SendWithCtrl {
					sendMods = ui.Cmd
				}
				if key.Key != ui.KeyEnter || key.Mods != sendMods {
					return false
				}
				ob.input = key.Text()
				send()
				if ob.input != key.Text() {
					key.SetText(ob.input)
				}
				return true
			}).OnPaste(func(text string) bool {
				data := svc.ReadClipboardData(transfer.FileList, transfer.PNG)
				if files, err := data.Files(); err == nil && len(files) > 0 {
					ob.addOneBotFiles(files)
					return true
				}
				if text == "" {
					if raw, err := data.Read(transfer.PNG); err == nil && len(raw) > 0 {
						ob.addOneBotClipboardImage(raw)
						return true
					}
				}
				return false
			})
			if h := ob.oneBotComposerHeight(c, hasRefs); h > 0 {
				in.Lines(0, 0).Height(h).MinHeight(oneBotComposerMinHeight)
			} else {
				in.Lines(1, 6).MinHeight(24)
			}
			if h := in.LayoutBounds().H; h > 0 {
				ob.composerLastH = h
			}
			if in.Changed() {
				if ob.input != "" && s != nil {
					s.cancelSuggestion()
				}
				if strings.HasPrefix(ob.input, "/") && !strings.ContainsAny(ob.input, " \t\n") {
					if !ob.slashOpen {
						ob.refreshOneBotCustomCommands(ob.qaActiveSpace())
					}
					ob.slashOpen = true
					ob.mentionOpen = false
				} else if ob.slashOpen && (!strings.HasPrefix(ob.input, "/") || strings.ContainsAny(ob.input, " \t\n")) {
					ob.slashOpen = false
				}
				if strings.HasSuffix(ob.input, "@") {
					ob.mentionOpen = true
					ob.mentionQuery = ""
					ob.slashOpen = false
				}
			}
			if ob.focusInput {
				ob.focusInput = false
				in.Focus()
			}
			ui.Row(c.Key("composer-toolbar")).Gap(6).AlignItems(ui.Center).Children(func() {
				sendLabel := i18n.T("发送 (Enter)")
				busySendLabel := i18n.T("选择插入或排队 (Enter)")
				switch ob.host.preferences().AI.EffectiveRunningSendMode() {
				case prefs.OneBotSendSteer:
					busySendLabel = i18n.T("插入当前对话 (Enter)")
				case prefs.OneBotSendQueue:
					busySendLabel = i18n.T("加入发送队列 (Enter)")
				}
				if ob.host.preferences().SendWithCtrl {
					sendLabel = i18n.T("发送 (Ctrl+Enter)")
					switch ob.host.preferences().AI.EffectiveRunningSendMode() {
					case prefs.OneBotSendSteer:
						busySendLabel = i18n.T("插入当前对话 (Ctrl+Enter)")
					case prefs.OneBotSendQueue:
						busySendLabel = i18n.T("加入发送队列 (Ctrl+Enter)")
					default:
						busySendLabel = i18n.T("选择插入或排队 (Ctrl+Enter)")
					}
				}
				busy := s.running()
				if task := ob.editTask; task != nil && (task.Running || task.Applying) {
					busy = true
				}
				ctxCleared := len(s.turns) == 0 || s.turns[len(s.turns)-1].contextBreakAfter
				ui.Row(c.Key("composer-tools")).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
					chrome.Menu(c, iconButton(c, "context-add", iconPlus, i18n.T("添加上下文"), i18n.T("添加附件或编辑范围"), false).Size(26, 26).Shrink(0).Role(ui.RoleMenuButton), func(m *ui.Menu) {
						if m.Item(i18n.T("添加附件")).Chosen() {
							ob.pickOneBotAttachments()
						}
						if sp := ob.qaActiveSpace(); sp != nil && ob.host.fileLocations() == nil {
							ob.referenceMenu(m, sp.ID)
							if ob.activeScopeDoc(sp) != "" {
								if m.Item(i18n.T("切换到整个空间")).Chosen() {
									ob.scopeSpace, ob.scopeDoc = "", ""
								}
							} else if d := ob.host.activeDocument(); d != nil && d.space == sp && d.loadErr == nil {
								if m.Item(i18n.T("关联当前文档")).Chosen() {
									ob.scopeSpace, ob.scopeDoc = sp.ID, d.rel
								}
							}
						}
						m.Separator()
						for _, scope := range []string{"selection", "section", "document"} {
							if m.Item(oneBotScopeLabel(scope)).Chosen() {
								ob.beginOneBotEdit(scope)
							}
						}
						if m.Item(i18n.T("选定多篇文档")).Chosen() {
							ob.editScope = "documents"
							ob.editOptionsOpen = true
							ob.editDocumentsOpen = true
						}
						if m.Item(i18n.T("创建新文档")).Chosen() {
							ob.beginOneBotEdit("new")
							ob.editOptionsOpen = true
						}
						m.Separator()
						if m.Item(i18n.T("提供三个方案")).Checked(ob.editCount == 3).Chosen() {
							ob.editCount = 3
							if !ob.editMode {
								ob.beginOneBotEdit("document")
							}
						}
						if m.Item(i18n.T("更多编辑选项")).Chosen() {
							ob.editOptionsOpen = true
						}
					})
					if !ctxCleared && iconButton(c, "qa-clear-context", iconEraser, i18n.T("清除上下文"), i18n.T("清除上下文（保留上方记录，重新开始对话）"), busy).Size(24, 24).Shrink(0).Clicked() {
						ob.clearOneBotContext(s.spaceID)
					}
					mentionBtn := iconButton(c, "qa-mention-btn", iconAtSign, i18n.T("引用文档或节点"), i18n.T("引用文档、白板节点或其他空间 (@)"), false).Size(24, 24).Shrink(0)
					if ob.mentionOpen {
						mentionBtn.Background(t.Accent.Alpha(0.12)).TextColor(t.Accent)
					}
					if mentionBtn.Clicked() {
						ob.mentionOpen = !ob.mentionOpen
						ob.mentionQuery = ""
						ob.slashOpen = false
					}
					slashBtn := iconButton(c, "qa-slash-btn", iconSlashCmd, i18n.T("快捷指令"), i18n.T("快捷指令 (/)"), false).Size(24, 24).Shrink(0)
					if ob.slashOpen {
						slashBtn.Background(t.Accent.Alpha(0.12)).TextColor(t.Accent)
					}
					if slashBtn.Clicked() {
						ob.slashOpen = !ob.slashOpen
						if ob.slashOpen {
							ob.refreshOneBotCustomCommands(ob.qaActiveSpace())
						}
						ob.mentionOpen = false
					}
				})
				ob.oneBotCompactModel(c)
				ob.reasoningMenu(c)
				ui.Spacer(c).MinWidth(0)
				ob.oneBotContextMeter(c, s, busy, ctxCleared)
				hasDraft := strings.TrimSpace(ob.input) != "" || (!ob.editMode && (len(ob.attachments) > 0 || len(ob.quotes) > 0))
				if busy && !hasDraft {
					if qaRoundButton(c, "qa-stop", iconStop, i18n.T("停止"), false).Clicked() {
						if task := ob.editTask; task != nil && (task.Running || task.Applying) {
							ob.stopOneBotEdit()
						} else {
							ob.stopQA()
						}
					}
				} else if busy && hasDraft && !ob.editMode {
					if qaRoundButton(c, "qa-queue-send", iconArrowUp, busySendLabel, in.Composing()).Clicked() {
						send()
					}
				} else if qaRoundButton(c, "qa-send", iconArrowUp, sendLabel, !hasDraft || in.Composing()).Clicked() {
					send()
				}
			})
		})
	})
}

func oneBotAttachmentIcon(kind string) *ui.SVG {
	if kind == "image" {
		return iconImage
	}
	return iconFile
}

// oneBotAttachmentChip renders one compact hairline chip for an attached file or image.
func (ob *qaState) oneBotAttachmentChip(c *ui.Context, key string, b oneBotAttachmentBadge, onRemove func()) bool {
	t := c.Theme()
	clickable := b.SpaceID != "" && b.RelPath != ""
	removed := false
	ui.Row(c.Key(key)).Height(24).Radius(8).AlignItems(ui.Center).
		Background(t.Surface).Border(1, t.Border).Children(func() {
		var body ui.Element
		if clickable {
			body = ui.Row(c.Key("open")).Height(22).PaddingX(8).Gap(6).Radius(7).AlignItems(ui.Center).
				Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(i18n.T("打开附件：") + b.Name).Tooltip(b.RelPath)
			if body.Hovered() {
				body.Background(hoverFill(t))
			}
		} else {
			body = ui.Row(c.Key("info")).Height(22).PaddingX(8).Gap(6).Radius(7).AlignItems(ui.Center)
			if b.MIME != "" {
				body.Tooltip(b.MIME)
			}
		}
		body.Children(func() {
			if b.Thumb != nil {
				ui.Image(c, b.Thumb).Size(16, 16).Radius(4).Shrink(0)
			} else {
				ui.Icon(c, oneBotAttachmentIcon(b.Kind)).FontSize(12).TextColor(t.TextMuted).Shrink(0)
			}
			ui.Text(c, b.Name).FontSize(11.5).TextColor(t.Text.Alpha(0.86)).SingleLine().MaxWidth(156)
		})
		if clickable && body.Clicked() {
			ob.host.openAnywhere(b.SpaceID, b.RelPath)
		}
		if onRemove != nil {
			x := ui.Row(c.Key("remove")).Size(20, 22).Radius(7).Center().Cursor(ui.CursorPointer).
				Focusable().Role(ui.RoleButton).Label(i18n.T("移除附件：") + b.Name)
			if x.Hovered() {
				x.Background(hoverFill(t))
			}
			x.Children(func() { ui.Icon(c, iconX).FontSize(11).TextColor(t.TextMuted) })
			if x.Clicked() {
				onRemove()
				removed = true
			}
		}
	})
	return removed
}

// oneBotTurnReferences renders a user turn's quotes and attachments together in
// one right-aligned wrapping strip so chips never stack into separate bands.
func (ob *qaState) oneBotTurnReferences(c *ui.Context, key string, quotes []oneBotQuote, badges []oneBotAttachmentBadge) {
	if len(quotes) == 0 && len(badges) == 0 {
		return
	}
	ui.Row(c.Key(key)).Gap(8).Wrap().Justify(ui.End).AlignItems(ui.Center).Children(func() {
		for i, q := range quotes {
			ob.oneBotQuoteChip(c, fmt.Sprintf("q-%d", i), q, nil)
		}
		for i, b := range badges {
			ob.oneBotAttachmentChip(c, fmt.Sprintf("a-%d", i), b, nil)
		}
	})
}

func (ob *qaState) oneBotCompactModel(c *ui.Context) {
	t := c.Theme()
	label := i18n.T("选择模型")
	activeConn := ob.host.preferences().AI.Current()
	if activeConn != nil && activeConn.Model != "" {
		label = oneBotModelName(activeConn.Name, activeConn.Model)
		if activeConn.Protocol == agent.ChatGPT {
			if model := activeConn.CurrentModel(); model != nil && model.Name != "" {
				label = oneBotModelName(activeConn.Name, model.Name)
			}
		}
	}
	b := ui.Row(c.Key("onebot-model")).Height(26).Padding(0, 6).Gap(4).Radius(controlRadius).
		AlignItems(ui.Center).Cursor(ui.CursorPointer).Focusable().Role(ui.RoleMenuButton).
		MinWidth(56).Shrink(1).Label(i18n.T("选择模型"))
	ink := t.TextMuted
	if ob.modelPickerOpen {
		b.Background(t.Accent.Alpha(0.12))
		ink = t.Accent
	} else if b.Hovered() {
		b.Background(hoverFill(t))
		ink = t.Text
	}
	b.Children(func() {
		lbl := ui.Text(c, label).FontSize(12).TextColor(ink).SingleLine().Shrink(1).MinWidth(0)
		tooltipIfTruncated(lbl, label)
		ui.Icon(c, iconChevronDown).FontSize(11).TextColor(ink.Alpha(0.75)).Shrink(0)
	})
	if b.Clicked() {
		ob.modelPickerOpen = !ob.modelPickerOpen
		if ob.modelPickerOpen {
			ob.meterOpen = false
			ob.modelPickerQuery = ""
		}
	}
	if !ob.modelPickerOpen {
		return
	}

	winW, _ := c.Size()
	ui.Overlay(c.Key("onebot-model-overlay"), func() {
		ui.PopoverBase(c.Key("onebot-model-popover"), b, &ob.modelPickerOpen, func(card ui.Element) {
			chrome.DropdownPanel(card, t).AttachTo(b, ui.AnchorTopLeft, ui.AnchorBottomLeft).Margin(0, 0, 8, 0).
				Width(min(312, max(240, winW-24))).MaxHeight(380).Padding(12).Gap(8).Radius(12).
				Role(ui.RoleDialog).Label(i18n.T("选择模型"))
			card.Children(func() {
				totalModels := 0
				for _, conn := range ob.host.preferences().AI.Connections {
					for _, m := range conn.Models {
						if m.Enabled && !conn.GenerationOnly(m.ID) {
							totalModels++
						}
					}
				}
				if totalModels >= 6 {
					chrome.TextInput(c.Key("model-search"), &ob.modelPickerQuery).WidthPercent(100).Height(30).
						Placeholder(i18n.T("搜索模型")).Label(i18n.T("搜索模型")).AutoFocus()
				}

				q := strings.ToLower(strings.TrimSpace(ob.modelPickerQuery))
				ui.Scroll(c.Key("model-list")).Grow(1).MinHeight(0).MaxHeight(240).PaddingEnd(scrollbarGutter + chrome.ChoiceGap).Children(func() {
					ui.Column(c.Key("groups")).Gap(8).Children(func() {
						shown := 0
						for _, conn := range ob.host.preferences().AI.Connections {
							var matches []agent.ModelInfo
							for _, model := range conn.Models {
								if !model.Enabled || conn.GenerationOnly(model.ID) {
									continue
								}
								name := model.ID
								if conn.Protocol == agent.ChatGPT && model.Name != "" {
									name = model.Name
								}
								if q != "" && !strings.Contains(strings.ToLower(name), q) && !strings.Contains(strings.ToLower(conn.Name), q) && !strings.Contains(strings.ToLower(model.ID), q) {
									continue
								}
								matches = append(matches, model)
							}
							if len(matches) == 0 {
								continue
							}
							shown += len(matches)
							ui.Column(c.Key("grp-" + conn.ID)).Gap(chrome.ChoiceGap).Children(func() {
								if conn.Name != "" {
									ui.Text(c, conn.Name).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted).Padding(4, 8).SingleLine()
								}
								for _, model := range matches {
									name := model.ID
									if conn.Protocol == agent.ChatGPT && model.Name != "" {
										name = model.Name
									}
									selected := conn.ID == ob.host.preferences().AI.Active && conn.Model == model.ID
									row := ui.Row(c.Key("m-"+conn.ID+"-"+model.ID)).Height(30).Padding(0, 8).Gap(6).Radius(8).
										AlignItems(ui.Center).Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).
										Label(oneBotModelName(conn.Name, name))
									if selected {
										row.Background(t.Accent.Alpha(0.10))
									} else if row.Hovered() {
										row.Background(hoverFill(t))
									}
									row.Children(func() {
										if selected {
											ui.Icon(c, iconCheck).FontSize(12).TextColor(t.Accent).Shrink(0)
										} else {
											ui.Box(c.Key("sp")).Size(12, 12).Shrink(0)
										}
										nameCol := t.Text
										if selected {
											nameCol = t.Accent
										}
										ui.Text(c, name).FontSize(12.5).TextColor(nameCol).SingleLine().Grow(1).Shrink(1).MinWidth(0)
										var caps []string
										if model.Capabilities.Context > 0 {
											caps = append(caps, formatTokenCount(model.Capabilities.Context))
										}
										if model.Capabilities.Reasoning == agent.Supported {
											caps = append(caps, i18n.T("推理"))
										}
										if model.Capabilities.Accepts("image") {
											caps = append(caps, i18n.T("视觉"))
										}
										if len(caps) > 0 {
											ui.Text(c, strings.Join(caps, " · ")).FontSize(11).FontFeatures("tnum").TextColor(t.TextMuted).NoWrap().Shrink(0)
										}
									})
									if row.Clicked() {
										if ob.host.preferences().AI.Active != conn.ID {
											ob.selectAIConnection(conn.ID)
										}
										ob.host.preferences().AI.Current().Model = model.ID
										ob.host.savePrefs()
										if sp := ob.qaActiveSpace(); sp != nil {
											sess := ob.qaSession(sp.ID)
											sess.modelRef = &prefs.AIModelRef{Connection: conn.ID, Model: model.ID}
											if len(sess.turns) > 0 {
												ob.saveOneBotConversation(sp.ID, sess)
											}
										}
										ob.modelPickerOpen = false
									}
								}
							})
						}
						if shown == 0 {
							ui.Text(c, i18n.T("没有匹配的模型")).FontSize(12).TextColor(t.TextMuted).Padding(8, 8)
						}
					})
				})

				ui.Box(c.Key("f-sep")).Height(1).Background(t.Border.Alpha(0.7))
				if quietOneBotAction(c, "manage-providers", i18n.T("管理供应商")).WidthPercent(100).Clicked() {
					ob.modelPickerOpen = false
					ob.host.openSettings(tabAI)
				}
			})
		})
	})
}

// oneBotModelName is the full name of a model: its provider, then its ID,
// so models of the same ID from two providers read apart.
func oneBotModelName(provider, model string) string {
	if provider = strings.TrimSpace(provider); provider == "" {
		return model
	}
	return provider + " / " + model
}

func (ob *qaState) attachOneBotTask(task *oneBotTask) {
	s := ob.qaSession(task.SpaceID)
	for _, turn := range s.turns {
		if turn.edit == task {
			return
		}
	}
	s.turns = append(s.turns, &qaTurn{assistant: task.Assistant, model: ob.qaSettings().Model, start: len(s.history), question: task.Instruction, edit: task})
	s.list.ScrollToEnd()
	ob.saveOneBotConversation(task.SpaceID, s)
}

func (ob *qaState) oneBotReply(c *ui.Context, task *oneBotTask) {
	if task == nil {
		return
	}
	t := c.Theme()
	ui.Column(c.Key("onebot-edit-reply")).Gap(12).Children(func() {
		if task.Stopped {
			ui.Text(c, i18n.T("已停止，未应用的内容保留为草稿")).FontSize(13).TextColor(t.TextMuted)
		}
		if task.Running || task.Applying {
			if task.Error != "" {
				ui.Text(c, task.Error).TextColor(t.Danger).FontSize(13)
			}
			label := i18n.T("正在生成修改")
			if task.Applying {
				label = i18n.T("正在应用并保存")
			}
			ui.Row(c.Key("edit-status")).Gap(8).AlignItems(ui.Center).Children(func() {
				qaLoader(c, &task.loader, loaderRingResize)
				ui.Text(c, label).FontSize(13).TextColor(t.TextMuted).Role(ui.RoleStatus)
			})
			if task.Running && task.Selected >= 0 && task.Selected < len(task.Candidates) {
				candidate := task.Candidates[task.Selected]
				ob.oneBotReplyText(c, task, candidate, candidate.Text)
			}
			return
		}
		if len(task.Candidates) == 0 {
			if task.Error != "" {
				ui.Text(c, task.Error).TextColor(t.Danger).FontSize(13)
			}
			return
		}
		if task.Selected < 0 || task.Selected >= len(task.Candidates) {
			task.Selected = 0
		}
		if len(task.Candidates) > 1 {
			ui.Row(c.Key("alternatives")).Gap(8).Wrap().Children(func() {
				for i := range task.Candidates {
					label := fmt.Sprintf(i18n.T("方案 %d"), i+1)
					selected := i == task.Selected
					el := ui.Row(c.Key(fmt.Sprint(i))).Height(26).Padding(0, 16).Radius(8).AlignItems(ui.Center).
						Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(label)
					ink := t.TextMuted
					if selected {
						ink = t.Accent
						el.Background(t.Accent.Alpha(0.12)).Border(1, t.Accent.Alpha(0.28))
					} else {
						el.Background(t.Text.Alpha(0.035))
						if el.Hovered() {
							ink = t.Text
							el.Background(hoverFill(t))
						}
					}
					el.Children(func() {
						txt := ui.Text(c, label).FontSize(12).TextColor(ink).NoWrap()
						if selected {
							txt.FontWeight(600)
						}
					})
					if el.Clicked() {
						if task.review != nil && task.Selected != i {
							task.review, task.Error = nil, ""
						}
						task.Selected = i
					}
				}
			})
		}
		candidate := task.Candidates[task.Selected]
		if candidate.Error != "" {
			ui.Text(c, candidate.Error).FontSize(13).TextColor(t.Danger)
			if quietOneBotAction(c, "retry", i18n.T("重试")).Clicked() {
				ob.editTask = task
				ob.editMode = true
				ob.input = task.Instruction
				ob.focusInput = true
			}
			return
		}
		if !candidate.Complete {
			if task.Error != "" {
				ui.Text(c, task.Error).TextColor(t.Danger).FontSize(13)
			}
			return
		}
		if len(candidate.Changes) == 0 {
			if task.Error != "" {
				ui.Text(c, task.Error).TextColor(t.Danger).FontSize(13)
			}
			text := candidate.Text
			if strings.TrimSpace(text) == "" {
				text = i18n.T("没有产生修改")
			}
			ob.oneBotReplyText(c, task, candidate, text)
			return
		}
		// The assistant answer previews its wording. JSON protocol text never
		// appears in the conversation, even while partial data is arriving.
		var parts []string
		pending, saved, kept := 0, 0, 0
		paths := map[string]bool{}
		for _, ch := range candidate.Changes {
			paths[ch.Path] = true
			if ch.Status == "pending" {
				pending++
			}
			if ch.Status == "saved" {
				saved++
			}
			if ch.Status == "kept" {
				kept++
			}
			content := ch.Operation.Text
			if ch.NewText != "" {
				content = ch.NewText
			}
			if content != "" {
				parts = append(parts, content)
			}
		}
		preview := strings.Join(parts, "\n\n")
		if len([]rune(preview)) > 2400 {
			preview = string([]rune(preview)[:2400]) + "…"
		}
		ob.oneBotReplyText(c, task, candidate, preview)
		label := fmt.Sprintf(i18n.T("%d 个文件 · %d 处修改"), len(paths), len(candidate.Changes))
		if kept == len(candidate.Changes) {
			label = i18n.T("已保留当前内容")
		} else if saved == len(candidate.Changes) {
			label = i18n.T("已保存") + " · " + label
		} else if saved+kept == len(candidate.Changes) {
			label = fmt.Sprintf(i18n.T("已保存 %d 处 · 已保留 %d 处"), saved, kept)
		} else if pending > 0 && pending < len(candidate.Changes) {
			label += fmt.Sprintf(i18n.T(" · 待审阅 %d"), pending)
		}
		// One unified hairline card hosts both the summary header and optional
		// inline diff so review never nests boxes inside boxes.
		ui.Column(c.Key("change-card")).Radius(12).Background(t.Surface).Border(1, t.Border).Clip().Children(func() {
			ui.Row(c.Key("change-summary")).Gap(8).Padding(8, 12).Wrap().AlignItems(ui.Center).Children(func() {
				sumIcon, sumInk := iconPencil, t.TextMuted
				if saved+kept == len(candidate.Changes) {
					sumIcon, sumInk = iconCheck, t.Success
				} else if pending > 0 {
					sumInk = t.Accent
				}
				toggle := ui.Row(c.Key("diff")).Height(26).Padding(0, 8, 0, 4).Gap(8).Radius(8).AlignItems(ui.Center).
					Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(label)
				if toggle.Hovered() {
					toggle.Background(hoverFill(t))
				}
				toggle.Children(func() {
					ui.Icon(c, sumIcon).FontSize(13).TextColor(sumInk).Shrink(0)
					ui.Text(c, label).FontSize(12.5).FontWeight(500).FontFeatures("tnum").TextColor(t.Text).NoWrap()
					rot := float32(0)
					if task.ShowDiff {
						rot = 90
					}
					ui.Box(c.Key("diff-chev")).Size(14, 14).Center().Shrink(0).
						AnimatePose(ui.Pose{Rotate: rot}, chrome.DisclosureMotion).Children(func() {
						ui.Icon(c, iconChevronRight).FontSize(11).TextColor(t.TextMuted)
					})
				})
				if toggle.Clicked() {
					task.ShowDiff = !task.ShowDiff
				}
				ui.Spacer(c)
				if task.ShowDiff {
					modeLabel := i18n.T("行内对比")
					if task.DiffLineMode {
						modeLabel = i18n.T("逐行对比")
					}
					if quietOneBotAction(c, "diff-mode", modeLabel).Tooltip(i18n.T("切换行内对比与逐行对比")).Clicked() {
						task.DiffLineMode = !task.DiffLineMode
					}
				}
				if pending > 0 && task.review == nil {
					if oneBotApplyButton(c, "apply", i18n.T("应用修改")).Clicked() {
						if err := ob.applyOneBotCandidate(task, task.Selected, -1); err != nil {
							task.Error = err.Error()
						}
					}
				}
				chrome.Menu(c, iconButton(c, "more", iconEllipsis, i18n.T("修改操作"), i18n.T("更多"), false).Size(26, 26).Role(ui.RoleMenuButton), func(m *ui.Menu) {
					if m.Item(i18n.T("继续调整方案")).Chosen() {
						ob.editTask = task
						ob.editMode = true
						ob.editFollow = true
						ob.focusInput = true
					}
					if m.Item(i18n.T("基于最新原文重试")).Chosen() {
						ob.restartOneBotTask(task)
					}
					if m.Item(i18n.T("拒绝全部")).Chosen() {
						task.review, task.Error = nil, ""
						for _, ch := range candidate.Changes {
							if ch.Status == "pending" {
								ch.Status, ch.Error = "rejected", ""
							}
						}
						ob.keepOneBotTask(task)
					}
					if m.Item(i18n.T("回退本方案")).Chosen() {
						ob.revertOneBotCandidate(task, candidate)
					}
				})
			})
			if task.review != nil {
				ob.oneBotConflictView(c.Key("resolve"), task)
			} else if task.Error != "" {
				ui.Row(c.Key("apply-error")).Gap(8).Padding(8, 12).AlignItems(ui.Start).
					Background(t.Danger.Alpha(0.06)).BorderWidth(1, 0, 0, 0).BorderColor(t.Danger.Alpha(0.22)).Children(func() {
					ui.Icon(c, iconAlert).FontSize(13).TextColor(t.Danger).Padding(2, 0, 0, 0).Shrink(0)
					ui.Text(c, task.Error).TextColor(t.Danger).FontSize(12).LineHeight(1.45).Selectable().Grow(1).MinWidth(0)
				})
			}
			if task.ShowDiff {
				for i, ch := range candidate.Changes {
					ui.Box(c.Key(fmt.Sprintf("sep-%d", i))).Height(1).Background(t.Border.Alpha(0.7))
					ob.oneBotChangeView(c.Key(i), task, task.Selected, i, ch)
				}
			}
		})
	})
}

func (ob *qaState) oneBotReplyText(c *ui.Context, task *oneBotTask, candidate *oneBotCandidate, text string) {
	if text == "" {
		return
	}
	candidate.preview.answer = text
	candidate.preview.view.parse(text, task.Running)
	session := ob.qaSession(task.SpaceID)
	for i := range candidate.preview.view.blocks {
		ob.qaAnswerBlock(c.Key(i), task.SpaceID, session, &candidate.preview, &candidate.preview.view.blocks[i])
	}
}

func reasoningLevels(conn *prefs.AIConnection) []string {
	if conn == nil {
		return nil
	}
	m := conn.CurrentModel()
	if m == nil || !m.Enabled || conn.GenerationOnly(m.ID) {
		return nil
	}
	return agent.ReasoningChoices(conn.ProtocolFor(m.ID), conn.Vendor, m.ID, m.Capabilities)
}
func (ob *qaState) reasoningMenu(c *ui.Context) {
	conn := ob.host.preferences().AI.Current()
	levels := reasoningLevels(conn)
	if len(levels) < 2 {
		return
	}
	chrome.ReasoningMenu(c.Key("onebot-reasoning"), levels, conn.Parameters.Reasoning, false, func(value string) {
		conn.Parameters.Reasoning = value
		conn.Parameters.ThinkingBudget = 0
		ob.host.savePrefs()
	})
}
