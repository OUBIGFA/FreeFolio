package chrome

import (
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
)

// Panel is the continuous work surface. Well groups related rows on it.
// Floating menus and form controls use Surface so they remain distinct.
func Panel(dark bool) ui.Color {
	if dark {
		return ui.Hex("#161618")
	}
	return ui.Hex("#FFFFFF")
}

func Well(dark bool) ui.Color {
	if dark {
		return ui.Hex("#1E1E22")
	}
	return ui.Hex("#F4F4F6")
}

// ClampFloatingRect leaves the panel header within reach after a drag or resize.
func ClampFloatingRect(left, top, panelW, panelH, areaW, areaH float32) (float32, float32) {
	if areaW <= 0 || areaH <= 0 || panelW <= 0 || panelH <= 0 {
		return left, top
	}
	keepX := min(float32(120), panelW)
	minLeft := keepX - panelW
	maxLeft := areaW - keepX
	if minLeft > maxLeft {
		minLeft, maxLeft = 0, 0
	}
	minTop := float32(8)
	maxTop := max(minTop, areaH-48)
	left = max(minLeft, min(maxLeft, left))
	top = max(minTop, min(maxTop, top))
	return left, top
}

// PositionFloatingPanel moves the layout, keeping text untransformed. Opposite
// margins preserve the panel's size and its original left or right anchor.
func PositionFloatingPanel(panel ui.Element, area ui.Rect, dx, dy *float32) {
	previous := ui.Local(panel, "drag-offset", func() ui.Point { return ui.Point{} })
	if *dx == 0 && *dy == 0 {
		*previous = ui.Point{}
		return
	}
	if r := panel.LayoutBounds(); r.W > 0 && r.H > 0 {
		// LayoutBounds already includes the previous frame's margins.
		x, y := r.X-area.X-previous.X, r.Y-area.Y-previous.Y
		left, top := ClampFloatingRect(x+*dx, y+*dy, r.W, r.H, area.W, area.H)
		*dx, *dy = left-x, top-y
	}
	panel.Margin(*dy, -*dx, -*dy, *dx)
	*previous = ui.Point{X: *dx, Y: *dy}
}

// ChoiceGap separates neighboring interactive fills, including the scrollbar track.
const ChoiceGap = 4

var DisclosureMotion = ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut}

func compact(c *ui.Context, control ui.Element) ui.Element {
	size := max(float32(13), c.Theme().FontSize)
	return control.Height(max(28, 1.5*size+8)).FontSize(size).Radius(6).Padding(0, 10).Gap(6)
}

func Button(c *ui.Context, label string) ui.Element {
	return compact(c, ui.Button(c, label))
}

func PrimaryButton(c *ui.Context, label string) ui.Element {
	return compact(c, ui.PrimaryButton(c, label)).PaddingX(12)
}

func TextInput(c *ui.Context, value *string) ui.Element {
	return compact(c, ui.TextInput(c, value)).PaddingX(8)
}

// ChoiceFill preserves the full hit area and scroll pitch of dense lists.
func ChoiceFill(row ui.Element, fill ui.Color) {
	row.Draw(func(p *ui.Painter, r ui.Rect) {
		r.Y += ChoiceGap / 2
		r.H = max(0, r.H-ChoiceGap)
		p.Fill(r, fill, 6)
	})
}

func InlineSwitch(c *ui.Context, value *bool, label string) ui.Element {
	return ui.LabeledSwitch(c, value, label).MinHeight(26)
}
