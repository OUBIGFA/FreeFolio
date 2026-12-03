package app

import (
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/chatarchive"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"maps"
)

type chatArchiveHost interface {
	spaces() *space.State
	window() *mygo.Window
	backgroundResult(func() func())
	refreshTree()
	refreshSearch()
	openAnywhere(string, string) bool
}
type chatArchivePanel struct {
	host               chatArchiveHost
	open, busy         bool
	file, spaceID, err string
	reportSpace        string
	items              []chatarchive.Conversation
	selected           map[int]bool
	report             *chatarchive.Report
}

func (p *chatArchivePanel) show() {
	p.open = true
	if sp := p.host.spaces().ActiveSpace(); sp != nil && !sp.IsExternal() {
		p.spaceID = sp.ID
	}
}
func (p *chatArchivePanel) choose() {
	win := p.host.window()
	if win == nil || p.busy {
		return
	}
	go func() {
		files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: i18n.T("选择对话导出文件")})
		win.Update(func() {
			if err != nil {
				p.err = err.Error()
			} else if len(files) > 0 {
				p.prepare(files[0])
			}
		})
	}()
}
func (p *chatArchivePanel) prepare(file string) {
	if p.busy {
		return
	}
	p.busy = true
	p.err = ""
	p.report = nil
	p.file = file
	p.host.backgroundResult(func() func() {
		items, err := chatarchive.Read(file)
		return func() {
			p.busy = false
			if err != nil {
				p.err = err.Error()
				return
			}
			p.items = items
			p.selected = map[int]bool{}
			for i := range items {
				p.selected[i] = true
			}
		}
	})
}
func (p *chatArchivePanel) save() {
	if p.busy {
		return
	}
	sp := p.host.spaces().Get(p.spaceID)
	if sp == nil || sp.IsExternal() {
		p.err = i18n.T("请选择导入目标空间")
		return
	}
	var items []chatarchive.Conversation
	for i, c := range p.items {
		if p.selected[i] {
			items = append(items, c)
		}
	}
	if len(items) == 0 {
		return
	}
	root := sp.Root
	p.reportSpace = sp.ID
	p.busy = true
	p.err = ""
	p.host.backgroundResult(func() func() {
		r, err := chatarchive.Import(root, items)
		return func() {
			p.busy = false
			p.report = &r
			if err != nil {
				p.err = err.Error()
			}
			p.host.refreshTree()
			p.host.refreshSearch()
		}
	})
}
func (p *chatArchivePanel) view(c *ui.Context) {
	if !p.open {
		return
	}
	w, h := c.Size()
	ui.Modal(c.Key("chat-archive"), &p.open, func() {
		ui.Column(c).Width(min(720, w-48)).MaxHeight(h - 48).Padding(24).Gap(16).Children(func() {
			ui.Text(c, i18n.T("导入 AI 对话")).FontSize(17).FontWeight(600)
			if ui.Button(c, i18n.T("选择对话导出文件")).Disabled(p.busy).Clicked() {
				p.choose()
			}
			ui.Text(c, "ChatGPT ZIP / JSON / Markdown").TextColor(c.Theme().TextMuted)
			ui.Button(c, i18n.T("导入目标空间")).Menu(func(m *ui.Menu) {
				for _, sp := range p.host.spaces().Spaces {
					if !sp.IsExternal() {
						if m.Item(sp.Name).Checked(p.spaceID == sp.ID).Chosen() {
							p.spaceID = sp.ID
						}
					}
				}
			})
			if p.busy {
				ui.Spinner(c)
			}
			if p.err != "" {
				ui.Text(c, p.err).TextColor(c.Theme().Danger)
			}
			ui.Scroll(c.Key("archive-preview")).MaxHeight(h - 320).Gap(12).Children(func() {
				for i, item := range p.items {
					selected := p.selected[i]
					if ui.Checkbox(c.Key(i), &selected, fmt.Sprintf("%s · %d", item.Title, len(item.Messages))).Disabled(p.busy).Changed() {
						p.selected = maps.Clone(p.selected)
						p.selected[i] = selected
					}
					for j, warning := range item.Warnings {
						ui.Text(c.Key(fmt.Sprintf("%d/%d", i, j)), warning).TextColor(c.Theme().TextMuted)
					}
				}
			})
			if p.report != nil {
				ui.Text(c, fmt.Sprintf(i18n.T("已归档 %d 个对话，跳过 %d 个重复项"), p.report.Created, p.report.Skipped))
				for _, rel := range p.report.Files {
					if ui.Button(c.Key(rel), rel).Clicked() {
						p.open = false
						p.host.openAnywhere(p.reportSpace, rel)
					}
				}
			}
			ui.Row(c).Gap(12).Children(func() {
				if ui.Button(c, i18n.T("确认导入")).Disabled(p.busy || len(p.items) == 0).Clicked() {
					p.save()
				}
				if ui.Button(c, i18n.T("关闭")).Clicked() {
					p.open = false
				}
			})
		})
	})
}
