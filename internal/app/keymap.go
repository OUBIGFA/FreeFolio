package app

import (
	"fmt"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

// Keyboard shortcuts that can be rebound: every command here has an ID
// prefs.json keys its shortcut by, its default keys, and whether the
// editor takes it. A rebound command answers only to its new key.

type binding struct {
	id, label string
	defaults  []editor.Combo
	// editor commands are the editor's (editor.DefaultBindings).
	editor bool
}

func combo(mods ui.Modifiers, key ui.Key) editor.Combo { return editor.Combo{Mods: mods, Key: key} }

// ctrlCmd is Control+Command on macOS (where Cmd is Super) and Ctrl+Alt
// elsewhere (where Cmd is already Ctrl, so Ctrl|Cmd would collapse to Ctrl).
func ctrlCmd() ui.Modifiers {
	if ui.Cmd == ui.Super {
		return ui.Ctrl | ui.Cmd
	}
	return ui.Ctrl | ui.Alt
}

func zoomInDefaults() []editor.Combo {
	if ui.Cmd == ui.Super {
		return []editor.Combo{combo(ui.Cmd, ui.KeyEqual), combo(ui.Cmd|ui.Shift, ui.KeyEqual)}
	}
	return []editor.Combo{combo(ui.Cmd, ui.KeyEqual)}
}

// bindings are the commands that can be rebound, in the order the
// settings list them.
var bindings = []binding{
	{id: "palette", label: "命令栏", defaults: []editor.Combo{combo(ui.Cmd, ui.KeyK), combo(ui.Cmd, ui.KeyL), combo(ui.Cmd, ui.KeyP)}},
	{id: "new-doc", label: "新建文档", defaults: []editor.Combo{combo(ui.Cmd, ui.KeyN)}},
	{id: "new-board", label: "新建白板", defaults: []editor.Combo{combo(ui.Cmd|ui.Alt, ui.KeyB)}},
	{id: "new-sticky", label: "新建便签", defaults: []editor.Combo{combo(ui.Cmd|ui.Alt, ui.KeyN)}},
	{id: "sticky-shelf", label: "空间便签"},
	{id: "new-database", label: "新建数据库", defaults: []editor.Combo{combo(ui.Cmd|ui.Alt, ui.KeyG)}},
	{id: "new-folder", label: "新建文件夹", defaults: []editor.Combo{combo(ui.Cmd|ui.Shift, ui.KeyN)}},
	{id: "daily", label: "今日笔记", defaults: []editor.Combo{combo(ui.Cmd|ui.Alt, ui.KeyT)}},
	{id: "replace-all", label: "在所有文档中查找和替换", defaults: []editor.Combo{combo(ui.Cmd|ui.Shift, ui.KeyR)}},
	{id: "sidebar", label: "收起/展开侧边栏", defaults: []editor.Combo{combo(ui.Cmd, ui.KeyBackslash)}},
	{id: "focus", label: "专注模式", defaults: []editor.Combo{combo(ui.Cmd|ui.Shift, ui.KeyF)}},
	{id: "settings", label: "设置", defaults: []editor.Combo{combo(ui.Cmd, ui.KeyComma)}},
	{id: "source", label: "富文本 ⇄ Markdown 源码", defaults: []editor.Combo{combo(ui.Cmd|ui.Shift, ui.KeyM)}},
	{id: "back", label: "后退", defaults: []editor.Combo{combo(ui.Cmd, ui.KeyBracketLeft)}},
	{id: "forward", label: "前进", defaults: []editor.Combo{combo(ui.Cmd, ui.KeyBracketRight)}},
	{id: "reload", label: "从磁盘重新载入", defaults: []editor.Combo{combo(ui.Cmd, ui.KeyR)}},
	{id: "prev-space", label: "上一个空间", defaults: []editor.Combo{combo(ui.Cmd|ui.Alt, ui.KeyLeft)}},
	{id: "next-space", label: "下一个空间", defaults: []editor.Combo{combo(ui.Cmd|ui.Alt, ui.KeyRight)}},
	{id: "trash", label: "最近删除", defaults: []editor.Combo{combo(ui.Cmd|ui.Shift, ui.KeyL)}},
	{id: "reveal-file", label: "在文件管理器中显示文档"},
	{id: "file-mode", label: "切换文件浏览与空间", defaults: []editor.Combo{combo(ui.Cmd|ui.Shift, ui.KeyB)}},
	{id: "split-add", label: "添加分屏", defaults: []editor.Combo{combo(ui.Ctrl|ui.Shift, ui.KeyEqual)}},
	{id: "split-close", label: "关闭此分屏", defaults: []editor.Combo{combo(ui.Ctrl|ui.Shift, ui.KeyMinus)}},
	{id: "split-next", label: "下一个分屏", defaults: []editor.Combo{combo(ui.Ctrl|ui.Shift, ui.KeyTab)}},
	{id: "save", label: "立即保存", defaults: []editor.Combo{combo(ui.Cmd, ui.KeyS)}},
	{id: "mindmap", label: "思维导图", defaults: []editor.Combo{combo(ctrlCmd(), ui.KeyM)}},
	{id: "outline", label: "展开/收起目录", defaults: []editor.Combo{combo(ui.Cmd|ui.Shift, ui.KeyO)}},
	{id: "full-width", label: "切换全宽显示", defaults: []editor.Combo{combo(ui.Cmd|ui.Alt, ui.KeyP)}},
	{id: "zoom-in", label: "放大页面", defaults: zoomInDefaults()},
	{id: "zoom-out", label: "缩小页面", defaults: []editor.Combo{combo(ui.Cmd, ui.KeyMinus)}},
	{id: "zoom-reset", label: "重置页面缩放", defaults: []editor.Combo{combo(ui.Cmd, ui.Key0)}},
	{id: "bookmark", label: "添加/移除书签", defaults: []editor.Combo{combo(ui.Cmd, ui.KeyD)}},
	{id: "bookmarks", label: "书签列表", defaults: []editor.Combo{combo(ui.Cmd|ui.Shift, ui.KeyD)}},
	{id: "prev-bookmark", label: "上一个书签", defaults: []editor.Combo{combo(ctrlCmd(), ui.KeyUp)}},
	{id: "next-bookmark", label: "下一个书签", defaults: []editor.Combo{combo(ctrlCmd(), ui.KeyDown)}},
	{id: "ask", label: "问答", defaults: []editor.Combo{combo(ui.Cmd, ui.KeyJ)}},
	{id: "history", label: "版本历史", defaults: []editor.Combo{combo(ui.Cmd|ui.Alt, ui.KeyY)}},
	{id: "export-pdf", label: "导出 PDF", defaults: []editor.Combo{combo(ui.Cmd|ui.Shift, ui.KeyE)}},
	{id: "inline-color-1", label: "常用配色 1", editor: true},
	{id: "inline-color-2", label: "常用配色 2", editor: true},
	{id: "inline-color-3", label: "常用配色 3", editor: true},
	{id: "inline-color-4", label: "常用配色 4", editor: true},
	{id: "bold", label: "粗体", editor: true},
	{id: "italic", label: "斜体", editor: true},
	{id: "underline", label: "下划线", editor: true},
	{id: "strike", label: "删除线", editor: true},
	{id: "code", label: "行内代码", editor: true},
	{id: "clear-format", label: "清除样式", editor: true},
	{id: "find", label: "查找", editor: true},
	{id: "replace", label: "查找和替换", editor: true},
	{id: "newline", label: "在下方新建段落", editor: true},
}

func init() {
	for i, label := range []string{"正文", "一级标题", "二级标题", "三级标题", "四级标题", "五级标题", "六级标题"} {
		bindings = append(bindings, binding{id: fmt.Sprintf("heading-%d", i), label: label, editor: true})
	}
	bindings = append(bindings, binding{id: "copy-plain", label: "复制为纯文本", editor: true})
	defaults := editor.DefaultBindings()
	for i, b := range bindings {
		if b.editor {
			bindings[i].defaults = []editor.Combo{defaults[b.id]}
		}
	}
}

// fixedShortcuts are the keys that cannot be rebound, for the settings'
// list; AGENTS.md keeps them in its table too.
var fixedShortcuts = []struct{ keys, label string }{
	{"⌃1…⌃9 / ⌘1…⌘9", "切换到第 N 个空间"},
	{"⌃⇧1…⌃⇧4", "切换到第 N 个分屏"},
	{"⌘Z / ⇧⌘Z", "撤销 / 重做"},
	{"⌘W", "关闭文档或标签页"},
	{"⌘ 点击", "打开链接、[[双链]] 或 #标签"},
	{"[[", "链接到其他文档"},
	{"Esc / ⇧↑ / ⇧↓", "选择内容块（选中后 ⇧⌘↑ / ⇧⌘↓ 一起移动）"},
}

// unbound is how prefs.json writes a command with no key.
const unbound = "none"

func bindingOf(id string) (binding, bool) {
	for _, b := range bindings {
		if b.id == id {
			return b, true
		}
	}
	return binding{}, false
}

// combos are the keys of the command with the ID: its own when rebound,
// else its defaults.
func (a *App) combos(id string) []editor.Combo {
	if a.prefs != nil {
		if s, ok := a.prefs.Keys[id]; ok {
			if c, ok := editor.ParseCombo(s); ok {
				return []editor.Combo{c}
			}
			return nil // unbound
		}
	}
	b, _ := bindingOf(id)
	return b.defaults
}

// pressed reports whether a key of the command with the ID was pressed.
func (a *App) pressed(c *ui.Context, id string) bool {
	for _, k := range a.combos(id) {
		if c.Shortcut(k.Mods, k.Key) {
			return true
		}
	}
	return false
}

// keyLabel shows the keys of the command with the ID, "" when it has none.
func (a *App) keyLabel(id string) string {
	var parts []string
	for _, k := range a.combos(id) {
		parts = append(parts, k.Label())
	}
	return strings.Join(parts, " / ")
}

// withKey is a tooltip with the command's key after it.
func (a *App) withKey(tip, id string) string {
	if k := a.keyLabel(id); k != "" {
		return tip + " (" + strings.Split(k, " / ")[0] + ")"
	}
	return tip
}

// menuKey gives a menu item the command's first key.
func (a *App) menuKey(item *ui.MenuItem, id string) *ui.MenuItem {
	if ks := a.combos(id); len(ks) > 0 {
		item.Shortcut(ks[0].Mods, ks[0].Key)
	}
	return item
}

func (a *App) ensureKeyCache() {
	n := 0
	if a.prefs != nil {
		n = len(a.prefs.Keys)
	}
	if a.keysCacheValid && a.keysCachePrefs == a.prefs && a.keysCacheGen == a.keyGen && a.keysCacheLen == n {
		return
	}
	var eb map[string]editor.Combo
	if a.prefs != nil && len(a.prefs.Keys) > 0 {
		eb = map[string]editor.Combo{}
		for _, b := range bindings {
			if !b.editor {
				continue
			}
			if _, ok := a.prefs.Keys[b.id]; ok {
				ks := a.combos(b.id)
				if len(ks) == 0 {
					eb[b.id] = editor.Combo{} // matches no key
					continue
				}
				eb[b.id] = ks[0]
			}
		}
	}
	var res []editor.Combo
	for _, id := range bookmarkKeys {
		res = append(res, a.combos(id)...)
	}
	res = append(res, a.combos("ask")...)
	res = append(res, a.combos("mindmap")...)
	a.cachedEditorBindings = eb
	a.cachedReserved = res
	a.cachedBookmarkKey = a.bookmarks.shortKey("bookmark")
	a.keysCachePrefs = a.prefs
	a.keysCacheGen = a.keyGen
	a.keysCacheLen = n
	a.keysCacheValid = true
}

// editorBindings are the editor's commands rebound by the user.
func (a *App) editorBindings() map[string]editor.Combo {
	a.ensureKeyCache()
	return a.cachedEditorBindings
}

func (a *App) cachedBookmarkShortKey() string {
	a.ensureKeyCache()
	return a.cachedBookmarkKey
}

// rebind gives the command with the ID the key, or none, after checking no
// other command has it; it reports whether it did.
func (a *App) rebind(id string, k *editor.Combo) bool {
	if a.prefs == nil {
		return false
	}
	if k != nil {
		if !k.Valid() {
			a.notify("快捷键需要包含 ⌘、⌃ 或 ⌥（功能键除外）")
			return false
		}
		for _, b := range bindings {
			if b.id == id {
				continue
			}
			for _, other := range a.combos(b.id) {
				if other == *k {
					a.notify("%s 已被「%s」使用", k.Label(), i18n.T(b.label))
					return false
				}
			}
		}
		for _, f := range reservedCombos() {
			if f == *k {
				a.notify("%s 是固定的快捷键，不能使用", k.Label())
				return false
			}
		}
	}
	if a.prefs.Keys == nil {
		a.prefs.Keys = map[string]string{}
	}
	switch b, _ := bindingOf(id); {
	case k == nil:
		a.prefs.Keys[id] = unbound
	case len(b.defaults) == 1 && b.defaults[0] == *k:
		delete(a.prefs.Keys, id)
	default:
		a.prefs.Keys[id] = k.String()
	}
	a.keyGen++
	a.savePrefs()
	return true
}

// resetKeys gives every command, or the one with the ID, its default keys.
func (a *App) resetKeys(id string) {
	if a.prefs == nil {
		return
	}
	if id == "" {
		a.prefs.Keys = nil
	} else {
		delete(a.prefs.Keys, id)
	}
	a.keyGen++
	a.savePrefs()
}

// reservedCombos are the fixed keys a command cannot take.
func reservedCombos() []editor.Combo {
	out := []editor.Combo{combo(ui.Cmd, ui.KeyZ), combo(ui.Cmd|ui.Shift, ui.KeyZ), combo(ui.Cmd, ui.KeyC),
		combo(ui.Cmd, ui.KeyV), combo(ui.Cmd, ui.KeyX), combo(ui.Cmd, ui.KeyA), combo(ui.Cmd, ui.KeyQ), combo(ui.Cmd, ui.KeyW)}
	for _, k := range []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9} {
		out = append(out, combo(ui.Cmd, k), combo(ui.Ctrl, k))
	}

	for _, k := range []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4} {
		out = append(out, combo(ui.Ctrl|ui.Shift, k))
	}
	// macOS keeps ⌘M (Minimize) and ⌥⌘M (Minimize All) for its windows
	// (upstream 14e92c1).
	if ui.Cmd == ui.Super {
		out = append(out, combo(ui.Cmd, ui.KeyM), combo(ui.Cmd|ui.Alt, ui.KeyM))
	}
	return out
}

