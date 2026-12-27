package app

import (
	"fmt"
	"math"
	"path"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/solar"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/spacefs"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/egoist/mygo/ui"
)

// qaWidth is the initial width; the divider lets the user resize it.
const qaWidth = 380

var (
	iconAsk          = solar.Must("dialog-2")
	iconArrowUp      = solar.Must("arrow-up")
	iconArrowDown    = solar.Must("arrow-down")
	iconArrowUpRight = solar.Must("arrow-right-up")
	iconStop         = solar.Must("stop")
	iconListTree     = solar.Must("structure")
	iconNewChat      = solar.Must("pen-new-square")
)

// qaExamples are questions the empty panel offers.
var qaExamples = []string{
	"这个空间里有哪些还没完成的任务",
	"总结一下最近修改的几篇笔记",
	"有没有前后矛盾的记录",
}

// fileQAExamples are the questions offered on the file browser's files.
var fileQAExamples = []string{
	"总结一下这篇文档",
	"这篇文档里有哪些待办事项",
	"有没有前后矛盾的地方",
}

// oneBotSpaceName names what OneBot reads: the open files in the file
// browser, the space otherwise.
func (ob *qaState) oneBotSpaceName(sp *space.Space) string {
	if sp != nil && sp == ob.host.fileLocations() {
		return i18n.T("已打开的文件")
	}
	if docRel := ob.activeScopeDoc(sp); docRel != "" {
		return vault.Title(path.Base(docRel))
	}
	return sp.Name
}

// fileQAHeadHeight is the height of OneBot's header under the file bar.
const fileQAHeadHeight = 40

// oneBotHeadHeight keeps OneBot's header level with the toolbar beside it
// in the spaces; under the file bar it needs no title bar room.
func (ob *qaState) oneBotHeadHeight(c *ui.Context) float32 {
	if ob.host.fileLocations() != nil || ob.host.sidebarBarVisible(false) {
		return fileQAHeadHeight
	}
	return max(ob.host.titleBar(c).Height, mainBarHeight)
}

// qaPanel is the question panel beside the document: its header level
// with the toolbar, a card with the conversation and the question field.
// It slides open as the sidebar does.
func (ob *qaState) qaPanel(c *ui.Context, docked float32) {
	t := c.Theme()
	sp := ob.qaActiveSpace()
	col := ui.Column(c.Key("qa-dock")).Shrink(0).Clip()
	horizontal := ob.oneBotHorizontal()
	w := ob.shown
	if horizontal {
		col.WidthPercent(100).Height(w)
	} else {
		col.Width(w)
	}
	col.Hidden(w < 0.5).Children(func() {
		if w < 0.5 || sp == nil {
			return
		}
		bar := ob.host.titleBar(c)
		position := ob.oneBotPosition()
		left := position == oneBotLeft
		top := position == oneBotTop
		if ob.host.preferences().SidebarLeft {
			bar.Left = max(0, bar.Left-docked)
		} else {
			bar.Right = max(0, bar.Right-docked)
		}
		flat := ob.host.fileLocations() != nil
		brandHere := ob.host.brandInLeftOneBot()
		underBar := !horizontal && !flat && ob.host.sidebarBarVisible(false)
		headInCard := underBar || brandHere
		aboveBar := !flat && (ob.host.sidebarBarVisible(true) || ob.host.sidebarUtilityBarVisible())
		fill := pick(t, white, t.Surface)
		qaCol := ui.Column(c.Key("qa")).MinWidth(0).MinHeight(0)
		if horizontal {
			qaCol.WidthPercent(100).Height(w).Shrink(0)
		} else {
			qaCol.Width(ob.oneBotWidth(docked)).Grow(1)
		}
		if flat {
			qaCol.Background(fill).BorderColor(t.Border)
			if horizontal {
				if top {
					qaCol.BorderWidth(0, 0, 1, 0)
				} else {
					qaCol.BorderWidth(1, 0, 0, 0)
				}
			} else if left {
				qaCol.BorderWidth(0, 1, 0, 0)
			} else {
				qaCol.BorderWidth(0, 0, 0, 1)
			}
		} else {
			if horizontal {
				bottomPad := float32(12)
				if (top && ob.shown > 0.5) || (!top && aboveBar) {
					bottomPad = 0
				}
				qaCol.Padding(0, 12, bottomPad, 12)
			} else {
				bottomPad := float32(12)
				if aboveBar {
					bottomPad = 0
				}
				if left {
					leftPad := float32(12)
					if ob.shown > 0.5 {
						leftPad = 0
					}
					qaCol.Padding(0, 0, bottomPad, leftPad)
				} else {
					rightPad := float32(12)
					if ob.shown > 0.5 {
						rightPad = 0
					}
					qaCol.Padding(0, rightPad, bottomPad, 0)
				}
			}
		}
		qaCol.Children(func() {
			s := ob.qaSession(sp.ID)
			name := ob.oneBotSpaceName(sp)
			drawHead := func() {
				headH := ob.oneBotHeadHeight(c)
				if headInCard {
					headH = fileQAHeadHeight
				}
				head := ui.Row(c.Key("qa-head")).Height(headH).Gap(8).AlignItems(ui.Center)
				switch {
				case flat:
					if horizontal {
						head.Padding(0, 12, 0, 12)
					} else if left {
						head.Padding(0, 20, 0, 12)
					} else {
						head.Padding(0, 12, 0, 20)
					}
					head.BorderWidth(0, 0, 1, 0).BorderColor(t.Border.Alpha(0.6))
				case headInCard:
					head.Padding(0, 12, 0, 16).BorderWidth(0, 0, 1, 0).BorderColor(t.Border.Alpha(0.6))
				case horizontal:
					head.Padding(0, 12, 0, 12).BorderWidth(0, 0, 1, 0).BorderColor(t.Border.Alpha(0.6))
				case left:
					head.Padding(0, 12, 0, bar.Left).DragWindow()
				default:
					head.Padding(0, bar.Right, 0, 12).DragWindow()
				}
				head.Children(func() {
					if s.running() {
						ui.Box(c.Key("qa-head-dot")).Size(7, 7).Radius(4).Background(t.Accent).Shrink(0)
					}
					ob.assistantSelector(c, s)
					ui.Text(c, "·").FontSize(12).TextColor(t.TextMuted.Alpha(0.55)).NoWrap()
					ui.Text(c, name).FontSize(12.5).TextColor(t.TextMuted).SingleLine().Shrink(1).MinWidth(0)
					if ob.agentMode == "plan" {
						ui.Box(c.Key("qa-head-mode")).Padding(2, 6).Radius(controlRadius).Background(t.Accent.Alpha(0.12)).Shrink(0).Children(func() {
							ui.Text(c, i18n.T("规划")).FontSize(11).FontWeight(500).TextColor(t.Accent).NoWrap()
						})
					}
					ui.Spacer(c)
					ob.oneBotHeaderMenu(c)
					histBtn := iconButton(c, "qa-history", iconHistory, i18n.T("历史记录"), i18n.T("历史记录"), false)
					if ob.historyOpen {
						histBtn.Background(t.Accent.Alpha(0.14)).TextColor(t.Accent)
					}
					if histBtn.Clicked() {
						ob.toggleOneBotHistory()
					}
					if iconButton(c, "qa-new", iconNewChat, i18n.T("新对话"), i18n.T("新对话（清空界面并重新开始）"), len(s.turns) == 0 && !ob.historyOpen).Clicked() {
						ob.clearQA()
					}
					if iconButton(c, "qa-close", iconX, i18n.T("关闭 OneBot"), ob.host.withKey(i18n.T("关闭 OneBot"), "ask"), false).Clicked() {
						ob.setOneBotOpen(false)
					}
				})
			}
			if brandHere {
				ui.Row(c.Key("qa-windowbar")).Height(ob.oneBotHeadHeight(c)).Padding(0, 12, 0, bar.Left+12).
					AlignItems(ui.Center).DragWindow().Children(func() {
					brand(c, "", true)
				})
			} else if !headInCard {
				drawHead()
			}
			card := ui.Column(c.Key("qa-card")).Grow(1).MinHeight(0).Clip()
			if !flat {
				card.Radius(workspaceCardRadius).Background(fill)
				strokeOneBotCardBorder(card, t, position, ob.host.sidebarBarVisible(false), aboveBar && (!horizontal || !top))
			}
			if !ob.historyOpen {
				fileOver := card.FileDragOver()
				droppedFiles := card.DroppedFiles()
				_, appOver := ui.DragOver[dragged](card)
				droppedDrag, isAppDrop := ui.Drop[dragged](card)
				_, favOver := ui.DragOver[favoriteDrag](qaCol)
				droppedFav, isFavDrop := ui.Drop[favoriteDrag](qaCol)
				ob.dropHover = fileOver || appOver || favOver
				if len(droppedFiles) > 0 {
					ob.addOneBotFiles(droppedFiles)
				}
				if isAppDrop {
					ob.host.consumeDragGrab()
					rels := ob.oneBotDraggedRels(droppedDrag)
					if len(rels) > 1 {
						ob.host.clearPicks("")
					}
					ob.addOneBotSpaceRefs(droppedDrag.space, rels)
				}
				if isFavDrop && droppedFav.index >= 0 && droppedFav.index < len(ob.host.spaces().Favorites) {
					fav := ob.host.spaces().Favorites[droppedFav.index]
					ob.addOneBotSpaceRefs(fav.Space, []string{fav.Path})
				}
			} else {
				ob.dropHover = false
			}
			card.Children(func() {
				if headInCard {
					drawHead()
				}
				if ob.historyOpen {
					ob.oneBotHistoryPanel(c, sp.ID, s)
					return
				}
				ob.oneBotConversationTitleBar(c, sp.ID, s)
				ob.qaBody(c, sp.ID, name, s)
				ob.oneBotComposer(c, s)
			})
		})
	})
}

