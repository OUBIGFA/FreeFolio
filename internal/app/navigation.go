package app

import (
	"fmt"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"github.com/OUBIGFA/FreeFolio/internal/search"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"github.com/egoist/mygo/ui"
)

const navigationRailWidth = 48
const noteListWidth = 300

type navigationHost interface {
	preferences() *prefs.Prefs
	savePrefs()
	liveIndex() *search.Index
	backgroundResult(func() func())
	navigationSpace() *space.Space
	navigationNodes() []*vault.Node
	navigationOpen(string)
	navigationCurrent() string
	navigationAction(string)
	navigationMenu(*ui.Menu, string)
	navigationBatch(*ui.Menu, []string)
	mergeSource(string) (string, error)
	navigationLiveSources([]string) map[string]string
	navigationChangeTag(string, string) error
	navigationTitleBar(*ui.Context) ui.TitleBar
	navigationTemplateMenu(*ui.Menu)
}

type navigationPanel struct {
	host                             navigationHost
	three, listMode, tagsMode, busy  bool
	query, folder, tag, filter, sort string
	spaceID                          string
	index                            *search.Index
	key                              string
	items                            []search.Summary
	all                              []search.Summary
	list                             ui.ListState
	picked                           map[string]bool
	anchor                           int
	width                            float32
	maximumWidth                     float32
	dragging                         bool
	dragWidth                        float32
	tagEditing                       bool
	tagFrom, tagTo, tagError         string
	focusIndex                       int
}

// Layout chooses columns from actual remaining room, preserving the user's
// list state while the middle column joins the sidebar in small windows.
func (p *navigationPanel) layout(width, sidebar, reserved float32, folded bool) {
	previous := p.three
	p.width = p.host.preferences().NoteListWidth
	if p.width == 0 {
		p.width = noteListWidth
	}
	p.width = min(600, max(240, p.width))
	p.maximumWidth = max(240, min(600, width-sidebar-reserved-680))
	p.three = !folded && width-sidebar-reserved-p.width >= 680
	if previous && !p.three {
		p.listMode = true
	}
}

func (p *navigationPanel) refresh() {
	sp := p.host.navigationSpace()
	if sp == nil {
		return
	}
	ix := p.host.liveIndex()
	key := sp.ID + "\x00" + p.query + "\x00" + p.folder + "\x00" + p.tag + "\x00" + p.filter + "\x00" + p.sort + fmt.Sprint(sp.Pins) + fmt.Sprintf("%p", p.host.navigationNodes())
	if p.busy || p.index == ix && p.key == key {
		return
	}
	if p.spaceID != sp.ID {
		p.folder, p.tag = "", ""
		p.picked = nil
		p.spaceID = sp.ID
		p.all, p.items = nil, nil
	}
	p.index, p.key, p.busy = ix, key, true
	query, folder, tag, filter, order := strings.ToLower(strings.TrimSpace(p.query)), p.folder, p.tag, p.filter, p.sort
	spaceID := sp.ID
	spaceCopy := *sp
	pinned := slices.Clone(sp.Pins)
	var nodes []vault.Node
	for _, node := range p.host.navigationNodes() {
		nodes = append(nodes, *node)
	}
	p.host.backgroundResult(func() func() {
		all := ix.Summaries(spaceID)
		byPath := map[string]search.Summary{}
		for _, item := range all {
			byPath[item.Path] = item
		}
		for _, node := range nodes {
			if _, ok := byPath[node.Path]; !ok {
				all = append(all, search.Summary{Space: spaceID, Path: node.Path, Modified: node.Modified})
			}
		}
		candidates := all
		if query != "" {
			candidates = ix.Browse(spaceID, query)
		}
		var items []search.Summary
		for _, item := range candidates {
			if order == "created" || order == "created-oldest" {
				if full, err := resolveFile(&spaceCopy, item.Path); err == nil {
					if info, e := os.Stat(full); e == nil {
						item.Created = fsutil.CreatedTime(info)
					}
				}
			}
			if folder != "" && !withinSearchFolder(item.Path, folder) {
				continue
			}
			if tag != "" && !slices.ContainsFunc(item.Tags, func(v string) bool { return strings.EqualFold(v, tag) }) {
				continue
			}
			if filter == "tagged" && len(item.Tags) == 0 || filter == "untagged" && len(item.Tags) > 0 || filter == "pinned" && !slices.Contains(pinned, item.Path) {
				continue
			}
			items = append(items, item)
		}
		slices.SortStableFunc(items, func(a, b search.Summary) int {
			ap, bp := slices.Contains(pinned, a.Path), slices.Contains(pinned, b.Path)
			if ap != bp {
				if ap {
					return -1
				}
				return 1
			}
			switch order {
			case "created", "created-oldest":
				if a.Created.IsZero() != b.Created.IsZero() {
					if a.Created.IsZero() {
						return 1
					}
					return -1
				}
				if order == "created-oldest" {
					return a.Created.Compare(b.Created)
				}
				return b.Created.Compare(a.Created)
			case "name":
				return strings.Compare(strings.ToLower(a.Path), strings.ToLower(b.Path))
			case "name-desc":
				return strings.Compare(strings.ToLower(b.Path), strings.ToLower(a.Path))
			case "oldest":
				return a.Modified.Compare(b.Modified)
			}
			return b.Modified.Compare(a.Modified)
		})
		return func() {
			p.busy = false
			if current := p.host.navigationSpace(); current != nil && current.ID == spaceID {
				p.all, p.items = all, items
			}
		}
	})
}

