package app

import (
	"fmt"
	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"github.com/OUBIGFA/FreeFolio/internal/search"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

const (
	navigationRailWidth       = 48
	noteListMinWidth          = 240
	noteListCollapseThreshold = 160
	noteListWidth             = 300
	noteListMaxWidth          = 960
	noteListMinDocumentWidth  = 400
	noteListThreeColDocMin    = 680
	// noteListContentDelay is how long the note list waits for typing to
	// pause before it reads the edited text into its snippets again.
	noteListContentDelay = 600 * time.Millisecond
)

type navigationHost interface {
	preferences() *prefs.Prefs
	savePrefs()
	saveNavigationState()
	liveIndex() *search.Index
	backgroundResult(func() func())
	navigationSpace() *space.Space
	navigationNodes() []*vault.Node
	navigationTreeVersion() uint64
	navigationTreeReady() bool
	navigationLoading() bool
	navigationFolders() []string
	navigationRenaming(string) bool
	navigationRenameField(*ui.Context)
	navigationSpaceRail(*ui.Context)
	sidebarPositionButton(*ui.Context)
	navigationOpen(string)
	navigationCurrent() string
	navigationAction(string)
	navigationMenu(*ui.Menu, string)
	noteSidebarMenuOpen()
	navigationBatch(*ui.Menu, []string)
	navigationNewDoc(string)
	navigationFocusDocument()
	navigationStartRename(string)
	navigationTrash([]string)
	navigationTrackDrag(*ui.Context, *space.Space, string, string, ui.Rect)
	mergeSource(string) (string, error)
	navigationLiveSources([]string) map[string]string
	navigationChangeTag(string, string) error
	navigationTitleBar(*ui.Context) ui.TitleBar
	navigationTemplateMenu(*ui.Menu)
	sidebarOnLeft() bool
	withKey(string, string) string
}

type navigationPanel struct {
	host                                    navigationHost
	opening                                 *navigationRequest
	recentNotes                             [2]parsedNote
	roomForThree, three, listMode, tagsMode bool
	busy                                    bool
	// loaded is set once a result for the space came in. Until then the list
	// shows that it loads; afterwards a refresh keeps the rows it has.
	loaded bool
	// sort holds an explicit note-list override; empty inherits sp.SortBy.
	query, folder, tag, filter, sort string
	spaceID                          string
	index                            *search.Index
	key                              string
	// pending is a newer index of the same list, waiting since pendingAt
	// for typing to pause (noteListContentDelay).
	pending   *search.Index
	pendingAt time.Time
	// reveal is the note a search opened, to scroll to once it is listed.
	reveal                    string
	pinIndex                  map[string]int
	items                     []search.Summary
	all                       []search.Summary
	list                      ui.ListState
	picked                    map[string]bool
	anchor                    int
	width                     float32
	maximumWidth              float32
	dragging                  bool
	dragWidth, dragStartWidth float32
	tagEditing                bool
	tagFrom, tagTo, tagError  string
	tagPopup                  appFloatingState
	focusIndex                int
}

// Layout chooses columns from actual remaining room, preserving the user's
// list state while the middle column joins the sidebar in small windows.
func (p *navigationPanel) layout(width, sidebar, reserved float32, folded, overlay bool) {
	prevRoom := p.roomForThree
	if overlay {
		p.roomForThree = !folded && width-sidebar-24 >= noteListMinWidth
	} else {
		p.roomForThree = !folded && width-sidebar-reserved >= noteListWidth+noteListThreeColDocMin
	}
	hidden := p.host.preferences().NoteListHidden
	p.three = p.roomForThree && !hidden
	if overlay {
		p.maximumWidth = max(noteListMinWidth, min(noteListMaxWidth, width-sidebar-24))
	} else {
		p.maximumWidth = max(noteListMinWidth, min(noteListMaxWidth, width-sidebar-reserved-noteListMinDocumentWidth))
	}
	preferred := p.host.preferences().NoteListWidth
	if preferred == 0 {
		preferred = noteListWidth
	}
	p.width = min(p.maximumWidth, max(noteListMinWidth, preferred))
	if prevRoom && !p.roomForThree && !hidden {
		p.listMode = true
	}
}

func (p *navigationPanel) collapseColumn() {
	p.host.preferences().NoteListHidden = true
	p.listMode = false
	p.dragging = false
	p.host.savePrefs()
}

func (p *navigationPanel) expandColumn() {
	p.host.preferences().NoteListHidden = false
	p.listMode = false
	p.host.savePrefs()
}

// Keep every folder entry point on the same per-space persistence path.
func (p *navigationPanel) selectFolder(folder string) {
	sp := p.host.navigationSpace()
	if sp == nil {
		return
	}
	p.cancelOpen()
	p.folder = folder
	if sp.NoteListFolder != folder {
		sp.NoteListFolder = folder
		p.host.saveNavigationState()
	}
}

// toggleIcon points where the note list goes: toward the sidebar's edge to
// collapse it, toward the page to expand it.
func (p *navigationPanel) toggleIcon(expand bool) *ui.SVG {
	if p.host.sidebarOnLeft() == expand {
		return iconChevronLast
	}
	return iconChevronFirst
}

func inheritedNoteSort(sortBy string) string {
	switch sortBy {
	case "modified":
		return "modified"
	case "name":
		return "name"
	default:
		return "manual"
	}
}

func (p *navigationPanel) effectiveSort(sp *space.Space) string {
	if p.sort != "" {
		return p.sort
	}
	if sp == nil {
		return "manual"
	}
	return inheritedNoteSort(sp.SortBy)
}

// manualPathCompare orders two document paths identically to the sidebar's
// manual tree (vault.Tree + Space.Arrange), so warm-start cache rows match
// the loaded tree without rebuilding.
func manualPathCompare(order map[string][]string, aPath, bPath string) int {
	aParts := strings.Split(aPath, "/")
	bParts := strings.Split(bPath, "/")
	dir := ""
	for i := 0; i < len(aParts) && i < len(bParts); i++ {
		if aParts[i] == bParts[i] {
			if dir == "" {
				dir = aParts[i]
			} else {
				dir += "/" + aParts[i]
			}
			continue
		}
		aSeg, bSeg := aParts[i], bParts[i]
		if list := order[dir]; len(list) > 0 {
			ai := slices.Index(list, aSeg)
			bi := slices.Index(list, bSeg)
			if ai >= 0 || bi >= 0 {
				if ai < 0 {
					return 1
				}
				if bi < 0 {
					return -1
				}
				if ai != bi {
					return ai - bi
				}
			}
		}
		aDir := i < len(aParts)-1
		bDir := i < len(bParts)-1
		if aDir != bDir {
			if aDir {
				return -1
			}
			return 1
		}
		if c := model.CompareNaturalText(aSeg, bSeg); c != 0 {
			return c
		}
		return strings.Compare(aSeg, bSeg)
	}
	return len(aParts) - len(bParts)
}

func compareNoteTitles(aPath, bPath string) int {
	aTitle := strings.ToLower(vault.Title(path.Base(aPath)))
	bTitle := strings.ToLower(vault.Title(path.Base(bPath)))
	if c := model.CompareNaturalText(aTitle, bTitle); c != 0 {
		return c
	}
	return strings.Compare(strings.ToLower(aPath), strings.ToLower(bPath))
}

// refresh lists the space's notes again when what they are listed by
// changed. The live index changes with the text of open documents only when
// that text changes (App.liveIndex), and such a change waits for typing to
// pause; a change of the space, filters, order, pins or files refreshes at
// once. Either way the rows shown stay until the new ones come, so the list
// never empties, shows a spinner or jumps while it refreshes.
func (p *navigationPanel) refresh(c *ui.Context) {
	sp := p.host.navigationSpace()
	if sp == nil {
		return
	}
	// The registry owns the selection across launches, space switches and
	// folder renames. Never infer it from whichever document is open.
	p.folder = sp.NoteListFolder
	if p.spaceID != sp.ID {
		p.sort = ""
	}
	order := p.effectiveSort(sp)
	treeVer := p.host.navigationTreeVersion()
	treeReady := p.host.navigationTreeReady()
	ix := p.host.liveIndex()
	key := fmt.Sprintf("%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%v\x00%d:%t", sp.ID, p.query, p.folder, p.tag, p.filter, order, sp.Pins, treeVer, treeReady)
	if p.busy || p.index == ix && p.key == key {
		return
	}
	if p.key == key && p.loaded {
		if p.pending != ix {
			p.pending, p.pendingAt = ix, c.Now()
		}
		if wait := noteListContentDelay - c.Now().Sub(p.pendingAt); wait > 0 {
			c.After(wait)
			return
		}
	}
	p.pending = nil
	if p.spaceID != sp.ID {
		p.tag = ""
		p.picked = nil
		p.spaceID = sp.ID
		p.all, p.items = nil, nil
		p.loaded = false
		key = fmt.Sprintf("%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%v\x00%d:%t", sp.ID, p.query, p.folder, p.tag, p.filter, order, sp.Pins, treeVer, treeReady)
	}
	// Without a cache, the restored document and bare tree rows are partial.
	// A cached index can supply the complete list before file verification.
	if !p.loaded && p.host.navigationLoading() {
		return
	}
	p.index, p.key, p.busy = ix, key, true
	query, folder, tag, filter := strings.ToLower(strings.TrimSpace(p.query)), p.folder, p.tag, p.filter
	spaceID := sp.ID
	spaceCopy := *sp
	spaceCopy.ExternalFiles = maps.Clone(sp.ExternalFiles)
	manualOrder := make(map[string][]string, len(sp.Order))
	for dir, names := range sp.Order {
		manualOrder[dir] = slices.Clone(names)
	}
	pinned := slices.Clone(sp.Pins)
	var nodes []vault.Node
	for _, node := range p.host.navigationNodes() {
		nodes = append(nodes, *node)
	}
	work := func() func() {
		nodeByPath := make(map[string]vault.Node, len(nodes))
		for _, node := range nodes {
			nodeByPath[node.Path] = node
		}
		raw := ix.Summaries(spaceID)
		all := make([]search.Summary, 0, max(len(raw), len(nodes)))
		byPath := make(map[string]bool, max(len(raw), len(nodes)))
		for _, item := range raw {
			if node, ok := nodeByPath[item.Path]; ok {
				if !node.Modified.IsZero() {
					item.Modified = node.Modified
				}
			} else if treeReady {
				continue
			}
			all = append(all, item)
			byPath[item.Path] = true
		}
		for _, node := range nodes {
			if !byPath[node.Path] {
				all = append(all, search.Summary{Space: spaceID, Path: node.Path, Modified: node.Modified})
			}
		}
		candidates := all
		if query != "" {
			browsed := ix.Browse(spaceID, query)
			candidates = make([]search.Summary, 0, len(browsed))
			for _, item := range browsed {
				if node, ok := nodeByPath[item.Path]; ok {
					if !node.Modified.IsZero() {
						item.Modified = node.Modified
					}
				} else if treeReady {
					continue
				}
				candidates = append(candidates, item)
			}
		}
		pinIndex := make(map[string]int, len(pinned))
		for i, p := range pinned {
			pinIndex[p] = i
		}
		needCreated := order == "created" || order == "created-oldest"
		var resolvedDirs map[string]string
		if needCreated && !spaceCopy.IsExternal() {
			resolvedDirs = map[string]string{}
		}
		items := make([]search.Summary, 0, len(candidates))
		for _, item := range candidates {
			if folder == "." {
				if dir := path.Dir(item.Path); dir != "." && dir != "" {
					continue
				}
			} else if folder != "" && !withinSearchFolder(item.Path, folder) {
				continue
			}
			if tag != "" && !slices.ContainsFunc(item.Tags, func(v string) bool { return strings.EqualFold(v, tag) }) {
				continue
			}
			_, isPinned := pinIndex[item.Path]
			if filter == "tagged" && len(item.Tags) == 0 || filter == "untagged" && len(item.Tags) > 0 || filter == "pinned" && !isPinned {
				continue
			}
			if needCreated {
				if info, ok := statSpaceFile(&spaceCopy, item.Path, resolvedDirs); ok {
					item.Created = fsutil.CreatedTime(info)
				}
			}
			items = append(items, item)
		}
		slices.SortStableFunc(items, func(a, b search.Summary) int {
			ai, ap := pinIndex[a.Path]
			bi, bp := pinIndex[b.Path]
			if ap != bp {
				if ap {
					return -1
				}
				return 1
			}
			if ap && bp && order == "manual" {
				return ai - bi
			}
			switch order {
			case "manual":
				return manualPathCompare(manualOrder, a.Path, b.Path)
			case "created", "created-oldest":
				if a.Created.IsZero() != b.Created.IsZero() {
					if a.Created.IsZero() {
						return 1
					}
					return -1
				}
				var c int
				if order == "created-oldest" {
					c = a.Created.Compare(b.Created)
				} else {
					c = b.Created.Compare(a.Created)
				}
				if c != 0 {
					return c
				}
				return compareNoteTitles(a.Path, b.Path)
			case "name":
				return compareNoteTitles(a.Path, b.Path)
			case "name-desc":
				return compareNoteTitles(b.Path, a.Path)
			}
			if c := compareModifiedFiles(a.Path, a.Modified, b.Path, b.Modified, order == "oldest"); c != 0 {
				return c
			}
			return compareNoteTitles(a.Path, b.Path)
		})
		return func() {
			p.busy = false
			if current := p.host.navigationSpace(); current != nil && current.ID == spaceID && slices.Equal(current.Pins, pinned) {
				p.revealNewPin(items, pinIndex)
				p.pinIndex = pinIndex
				// Verification of unchanged files must retain the displayed data,
				// including its row identities and scroll state.
				same := func(a, b search.Summary) bool {
					return a.Space == b.Space && a.Path == b.Path && a.Snippet == b.Snippet &&
						a.Modified.Equal(b.Modified) && a.Created.Equal(b.Created) && slices.Equal(a.Tags, b.Tags)
				}
				if !slices.EqualFunc(p.all, all, same) {
					p.all = all
				}
				if !slices.EqualFunc(p.items, items, same) {
					p.items = items
				}
				p.loaded = true
			}
		}
	}
	// The default list uses only in-memory previews and dates. Build it in
	// this frame so a warm start or space switch never flashes a loading row.
	if !p.loaded && query == "" && order != "created" && order != "created-oldest" {
		work()()
	} else {
		p.host.backgroundResult(work)
	}
}

func (p *navigationPanel) tools(c *ui.Context) {
	t := c.Theme()
	ui.Row(c.Key("navigation-tools")).MinWidth(0).PaddingX(20).Gap(4).AlignItems(ui.Center).Children(func() {
		tab := func(key, text, label string, active bool, onClick func()) {
			b := ui.ButtonBase(c.Key(key)).Height(28).Padding(0, 8).Radius(controlRadius).Shrink(0).
				AlignItems(ui.Center).Justify(ui.Center).Focusable().Cursor(ui.CursorPointer).Label(label)
			ink := t.TextMuted
			if active {
				b.Background(navigationFill(t))
				ink = t.Accent
			} else if b.Pressed() {
				b.Background(t.SurfacePressed)
				ink = t.Text
			} else if b.Hovered() || b.FocusVisible() {
				b.Background(hoverFill(t))
				ink = t.Text
			}
			b.Children(func() { ui.Text(c, text).FontSize(12.5).FontWeight(500).TextColor(ink).SingleLine() })
			if b.Clicked() {
				onClick()
			}
		}
		tab("notes", i18n.T("笔记"), i18n.T("笔记列表"), !p.three && p.listMode && !p.tagsMode, func() {
			p.listMode = !p.listMode
			p.tagsMode = false
		})
		tab("tags", i18n.T("标签"), i18n.T("标签"), p.tagsMode && (!p.three || p.listMode), func() {
			p.tagsMode = !p.tagsMode
			p.listMode = true
		})
		ui.Spacer(c).MinWidth(0)
		// Let the menu label yield space before the fixed expand button reaches the edge.
		p.workflowsMenu(c).MinWidth(0).Shrink(1)
		if p.roomForThree && p.host.preferences().NoteListHidden {
			if iconButton(c, "expand-note-list", p.toggleIcon(true), i18n.T("展开笔记列表"), i18n.T("展开笔记列表"), false).Shrink(0).Clicked() {
				p.expandColumn()
			}
		}
	})
}

func (p *navigationPanel) newStickyButton(c *ui.Context, sp *space.Space, size float32) {
	if sp == nil || sp.IsExternal() {
		return
	}
	label := i18n.T("新建便签")
	if iconButton(c, "new-sticky", iconStickyPlus, label, p.host.withKey(label, "new-sticky"), false).
		Size(size, size).Shrink(0).Clicked() {
		p.host.navigationAction("new-sticky")
	}
}

func (p *navigationPanel) rail(c *ui.Context) {
	bar := p.host.navigationTitleBar(c)
	_, height := c.Size()
	button, gap := float32(32), float32(4)
	if height < 460 {
		button, gap = 24, 0
	} else if height < 560 {
		// Leave room for a space and the add button in a short window.
		button, gap = 28, 0
	}
	ui.Column(c.Key("navigation-rail")).Width(navigationRailWidth).Grow(1).MinHeight(0).Padding(max(mainBarHeight, bar.Height), 6, 8, 6).Gap(gap).AlignItems(ui.Center).Children(func() {
		for _, item := range []struct {
			id, label string
			icon      *ui.SVG
		}{{"expand", "展开导航栏", iconSidebar}, {"new", "新建文档", iconPlus}, {"notes", "笔记列表", iconFile}, {"tags", "标签", iconStar}, {"tasks", "全部任务", iconCheck}, {"assets", "附件素材库", iconLink}, {"templates", "模板", iconFile}} {
			tip := i18n.T(item.label)
			switch item.id {
			case "expand":
				tip = p.host.withKey(tip, "sidebar")
				item.icon = iconPanelRightOpen
				if p.host.preferences().SidebarLeft {
					item.icon = iconPanelLeftOpen
				}
			case "new":
				tip = p.host.withKey(tip, "new-doc")
			}
			if item.id == "templates" {
				chrome.Menu(c, iconButton(c, item.id, item.icon, i18n.T(item.label), i18n.T(item.label), false).Size(button, button), p.host.navigationTemplateMenu)
				continue
			}
			if iconButton(c, item.id, item.icon, i18n.T(item.label), tip, false).Size(button, button).Clicked() {
				if item.id == "notes" || item.id == "tags" {
					p.listMode = true
					p.tagsMode = item.id == "tags"
				}
				p.host.navigationAction(item.id)
			}
			if item.id == "expand" {
				p.host.sidebarPositionButton(c)
			}
			if item.id == "new" {
				p.newStickyButton(c, p.host.navigationSpace(), button)
			}
		}
		ui.Spacer(c).MinHeight(4)
		p.host.navigationSpaceRail(c)
		if iconButton(c, "trash", iconTrash, i18n.T("最近删除"), p.host.withKey(i18n.T("最近删除"), "trash"), false).Size(button, button).Clicked() {
			p.host.navigationAction("trash")
		}
		if iconButton(c, "settings", settingsIcons["settings"], i18n.T("设置"), p.host.withKey(i18n.T("设置"), "settings"), false).Size(button, button).Clicked() {
			p.host.navigationAction("settings")
		}
	})
}

// MyGo normally follows the old top row through a reorder. A new pin
// can land just above it, even with the list scrolled to zero.
func (p *navigationPanel) revealNewPin(items []search.Summary, pins map[string]int) {
	if !p.loaded || p.reveal != "" {
		return
	}
	for i, item := range items {
		if _, pinned := pins[item.Path]; !pinned {
			return // Pinned notes are sorted first.
		}
		if _, wasPinned := p.pinIndex[item.Path]; !wasPinned {
			p.list.ScrollIntoView(i)
			p.focusIndex = i
			return
		}
	}
}

// locate scrolls the list to rel once it is listed, clearing the list's
// filters if they hide it (searchState.locateResult).
func (p *navigationPanel) locate(rel string) {
	p.reveal = rel
	p.tagsMode = false
}

// revealPending scrolls to the note to locate when the rows are current: in
// view, before the list is built, as ListState.ScrollTo asks.
func (p *navigationPanel) revealPending() {
	if p.reveal == "" || p.busy || !p.loaded {
		return
	}
	if i := slices.IndexFunc(p.items, func(s search.Summary) bool { return s.Path == p.reveal }); i >= 0 {
		p.list.ScrollTo(i, ui.Center)
		p.focusIndex = i
		p.reveal = ""
		return
	}
	if slices.ContainsFunc(p.all, func(s search.Summary) bool { return s.Path == p.reveal }) && (p.query != "" || p.folder != "" || p.tag != "" || p.filter != "") {
		// The filters hide it: list everything, and locate it then.
		p.query, p.tag, p.filter = "", "", ""
		p.selectFolder("")
		return
	}
	p.reveal = ""
}

func (p *navigationPanel) view(c *ui.Context) {
	p.refresh(c)
	p.revealPending()
	t := c.Theme()
	// Keep horizontal padding inside the scroll containers so their overlay
	// scrollbars sit in the right margin rather than over row fills or text.
	ui.Column(c.Key("note-list")).Grow(1).MinHeight(0).Padding(0, 0, 12, 0).Gap(8).Children(func() {
		ui.Column(c.Key("note-list-head")).PaddingX(16).Gap(8).Children(func() {
			ui.Row(c).Height(max(mainBarHeight, p.host.navigationTitleBar(c).Height)).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, i18n.T("笔记列表")).FontSize(13).FontWeight(600).Grow(1).MinWidth(0).SingleLine()
				ui.Text(c, fmt.Sprint(len(p.items))).FontSize(12).FontWeight(500).TextColor(t.TextMuted).Shrink(0)
				ui.Row(c).Gap(0).AlignItems(ui.Center).Shrink(0).Children(func() {
					chrome.Menu(c, iconButton(c, "options", iconEllipsis, i18n.T("列表选项"), i18n.T("列表选项"), false).Role(ui.RoleMenuButton).Shrink(0), func(m *ui.Menu) {
						m.Submenu(i18n.T("排序方式"), func(sub *ui.Menu) {
							sp := p.host.navigationSpace()
							current := p.effectiveSort(sp)
							inherited := ""
							if sp != nil {
								inherited = inheritedNoteSort(sp.SortBy)
							}
							for _, v := range []struct{ id, label string }{{"manual", "手动排序"}, {"modified", "最近修改"}, {"oldest", "最早修改"}, {"created", "最近创建"}, {"created-oldest", "最早创建"}, {"name", "标题 A–Z"}, {"name-desc", "标题 Z–A"}} {
								if sub.Item(i18n.T(v.label)).Checked(current == v.id).Chosen() {
									if v.id == inherited {
										p.sort = ""
									} else {
										p.sort = v.id
									}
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
					if p.three {
						if iconButton(c, "collapse-note-list", p.toggleIcon(false), i18n.T("收起笔记列表"), i18n.T("收起笔记列表"), false).Shrink(0).Clicked() {
							p.collapseColumn()
						}
					}
				})
			})
			ui.Row(c.Key("note-list-search-row")).Gap(4).AlignItems(ui.Center).Children(func() {
				chrome.TextInput(c.Key("search"), &p.query).Placeholder(i18n.T("搜索当前列表")).Label(i18n.T("搜索当前列表")).Grow(1).MinWidth(0)
				if p.query != "" {
					if iconButton(c, "clear-search", iconX, i18n.T("清除搜索"), i18n.T("清除搜索"), false).Size(28, 28).Shrink(0).Clicked() {
						p.query = ""
						if cur := p.host.navigationCurrent(); cur != "" {
							p.locate(cur)
						}
					}
				}
			})
			label := i18n.T("全部文件夹")
			if p.folder == "." {
				label = i18n.T("根目录")
			} else if p.folder != "" {
				label = p.folder
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				// The list's scope, not a note: a caption line with no fill, a muted
				// "文件夹" before the folder's name, its chevron right after the
				// name, and a hairline under it parting it from the rows.
				fb := ui.ButtonBase(c.Key("folder")).Height(30).Grow(1).MinWidth(0).Padding(0, 4).
					Gap(6).AlignItems(ui.Center).Focusable().Cursor(ui.CursorPointer).Label(label).
					BorderWidth(0, 0, 1, 0).BorderColor(listDivider(t))
				ink := t.TextMuted
				if p.folder != "" {
					ink = t.Text
				}
				if fb.Hovered() || fb.FocusVisible() {
					ink = t.Accent
				}
				fb.Children(func() {
					ui.Icon(c, iconFolder).FontSize(13).TextColor(t.TextMuted).Shrink(0)
					ui.Text(c, i18n.T("文件夹")).FontSize(11.5).TextColor(t.TextMuted).Shrink(0)
					// After the "文件夹" caption, all folders read as "全部".
					shown := label
					if p.folder == "" {
						shown = i18n.T("全部")
					}
					ui.Text(c, shown).FontSize(12.5).FontWeight(600).TextColor(ink).SingleLine().Shrink(1).MinWidth(0)
					ui.Icon(c, iconChevronDown).FontSize(11).TextColor(ink).Shrink(0)
					ui.Spacer(c)
				})
				chrome.Menu(c, fb, func(m *ui.Menu) {
					if m.Item(i18n.T("全部文件夹")).Checked(p.folder == "").Chosen() {
						p.selectFolder("")
					}
					if m.Item(i18n.T("根目录")).Checked(p.folder == ".").Chosen() {
						p.selectFolder(".")
					}
					folders := map[string]bool{}
					for _, item := range p.all {
						for dir := path.Dir(item.Path); dir != "." && dir != ""; dir = path.Dir(dir) {
							folders[dir] = true
						}
					}
					for _, dir := range p.host.navigationFolders() {
						if dir != "" && dir != "." {
							folders[dir] = true
						}
					}
					var paths []string
					for dir := range folders {
						paths = append(paths, dir)
					}
					slices.Sort(paths)
					if len(paths) > 0 {
						m.Separator()
					}
					for _, dir := range paths {
						if m.Item(dir).Checked(p.folder == dir).Chosen() {
							p.selectFolder(dir)
						}
					}
				})
				if (p.tag != "" || p.filter != "" || p.query != "") && (len(p.items) > 0 || !p.loaded) {
					if quietTextButton(c, "clear", i18n.T("清除筛选")).Clicked() {
						p.query, p.tag, p.filter = "", "", ""
						if cur := p.host.navigationCurrent(); cur != "" {
							p.locate(cur)
						}
					}
				}
			})
			if p.tag != "" || p.filter != "" {
				ui.Row(c.Key("active-filters")).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
					chip := func(key, text string, onClear func()) {
						b := ui.ButtonBase(c.Key(key)).Height(24).Padding(0, 8).Radius(controlRadius).Gap(4).
							AlignItems(ui.Center).Focusable().Cursor(ui.CursorPointer).Background(navigationFill(t)).
							Label(i18n.T("清除筛选") + " " + text).Tooltip(i18n.T("清除筛选"))
						if b.Hovered() || b.FocusVisible() {
							b.Background(t.Accent.Alpha(0.18))
						}
						b.Children(func() {
							ui.Text(c, text).FontSize(12).FontWeight(500).TextColor(t.Accent).SingleLine()
							ui.Icon(c, iconX).FontSize(11).TextColor(t.Accent).Shrink(0)
						})
						if b.Clicked() {
							onClear()
							if cur := p.host.navigationCurrent(); cur != "" {
								p.locate(cur)
							}
						}
					}
					if p.tag != "" {
						chip("chip-tag", "#"+p.tag, func() { p.tag = "" })
					}
					if p.filter != "" {
						filterLabel := map[string]string{
							"pinned":   i18n.T("置顶"),
							"tagged":   i18n.T("有标签"),
							"untagged": i18n.T("无标签"),
						}[p.filter]
						if filterLabel != "" {
							chip("chip-filter", filterLabel, func() { p.filter = "" })
						}
					}
				})
			}
		})
		if p.tagsMode {
			p.tags(c)
			return
		}
		if len(p.picked) > 0 {
			p.selection(c)
		}
		if !p.loaded {
			ui.Row(c).Padding(12, 0).Center().Children(func() {
				ui.Spinner(c).Size(20, 20).TextColor(t.Accent)
			})
		}
		if len(p.items) == 0 && p.loaded {
			hasFilter := p.query != "" || p.tag != "" || p.filter != ""
			sp := p.host.navigationSpace()
			canCreate := sp != nil && !sp.IsExternal()
			ui.Column(c.Key("note-list-empty")).Padding(24, 28).Gap(12).AlignItems(ui.Center).Children(func() {
				switch {
				case hasFilter:
					ui.Text(c, i18n.T("没有符合搜索的项目")).FontSize(13).TextColor(t.TextMuted).TextAlign(ui.Center)
					if chrome.Button(c.Key("empty-clear-filter"), i18n.T("清除筛选")).Clicked() {
						p.query, p.tag, p.filter = "", "", ""
						if cur := p.host.navigationCurrent(); cur != "" {
							p.locate(cur)
						}
					}
				case p.folder != "":
					ui.Text(c, i18n.T("当前文件夹暂无笔记")).FontSize(13).TextColor(t.TextMuted).TextAlign(ui.Center)
					ui.Row(c).Gap(8).Wrap().Justify(ui.Center).Children(func() {
						if canCreate {
							if chrome.PrimaryButton(c.Key("empty-folder-new"), i18n.T("新建文档")).Clicked() {
								p.host.navigationNewDoc(p.folder)
							}
						}
						if chrome.Button(c.Key("empty-folder-all"), i18n.T("查看全部文件夹")).Clicked() {
							p.selectFolder("")
						}
					})
				default:
					ui.Text(c, i18n.T("此空间暂无笔记")).FontSize(13).TextColor(t.TextMuted).TextAlign(ui.Center)
					if canCreate {
						if chrome.PrimaryButton(c.Key("empty-space-new"), i18n.T("新建文档")).Clicked() {
							p.host.navigationNewDoc("")
						}
					}
				}
			})
		}
		// Separate hover and selection fills without shrinking the row hit areas.
		// Rows are parted by 8 of room with a faint hairline in its middle,
		// which steps aside beside a filled row so the fill alone shows.
		list := ui.List(c.Key("items"), &p.list, len(p.items)).Grow(1).MinHeight(0).Padding(0, 16).ItemKey(func(i int) any { return p.items[i].Path })
		filledRow := -1
		list.Rows(func(row ui.ListRow) {
			item := p.items[row.Index]
			title := sidebarFileTitle(item.Path, vault.Title(item.Path), false)
			selected := p.host.navigationCurrent() == item.Path || p.picked[item.Path]
			sp := p.host.navigationSpace()
			pinned := sp != nil && sp.IsPinned(item.Path)
			// Leave more room around the line separating pinned and ordinary notes.
			afterPins := row.Index > 0 && !pinned && sp != nil && sp.IsPinned(p.items[row.Index-1].Path)
			if afterPins {
				ui.Box(c.Key("pinned-divider")).Height(1).Margin(14, 4, 14, 4).Background(pinnedDivider(t))
			}
			ui.Column(c.Key("row-group")).Children(func() {
				var divider ui.Element
				if row.Index > 0 && !afterPins {
					divider = ui.Box(c.Key("divider")).Height(1).Margin(4, 12, 3, 12)
				}
				// The row above is filled when picked, or when hovered as it was
				// built just before; the line shows once this row is built.
				above := row.Index > 0 && (filledRow == row.Index-1 || p.host.navigationCurrent() == p.items[row.Index-1].Path || p.picked[p.items[row.Index-1].Path])
				filled := selected
				defer func() {
					if divider != (ui.Element{}) && !above && !filled {
						divider.Background(listDivider(t))
					}
					if filled {
						filledRow = row.Index
					}
				}()
				compact := p.host.preferences().NoteListCompact
				height := float32(88)
				if compact {
					height = 36
				}
				renaming := p.host.navigationRenaming(item.Path)
				renderContent := func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							if renaming {
								p.host.navigationRenameField(c)
							} else {
								size, weight := float32(13.5), 500
								if compact {
									size = 13
								}
								if selected {
									weight = 600
								}
								ui.Text(c, title).FontSize(size).FontWeight(weight).TextColor(t.Text).SingleLine().Grow(1).MinWidth(0)
							}
							// Use the live pin state so the marker follows pin/unpin immediately.
							if !renaming {
								if pinned {
									ui.Icon(c.Key("pinned"), iconPin).FontSize(14).TextColor(t.TextMuted).Shrink(0).Label(i18n.T("置顶")).Tooltip(i18n.T("置顶"))
								}
								date := item.Modified
								if order := p.effectiveSort(p.host.navigationSpace()); order == "created" || order == "created-oldest" {
									date = item.Created
								}
								if !date.IsZero() {
									ui.Text(c, date.Format(time.DateOnly)).FontSize(11.5).TextColor(t.TextMuted).SingleLine().Shrink(0).Tooltip(date.Format(time.DateTime))
								}
							}
						})
						if !compact {
							if item.Snippet != "" {
								ui.Text(c, item.Snippet).FontSize(12).TextColor(t.TextMuted).SingleLine()
							}
							if len(item.Tags) > 0 {
								ui.Text(c, strings.Join(item.Tags, " · ")).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
							}
						}
					})
				}
				if renaming {
					filled = true
					ui.Row(c.Key(item.Path)).Height(height).Padding(8, 12).AlignItems(ui.Center).Radius(panelRadius).Background(t.Accent.Alpha(.10)).Children(renderContent)
					return
				}
				button := ui.ButtonBase(c.Key(item.Path)).Height(height).Padding(8, 12).Justify(ui.Start).Radius(panelRadius).Label(i18n.T("打开笔记 ") + title).Focusable().Cursor(ui.CursorPointer)
				if sp := p.host.navigationSpace(); sp != nil {
					button.Drag(dragged{sp.ID, item.Path})
					if button.Dragging() {
						if len(p.picked) > 0 && !p.picked[item.Path] {
							p.picked = nil
						}
						p.host.navigationTrackDrag(c, sp, item.Path, title, button.Bounds())
						button.Opacity(0.45)
					}
				}
				if selected {
					button.Background(navigationFill(t))
				} else if button.Hovered() {
					button.Background(t.SurfaceHover)
					filled = true
				}
				button.Children(renderContent)
				chrome.ContextMenu(c, button, func(m *ui.Menu) {
					p.host.noteSidebarMenuOpen()
					p.host.navigationMenu(m, item.Path)
				})
				if button.Clicked() {
					p.focusIndex = row.Index
					mods := button.ClickModifiers()
					if mods&(ui.Cmd|ui.Ctrl|ui.Shift) != 0 {
						if len(p.picked) == 0 {
							if cur := p.host.navigationCurrent(); cur != "" {
								for idx, it := range p.items {
									if it.Path == cur {
										p.picked = map[string]bool{cur: true}
										if p.anchor < 0 || p.anchor >= len(p.items) {
											p.anchor = idx
										}
										break
									}
								}
							}
						}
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
						p.anchor = row.Index
						p.host.navigationOpen(item.Path)
					}
				}
			})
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
			if p.list.Shortcut(c, 0, ui.KeyHome) {
				p.focusIndex = 0
				moved = true
			}
			if p.list.Shortcut(c, 0, ui.KeyEnd) {
				p.focusIndex = len(p.items) - 1
				moved = true
			}
			p.focusIndex = min(len(p.items)-1, max(0, p.focusIndex))
			if moved {
				p.list.ScrollIntoView(p.focusIndex)
				p.host.navigationOpen(p.items[p.focusIndex].Path)
			}
			if p.list.Shortcut(c, 0, ui.KeyEnter) {
				p.host.navigationOpen(p.items[p.focusIndex].Path)
				p.host.navigationFocusDocument()
			}
			if p.list.Shortcut(c, 0, ui.KeyF2) {
				p.host.navigationStartRename(p.items[p.focusIndex].Path)
			}
			if p.list.Shortcut(c, ui.Cmd, ui.KeyBackspace) || p.list.Shortcut(c, 0, ui.KeyDelete) {
				var targets []string
				if len(p.picked) > 0 {
					for _, item := range p.items {
						if p.picked[item.Path] {
							targets = append(targets, item.Path)
						}
					}
					p.picked = nil
				} else {
					targets = []string{p.items[p.focusIndex].Path}
				}
				p.host.navigationTrash(targets)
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
	t := c.Theme()
	ui.Row(c).Margin(0, 16).Background(t.SurfaceHover).Radius(controlRadius).Padding(4, 12).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, fmt.Sprintf(i18n.T("已选择 %d 项"), len(p.picked))).FontSize(13).Grow(1).MinWidth(0)
		chrome.Menu(c, iconButton(c, "batch-actions", iconEllipsis, i18n.T("批量操作"), i18n.T("批量操作"), false).Size(28, 28).Role(ui.RoleMenuButton).Shrink(0), func(m *ui.Menu) {
			var paths []string
			for _, item := range p.items {
				if p.picked[item.Path] {
					paths = append(paths, item.Path)
				}
			}
			p.host.navigationBatch(m, paths)
		})
		if quietTextButton(c, "cancel-pick", i18n.T("取消选择")).Clicked() {
			p.picked = nil
		}
	})
}