func (ob *qaState) qaBody(c *ui.Context, spaceID, name string, s *qaSession) {
	t := c.Theme()
	s.beginCitationFrame(c)
	if len(s.turns) == 0 {
		s.finishCitationFrame(c)
		ui.Box(c.Key("welcome-above")).Grow(1)
		ui.Scroll(c.Key("qa-welcome")).MinHeight(0).Shrink(1).PaddingX(20).AlignItems(ui.Center).Children(func() { ob.qaEmpty(c, name) })
		ui.Box(c.Key("welcome-below")).Grow(1)
		return
	}
	for _, turn := range s.turns {
		turn.prepareStream(c)
	}
	rows := s.visibleRowsWith(func() *spacefs.FS {
		if fs := ob.spaces[spaceID]; fs != nil {
			return fs
		}
		return ob.qaSpace(spaceID)
	})
	for _, turn := range s.turns {
		turn.view.animate(c.Now(), turn.animateAnswer(c))
	}
	follow := true
	if n := len(s.turns); n > 0 {
		last := s.turns[n-1]
		if !last.running && !last.revealing && last.stepsOpen() {
			follow = false
		}
	}
	s.list.FollowEnd = follow && !ob.host.preferences().NoFollowAnswer
	wrap := ui.Column(c.Key("qa-list-wrap")).Grow(1).MinHeight(0)
	wrap.Draw(func(_ *ui.Painter, r ui.Rect) {
		s.preview.panelRect = r
	})
	wrap.Children(func() {
		list := ui.List(c.Key("qa-scroll-"+spaceID+"-"+s.id), &s.list, len(rows)).Grow(1).MinHeight(0).Padding(24, 28).
			Label(i18n.T("OneBot")).ItemKey(func(i int) any { return rows[i] }).
			// One selection across the paragraphs of every row, not one
			// per paragraph, so several paragraphs copy together.
			Selectable()
		list.Rows(func(row ui.ListRow) {
			c := row.Context
			r := rows[row.Index]
			gap := r.gap()
			if row.Index+1 < len(rows) && rows[row.Index+1].turn != r.turn {
				gap = 24
			}
			ui.Column(c.Key("content")).Padding(0, 0, gap, 0).Children(func() {
				switch r.kind {
				case qaQuestionRow:
					ob.qaQuestion(c, spaceID, s, r.turn)
				case qaReasoningRow:
					ob.qaReasoning(c, r.turn)
				case qaStepsRow:
					ob.qaSteps(c, spaceID, r.turn)
				case qaAnswerRow:
					ob.qaAnswerBlock(c, spaceID, s, r.turn, &r.turn.view.blocks[r.index])
				case qaSourcesRow:
					ob.qaTurnFooter(c, spaceID, s, r.turn)
				case qaStatusRow:
					ob.qaStatus(c, spaceID, r.turn)
				case qaEditRow:
					ob.oneBotReply(c, r.turn.edit)
				case qaContextBreakRow:
					ob.qaContextBreak(c, spaceID, s, r.turn)
				}
			})
		})
		_, lastVis := s.list.Visible()
		if len(s.turns) > 0 && lastVis >= 0 && !s.list.AtEnd() {
			col := previewColors(t, ob.host.currentLook())
			ui.Row(c.Key("qa-jump-pos")).Absolute().Left(0).Right(0).Bottom(10).Justify(ui.Center).PassThrough().
				Transition(ui.ElementTransition{
					Duration: 150 * time.Millisecond,
					Enter:    &ui.Motion{Y: 6, Opacity: 0},
					Exit:     &ui.Motion{Y: 6, Opacity: 0},
				}).Children(func() {
				pill := ui.Row(c.Key("qa-jump-latest")).Height(28).Padding(0, 16).Gap(8).Radius(999).AlignItems(ui.Center).
					Background(col.fill).Border(1, t.Accent.Alpha(0.42)).
					Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(i18n.T("回到最新"))
				if pill.Hovered() {
					pill.Background(col.fill.Mix(t.Accent, 0.08)).Border(1, t.Accent.Alpha(0.72))
				}
				pill.Children(func() {
					if s.running() {
						pulse := float32(0.55 + 0.45*math.Sin(float64(c.Now().UnixMilli())/260.0))
						ui.Box(c.Key("dot")).Size(6, 6).Radius(8).Background(t.Accent.Alpha(pulse)).Shrink(0)
						if !c.Preferences().ReduceMotion {
							c.After(33 * time.Millisecond)
						}
					}
					ui.Icon(c, iconArrowDown).FontSize(12).TextColor(t.Accent)
					ui.Text(c, i18n.T("回到最新")).FontSize(11.5).FontWeight(600).TextColor(col.title).NoWrap()
				})
				if pill.Clicked() {
					s.list.ScrollToEnd()
				}
			})
		}
	})
	s.finishCitationFrame(c)
	ob.qaCitationPreview(c, s)
}