func (p *navigationPanel) tools(c *ui.Context) {
	ui.Row(c.Key("navigation-tools")).PaddingX(12).Gap(4).Children(func() {
		if ui.Button(c.Key("notes"), i18n.T("笔记")).Label(i18n.T("笔记列表")).Grow(1).Clicked() {
			p.listMode = !p.listMode
			p.tagsMode = false
		}
		if ui.Button(c.Key("tags"), i18n.T("标签")).Clicked() {
			p.tagsMode = !p.tagsMode
			p.listMode = true
		}
		ui.MenuButton(c.Key("workflows"), i18n.T("常用入口"), func(m *ui.Menu) {
			for _, item := range workflowActions {
				if m.Item(i18n.T(item.label)).Chosen() {
					p.host.navigationAction(item.id)
				}
			}
		})
	})
}

func (p *navigationPanel) rail(c *ui.Context) {
	bar := p.host.navigationTitleBar(c)
	ui.Column(c.Key("navigation-rail")).Width(navigationRailWidth).Grow(1).Padding(max(52, bar.Height), 8, 8, 8).Gap(8).Children(func() {
		for _, item := range []struct {
			id, label string
			icon      *ui.SVG
		}{{"expand", "展开导航栏", iconSidebar}, {"new", "新建文档", iconPlus}, {"notes", "笔记列表", iconFile}, {"tags", "标签", iconStar}, {"tasks", "全部任务", iconCheck}, {"assets", "附件素材库", iconLink}, {"templates", "模板", iconFile}, {"trash", "最近删除", iconTrash}} {
			if item.id == "expand" {
				item.icon = iconPanelRightOpen
				if p.host.preferences().SidebarLeft {
					item.icon = iconPanelLeftOpen
				}
			}
			if item.id == "templates" {
				iconButton(c, item.id, item.icon, i18n.T(item.label), i18n.T(item.label), false).Size(32, 32).Menu(p.host.navigationTemplateMenu)
				continue
			}
			if iconButton(c, item.id, item.icon, i18n.T(item.label), i18n.T(item.label), false).Size(32, 32).Clicked() {
				if item.id == "notes" || item.id == "tags" {
					p.listMode = true
					p.tagsMode = item.id == "tags"
				}
				p.host.navigationAction(item.id)
			}
		}
		ui.Spacer(c)
		if iconButton(c, "new-space", iconFolderPlus, i18n.T("新建空间"), i18n.T("新建空间"), false).Size(32, 32).Clicked() {
			p.host.navigationAction("new-space")
		}
		if iconButton(c, "library", iconFolder, i18n.T("资料库"), i18n.T("资料库"), false).Size(32, 32).Clicked() {
			p.host.navigationAction("library")
		}
		if iconButton(c, "settings", settingsIcons["settings"], i18n.T("设置"), i18n.T("设置"), false).Size(32, 32).Clicked() {
			p.host.navigationAction("settings")
		}
	})
}