// settingsShortcuts lists the shortcuts; a click on one records a new key
// for it.
func (a *App) settingsShortcuts(c *ui.Context) {
	t := c.Theme()
	hasCustom := a.prefs != nil && len(a.prefs.Keys) > 0
	if !hasCustom {
		a.shortcutCustomOnly = false
	}
	ui.Row(c).AlignItems(ui.Center).Gap(20).Children(func() {
		ui.Column(c).Grow(1).Children(func() {
			settingsHeading(c, i18n.T("快捷键"))
		})
		if chrome.Button(c.Key("keys-reset-all"), i18n.T("全部恢复默认")).Disabled(!hasCustom).Clicked() {
			a.resetKeys("")
			a.recording = ""
		}
	})
	ui.Row(c.Key("shortcut-filter-row")).Margin(0, 0, 4, 0).Gap(12).AlignItems(ui.Center).Children(func() {
		chrome.TextInput(c.Key("shortcut-filter"), &a.shortcutQuery).Placeholder(i18n.T("筛选快捷键")).Label(i18n.T("筛选快捷键")).Grow(1).MinWidth(0)
		if a.shortcutQuery != "" {
			if iconButton(c, "shortcut-filter-clear", iconX, i18n.T("清除搜索"), i18n.T("清除搜索"), false).Size(28, 28).Shrink(0).Clicked() {
				a.shortcutQuery = ""
			}
		}
		if hasCustom {
			chrome.InlineSwitch(c.Key("shortcut-custom-only"), &a.shortcutCustomOnly, i18n.T("仅显示已修改"))
		}
	})
	q := strings.ToLower(strings.TrimSpace(a.shortcutQuery))
	matchesQuery := func(parts ...string) bool {
		if q == "" {
			return true
		}
		for _, part := range parts {
			if strings.Contains(strings.ToLower(part), q) {
				return true
			}
		}
		return false
	}
	var shownBindings []binding
	for _, b := range bindings {
		_, custom := a.prefs.Keys[b.id]
		if a.shortcutCustomOnly && !custom {
			continue
		}
		if !matchesQuery(b.label, i18n.T(b.label), b.id, a.keyLabel(b.id)) {
			continue
		}
		shownBindings = append(shownBindings, b)
	}
	var shownFixed []struct{ keys, label string }
	if !a.shortcutCustomOnly {
		for _, s := range fixedShortcuts {
			if matchesQuery(s.label, i18n.T(s.label), s.keys, i18n.T(s.keys)) {
				shownFixed = append(shownFixed, s)
			}
		}
	}
	ui.Scroll(c.Key("shortcut-table")).Grow(1).MinHeight(0).PaddingEnd(scrollbarGutter + chrome.ChoiceGap).Children(func() {
		if len(shownBindings) == 0 && len(shownFixed) == 0 {
			settingsGroup(c, "shortcut-empty", func() {
				ui.Column(c).Padding(24, 12).Gap(12).AlignItems(ui.Center).Children(func() {
					ui.Text(c, i18n.T("没有匹配的快捷键")).FontSize(13).TextColor(t.TextMuted)
					if chrome.Button(c.Key("shortcut-empty-clear"), i18n.T("清除筛选")).Clicked() {
						a.shortcutQuery = ""
						a.shortcutCustomOnly = false
					}
				})
			})
			return
		}
		if len(shownBindings) > 0 {
			settingsGroup(c, "shortcut-list", func() {
				for i, b := range shownBindings {
					id := b.id
					if i > 0 {
						settingsSeparator(c)
					}
					row := ui.Row(c.Key("key-row:" + id)).Height(40).PaddingX(0).Gap(12).AlignItems(ui.Center)
					row.Children(func() {
						ui.Text(c, i18n.T(b.label)).FontSize(13).Grow(1).MinWidth(0)
						_, custom := a.prefs.Keys[id]
						if custom && a.recording != id {
							reset := quietButton(c, "key-reset:"+id, func(btn ui.Element) ui.Element {
								return btn.Label(i18n.T("恢复默认：") + i18n.T(b.label)).Children(func() {
									ui.Text(c, i18n.T("恢复默认")).FontSize(12).TextColor(t.TextMuted)
								})
							})
							if reset.Clicked() {
								a.resetKeys(id)
							}
						}
						a.keyField(c, b)
					})
				}
			})
		}
		if len(shownFixed) > 0 {
			if len(shownBindings) > 0 {
				ui.Box(c).Height(16)
			}
			settingsSection(c, i18n.T("固定快捷键"))
			ui.Box(c).Height(8)
			settingsGroup(c, "shortcut-fixed", func() {
				for i, s := range shownFixed {
					if i > 0 {
						settingsSeparator(c)
					}
					row := ui.Row(c.Key(s.keys)).Height(36).PaddingX(0).AlignItems(ui.Center)
					row.Children(func() {
						ui.Text(c, i18n.T(s.label)).FontSize(13).Grow(1).MinWidth(0)
						ui.Text(c, i18n.T(s.keys)).FontSize(12).TextColor(t.TextMuted).NoWrap()
					})
				}
			})
		}
	})
}

