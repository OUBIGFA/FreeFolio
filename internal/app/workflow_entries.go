package app

import (
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"github.com/egoist/mygo/ui"
	"slices"
)

type workflowHost interface {
	preferences() *prefs.Prefs
	savePrefs()
	runWorkflowEntry(string)
}
type workflowPanel struct {
	host workflowHost
	open bool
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
	_, h := c.Size()
	ui.Modal(c.Key("workflow-entries"), &p.open, func() {
		ui.Column(c).Width(480).MaxHeight(h - 48).Padding(24).Gap(16).Children(func() {
			ui.Text(c, i18n.T("自定义常用入口")).FontSize(17).FontWeight(600)
			items := p.items()
			order := slices.Clone(items)
			for _, action := range workflowActions {
				if !slices.Contains(order, action.id) {
					order = append(order, action.id)
				}
			}
			for _, id := range order {
				index := slices.Index(items, id)
				selected := index >= 0
				ui.Row(c.Key(id)).Gap(12).Children(func() {
					if ui.Checkbox(c, &selected, workflowLabel(id)).Grow(1).Changed() {
						if selected {
							p.save(append(items, id))
						} else {
							p.save(slices.Delete(items, index, index+1))
						}
					}
					if index >= 0 {
						if ui.Button(c.Key("up"), "↑").Label(i18n.T("向前移动")).Disabled(index == 0).Clicked() {
							items[index], items[index-1] = items[index-1], items[index]
							p.save(items)
						}
						if ui.Button(c.Key("down"), "↓").Label(i18n.T("向后移动")).Disabled(index == len(items)-1).Clicked() {
							items[index], items[index+1] = items[index+1], items[index]
							p.save(items)
						}
					}
				})
			}
			if ui.Button(c, i18n.T("完成")).Clicked() {
				p.open = false
			}
		})
	})
}