func (p *navigationPanel) view(c *ui.Context) {
	p.refresh()
	t := c.Theme()
	ui.Column(c.Key("note-list")).Grow(1).MinHeight(0).Padding(12).Gap(8).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, i18n.T("笔记列表")).FontSize(15).FontWeight(600).Grow(1)
			ui.Text(c, fmt.Sprint(len(p.items))).TextColor(t.TextMuted)
			ui.MenuButton(c.Key("options"), "…", func(m *ui.Menu) {
				m.Submenu(i18n.T("排序方式"), func(sub *ui.Menu) {
					for _, v := range []struct{ id, label string }{{"", "最近修改"}, {"oldest", "最早修改"}, {"created", "最近创建"}, {"created-oldest", "最早创建"}, {"name", "标题 A–Z"}, {"name-desc", "标题 Z–A"}} {
						if sub.Item(i18n.T(v.label)).Checked(p.sort == v.id).Chosen() {
							p.sort = v.id
						}
					}
				})
				m.Submenu(i18n.T("筛选"), func(sub *ui.Menu) {
					for _, v := range []struct{ id, label string }{{"", "全部"}, {"pinned", "置顶"}, {"tagged", "有标签"}, {"untagged", "无标签"}} {
						if sub.Item(i18n.T(v.label)).Checked(p.filter == v.id).Chosen() {
							p.filter = v.id
						}
					}
				})
				if m.Item(i18n.T("紧凑列表")).Checked(p.host.preferences().NoteListCompact).Chosen() {
					p.host.preferences().NoteListCompact = !p.host.preferences().NoteListCompact
					p.host.savePrefs()
				}
			})
		})
		ui.TextInput(c.Key("search"), &p.query).Placeholder(i18n.T("搜索当前列表")).Label(i18n.T("搜索当前列表"))
		label := i18n.T("全部文件夹")
		if p.folder != "" {
			label = p.folder
		}
		ui.MenuButton(c.Key("folder"), label, func(m *ui.Menu) {
			if m.Item(i18n.T("全部文件夹")).Chosen() {
				p.folder = ""
			}
			folders := map[string]bool{}
			for _, item := range p.all {
				for dir := path.Dir(item.Path); dir != "." && dir != ""; dir = path.Dir(dir) {
					folders[dir] = true
				}
			}
			var paths []string
			for dir := range folders {
				paths = append(paths, dir)
			}
			slices.Sort(paths)
			for _, dir := range paths {
				if m.Item(dir).Checked(p.folder == dir).Chosen() {
					p.folder = dir
				}
			}
		})
		if p.tagsMode {
			p.tags(c)
			return
		}
		if p.tag != "" || p.filter != "" || p.query != "" {
			if ui.Button(c.Key("clear"), i18n.T("清除筛选")).Clicked() {
				p.query, p.tag, p.filter = "", "", ""
			}
		}
		if len(p.picked) > 0 {
			p.selection(c)
		}
		if p.busy {
			ui.Spinner(c).Size(20, 20)
		}
		if len(p.items) == 0 && !p.busy {
			ui.Text(c, i18n.T("没有符合搜索的项目")).TextColor(t.TextMuted)
		}
		list := ui.List(c.Key("items"), &p.list, len(p.items)).Grow(1).MinHeight(0).ItemKey(func(i int) any { return p.items[i].Path })
		list.Rows(func(row ui.ListRow) {
			item := p.items[row.Index]
			title := strings.TrimSuffix(path.Base(item.Path), path.Ext(item.Path))
			selected := p.host.navigationCurrent() == item.Path || p.picked[item.Path]
			height := float32(84)
			if p.host.preferences().NoteListCompact {
				height = 36
			}
			button := ui.ButtonBase(c.Key(item.Path)).Height(height).Padding(8, 12).Justify(ui.Start).Radius(controlRadius).Label(i18n.T("打开笔记 ") + title).Tooltip(item.Path).Focusable().Cursor(ui.CursorPointer)
			if selected {
				button.Background(t.Accent.Alpha(.10))
			} else if button.Hovered() {
				button.Background(t.SurfaceHover)
			}
			button.Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Row(c).Gap(8).Children(func() {
						ui.Text(c, title).FontSize(14).FontWeight(500).SingleLine().Grow(1).MinWidth(0)
						date := item.Modified
						if p.sort == "created" || p.sort == "created-oldest" {
							date = item.Created
						}
						if !date.IsZero() {
							ui.Text(c, date.Format("01-02")).FontSize(11).TextColor(t.TextMuted).Tooltip(date.Format("2006-01-02 15:04"))
						}
					})
					if !p.host.preferences().NoteListCompact {
						ui.Text(c, item.Snippet).FontSize(12).TextColor(t.TextMuted).SingleLine()
						if len(item.Tags) > 0 {
							ui.Text(c, strings.Join(item.Tags, " · ")).FontSize(11).TextColor(t.TextMuted).SingleLine()
						}
					}
				})
			})
			button.ContextMenu(func(m *ui.Menu) { p.host.navigationMenu(m, item.Path) })
			if button.Clicked() {
				p.focusIndex = row.Index
				mods := button.ClickModifiers()
				if mods&(ui.Cmd|ui.Ctrl|ui.Shift) != 0 {
					if p.picked == nil {
						p.picked = map[string]bool{}
					}
					if mods&ui.Shift != 0 {
						for i := min(min(p.anchor, len(p.items)-1), row.Index); i <= max(min(p.anchor, len(p.items)-1), row.Index); i++ {
							p.picked[p.items[i].Path] = true
						}
					} else {
						if p.picked[item.Path] {
							delete(p.picked, item.Path)
						} else {
							p.picked[item.Path] = true
						}
						p.anchor = row.Index
					}
				} else {
					p.picked = nil
					p.host.navigationOpen(item.Path)
				}
			}
		})
		if p.list.FocusWithin(c) && !c.FocusTakesText() && len(p.items) > 0 {
			moved := false
			if p.list.Shortcut(c, 0, ui.KeyDown) {
				p.focusIndex++
				moved = true
			}
			if p.list.Shortcut(c, 0, ui.KeyUp) {
				p.focusIndex--
				moved = true
			}
			p.focusIndex = min(len(p.items)-1, max(0, p.focusIndex))
			if moved {
				p.list.ScrollIntoView(p.focusIndex)
				p.host.navigationOpen(p.items[p.focusIndex].Path)
			}
			if p.list.Shortcut(c, ui.Cmd, ui.KeyA) {
				p.picked = map[string]bool{}
				for _, item := range p.items {
					p.picked[item.Path] = true
				}
			}
			if p.list.Shortcut(c, 0, ui.KeyEscape) {
				p.picked = nil
			}
		}

	})
}