// qaRoundButton is the round send or stop button beside the field.
func qaRoundButton(c *ui.Context, key string, icon *ui.SVG, label string, disabled bool) ui.Element {
	t := c.Theme()
	b := ui.Box(c.Key(key)).Size(28, 28).Radius(14).Center().Focusable().Role(ui.RoleButton).Label(label).Tooltip(label).Disabled(disabled)
	fill, ink := t.Accent, t.AccentText
	if disabled {
		fill, ink = t.Text.Alpha(0.08), t.Text.Alpha(0.3)
	} else {
		b.Cursor(ui.CursorPointer)
		if b.Hovered() {
			fill = fill.Mix(white, 0.12)
		}
	}
	b.Background(fill).Children(func() { ui.Icon(c, icon).FontSize(16).TextColor(ink) })
	return b
}

func (ob *qaState) qaEmpty(c *ui.Context, name string) {
	t := c.Theme()
	ui.Column(c.Key("qa-empty")).Role(ui.RoleGroup).Label(i18n.T("新对话")).WidthPercent(100).MaxWidth(320).Gap(20).Padding(12, 4).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Box(c.Key("qa-badge")).Size(24, 24).Center().Children(func() {
				ui.Icon(c, iconAsk).FontSize(22).TextColor(t.TextMuted)
			})
			title := fmt.Sprintf(i18n.T("向「%s」提问"), name)
			if ob.host.fileLocations() != nil {
				title = i18n.T("向打开的文件提问")
			}
			ui.Text(c, title).FontSize(16).FontWeight(600).TextAlign(ui.Center)
		})
		if err := ob.qaReady(); err != nil {
			ui.Column(c.Key("qa-unset-card")).WidthPercent(100).Gap(12).Padding(16, 20).Radius(12).AlignItems(ui.Center).
				Background(t.Text.Alpha(0.03)).Border(1, t.Border).Children(func() {
				ui.Text(c, err.Error()).FontSize(12.5).LineHeight(1.45).TextColor(t.TextMuted).TextAlign(ui.Center)
				if chrome.PrimaryButton(c.Key("qa-setup"), i18n.T("设置模型")).Clicked() {
					ob.host.openSettings(tabAI)
				}
			})
			return
		}
		ui.Column(c).Gap(4).AlignItems(ui.Stretch).WidthPercent(100).Children(func() {
			examples := qaExamples
			if ob.host.fileLocations() != nil || ob.activeScopeDoc(ob.qaActiveSpace()) != "" {
				examples = fileQAExamples
			}
			for i, ex := range examples {
				ex := i18n.T(ex)
				row := ui.Row(c.Key(fmt.Sprintf("qa-example-%d", i))).Padding(10, 12).Radius(controlRadius).Gap(8).AlignItems(ui.Center).
					Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(ex)
				ink := t.Text.Alpha(0.86)
				arrowInk := t.TextMuted.Alpha(0.55)
				if row.Hovered() || row.Focused() {
					ink = t.Accent
					arrowInk = t.Accent
				}
				row.Children(func() {
					ui.Text(c, ex).FontSize(13).LineHeight(1.45).TextColor(ink).Grow(1).Shrink(1).MinWidth(0)
					ui.Icon(c, iconArrowUpRight).FontSize(13).TextColor(arrowInk).Shrink(0)
				})
				if row.Clicked() {
					ob.input = ex
					ob.askQA()
				}
			}
		})
		ui.Text(c, i18n.T("提问时，读到的文档片段会发送给你设置的模型服务")).FontSize(12).LineHeight(1.45).TextColor(t.TextMuted).TextAlign(ui.Center)
	})
}

func qaQuietIconAction(c *ui.Context, key string, icon *ui.SVG, label, tooltip string, active, disabled bool) ui.Element {
	t := c.Theme()
	b := ui.Box(c.Key(key)).Size(24, 24).Radius(8).Center().Focusable().
		Role(ui.RoleButton).Label(label).Tooltip(tooltip).Disabled(disabled)
	ink := t.TextMuted.Alpha(0.72)
	switch {
	case disabled:
		ink = t.Text.Alpha(0.26)
	case active:
		ink = t.Accent
		b.Cursor(ui.CursorPointer)
		if b.Hovered() {
			b.Background(hoverFill(t))
		}
	default:
		b.Cursor(ui.CursorPointer)
		if b.Hovered() {
			b.Background(hoverFill(t))
			ink = t.Text
		}
	}
	b.Children(func() { ui.Icon(c, icon).FontSize(12.5).TextColor(ink) })
	return b
}