func (p *navigationPanel) resizer(c *ui.Context) ui.Element {
	// The divider is a full-height boundary. Keep its hit area through the
	// title bar so hover feedback and the resize tooltip do not stop at y=52.
	h := ui.Box(c.Key("note-list-resizer")).Absolute().Top(0).Bottom(0).Width(8).Focusable().Cursor(ui.CursorResizeEW).Role(ui.RoleSplitter).Label(i18n.T("调整笔记列表宽度"))
	onLeft := p.host.sidebarOnLeft()
	if onLeft {
		h.Right(0)
	} else {
		h.Left(0)
	}
	set := func(w float32) {
		p.width = min(p.maximumWidth, max(noteListMinWidth, w))
		p.host.preferences().NoteListWidth = p.width
	}
	dx, held := h.DividerDrag(false)
	if held {
		if !p.dragging {
			p.dragging = true
			p.dragWidth = p.width
			p.dragStartWidth = p.host.preferences().NoteListWidth
		}
		if !onLeft {
			dx = -dx
		}
		p.dragWidth += dx
		if p.dragWidth < noteListCollapseThreshold {
			p.host.preferences().NoteListWidth = p.dragStartWidth
			p.collapseColumn()
			return h
		}
		set(p.dragWidth)
	} else if p.dragging {
		p.dragging = false
		p.host.savePrefs()
	}
	if (h.DoubleClicked() || h.Shortcut(0, ui.KeyEnter)) && p.width != min(noteListWidth, p.maximumWidth) {
		set(noteListWidth)
		p.host.savePrefs()
		c.After(0)
	}
	if h.Shortcut(0, ui.KeyLeft) {
		set(p.width - 16)
		p.host.savePrefs()
	}
	if h.Shortcut(0, ui.KeyRight) {
		set(p.width + 16)
		p.host.savePrefs()
	}
	return h
}