func (p *navigationPanel) selection(c *ui.Context) {
	ui.Row(c).Gap(8).Children(func() {
		ui.Text(c, fmt.Sprintf(i18n.T("已选择 %d 项"), len(p.picked))).Grow(1)
		ui.MenuButton(c, "…", func(m *ui.Menu) {
			var paths []string
			for _, item := range p.items {
				if p.picked[item.Path] {
					paths = append(paths, item.Path)
				}
			}
			p.host.navigationBatch(m, paths)
		})
		if ui.Button(c, i18n.T("取消选择")).Clicked() {
			p.picked = nil
		}
	})
}

func (p *navigationPanel) resizer(c *ui.Context) {
	h := ui.Box(c.Key("note-list-resizer")).Absolute().Top(52).Bottom(0).Width(8).Focusable().Cursor(ui.CursorResizeEW).Role(ui.RoleSplitter).Label(i18n.T("调整笔记列表宽度"))
	if p.host.preferences().SidebarLeft {
		h.Right(0)
	} else {
		h.Left(0)
	}
	set := func(w float32) {
		p.width = min(p.maximumWidth, max(240, w))
		p.host.preferences().NoteListWidth = p.width
	}
	if dx, _, held := h.Dragged(); held {
		if !p.dragging {
			p.dragging = true
			p.dragWidth = p.width
		}
		if !p.host.preferences().SidebarLeft {
			dx = -dx
		}
		p.dragWidth += dx
		set(p.dragWidth)
	} else if p.dragging {
		p.dragging = false
		p.host.savePrefs()
	}
	if h.DoubleClicked() || h.Shortcut(0, ui.KeyEnter) {
		set(noteListWidth)
		p.host.savePrefs()
	}
	if h.Shortcut(0, ui.KeyLeft) {
		set(p.width - 16)
		p.host.savePrefs()
	}
	if h.Shortcut(0, ui.KeyRight) {
		set(p.width + 16)
		p.host.savePrefs()
	}
}

