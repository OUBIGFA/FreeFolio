package app

import (
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/chatarchive"
	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/egoist/mygo"
	"maps"
	"path/filepath"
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
	popup              appFloatingState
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
		windowUpdate(win)(func() {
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
	t := c.Theme()
	targetLabel := i18n.T("选择空间")
	if sp := p.host.spaces().Get(p.spaceID); sp != nil {
		targetLabel = sp.Name
	}
	styledFloatingModal(c, "chat-archive", &p.open, &p.popup, func(drag func(string, func()), pin func(string)) {
		ui.Column(c).Width(min(720, max(240, w-88))).MaxHeight(max(220, h-88)).Gap(16).Children(func() {
			modalHeader(c, "archive-head", iconFileImport, i18n.T("导入 AI 对话"), drag, pin, nil, func() { p.open = false })
			ui.Scroll(c.Key("archive-body")).Grow(1).MinHeight(0).PaddingEnd(scrollbarGutter).Gap(12).Children(func() {
				modalCard(c, "archive-source").Children(func() {
					ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
						ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
							ui.Text(c, i18n.T("对话导出文件")).FontSize(14)
							detail := "ChatGPT ZIP / JSON / Markdown"
							if p.file != "" {
								detail = filepath.Base(p.file)
							}
							ui.Text(c, detail).FontSize(13).TextColor(t.TextMuted).SingleLine().Tooltip(p.file)
						})
						if chrome.Button(c, i18n.T("选择对话导出文件")).Disabled(p.busy).Shrink(0).Clicked() {
							p.choose()
						}
					})
					settingsSeparator(c)
					ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
						ui.Text(c, i18n.T("导入目标空间")).FontSize(14).Grow(1).MinWidth(0)
						chrome.MenuButton(c.Key("archive-space"), targetLabel, func(m *ui.Menu) {
							for _, sp := range p.host.spaces().Spaces {
								if !sp.IsExternal() {
									if m.Item(sp.Name).Checked(p.spaceID == sp.ID).Chosen() {
										p.spaceID = sp.ID
									}
								}
							}
						}).Label(i18n.T("导入目标空间")).Disabled(p.busy)
					})
				})
				if p.busy {
					modalBanner(c, "archive-busy", i18n.T("正在读取对话导出文件"), "accent", nil)
				}
				if p.err != "" {
					modalBanner(c, "archive-err", p.err, "danger", nil)
				}
				if len(p.items) > 0 {
					modalCard(c, "archive-items").Children(func() {
						ui.Text(c, fmt.Sprintf(i18n.T("共 %d 个对话"), len(p.items))).FontSize(13).FontWeight(600).TextColor(t.TextMuted)
						ui.Scroll(c.Key("archive-preview")).MaxHeight(max(120, h-380)).PaddingEnd(scrollbarGutter).Gap(8).Children(func() {
							for i, item := range p.items {
								selected := p.selected[i]
								if ui.Checkbox(c.Key(i), &selected, fmt.Sprintf("%s · %d", item.Title, len(item.Messages))).Disabled(p.busy).Changed() {
									p.selected = maps.Clone(p.selected)
									p.selected[i] = selected
								}
								for j, warning := range item.Warnings {
									ui.Text(c.Key(fmt.Sprintf("%d/%d", i, j)), warning).FontSize(12).TextColor(t.TextMuted)
								}
							}
						})
					})
				}
				if p.report != nil {
					modalBanner(c, "archive-report", fmt.Sprintf(i18n.T("已归档 %d 个对话，跳过 %d 个重复项"), p.report.Created, p.report.Skipped), "success", nil)
					if len(p.report.Files) > 0 {
						modalCard(c, "archive-files").Gap(4).Children(func() {
							for _, rel := range p.report.Files {
								row := ui.ButtonBase(c.Key(rel)).Height(34).Padding(0, 8).Radius(controlRadius).
									Gap(8).AlignItems(ui.Center).Justify(ui.Start).Focusable().Cursor(ui.CursorPointer).Label(rel)
								if row.Hovered() {
									row.Background(t.SurfaceHover)
								}
								row.Children(func() {
									ui.Icon(c, iconFile).FontSize(14).TextColor(t.TextMuted).Shrink(0)
									ui.Text(c, rel).FontSize(13).SingleLine().Grow(1).MinWidth(0)
								})
								if row.Clicked() {
									p.open = false
									p.host.openAnywhere(p.reportSpace, rel)
								}
							}
						})
					}
				}
			})
			ui.Row(c).Shrink(0).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Spacer(c)
				if chrome.Button(c, i18n.T("关闭")).Clicked() {
					p.open = false
				}
				if chrome.PrimaryButton(c, i18n.T("确认导入")).Disabled(p.busy || len(p.items) == 0).Clicked() {
					p.save()
				}
			})
		})
	})
}