// keyField shows a command's keys; clicked, it takes the next key pressed.
func (a *App) keyField(c *ui.Context, b binding) {
	t := c.Theme()
	recording := a.recording == b.id
	f := ui.Box(c.Key("key-field:" + b.id)).Height(26).MinWidth(96).PaddingX(16).Radius(controlRadius).Center().Focusable().
		Role(ui.RoleButton).Label(i18n.T("更改快捷键：") + i18n.T(b.label)).Cursor(ui.CursorPointer).Background(t.Text.Alpha(0.06))
	if recording {
		f.Border(1.5, t.Accent).Background(t.Accent.Alpha(0.1))
		if a.recordFocus {
			f.Focus()
			a.recordFocus = !f.Focused()
		}
		f.HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind != ui.InputKeyDown {
				return false
			}
			switch {
			case ev.Key == ui.KeyEscape && ev.Mods == 0:
				a.recording = ""
			case (ev.Key == ui.KeyBackspace || ev.Key == ui.KeyDelete) && ev.Mods == 0:
				if a.rebind(b.id, nil) {
					a.recording = ""
				}
			default:
				k := editor.Combo{Mods: ev.Mods, Key: ev.Key}
				if k.Valid() || ev.Mods != 0 {
					if a.rebind(b.id, &k) {
						a.recording = ""
					}
				}
			}
			return true
		})
		if !f.Focused() && !a.recordFocus {
			// Focus went elsewhere: stop recording.
			a.recording = ""
		}
	} else if f.Hovered() {
		f.Background(t.Text.Alpha(0.1))
	}
	f.Children(func() {
		switch label := a.keyLabel(b.id); {
		case recording:
			ui.Text(c, i18n.T("按下快捷键")).FontSize(12).TextColor(t.Accent).NoWrap()
		case label == "":
			ui.Text(c, i18n.T("未设置")).FontSize(12).TextColor(t.TextMuted).NoWrap()
		default:
			ui.Text(c, label).FontSize(12).NoWrap()
		}
	})
	if f.Clicked() && !recording {
		a.recording, a.recordFocus = b.id, true
	}
}
