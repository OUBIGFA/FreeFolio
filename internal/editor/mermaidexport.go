package editor

import (
	"errors"
	"fmt"
	"image"
	"math"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/mermaid"
)

// MermaidExport holds the full layout at the time of the click, independent
// of the viewport, selection, hover state and any later edits.
type MermaidExport struct {
	diagram    mermaid.Diagram
	scale      int
	background string
	Copy, SVG  bool
}

func (r MermaidExport) WhitePaper() bool { return r.background == "白色" }

func (r MermaidExport) Title() string { return diagramTitle(r.diagram.Kind) }

// Vector uses the HTML exporter's font metrics and formula renderer.
func (r MermaidExport) Vector(t *ui.Theme, pg Page) []byte {
	pal := exportMermaidStyle(HTMLStyle{Theme: t, Page: pg})
	pal.Transparent = r.background == "透明"
	return []byte(mermaid.ExportSVGWith(r.diagram, pal, r.Title(), renderMermaidSVGLabel))
}

// Raster keeps the requested scale even for long, narrow charts. Bound both
// dimensions and the overall allocation before handing them to the renderer.
func (r MermaidExport) Raster(t *ui.Theme, pg Page) (*image.RGBA, error) {
	const pad = 12
	w, h := math.Ceil(float64(r.diagram.W))+2*pad, math.Ceil(float64(r.diagram.H))+2*pad
	scale := float64(r.scale)
	if !(scale >= 1 && scale <= 3 && w > 2*pad && h > 2*pad && max(w, h)*scale <= 16384 && w*h*scale*scale <= 16<<20) {
		return nil, errors.New(i18n.T("图表过大，请导出 SVG 或降低 PNG 倍率"))
	}
	ed := New("")
	ed.printing = true
	t, ed.page = resolveBridgeThemeAndPage(t, pg)
	return ed.renderDiagram(r.diagram, t, int(w), int(h), float32(scale), 1, r.background == "透明"), nil
}

func mermaidExportButton(d decoration, locked bool) ui.Rect {
	if locked {
		return mermaidAction(d, 2)
	}
	return mermaidAction(d, 3)
}

func (e *Editor) mermaidExportMenu(c *ui.Context, surface ui.Element, o Options) {
	e.mermaidHover = ""
	bounds := e.surfaceBounds(surface)
	for i := range e.visibleDecorations(1) {
		d := *e.indexedDecoration(i)
		if d.kind != "mermaid" || !d.mermaidHidden || d.id == "" {
			continue
		}
		at := mermaidExportButton(d, e.ReadOnly)
		if at.W == 0 {
			continue
		}
		x, y := bounds.X+at.X, bounds.Y+at.Y+e.ownerVisualDY(d.ownerID)
		if y < e.scrollBounds.Y || y+at.H > e.scrollBounds.Y+e.scrollBounds.H {
			continue
		}
		ui.Overlay(c, func() {
			trigger := ui.ButtonBase(c.Key("mermaid-export:" + d.id)).Absolute().Left(x).Top(y).Width(at.W).Height(at.H).KeepFocus().Label(i18n.T("导出图表")).Cursor(ui.CursorPointer)
			if trigger.Hovered() || trigger.Focused() {
				e.mermaidHover = d.id
			}
			chrome.Menu(c, trigger, func(m *ui.Menu) { e.buildMermaidExport(m, d.id, o) })
		})
	}
}

func (e *Editor) buildMermaidExport(m *ui.Menu, id string, o Options) {
	scale := e.mermaidScale
	if scale == 0 {
		scale = 2
	}
	bg := e.mermaidBackground
	if bg == "" {
		bg = "跟随主题"
	}
	run := func(copyImage, svg bool) {
		b := e.blockByID(id)
		if b == nil || !isMermaidBlock(b) {
			return
		}
		shape := e.diagram(id, b.Language, b.Text())
		if shape.err != nil {
			return
		}
		o.ExportMermaid(MermaidExport{diagram: shape.diag, scale: scale, background: bg, Copy: copyImage, SVG: svg})
	}
	menuAction(m, i18n.T("复制为 PNG 图片"), func() { run(true, false) })
	menuAction(m, i18n.T("导出 PNG…"), func() { run(false, false) })
	menuAction(m, i18n.T("导出 SVG…"), func() { run(false, true) })
	m.Separator()
	m.Submenu(i18n.T("PNG 倍率"), func(sub *ui.Menu) {
		for n := 1; n <= 3; n++ {
			if sub.Item(fmt.Sprintf("%d×", n)).Radio(scale == n).Chosen() {
				e.mermaidScale = n
			}
		}
	})
	m.Submenu(i18n.T("图片背景"), func(sub *ui.Menu) {
		for _, name := range []string{"跟随主题", "白色", "透明"} {
			if sub.Item(i18n.T(name)).Radio(bg == name).Chosen() {
				e.mermaidBackground = name
			}
		}
	})
}
