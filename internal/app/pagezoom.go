package app

import (
	"fmt"
	"math"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
)

// pageZoomHost is what page zoom needs from the window.
type pageZoomHost interface {
	activeDocument() *document
	inWindow(d *document) bool
	menuKey(item *ui.MenuItem, id string) *ui.MenuItem
	modalOrOverlayBlocksEsc() bool
	preferences() *prefs.Prefs
	recordPeekOpen() bool
	savePrefs()
	splitShown() bool
	withKey(tip, id string) string
}

// pageZoomFeature scales the page from 50% to 200%: shortcuts, the menu and
// the title-bar button.
type pageZoomFeature struct {
	host pageZoomHost
}

var pageZoomPresets = []float32{0.75, 1.00, 1.25, 1.50, 2.00}

func (pz *pageZoomFeature) pageZoom() float32 {
	if pz.host.preferences() == nil {
		return prefs.DefaultPageZoom
	}
	return pz.zoomFor(pz.host.activeDocument())
}

func pageZoomPercent(z float32) int {
	return int(math.Round(float64(prefs.NormalizePageZoom(z)) * 100))
}

func (pz *pageZoomFeature) canZoomPage(d *document) bool {
	if !canAdjustPageWidth(d) {
		return false
	}
	if d.isMDZ() {
		if ed := d.mdz.activeEditor(); ed != nil && ed.HasZoomModal() {
			return false
		}
		return true
	}
	if d.ed != nil && d.ed.HasZoomModal() {
		return false
	}
	return true
}

func (pz *pageZoomFeature) overlayBlocksZoom() bool {
	return pz.host.modalOrOverlayBlocksEsc() || pz.host.recordPeekOpen()
}

func (pz *pageZoomFeature) setPageZoom(zoom float32) {
	if pz.host.preferences() == nil {
		return
	}
	next := prefs.NormalizePageZoom(zoom)
	if next == pz.pageZoom() {
		return
	}
	if p := pz.host.preferences(); p.DefaultDocumentZoom == 0 {
		p.DefaultDocumentZoom = p.Zoom()
	}
	if next == prefs.DefaultPageZoom {
		pz.host.preferences().PageZoom = 0
	} else {
		pz.host.preferences().PageZoom = next
	}
	if d := pz.host.activeDocument(); d != nil {
		d.changeReading(pz.host.preferences(), func(state *prefs.ReadingState) { state.Zoom = next })
	}
	pz.host.savePrefs()
}

func (pz *pageZoomFeature) stepPageZoom(delta int) {
	pz.setPageZoom(prefs.StepPageZoom(pz.pageZoom(), delta))
}

func (pz *pageZoomFeature) resetPageZoom() {
	pz.setPageZoom(prefs.DefaultPageZoom)
}

func (pz *pageZoomFeature) pageZoomMenu(m *ui.Menu) {
	z := pz.pageZoom()
	if pz.host.menuKey(m.Item(i18n.T("放大页面")), "zoom-in").Disabled(z >= prefs.MaxPageZoom).Chosen() {
		pz.stepPageZoom(1)
	}
	if pz.host.menuKey(m.Item(i18n.T("缩小页面")), "zoom-out").Disabled(z <= prefs.MinPageZoom).Chosen() {
		pz.stepPageZoom(-1)
	}
	if pz.host.menuKey(m.Item(i18n.T("重置为 100%")), "zoom-reset").Disabled(z == prefs.DefaultPageZoom).Chosen() {
		pz.resetPageZoom()
	}
	m.Separator()
	curPct := pageZoomPercent(z)
	for _, preset := range pageZoomPresets {
		pct := pageZoomPercent(preset)
		val := preset
		if m.Item(fmt.Sprintf("%d%%", pct)).Radio(curPct == pct).Chosen() {
			pz.setPageZoom(val)
		}
	}
}

func (pz *pageZoomFeature) showPageZoomButton(d *document) bool {
	return pz.canZoomPage(d) && pz.pageZoom() != prefs.DefaultPageZoom
}

