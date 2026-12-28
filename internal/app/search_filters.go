package app

import (
	"path"
	"slices"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

func withinSearchFolder(rel, dir string) bool {
	return dir == "" || dir == "." || rel == dir || strings.HasPrefix(rel, dir+"/")
}

func (a *App) filterSearchResults(items []action) []action {
	p := &a.palette
	filtered := make([]action, 0, len(items))
	for _, item := range items {
		if item.doc.rel == "" {
			if p.matchField == "" && p.scopeSpace == "" {
				filtered = append(filtered, item)
			}
			continue
		}
		if p.scopeSpace != "" && item.doc.space != p.scopeSpace || !withinSearchFolder(item.doc.rel, p.scopeDir) {
			continue
		}
		excluded := false
		if !p.includeExcluded {
			for _, dir := range a.prefs.SearchExcluded[item.doc.space] {
				if withinSearchFolder(item.doc.rel, dir) {
					excluded = true
					break
				}
			}
		}
		if !excluded {
			filtered = append(filtered, item)
		}
	}
	if p.recentFirst {
		// Dates come from the immutable index; no filesystem reads during View.
		ix := a.liveIndex()
		slices.SortStableFunc(filtered, func(x, y action) int {
			return ix.Modified(y.doc.space, y.doc.rel).Compare(ix.Modified(x.doc.space, x.doc.rel))
		})
	}
	return groupSearchResults(filtered, a.state.Active)
}

func (a *App) searchFiltersView(c *ui.Context) {
	p := &a.palette
	t := c.Theme()
	pill := func(key, text string, active bool, build func(*ui.Menu)) {
		b := ui.ButtonBase(c.Key(key)).Height(28).Padding(0, 8).Radius(controlRadius).
			Gap(4).AlignItems(ui.Center).Justify(ui.Center).Focusable().Cursor(ui.CursorPointer).Label(text)
		ink := t.TextMuted
		if active {
			b.Background(navigationFill(t))
			ink = t.Accent
		} else if b.Hovered() || b.FocusVisible() {
			b.Background(hoverFill(t))
			ink = t.Text
		}
		b.Children(func() {
			ui.Text(c, text).FontSize(12.5).TextColor(ink).SingleLine()
			ui.Icon(c, iconChevronDown).FontSize(12).TextColor(ink)
		})
		chrome.Menu(c, b, build)
	}
	ui.Row(c.Key("search-filters")).Padding(0, 16).Gap(8).AlignItems(ui.Center).Children(func() {
		label := i18n.T("标题和正文")
		if p.matchField == "title" {
			label = i18n.T("仅标题")
		}
		if p.matchField == "body" {
			label = i18n.T("仅正文")
		}
		pill("field", label, p.matchField != "", func(m *ui.Menu) {
			for _, item := range []struct{ key, title string }{{"", "标题和正文"}, {"title", "仅标题"}, {"body", "仅正文"}} {
				if m.Item(i18n.T(item.title)).Checked(p.matchField == item.key).Chosen() {
					p.matchField = item.key
					p.index = 0
				}
			}
		})
		scope := i18n.T("所有空间")
		if p.scopeDir != "" {
			scope = p.scopeDir
		} else if p.scopeSpace != "" {
			if sp := a.state.Get(p.scopeSpace); sp != nil {
				scope = sp.Name
			}
		}
		pill("scope", scope, p.scopeSpace != "" || p.scopeDir != "" || p.includeExcluded, func(m *ui.Menu) {
			if m.Item(i18n.T("所有空间")).Chosen() {
				p.scopeSpace, p.scopeDir = "", ""
				p.index = 0
			}
			if sp := a.state.ActiveSpace(); sp != nil {
				if m.Item(i18n.T("当前空间")).Chosen() {
					p.scopeSpace, p.scopeDir = sp.ID, ""
					p.index = 0
				}
				if d := a.doc; d != nil && d.space == sp {
					dir := path.Dir(d.rel)
					if m.Item(i18n.T("当前文件夹")).Chosen() {
						p.scopeSpace, p.scopeDir = sp.ID, dir
						p.index = 0
					}
					if m.Item(i18n.T("从搜索中排除此文件夹")).Disabled(dir == ".").Chosen() {
						if a.prefs.SearchExcluded == nil {
							a.prefs.SearchExcluded = map[string][]string{}
						}
						if !slices.Contains(a.prefs.SearchExcluded[sp.ID], dir) {
							a.prefs.SearchExcluded[sp.ID] = append(a.prefs.SearchExcluded[sp.ID], dir)
							a.savePrefs()
						}
					}
				}
				for _, dir := range slices.Clone(a.prefs.SearchExcluded[sp.ID]) {
					if m.Item(i18n.T("取消排除：") + dir).Chosen() {
						a.prefs.SearchExcluded[sp.ID] = slices.DeleteFunc(a.prefs.SearchExcluded[sp.ID], func(s string) bool { return s == dir })
						a.savePrefs()
					}
				}
			}
			if m.Item(i18n.T("包括已排除文件夹")).Checked(p.includeExcluded).Chosen() {
				p.includeExcluded = !p.includeExcluded
				p.index = 0
			}
		})
		sortLabel := i18n.T("相关度")
		if p.recentFirst {
			sortLabel = i18n.T("最近修改")
		}
		pill("sort", sortLabel, p.recentFirst, func(m *ui.Menu) {
			if m.Item(i18n.T("相关度")).Checked(!p.recentFirst).Chosen() {
				p.recentFirst = false
				p.index = 0
			}
			if m.Item(i18n.T("最近修改")).Checked(p.recentFirst).Chosen() {
				p.recentFirst = true
				p.index = 0
			}
		})
	})
}
