package app

import (
	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"slices"
)

type workflowHost interface {
	preferences() *prefs.Prefs
	savePrefs()
	runWorkflowEntry(string)
}
type workflowPanel struct {
	host  workflowHost
	open  bool
	popup appFloatingState
}

var workflowActions = []struct{ id, label string }{{"tasks", "全部任务"}, {"daily", "每日回顾"}, {"assets", "附件素材库"}, {"import", "导入已有笔记"}, {"archive", "导入 AI 对话"}, {"audio", "音频转写"}, {"clipper", "浏览器剪藏"}, {"backup", "空间备份与恢复"}}

func workflowLabel(id string) string {
	for _, item := range workflowActions {
		if item.id == id {
			return i18n.T(item.label)
		}
	}
	return ""
}
func (p *workflowPanel) items() []string {
	if !p.host.preferences().WorkflowEntriesSet {
		return []string{"tasks", "daily", "assets", "import", "archive", "audio", "clipper", "backup"}
	}
	var items []string
	for _, id := range p.host.preferences().WorkflowEntries {
		if workflowLabel(id) != "" && !slices.Contains(items, id) {
			items = append(items, id)
		}
	}
	return items
}
func (p *workflowPanel) save(items []string) {
	p.host.preferences().WorkflowEntriesSet = true
	p.host.preferences().WorkflowEntries = slices.Clone(items)
	p.host.savePrefs()
}
func (p *workflowPanel) menu(m *ui.Menu) {
	for _, id := range p.items() {
		if m.Item(workflowLabel(id)).Chosen() {
			p.host.runWorkflowEntry(id)
		}
	}
	m.Separator()
	if m.Item(i18n.T("自定义常用入口")).Chosen() {
		p.open = true
	}
}
func (p *workflowPanel) view(c *ui.Context) {
	if !p.open {
		return
	}
	w, h := c.Size()
	styledFloatingModal(c, "workflow-entries", &p.open, &p.popup, func(drag func(string, func()), pin func(string)) {
		ui.Column(c).Width(min(480, max(240, w-88))).MaxHeight(max(220, h-88)).Gap(16).Children(func() {
			modalHeader(c, "workflow-entries-head", iconPlugins, i18n.T("自定义常用入口"), drag, pin, nil, func() { p.open = false })
			items := p.items()
			order := slices.Clone(items)
			for _, action := range workflowActions {
				if !slices.Contains(order, action.id) {
					order = append(order, action.id)
				}
			}
			ui.Scroll(c.Key("workflow-entries-body")).Grow(1).MinHeight(0).PaddingEnd(scrollbarGutter).Children(func() {
				modalCard(c, "workflow-entries-list").Gap(0).Children(func() {
					for i, id := range order {
						if i > 0 {
							settingsSeparator(c)
						}
						index := slices.Index(items, id)
						selected := index >= 0
						ui.Row(c.Key(id)).MinHeight(40).Padding(4, 0).Gap(12).AlignItems(ui.Center).Children(func() {
							if ui.Checkbox(c, &selected, workflowLabel(id)).Grow(1).Changed() {
								if selected {
									p.save(append(items, id))
								} else {
									p.save(slices.Delete(items, index, index+1))
								}
							}
							if index >= 0 {
								quietReorderButtons(c, index > 0, index < len(items)-1, func(delta int) {
									next := index + delta
									items[index], items[next] = items[next], items[index]
									p.save(items)
								})
							}
						})
					}
				})
			})
			ui.Row(c).Shrink(0).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Spacer(c)
				if chrome.PrimaryButton(c, i18n.T("完成")).Clicked() {
					p.open = false
				}
			})
		})
	})
}
