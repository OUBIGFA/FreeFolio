package app

import (
	"math"
	"slices"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/space"
)

func toggleDocumentMap(d *document) {
	d.mapInitialized = true
	if d.mindMap == nil {
		d.mindMap = &editor.MindMap{}
	} else {
		d.mindMap = nil
	}
}

func (a *App) toggleDocumentMap(d *document) {
	toggleDocumentMap(d)
	a.prefs.MindMapOpen = d.mindMap != nil
	a.savePrefs()
}

func (a *App) toggleActiveDocumentMap() {
	if a.doc == nil || a.doc.loadErr != nil || a.doc.source || a.doc.isMDZ() || a.doc.isDatabase() {
		return
	}
	if a.focus {
		a.focus = false
	}
	a.toggleDocumentMap(a.doc)
}

func mapBranchPalette(d *document, dark bool) []ui.Color {
	look := space.ThemeOf(d.space).Look(dark)
	base := ui.Hex(look.Accent)
	colors := []ui.Color{base}
	for _, hex := range look.Colors {
		col := ui.Hex(hex)
		if !slices.Contains(colors, col) {
			colors = append(colors, col)
		}
	}
	// The same swatches as FreeFolio's sidebar document icons, gently
	// harmonized with this space instead of repeating a single hue.
	for _, i := range []int{2, 10, 7, 4, 0, 8, 9, 6} {
		colors = append(colors, docPalette[i].MixOklab(base, .18))
	}
	return colors
}

func snapMapFraction(f, total float32) float32 {
	if total <= 0 {
		return f
	}
	for _, target := range []float32{.42, .50} {
		if math.Abs(float64((f-target)*total)) <= 5 {
			return target
		}
	}
	return f
}

// Use the document's normal surface and full width while the dock is closed.
func (a *App) documentMapWorkspace(c *ui.Context, d *document, width float32, border workspaceBorder) {
	if !d.mapInitialized {
		d.mapInitialized = true
		if a.prefs.MindMapOpen && !(a.split != nil && len(a.split.panes) > 1) {
			d.mindMap = &editor.MindMap{}
		}
	}
	if d.source {
		// Source mode has the page to itself, as the mind map hides.
		a.sourceMode.sourceView(c, d, width, border)
		return
	}
	if d.mindMap == nil {
		if store, _, _, _ := a.databases.owningDatabaseFor(d); store != nil {
			ui.Column(c.Key(d.viewKey() + ":propswrap")).Grow(1).MinWidth(0).MinHeight(0).Children(func() {
				a.databases.pagePropertiesHeader(c, d)
				editor.View(c.Key(d.viewKey()), d.ed, a.editorOptionsFor(c, width, false, d))
			})
			return
		}
		editor.View(c.Key(d.viewKey()), d.ed, a.editorOptionsFor(c, width, false, d))
		return
	}
	if d.mapFraction == 0 {
		d.mapFraction = .42
	}
	if d.mapVFraction == 0 {
		d.mapVFraction = .44
	}
	onClose := func() { a.toggleDocumentMap(d) }
	closeTip := a.withKey(i18n.T("关闭思维导图"), "mindmap")
	setLayout := func(layout string) {
		a.prefs.MindMapLayout = layout
		a.savePrefs()
	}

	if width < 580 {
		opts := a.editorOptionsFor(c, width, false, d)
		colors := mapBranchPalette(d, opts.Theme.Dark)
		ws := ui.Column(c.Key("document-workspace")).Grow(1).MinWidth(0).MinHeight(0).AlignItems(ui.Stretch).Clip()
		wsH := ws.LayoutBounds().H
		ws.Children(func() {
			ui.Column(c.Key("document-body")).HeightPercent((1 - d.mapVFraction) * 100).MinWidth(0).MinHeight(0).Clip().Children(func() {
				a.databases.pagePropertiesHeader(c, d)
				editor.View(c.Key(d.viewKey()), d.ed, opts)
			})
			divider := ui.Box(c.Key("map-divider")).Absolute().TopPercent((1-d.mapVFraction)*100).Translate(0, -4).Height(8).Left(0).Right(0).Focusable().Role(ui.RoleSplitter).
				Label(i18n.T("调整思维导图高度")).Tooltip(i18n.T("调整思维导图高度")).Cursor(ui.CursorResizeNS)
			border.dividerGrip(c, divider, true, false)
			adjustV := func(dy float32) {
				denom := max(float32(200), wsH)
				next := min(float32(.68), max(float32(.28), d.mapVFraction-dy/denom))
				d.mapVFraction = snapMapFraction(next, denom)
				c.After(0)
			}
			if _, dy, held := divider.Dragged(); held && dy != 0 {
				adjustV(dy)
			}
			if divider.Shortcut(0, ui.KeyUp) {
				adjustV(-12)
			}
			if divider.Shortcut(0, ui.KeyDown) {
				adjustV(12)
			}
			if divider.DoubleClicked() {
				d.mapVFraction = .44
				c.After(0)
			}
			ui.Column(c.Key("map-bottom")).Grow(1).MinWidth(0).MinHeight(0).Clip().Children(func() {
				d.mindMap.View(c.Key("document-map-panel"), d.ed, opts, width, colors, a.prefs.MindMapLayout, setLayout, closeTip, onClose)
			})
		})
		return
	}

	maxSide := max(float32(240), width-300)
	minSide := min(maxSide, max(float32(240), width*.22))
	side := min(maxSide, max(minSide, width*d.mapFraction))
	opts := a.editorOptionsFor(c, width-side, false, d)
	colors := mapBranchPalette(d, opts.Theme.Dark)
	ui.Row(c.Key("document-workspace")).Grow(1).MinWidth(0).MinHeight(0).AlignItems(ui.Stretch).Clip().Children(func() {
		ui.Column(c.Key("document-body")).Grow(1).MinWidth(0).MinHeight(0).Clip().Children(func() {
			a.databases.pagePropertiesHeader(c, d)
			editor.View(c.Key(d.viewKey()), d.ed, opts)
		})
		divider := ui.Box(c.Key("map-divider")).Absolute().Right(side - 4).Width(8).Top(0).Bottom(0).Focusable().Role(ui.RoleSplitter).
			Label(i18n.T("调整思维导图宽度")).Tooltip(i18n.T("调整思维导图宽度")).Cursor(ui.CursorResizeEW)
		border.dividerGrip(c, divider, false, false)
		adjust := func(dx float32) {
			next := min(float32(.76), max(float32(.22), d.mapFraction-dx/max(1, width)))
			d.mapFraction = snapMapFraction(next, width)
			c.After(0)
		}
		if dx, _, held := divider.Dragged(); held && dx != 0 {
			adjust(dx)
		}
		if divider.Shortcut(0, ui.KeyLeft) {
			adjust(-12)
		}
		if divider.Shortcut(0, ui.KeyRight) {
			adjust(12)
		}
		if divider.DoubleClicked() {
			d.mapFraction = .42
			c.After(0)
		}
		d.mindMap.View(c.Key("document-map-panel"), d.ed, opts, side, colors, a.prefs.MindMapLayout, setLayout, closeTip, onClose)
	})
}

