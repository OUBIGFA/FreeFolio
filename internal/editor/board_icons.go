package editor

import (
	"embed"
	"sync"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
)

// Excalidraw icons are from Quiet.md e59c49a, originally Excalidraw and
// Tabler (MIT); each SVG retains its source header.
//
//go:embed boardicons/*.svg
var boardIconFiles embed.FS
var boardIcons sync.Map
var boardToolIcons = map[BoardTool]string{ToolHand: "hand", ToolSelect: "selection", ToolRect: "rectangle", ToolDiamond: "diamond", ToolEllipse: "ellipse", ToolArrow: "arrow", ToolLine: "line", ToolFreedraw: "freedraw", ToolText: "text", ToolNote: "sticky-note", ToolEraser: "eraser", ToolImage: "image", ToolFrame: "frame", ToolLasso: "lasso"}

// Compact icons keep at least a one-pixel stroke at the board's normal zoom.
const boardCompactIconSize = 16
const boardToolSize = 28

func boardIcon(name string) *ui.SVG {
	if value, ok := boardIcons.Load(name); ok {
		return value.(*ui.SVG)
	}
	data, err := boardIconFiles.ReadFile("boardicons/" + name + ".svg")
	if err != nil {
		return nil
	}
	svg, err := ui.ParseSVG(data)
	if err != nil {
		return nil
	}
	boardIcons.Store(name, svg)
	return svg
}

func paintBoardIcon(p *ui.Painter, icon *ui.SVG, rect ui.Rect, color ui.Color, zoom float32) {
	// MyGo 0.10 rasterizes SVG icons before applying the board transform.
	// Request the displayed pixel size, then cancel only that extra scale.
	p.Transform(ui.Scaling(1/zoom, 1/zoom), 0, 0, func() {
		p.Icon(icon, ui.Rect{X: rect.X * zoom, Y: rect.Y * zoom, W: rect.W * zoom, H: rect.H * zoom}, color)
	})
}

func boardScaledIcon(c *ui.Context, icon *ui.SVG, size float32, color ui.Color, zoom float32) ui.Element {
	return ui.Box(c).Size(size, size).Shrink(0).Draw(func(p *ui.Painter, rect ui.Rect) {
		paintBoardIcon(p, icon, rect, color, zoom)
	})
}

func boardIconButton(c *ui.Context, key, name, label string, active bool) ui.Element {
	st := boardChromeFor(c.Theme())
	b := ui.ButtonBase(c.Key(key)).Size(boardToolSize, boardToolSize).Center().Radius(6).Focusable().Label(label).Tooltip(label)
	ink := st.muted
	if active {
		b.Background(st.activeBg)
		ink = st.activeInk
	} else if b.Hovered() || b.FocusVisible() {
		b.Background(st.hover)
		ink = st.text
	}
	b.Children(func() {
		if icon := boardIcon(name); icon != nil {
			ui.Icon(c, icon).FontSize(14).TextColor(ink)
		}
	})
	return b
}