func (ob *qaState) qaQuestion(c *ui.Context, spaceID string, s *qaSession, turn *qaTurn) {
	t := c.Theme()
	// Only its entrance animates: its place and size follow the panel's
	// width at once while the panel is dragged or the window resized.
	qCol := ui.Column(c.Key("q")).Gap(8).AlignItems(ui.End).Transition(ui.ElementTransition{
		Duration: 180 * time.Millisecond,
		Colors:   true,
		Enter:    &ui.Motion{Y: 5, Opacity: 0},
	})
	qCol.Children(func() {
		ob.oneBotTurnReferences(c, "q-refs", turn.quotes, turn.attachments)
		if ob.editingTurn == turn {
			ui.Column(c.Key("q-edit")).WidthPercent(100).MaxWidth(520).Padding(16, 20).Radius(12).
				Background(field(t)).Border(1, t.Accent.Alpha(0.55)).Gap(12).Children(func() {
				edIn := ui.TextArea(c.Key("edit-turn-input"), &ob.editingText).MinHeight(56).
					Border(0, t.Border).Background(ui.Color{}).Padding(0).Label(i18n.T("编辑问题"))
				if ob.focusEditTurn {
					ob.focusEditTurn = false
					edIn.Focus()
				}
				if edIn.Focused() && c.Shortcut(0, ui.KeyEscape) {
					ob.cancelEditQATurn()
					return
				}
				canSave := strings.TrimSpace(ob.editingText) != "" || len(turn.attachments) > 0 || len(turn.quotes) > 0
				if (edIn.Submitted() || (edIn.Focused() && c.Shortcut(ui.Cmd, ui.KeyEnter))) && canSave {
					ob.submitEditQATurn(spaceID)
					return
				}
				ui.Row(c.Key("edit-actions")).Gap(8).Justify(ui.End).AlignItems(ui.Center).Children(func() {
					if chrome.Button(c.Key("edit-cancel"), i18n.T("取消")).FontSize(12).Clicked() {
						ob.cancelEditQATurn()
					}
					if chrome.PrimaryButton(c.Key("edit-save"), i18n.T("保存并发送")).FontSize(12).Disabled(!canSave).Clicked() {
						ob.submitEditQATurn(spaceID)
					}
				})
			})
			return
		}
		if turn.question != "" {
			bubbleFill := pick(t, t.Text.Alpha(0.055), t.Text.Alpha(0.09))
			longPrompt := isLongOneBotPrompt(turn.question)
			lines := strings.Count(strings.TrimSpace(turn.question), "\n") + 1
			ui.Column(c.Key("bubble")).Padding(12, 16).Radius(12).Gap(6).
				Background(bubbleFill).MaxWidth(520).Children(func() {
				txt := ui.Text(c, turn.question).FontSize(13.5).LineHeight(1.55).Selectable()
				if longPrompt && !turn.questionOpen {
					txt.MaxLines(4)
				}
				if longPrompt {
					toggleLabel := fmt.Sprintf(i18n.T("展开完整内容 (%d 行)"), lines)
					if turn.questionOpen {
						toggleLabel = i18n.T("收起")
					}
					toggle := ui.Row(c.Key("q-expand")).Height(22).Gap(4).AlignItems(ui.Center).
						Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(toggleLabel)
					ink := t.TextMuted
					if toggle.Hovered() {
						ink = t.Text
					}
					toggle.Children(func() {
						ui.Text(c, toggleLabel).FontSize(11.5).FontWeight(500).TextColor(ink).NoWrap()
					})
					if toggle.Clicked() {
						turn.questionOpen = !turn.questionOpen
					}
				}
			})
			if !turn.running && !turn.revealing {
				copyKey := fmt.Sprintf("qcopy-%p", turn)
				copied := ob.isQACopied(c, copyKey)
				actions := ui.Row(c.Key("q-actions")).Gap(4).AlignItems(ui.Center)
				revealOnIntent(qCol, actions)
				actions.Children(func() {
					if !turn.startedAt.IsZero() {
						ui.Text(c, turn.startedAt.Format("15:04")).FontSize(11).FontFeatures("tnum").TextColor(t.TextMuted.Alpha(0.68)).NoWrap()
					}
					copyTip, copyIcon := i18n.T("复制问题"), iconCopy
					if copied {
						copyTip, copyIcon = i18n.T("已复制"), iconCheck
					}
					if qaQuietIconAction(c, "q-copy", copyIcon, i18n.T("复制问题"), copyTip, copied, false).Clicked() {
						ob.copyQAText(c, copyKey, turn.question)
					}
					if qaQuietIconAction(c, "q-edit", iconPencil, i18n.T("编辑并重发"), i18n.T("编辑并重发"), false, s.running()).Clicked() {
						ob.beginEditQATurn(turn)
					}
				})
			}
		}
	})
}