// pageZoomButton draws a subtle percentage pill in the top-right corner when
// page zoom differs from 100%, staying hidden at 100% to keep the bar calm.
func (pz *pageZoomFeature) pageZoomButton(c *ui.Context, d *document) ui.Element {
	pct := pageZoomPercent(pz.pageZoom())
	t := c.Theme()
	tip := pz.host.withKey(fmt.Sprintf(i18n.T("页面缩放：%d%%"), pct), "zoom-reset")
	b := ui.ButtonBase(c.Key("page-zoom")).Height(28).PaddingX(8).Radius(8).Center().
		Cursor(ui.CursorPointer).Role(ui.RoleMenuButton).
		Label(i18n.T("页面缩放")).Tooltip(tip)
	if b.Hovered() {
		b.Background(hoverFill(t))
	} else if !pz.host.inWindow(d) && !pz.host.splitShown() {
		b.Background(glass(t))
	} else {
		b.Background(t.Accent.Alpha(.14))
	}
	b.Children(func() {
		ui.Text(c, fmt.Sprintf("%d%%", pct)).FontSize(12).FontWeight(500).TextColor(t.Text).NoWrap()
	})
	chrome.Menu(c, b, pz.pageZoomMenu)
	return b
}

func (d *document) readingKey() string {
	if d == nil || d.space == nil || d.rel == "" {
		return ""
	}
	return d.space.ID + "/" + d.rel
}

// Background edits may load a document without restoring its view.
func savedDocumentLock(p *prefs.Prefs, spaceID, rel string) bool {
	return p != nil && p.Reading[spaceID+"/"+rel].Locked
}

func (d *document) changeReading(p *prefs.Prefs, change func(*prefs.ReadingState)) bool {
	return changeReadingAt(p, d.readingKey(), change)
}

func changeReadingAt(p *prefs.Prefs, key string, change func(*prefs.ReadingState)) bool {
	if key == "" || p == nil {
		return false
	}
	state := p.Reading[key]
	before := state
	change(&state)
	if state == before {
		return false
	}
	if p.Reading == nil {
		p.Reading = make(map[string]prefs.ReadingState)
	}
	if state == (prefs.ReadingState{}) {
		delete(p.Reading, key)
	} else {
		p.Reading[key] = state
	}
	return true
}
func (pz *pageZoomFeature) zoomFor(d *document) float32 {
	p := pz.host.preferences()
	if p == nil {
		return prefs.DefaultPageZoom
	}
	if z := p.Reading[d.readingKey()].Zoom; z != 0 {
		return prefs.NormalizePageZoom(z)
	}
	if p.DefaultDocumentZoom != 0 && d != nil && !d.isPDF() && !d.isWhiteboard() && !d.isMDZ() && !d.isDatabase() {
		return prefs.NormalizePageZoom(p.DefaultDocumentZoom)
	}
	return p.Zoom()
}
func (d *document) rememberReading(p *prefs.Prefs) bool {
	if d == nil || d.ed == nil || d.space == nil || d.loadErr != nil || d.source || d.isWhiteboard() || d.isDatabase() || d.isMDZ() {
		return false
	}
	place, ok := placeOf(d)
	if !ok {
		return false
	}
	return d.changeReading(p, func(state *prefs.ReadingState) {
		if !d.space.IsExternal() {
			state.Block, state.Fraction, state.Page = place.Block, place.Frac, place.Page
		}
		if d.pdf != nil {
			state.PDFZoom = d.pdf.Zoom
		}
	})
}
func (d *document) restoreReading(p *prefs.Prefs) {
	if p == nil || d == nil || d.ed == nil || d.readingRestored || d.loadErr != nil {
		return
	}
	d.readingRestored = true
	state, ok := p.Reading[d.readingKey()]
	if !ok {
		return
	}
	if state.Locked {
		d.ed.SetReadOnly(true)
	}
	if d.pdf != nil && state.PDFZoom > 0 {
		d.pdf.Zoom = state.PDFZoom
	}
	if !d.space.IsExternal() && (state.Block > 0 || state.Fraction > 0 || state.Page > 0) {
		applyFilePlace(d, filePlace{Block: state.Block, Frac: state.Fraction, Page: state.Page})
	}
}
func (d *document) toggleLock(p *prefs.Prefs, save func()) {
	if d == nil || d.ed == nil || d.ed.Locked {
		return
	}
	d.ed.SetReadOnly(!d.ed.ReadOnly)
	if d.changeReading(p, func(s *prefs.ReadingState) { s.Locked = d.ed.ReadOnly }) {
		save()
	}
}
