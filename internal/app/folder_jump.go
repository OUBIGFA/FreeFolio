package app

import (
	"path"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/fuzzy"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

// Snapshot the visible space's in-memory tree once when opening the picker.
func (a *App) openFolderJump() {
	if a.files != nil {
		return
	}
	p := palette{open: true, folders: true}
	for _, n := range collectFolders(a.tree) {
		p.folderPaths = append(p.folderPaths, n.Path)
	}
	a.palette = p
}
func (a *App) folderJumpResults(q string) []action {
	sp := a.state.ActiveSpace()
	if sp == nil {
		return nil
	}
	var out []action
	for _, folder := range a.palette.folderPaths {
		title := vault.DisplayName(folder)
		if _, ok := fuzzy.Score(q, title); strings.TrimSpace(q) != "" && !ok {
			continue
		}
		out = append(out, action{kind: i18n.T("文件夹"), title: title, run: func() { a.jumpFolder(sp, folder, a.palette.collapseOthers) }})
	}
	return out
}
func (a *App) jumpFolder(sp *space.Space, folder string, collapse bool) {
	if sp != a.state.ActiveSpace() || folder == "" || folder == "." {
		return
	}
	a.revealSidebar()
	if collapse {
		sp.Expanded = nil
	}
	for dir := folder; dir != "."; dir = path.Dir(dir) {
		sp.SetExpanded(dir, true)
	}
	a.navigation.selectFolder(folder)
	a.navigation.tagsMode = false
	a.search.reveal = place{sp.ID, folder}
	a.saveState()
}

// Use the previous frame's rows so the fixed header never displaces the tree.
func (a *App) visibleTreeParent(sp *space.Space, live bool) string {
	if !live || a.session(sp.ID).tree.Y <= 0 {
		return ""
	}
	top := a.session(sp.ID).treeTop
	for _, row := range a.rows {
		if row.rel != "" && row.r.H > 0 && row.r.Y+row.r.H > top {
			return parentDir(row.rel)
		}
	}
	return ""
}