func (ob *qaState) qaTurnFooter(c *ui.Context, spaceID string, s *qaSession, turn *qaTurn) {
	t := c.Theme()
	ui.Column(c.Key("turn-footer")).Gap(8).Children(func() {
		if len(turn.view.refs) > 0 {
			ob.qaSources(c, spaceID, turn)
		}
		if turn.contextNotice != "" {
			ui.Text(c, turn.contextNotice).FontSize(11.5).TextColor(t.TextMuted)
		}
		if turn.editUnavailable && turn.edit == nil {
			ui.Text(c, i18n.T("当前模型不支持工具调用，不能直接修改文档")).FontSize(11.5).TextColor(t.TextMuted)
		}
		isLast := len(s.turns) > 0 && s.turns[len(s.turns)-1] == turn
		canRegen := turn.answer != "" || turn.stopped || turn.err != nil || len(turn.steps) > 0
		ui.Row(c.Key("qa-actions")).Gap(4).Wrap().AlignItems(ui.Center).Children(func() {
			if turn.answer != "" {
				copyKey := fmt.Sprintf("acopy-%p", turn)
				copied := ob.isQACopied(c, copyKey)
				copyIcon, copyTip := iconCopy, i18n.T("复制")
				if copied {
					copyIcon, copyTip = iconCheck, i18n.T("已复制")
				}
				if qaQuietIconAction(c, "copy", copyIcon, i18n.T("复制"), copyTip, copied, false).Clicked() {
					ob.copyQAText(c, copyKey, qaCleanCopyMarkdown(turn.answer))
				}
			}
			if canRegen {
				if qaQuietIconAction(c, "regenerate", iconReload, i18n.T("重新生成"), i18n.T("重新生成回复"), false, s.running()).Clicked() {
					ob.retryQA(spaceID, turn)
				}
			}
			if !s.running() && isLast && (turn.stopped || turn.finishReason == "length" || (turn.err != nil && canContinueQATurn(turn))) {
				cont := ui.Row(c.Key("continue")).Height(24).Padding(0, 12).Gap(8).Radius(8).AlignItems(ui.Center).
					Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(i18n.T("继续生成"))
				if cont.Hovered() {
					cont.Background(hoverFill(t))
				}
				cont.Children(func() {
					ui.Icon(c, iconForward).FontSize(12).TextColor(t.Text.Alpha(0.82))
					ui.Text(c, i18n.T("继续生成")).FontSize(11.5).FontWeight(500).TextColor(t.Text.Alpha(0.82)).NoWrap()
				})
				if cont.Clicked() {
					ob.continueQA(spaceID, turn)
				}
			}
			if turn.answer != "" && ob.canInsertQAToDoc() {
				insKey := fmt.Sprintf("ains-%p", turn)
				inserted := ob.isQACopied(c, insKey)
				insIcon, insTip := iconFilePlus, i18n.T("插入到当前文档")
				if inserted {
					insIcon, insTip = iconCheck, i18n.T("已插入到文档")
				}
				if qaQuietIconAction(c, "insert-doc", insIcon, i18n.T("插入到当前文档"), insTip, inserted, false).Clicked() {
					ob.insertQATurnToDoc(c, insKey, turn)
				}
			}
			more := qaQuietIconAction(c, "more", iconEllipsis, i18n.T("更多操作"), i18n.T("更多操作"), false, false)
			chrome.Menu(c, more.Role(ui.RoleMenuButton), func(m *ui.Menu) {
				if turn.answer != "" {
					if m.Item(i18n.T("复制纯文本")).Chosen() {
						ob.copyQAText(c, fmt.Sprintf("acopy-%p", turn), qaPlainCopyText(turn.answer))
					}
				}
				if isLast && (canContinueQATurn(turn) || turn.stopped) {
					if m.Item(i18n.T("从此轮继续生成")).Disabled(s.running()).Chosen() {
						ob.continueQA(spaceID, turn)
					}
				}
				if m.Item(i18n.T("从此轮新建分支对话")).Disabled(s.running()).Chosen() {
					ob.forkOneBotFromTurn(spaceID, turn)
				}
				if isLast {
					if m.Item(i18n.T("清除上下文（从此处重新开始）")).Disabled(s.running() || turn.contextBreakAfter).Chosen() {
						ob.clearOneBotContext(spaceID)
					}
				}
				m.Separator()
				if m.Item(i18n.T("删除此轮及后续")).Disabled(s.running()).Chosen() {
					ob.deleteQATurnFrom(spaceID, turn)
				}
			})
			ui.Spacer(c)
			if turn.duration >= time.Second {
				ui.Text(c, formatOneBotDuration(turn.duration)).FontSize(11).FontFeatures("tnum").TextColor(t.TextMuted.Alpha(0.68)).NoWrap().Shrink(0)
				if turn.model != "" {
					ui.Text(c, "·").FontSize(11).TextColor(t.TextMuted.Alpha(0.5)).NoWrap().Shrink(0)
				}
			}
			if turn.model != "" {
				if turn.assistant != nil {
					ob.assistantAvatar(c, turn.assistant, 18)
					tooltipIfTruncated(ui.Text(c, turn.assistant.Name).FontSize(11).SingleLine().MinWidth(0), turn.assistant.Name)
				}
				tooltipIfTruncated(ui.Text(c, turn.model).FontSize(11).TextColor(t.TextMuted.Alpha(0.68)).SingleLine().Shrink(1).MinWidth(0), turn.model)
			}
		})
	})
}

func (ob *qaState) qaContextBreak(c *ui.Context, spaceID string, s *qaSession, turn *qaTurn) {
	t := c.Theme()
	isLast := len(s.turns) > 0 && s.turns[len(s.turns)-1] == turn
	ui.Row(c.Key("context-break")).Gap(12).Padding(8, 0).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Grow(1).Height(1).Background(separator(t).Alpha(0.7))
		ui.Row(c.Key("pill")).Gap(8).Padding(4, 12).Radius(999).AlignItems(ui.Center).
			Background(t.Text.Alpha(0.045)).Children(func() {
			ui.Icon(c, iconEraser).FontSize(11).TextColor(t.TextMuted)
			ui.Text(c, i18n.T("以上上下文已清除 · 重新开始")).FontSize(11).TextColor(t.TextMuted).NoWrap()
			if isLast && !s.running() {
				undo := ui.Row(c.Key("undo")).Padding(4, 8).Radius(8).Cursor(ui.CursorPointer).
					Focusable().Role(ui.RoleButton).Label(i18n.T("撤销"))
				if undo.Hovered() {
					undo.Background(t.Accent.Alpha(0.12))
				}
				undo.Children(func() {
					ui.Text(c, i18n.T("撤销")).FontSize(11).FontWeight(600).TextColor(t.Accent).NoWrap()
				})
				if undo.Clicked() {
					ob.undoOneBotContextBreak(spaceID, turn)
				}
			}
		})
		ui.Box(c).Grow(1).Height(1).Background(separator(t).Alpha(0.7))
	})
}