func (p *navigationPanel) tags(c *ui.Context) {
	sp := p.host.navigationSpace()
	if sp == nil {
		return
	}
	t := c.Theme()
	tags := p.host.liveIndex().PropertyTagsIn(sp.ID)
	ui.Scroll(c.Key("tags")).Grow(1).MinHeight(0).Padding(0, 16).Gap(4).Children(func() {
		if len(tags) == 0 {
			ui.Column(c).Padding(24, 12).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconHash).FontSize(18).TextColor(t.TextMuted)
				ui.Text(c, i18n.T("空间内暂无标签")).FontSize(13).FontWeight(500).TextColor(t.Text)
				ui.Text(c, i18n.T("在文档属性中添加 tag 或 tags 后会显示在这里")).FontSize(12).TextColor(t.TextMuted).TextAlign(ui.Center)
			})
			return
		}
		for _, tag := range tags {
			row := ui.Row(c.Key(tag.Name)).Height(36).Padding(0, 4, 0, 12).Radius(controlRadius).Gap(8).AlignItems(ui.Center)
			active := strings.EqualFold(p.tag, tag.Name)
			if active {
				row.Background(t.Accent.Alpha(0.10))
			} else if row.Hovered() {
				row.Background(t.SurfaceHover)
			}
			row.Children(func() {
				pick := ui.ButtonBase(c.Key("select")).Grow(1).MinWidth(0).Height(36).Gap(8).AlignItems(ui.Center).
					Justify(ui.Start).Focusable().Cursor(ui.CursorPointer).Label(fmt.Sprintf("%s  %d", tag.Name, tag.Count))
				pick.Children(func() {
					ink := t.TextMuted
					if active {
						ink = t.Accent
					}
					ui.Icon(c, iconHash).FontSize(14).TextColor(ink).Shrink(0)
					ui.Text(c, tag.Name).FontSize(14).Grow(1).MinWidth(0).SingleLine()
					ui.Text(c, fmt.Sprint(tag.Count)).FontSize(12).FontWeight(500).TextColor(t.TextMuted).Shrink(0)
				})
				if pick.Clicked() {
					p.tag = tag.Name
					p.tagsMode = false
				}
				actions := ui.Row(c.Key("tag-actions")).Shrink(0)
				revealOnIntent(row, actions)
				actions.Children(func() {
					chrome.Menu(c, iconButton(c, "actions", iconEllipsis, i18n.T("标签操作"), i18n.T("标签操作"), false).Size(28, 28).Role(ui.RoleMenuButton).Shrink(0), func(m *ui.Menu) {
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
			})
		}
	})
}

func (p *navigationPanel) dialogs(c *ui.Context) {
	if !p.tagEditing {
		return
	}
	w, _ := c.Size()
	styledFloatingModal(c, "navigation-tag", &p.tagEditing, &p.tagPopup, func(drag func(string, func()), pin func(string)) {
		ui.Column(c).Width(min(400, max(240, w-88))).Gap(16).Children(func() {
			modalHeader(c, "tag-edit-head", iconHash, p.tagFrom, drag, pin, nil, func() { p.tagEditing = false })
			var nameInput ui.Element
			modalCard(c, "tag-edit-card").Children(func() {
				nameInput = chrome.TextInput(c.Key("name"), &p.tagTo).AutoFocus().Label(i18n.T("新的标签名"))
				ui.Text(c, i18n.T("留空移除属性标签，正文与笔记保留")).FontSize(13).TextColor(c.Theme().TextMuted)
			})
			applyTag := func() {
				if err := p.host.navigationChangeTag(p.tagFrom, strings.TrimSpace(p.tagTo)); err != nil {
					p.tagError = err.Error()
				} else {
					p.tagEditing = false
					p.index = nil
				}
			}
			if nameInput.Submitted() {
				applyTag()
				return
			}
			if p.tagError != "" {
				modalBanner(c, "tag-edit-err", p.tagError, "danger", nil)
			}
			ui.Row(c).Justify(ui.End).Gap(12).Children(func() {
				if chrome.Button(c, i18n.T("取消")).Clicked() {
					p.tagEditing = false
				}
				if chrome.PrimaryButton(c, i18n.T("应用")).Clicked() {
					applyTag()
				}
			})
		})
	})
}

// workflowsMenu is the menu of common entries, a drop button.
func (p *navigationPanel) workflowsMenu(c *ui.Context) ui.Element {
	return chrome.Menu(c, dropButton(c, "workflows", i18n.T("常用入口"), false, false), func(m *ui.Menu) {
		for _, item := range workflowActions {
			if m.Item(i18n.T(item.label)).Chosen() {
				p.host.navigationAction(item.id)
			}
		}
	})
}

// dropButton is a quiet button that opens a list: its text and a chevron
// toward where the list drops, up when up is set; open tints it.
func dropButton(c *ui.Context, key, text string, open, up bool) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Height(28).Padding(0, 8).Radius(controlRadius).
		Gap(4).AlignItems(ui.Center).Justify(ui.Center).Focusable().Cursor(ui.CursorPointer).Label(text).Role(ui.RoleMenuButton)
	tooltipIfTruncated(b, text)
	ink := t.TextMuted
	switch {
	case open:
		b.Background(navigationFill(t))
		ink = t.Accent
	case b.Hovered() || b.FocusVisible():
		b.Background(hoverFill(t))
		ink = t.Text
	}
	chevron := iconChevronDown
	if up {
		chevron = iconChevronUp
	}
	return b.Children(func() {
		ui.Text(c, text).FontSize(12.5).TextColor(ink).SingleLine().MinWidth(0)
		ui.Icon(c, chevron).FontSize(12).TextColor(ink).Shrink(0)
	})
}