// hasWordCount reports whether d has an active rich-text editor whose word count
// should be displayed.
func hasWordCount(d *document) bool {
	return d != nil && d.loadErr == nil && !d.boardLoading && d.board == nil && d.boardOverlay == nil && !d.source && !d.isPDF()
}

func (a *App) documentCorner(c *ui.Context, d *document, width float32) {
	if a.documentTools(c, d, width) {
		a.sourceMode.toggleButton(c, d)
	}
}

// documentTools draws the mode-specific actions and reports whether the
// caller should place a source toggle at the fixed end of its toolbar.
func (a *App) documentTools(c *ui.Context, d *document, width float32) bool {
	if d == nil || d.loadErr != nil {
		return false
	}
	if d.isMDZ() {
		a.mdzFiles.mdzCorner(c, d)
		return false
	}
	if d.isDatabase() {
		a.databases.databaseCorner(c, d)
		return false
	}
	if d.isPDF() {
		a.pdfCorner(c, d)
		return false
	}
	if d.srcFile != nil || d.converted {
		a.formatCorner(c, d)
		return false
	}
	if d.board != nil || d.boardOverlay != nil {
		target := d
		if d.boardOverlay != nil {
			target = d.boardOverlay
		}
		board := d.board
		if d.boardOverlay != nil {
			board = d.boardOverlay.board
		}
		lock := iconButton(c, "board-readonly", iconLocked, i18n.T("只读"), i18n.T("切换白板只读状态"), false).Checked(target.ed.ReadOnly)
		if target.ed.ReadOnly {
			lock.Background(navigationFill(c.Theme())).TextColor(c.Theme().Accent)
		}
		if lock.Clicked() {
			target.ed.ReadOnly = !target.ed.ReadOnly
			board.ReadOnly = target.ed.ReadOnly
		}
		return false
	}
	if a.zoom.showPageZoomButton(d) {
		a.zoom.pageZoomButton(c, d)
	}
	a.writing.toolbar(c, d, width)
	if !d.source {
		b := iconButton(c, "document-map", iconListTree, i18n.T("思维导图"), a.withKey(i18n.T("思维导图"), "mindmap"), false)
		if d.mindMap != nil {
			b.Background(navigationFill(c.Theme())).TextColor(c.Theme().Accent)
		}
		if b.Clicked() {
			a.toggleDocumentMap(d)
		}
		if a.files == nil || a.winW >= 1000 {
			if a.files != nil || a.winW >= 1000 && (a.folded() || a.winW-a.sidebarW() >= 900) {
				a.pageWidthButton(c, d)
			}
			d.ed.ActionsCorner(c)
		}
	}
	return true
}