func (ob *qaState) qaStatus(c *ui.Context, spaceID string, turn *qaTurn) {
	t := c.Theme()
	continuing := turn.running && turn.continueBase > 0 && len(turn.answer) == turn.continueBase
	if ((turn.running || turn.revealing) && turn.displayAnswer() == "" && len(turn.steps) == 0) || continuing {
		label := i18n.T("正在查找")
		if continuing {
			label = i18n.T("继续生成")
		}
		switch {
		case turn.compacting:
			label = i18n.T("正在压缩上下文")
		case turn.retrying:
			label = i18n.T("正在重试")
		case turn.thinking:
			label = i18n.T("思考中")
		}
		ui.Row(c.Key("working")).Gap(8).Padding(4, 0).MinHeight(28).AlignItems(ui.Center).
			Transition(ui.ElementTransition{
				Duration: 160 * time.Millisecond,
				Enter:    &ui.Motion{Y: 4, Opacity: 0},
				Exit:     &ui.Motion{Collapse: true, Opacity: 0},
			}).Children(func() {
			qaLoader(c, &turn.loader, turn.loaderStyle(c.Now()))
			ui.Text(c, label).FontSize(13).FontWeight(500).TextColor(t.TextMuted).Role(ui.RoleStatus)
		})
	}
	if turn.stopped {
		ui.Row(c.Key("stopped")).Gap(8).AlignItems(ui.Center).Padding(4, 0).Children(func() {
			ui.Box(c).Size(6, 6).Radius(8).Background(t.TextMuted.Alpha(0.55))
			ui.Text(c, i18n.T("已停止")).FontSize(12).TextColor(t.TextMuted)
		})
	}
	if turn.err != nil {
		ui.Column(c.Key("error")).Gap(12).Padding(16, 20).Radius(12).
			Background(t.Danger.Alpha(0.06)).Border(1, t.Danger.Alpha(0.28)).Children(func() {
			ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
				ui.Icon(c, iconAlert).FontSize(14).TextColor(t.Danger).Padding(4, 0, 0, 0)
				ui.Text(c, qaErrorText(turn.err)).FontSize(13).LineHeight(1.45).TextColor(t.Danger).Selectable().Shrink(1).MinWidth(0)
			})
			ui.Row(c).Gap(12).Children(func() {
				s := ob.qaSession(spaceID)
				isLast := s != nil && len(s.turns) > 0 && s.turns[len(s.turns)-1] == turn
				if !s.running() && isLast && canContinueQATurn(turn) {
					if chrome.Button(c.Key("continue-err"), i18n.T("继续生成")).Clicked() {
						ob.continueQA(spaceID, turn)
					}
				}
				if chatGPTUsageLimit(turn.err) && chrome.Button(c.Key("usage"), i18n.T("管理用量")).Clicked() {
					ob.host.chatGPT().openChatGPTUsage()
				}
				if chrome.Button(c.Key("retry"), i18n.T("重试")).Clicked() {
					ob.retryQA(spaceID, turn)
				}
				if ob.qaReady() != nil && chrome.Button(c.Key("setup"), i18n.T("设置模型")).Clicked() {
					ob.host.openSettings(tabAI)
				}
			})
		})
	}
}

// liveStepHeadline describes what the agent is actively doing in the header.
func (t *qaTurn) liveStepHeadline() string {
	if t.compacting {
		return i18n.T("正在压缩上下文")
	}
	if t.retrying {
		return i18n.T("正在重试")
	}
	for i := len(t.steps) - 1; i >= 0; i-- {
		st := t.steps[i]
		if !st.done {
			m := stepMeta(st.call)
			if m.subject != "" {
				return m.active + " " + m.subject
			}
			return m.active
		}
	}
	if t.thinking {
		return i18n.T("思考中")
	}
	return i18n.T("正在查找")
}

// qaReasoning renders the collapsible reasoning trail for thinking models.
func (ob *qaState) qaReasoning(c *ui.Context, turn *qaTurn) {
	t := c.Theme()
	open := turn.reasoningExpanded()
	dur := turn.thinkDuration
	if turn.thinking && !turn.thinkStartedAt.IsZero() {
		dur += c.Now().Sub(turn.thinkStartedAt)
		if !c.Preferences().ReduceMotion {
			c.After(120 * time.Millisecond)
		}
	}
	headline := i18n.T("思考过程")
	if turn.thinking {
		if dur >= 100*time.Millisecond {
			headline = fmt.Sprintf(i18n.T("思考中 · %.1f 秒"), dur.Seconds())
		} else {
			headline = i18n.T("思考中")
		}
	} else if dur >= 100*time.Millisecond {
		headline = fmt.Sprintf(i18n.T("已思考 %.1f 秒"), dur.Seconds())
	}

	ui.Column(c.Key("reasoning")).Children(func() {
		head := ui.Row(c.Key("reasoning-head")).Gap(8).Padding(4, 8).MinHeight(30).Radius(8).AlignItems(ui.Center).
			Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(i18n.T("思考过程"))
		if head.Hovered() {
			head.Background(hoverFill(t))
		}
		head.Children(func() {
			if turn.thinking {
				qaLoader(c, &turn.loader, loaderDotsFade)
			} else {
				ui.Box(c.Key("ic")).Size(18, 18).Center().Shrink(0).Children(func() {
					ui.Icon(c, iconLightbulb).FontSize(13.5).TextColor(t.TextMuted)
				})
			}
			ink := t.TextMuted
			if turn.thinking || head.Hovered() {
				ink = t.Text
			}
			ui.Text(c, headline).FontSize(12.5).FontWeight(500).FontFeatures("tnum").TextColor(ink).SingleLine().Shrink(1).MinWidth(0)
			ui.Spacer(c)
			rot := float32(0)
			if open {
				rot = 90
			}
			ui.Box(c.Key("chev")).Size(16, 16).Center().Shrink(0).
				AnimatePose(ui.Pose{Rotate: rot}, chrome.DisclosureMotion).Children(func() {
				ui.Icon(c, iconChevronRight).FontSize(12).TextColor(t.TextMuted)
			})
		})
		if head.Clicked() {
			turn.reasoningOpen = !open
			turn.reasoningUserToggled = true
		}
		if !open {
			return
		}
		ui.Column(c.Key("reasoning-body")).
			Margin(4, 0, 0, 16).Padding(0, 0, 0, 12).
			BorderWidth(0, 0, 0, 1).BorderColor(t.Border.Alpha(0.75)).
			Transition(ui.ElementTransition{
				Duration: 150 * time.Millisecond,
				Enter:    &ui.Motion{Collapse: true, Y: -3},
				Exit:     &ui.Motion{Collapse: true, Y: -3},
			}).Children(func() {
			ui.Text(c, turn.reasoning).FontSize(12.5).LineHeight(1.5).TextColor(t.TextMuted).Selectable()
		})
	})
}