func (p *navigationPanel) tags(c *ui.Context) {
	sp := p.host.navigationSpace()
	if sp == nil {
		return
	}
	tags := p.host.liveIndex().PropertyTagsIn(sp.ID)
	ui.Scroll(c.Key("tags")).Grow(1).MinHeight(0).Children(func() {
		for _, tag := range tags {
			ui.Row(c.Key(tag.Name)).Gap(8).Children(func() {
				if ui.Button(c.Key("select"), fmt.Sprintf("%s  %d", tag.Name, tag.Count)).Height(36).Grow(1).Clicked() {
					p.tag = tag.Name
					p.tagsMode = false
				}
				ui.MenuButton(c.Key("actions"), "…", func(m *ui.Menu) {
					if m.Item(i18n.T("重命名")).Chosen() {
						p.tagEditing = true
						p.tagFrom, p.tagTo = tag.Name, tag.Name
						p.tagError = ""
					}
					if m.Item(i18n.T("移除标签分配")).Chosen() {
						p.tagEditing = true
						p.tagFrom, p.tagTo = tag.Name, ""
						p.tagError = ""
					}
				})
			})
		}
	})
}

func (p *navigationPanel) dialogs(c *ui.Context) {
	if !p.tagEditing {
		return
	}
	ui.Modal(c.Key("navigation-tag"), &p.tagEditing, func() {
		ui.Column(c).Width(400).Padding(24).Gap(16).Children(func() {
			ui.Text(c, p.tagFrom).FontSize(18).FontWeight(600)
			ui.TextInput(c.Key("name"), &p.tagTo).Label(i18n.T("新的标签名"))
			ui.Text(c, i18n.T("留空移除属性标签，正文与笔记保留")).FontSize(12)
			if p.tagError != "" {
				ui.Text(c, p.tagError).TextColor(c.Theme().Danger)
			}
			ui.Row(c).Justify(ui.End).Gap(12).Children(func() {
				if ui.Button(c, i18n.T("取消")).Clicked() {
					p.tagEditing = false
				}
				if ui.PrimaryButton(c, i18n.T("应用")).Clicked() {
					if err := p.host.navigationChangeTag(p.tagFrom, strings.TrimSpace(p.tagTo)); err != nil {
						p.tagError = err.Error()
					} else {
						p.tagEditing = false
						p.index = nil
					}
				}
			})
		})
	})
}