// qaSteps renders a quiet, minimalist collapsible trace of agent tool steps:
// one inline disclosure row (live vector loader while running, subtle icon when
// done) above a hairline-indented list with consistent linear icons and zero
// decorative card chrome or colored monogram boxes.
func (ob *qaState) qaSteps(c *ui.Context, spaceID string, turn *qaTurn) {
	t := c.Theme()
	waiting := (turn.running || turn.revealing) && turn.displayAnswer() == ""
	open := turn.stepsOpen()

	reads := 0
	for _, st := range turn.steps {
		if st.call.Name == agent.ToolRead {
			reads++
		}
	}

	trace := ui.Column(c.Key("steps")).
		Transition(ui.ElementTransition{
			Duration: 160 * time.Millisecond,
			Size:     true,
			Enter:    &ui.Motion{Y: 4, Opacity: 0},
		})

	trace.Children(func() {
		if waiting {
			ui.Row(c.Key("live-row")).Gap(8).Padding(4, 8).MinHeight(28).AlignItems(ui.Center).
				Transition(ui.ElementTransition{
					Duration: 150 * time.Millisecond,
					Enter:    &ui.Motion{Collapse: true, Opacity: 0},
					Exit:     &ui.Motion{Collapse: true, Opacity: 0},
				}).Children(func() {
				qaLoader(c, &turn.loader, turn.loaderStyle(c.Now()))
				ui.Text(c, turn.liveStepHeadline()).FontSize(13).FontWeight(500).
					TextColor(t.Text).SingleLine().Shrink(1).MinWidth(0).Role(ui.RoleStatus)
			})
		}
		head := ui.Row(c.Key("steps-head")).Gap(8).Padding(4, 8).MinHeight(32).Radius(8).AlignItems(ui.Center).
			Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(i18n.T("查找过程"))
		if head.Hovered() {
			head.Background(hoverFill(t))
		}
		head.Children(func() {
			ui.Box(c.Key("trace-ic")).Size(20, 20).Center().Shrink(0).Children(func() {
				ui.Icon(c, iconListTree).FontSize(14).TextColor(t.TextMuted)
			})
			ink := t.TextMuted
			if head.Hovered() {
				ink = t.Text
			}
			summary := fmt.Sprintf(i18n.T("查找了 %d 步 · 阅读 %d 处"), len(turn.steps), reads)
			if turn.running && !turn.startedAt.IsZero() {
				elapsed := c.Now().Sub(turn.startedAt)
				if elapsed >= time.Second {
					summary += " · " + formatOneBotDuration(elapsed)
				}
				if !c.Preferences().ReduceMotion {
					c.After(time.Second)
				}
			} else if turn.duration >= time.Second {
				summary += " · " + formatOneBotDuration(turn.duration)
			}
			ui.Text(c, summary).
				FontSize(12.5).FontWeight(500).FontFeatures("tnum").TextColor(ink).SingleLine().Shrink(1).MinWidth(0)
			ui.Spacer(c)
			rot := float32(0)
			if open {
				rot = 90
			}
			ui.Box(c.Key("chev")).Size(16, 16).Center().Shrink(0).
				AnimatePose(ui.Pose{Rotate: rot}, chrome.DisclosureMotion).Children(func() {
				ui.Icon(c, iconChevronRight).FontSize(12).TextColor(t.TextMuted)
			})
		})
		if head.Clicked() {
			turn.expanded = !open
			turn.userToggled = true
		}

		if !open {
			return
		}

		ui.Column(c.Key("steps-body")).
			Margin(4, 0, 0, 16).Padding(0, 0, 0, 12).
			BorderWidth(0, 0, 0, 1).BorderColor(t.Border.Alpha(0.75)).
			Transition(ui.ElementTransition{
				Duration: 160 * time.Millisecond,
				Enter:    &ui.Motion{Collapse: true, Y: -4},
				Exit:     &ui.Motion{Collapse: true, Y: -4},
			}).Children(func() {
			ui.Column(c.Key("timeline")).Gap(4).Children(func() {
				for i, st := range turn.steps {
					ob.qaStepItem(c, spaceID, st, i)
				}
			})
		})
	})
}

func (ob *qaState) qaStepItem(c *ui.Context, spaceID string, st *qaStep, index int) {
	t := c.Theme()
	meta := stepMeta(st.call)
	hits := st.ensureHits()
	nodeID := meta.nodeID
	if nodeID == "" && st.done && !st.failed && strings.HasPrefix(st.result, "created ") {
		nodeID = strings.TrimSpace(strings.TrimPrefix(strings.Split(st.result, ";")[0], "created "))
	}
	canLocateNode := nodeID != "" && ob.host.activeDocument() != nil && ob.host.activeDocument().board != nil && ob.host.activeDocument().board.Scene.ElementByID(nodeID) != nil
	canJump := meta.docPath != "" && !st.failed
	canExpand := meta.docPath == "" && len(hits) > 0
	canDetail := !canJump && !canExpand && st.done && (st.failed || strings.TrimSpace(st.result) != "" || (strings.TrimSpace(st.call.Args) != "" && strings.TrimSpace(st.call.Args) != "{}"))
	interactive := canJump || canExpand || canDetail

	ui.Column(c.Key(fmt.Sprintf("step-%d", index))).
		Transition(ui.ElementTransition{
			Duration: 150 * time.Millisecond,
			Enter:    &ui.Motion{Collapse: true, Y: -2, Opacity: 0},
		}).Children(func() {
		row := ui.Row(c.Key("bar")).Gap(8).Padding(4, 8).Radius(8).MinHeight(28).AlignItems(ui.Center)
		if interactive {
			row.Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).
				Label(strings.TrimSpace(meta.verb + " " + meta.subject))
			if row.Hovered() {
				row.Background(hoverFill(t))
			}
		}
		hovered := row.Hovered()
		row.Children(func() {
			qaStepIcon(c, st)
			verbInk := t.TextMuted
			subjInk := t.Text.Alpha(0.88)
			if st.failed {
				verbInk, subjInk = t.Danger, t.Danger
			}
			ui.Text(c, meta.verb).FontSize(12).TextColor(verbInk).NoWrap().Shrink(0)
			if meta.subject != "" {
				shownSubj := docName(meta.subject)
				subjText := ui.Text(c, shownSubj).FontSize(12).FontWeight(500).TextColor(subjInk).
					SingleLine().Shrink(1).MinWidth(0)
				if shownSubj != meta.subject || subjText.Truncated() {
					subjText.Tooltip(meta.subject)
				}
			}
			if meta.scope != "" {
				ui.Text(c, "·").FontSize(11.5).TextColor(t.TextMuted.Alpha(0.7)).NoWrap().Shrink(0)
				tooltipIfTruncated(ui.Text(c, meta.scope).FontSize(11.5).TextColor(t.TextMuted).
					SingleLine().Shrink(2).MinWidth(0).MaxWidth(96), meta.scope)
			}
			ui.Spacer(c)
			if r := stepResult(st); r != "" {
				resInk := t.TextMuted
				if st.failed {
					resInk = t.Danger
				}
				ui.Text(c, r).FontSize(11.5).FontFeatures("tnum").TextColor(resInk).NoWrap().Shrink(0)
			}
			if canLocateNode {
				loc := ui.Row(c.Key("locate-node")).Height(20).Padding(0, 6).Radius(6).AlignItems(ui.Center).
					Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(i18n.T("定位节点"))
				if loc.Hovered() {
					loc.Background(t.Accent.Alpha(0.12))
				}
				loc.Children(func() {
					ui.Text(c, i18n.T("定位")).FontSize(11).FontWeight(500).TextColor(t.Accent).NoWrap()
				})
				if loc.Clicked() {
					if d := ob.host.activeDocument(); d != nil && d.board != nil {
						d.board.RevealElement(nodeID)
					}
				}
			}
			if st.done && st.duration >= 100*time.Millisecond {
				ui.Text(c, fmt.Sprintf("%.1fs", st.duration.Seconds())).FontSize(11).FontFeatures("tnum").TextColor(t.TextMuted.Alpha(0.72)).NoWrap().Shrink(0)
			}
			if canExpand || canDetail {
				rot := float32(0)
				if st.open {
					rot = 90
				}
				ui.Box(c.Key("hit-chev")).Size(14, 14).Center().Shrink(0).
					AnimatePose(ui.Pose{Rotate: rot}, chrome.DisclosureMotion).Children(func() {
					ui.Icon(c, iconChevronRight).FontSize(11).TextColor(t.TextMuted)
				})
			} else if canJump && hovered {
				ui.Icon(c, iconArrowUpRight).FontSize(12).TextColor(t.Accent).Shrink(0)
			}
		})

		if row.Clicked() {
			switch {
			case canJump:
				ob.openCitation(spaceID, agent.Citation{Path: meta.docPath, From: meta.from, To: meta.to})
			case canExpand, canDetail:
				st.open = !st.open
			}
		}

		if canDetail && st.open {
			ui.Column(c.Key("step-detail")).Gap(6).Margin(4, 0, 4, 24).Padding(6, 0, 6, 12).
				BorderWidth(0, 0, 0, 1).BorderColor(t.Border.Alpha(0.7)).Children(func() {
				if args := strings.TrimSpace(st.call.Args); args != "" && args != "{}" {
					ui.Text(c, args).FontSize(11.5).TextColor(t.TextMuted).MaxLines(4).Selectable()
				}
				if res := strings.TrimSpace(st.result); res != "" {
					ink := t.TextMuted
					if st.failed {
						ink = t.Danger
					}
					r := []rune(res)
					if len(r) > 600 {
						res = string(r[:600]) + "…"
					}
					ui.Text(c, res).FontSize(12).LineHeight(1.45).TextColor(ink).Selectable()
				}
				if st.result != "" && quietOneBotAction(c, "copy-step", i18n.T("复制")).Clicked() {
					ob.copyQAText(c, fmt.Sprintf("stepcopy-%p", st), st.result)
				}
			})
		}

		if canExpand && st.open {
			ui.Column(c.Key("hits")).Gap(4).Padding(4, 0, 4, 24).
				Transition(ui.ElementTransition{
					Duration: 150 * time.Millisecond,
					Enter:    &ui.Motion{Collapse: true, Y: -2, Opacity: 0},
					Exit:     &ui.Motion{Collapse: true, Y: -2, Opacity: 0},
				}).Children(func() {
				for hi, h := range hits {
					hRow := ui.Column(c.Key(hi)).Gap(4).Padding(8, 12).Radius(8).
						Cursor(ui.CursorPointer).Focusable().Role(ui.RoleLink).Label(h.head)
					if hRow.Hovered() {
						hRow.Background(hoverFill(t))
					}
					hRow.Children(func() {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Icon(c, iconFile).FontSize(13).TextColor(t.TextMuted).Shrink(0)
							ui.Text(c, docName(h.head)).FontSize(12).FontWeight(500).TextColor(t.Text.Alpha(0.88)).
								SingleLine().Shrink(1).MinWidth(0)
							ui.Spacer(c)
							if h.loc != "" {
								ui.Text(c, h.loc).FontSize(11.5).FontFeatures("tnum").TextColor(t.TextMuted).NoWrap().Shrink(0)
							}
						})
						if h.text != "" {
							ui.Text(c, h.text).FontSize(11.5).TextColor(t.TextMuted).SingleLine().Shrink(1).MinWidth(0).Padding(0, 0, 0, 20)
						}
					})
					if hRow.Clicked() && h.path != "" {
						ob.openCitation(spaceID, agent.Citation{Path: h.path, From: max(h.line, 1), To: max(h.line, 1)})
					}
				}
			})
		}
	})
}

func qaStepIcon(c *ui.Context, st *qaStep) {
	t := c.Theme()
	switch {
	case !st.done:
		qaStepSpinner(c, "spin")
	case st.failed:
		ui.Box(c.Key("err")).Size(16, 16).Center().Shrink(0).Children(func() {
			ui.Icon(c, iconAlert).FontSize(13).TextColor(t.Danger)
		})
	default:
		icon := iconSearch
		switch st.call.Name {
		case agent.ToolRead:
			icon = iconFile
		case agent.ToolGlob:
			icon = iconFolder
		case agent.ToolOutline:
			icon = iconListTree
		case agent.ToolLinks, agent.ToolWebFetch:
			icon = iconLink
		case "edit", "write", "patch":
			icon = iconPencil
		case "board_read", "board_add_card", "board_set_text", "board_connect", "board_add_ai_node", "board_run_ai", "board_arrange", "board_delete":
			icon = iconWhiteboard
		}
		ui.Box(c.Key("ic")).Size(16, 16).Center().Shrink(0).Children(func() {
			ui.Icon(c, icon).FontSize(13).TextColor(t.TextMuted)
		})
	}
}

func isLongOneBotPrompt(text string) bool {
	trimmed := strings.TrimSpace(text)
	if len([]rune(trimmed)) > 240 {
		return true
	}
	return strings.Count(trimmed, "\n") >= 4
}

func formatOneBotDuration(d time.Duration) string {
	if d < time.Second {
		return ""
	}
	if d < 10*time.Second {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	sec := int(d.Round(time.Second).Seconds())
	if sec < 60 {
		return fmt.Sprintf("%ds", sec)
	}
	return fmt.Sprintf("%dm %ds", sec/60, sec%60)
}
