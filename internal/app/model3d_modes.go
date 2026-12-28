package app

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"github.com/egoist/mygo"
)

func studioRender(view model3d.View) bool {
	return view.Studio.Enabled && !view.Interactive && !view.Wireframe && view.Shading != model3d.Normals
}

func (mf *model3DFeature) previewModes(c *ui.Context, window *model3DWindow) {
	view := &window.view
	previous := *view
	modes := []struct {
		label       string
		shading     model3d.Shading
		edges, wire bool
	}{
		{"材质", model3d.Material, false, false}, {"材质+线条", model3d.Material, true, false},
		{"白模", model3d.Clay, false, false}, {"白模+线条", model3d.Clay, true, false},
		{"线框", model3d.Material, false, true}, {"法线", model3d.Normals, false, false},
		{"原色", model3d.Unlit, false, false}, {"UV 棋盘格", model3d.UVChecker, false, false},
	}
	current := 0
	for index, mode := range modes {
		if view.Shading == mode.shading && view.Edges == mode.edges && view.Wireframe == mode.wire {
			current = index
		}
	}
	chrome.MenuButton(c.Key("preview-mode"), i18n.T(modes[current].label), func(menu *ui.Menu) {
		for index, mode := range modes {
			if menu.Item(i18n.T(mode.label)).Checked(current == index).Chosen() {
				view.Shading, view.Edges, view.Wireframe = mode.shading, mode.edges, mode.wire
			}
		}
	}).Disabled(window.model == nil)
	chrome.MenuButton(c.Key("preview-camera"), i18n.T("视角"), func(menu *ui.Menu) {
		if menu.Item(i18n.T("正交投影")).Checked(view.Orthographic).Chosen() {
			view.Orthographic = !view.Orthographic
		}
		menu.Separator()
		for _, direction := range []struct {
			label      string
			yaw, pitch float64
		}{
			{"正视图", 0, 0}, {"左视图", -math.Pi / 2, 0}, {"右视图", math.Pi / 2, 0}, {"后视图", math.Pi, 0}, {"顶视图", 0, math.Pi / 2}, {"底视图", 0, -math.Pi / 2}, {"等轴测", math.Pi / 4, math.Asin(1 / math.Sqrt(3))},
		} {
			if menu.Item(i18n.T(direction.label)).Chosen() {
				view.Yaw, view.Pitch = direction.yaw, direction.pitch
				view.PanX, view.PanY = 0, 0
			}
		}
	}).Disabled(window.model == nil)
	studio := &view.Studio
	ready := mf.host.optionalResources().installed["f3d"]
	button := chrome.MenuButton(c.Key("preview-studio"), "F3D", func(menu *ui.Menu) {
		if !ready && !studio.Enabled {
			menu.Item(i18n.T("请在设置的可选资源中下载 F3D")).Disabled(true)
			return
		}
		if view.Wireframe || view.Shading == model3d.Normals {
			menu.Item(i18n.T("线框和法线使用原生渲染")).Disabled(true)
			return
		}
		if menu.Item(i18n.T("启用 F3D 渲染")).Checked(studio.Enabled).Chosen() {
			studio.Enabled = !studio.Enabled
		}
		toggle := func(menu *ui.Menu, label string, flag *bool) {
			if menu.Item(i18n.T(label)).Checked(*flag).Chosen() {
				*flag = !*flag
				studio.Enabled = true
			}
		}
		menu.Submenu(i18n.T("场景辅助"), func(sub *ui.Menu) {
			toggle(sub, "地面网格", &studio.Grid)
			toggle(sub, "坐标轴", &studio.Axis)
			toggle(sub, "顶点法线", &studio.Glyphs)
			toggle(sub, "骨骼", &studio.Bones)
			toggle(sub, "点云", &studio.Points)
			toggle(sub, "深度图", &studio.Depth)
		})
		menu.Submenu(i18n.T("光照"), func(sub *ui.Menu) {
			toggle(sub, "环境光", &studio.Environment)
			toggle(sub, "环境光遮蔽", &studio.AO)
			toggle(sub, "色调映射", &studio.Tone)
			for _, intensity := range []float64{.5, 1, 1.5, 2, 3} {
				if sub.Item(fmt.Sprintf("%g×", intensity)).Checked(studio.Light == intensity || studio.Light == 0 && intensity == 1).Chosen() {
					studio.Light = intensity
					studio.Enabled = true
				}
			}
		})
		menu.Submenu(i18n.T("光线追踪"), func(sub *ui.Menu) {
			toggle(sub, "光线追踪", &studio.Raytrace)
			if sub.Item(i18n.T("光追降噪")).Checked(studio.Denoise).Disabled(!studio.Raytrace).Chosen() {
				studio.Denoise = !studio.Denoise
				studio.Enabled = true
			}
			for _, samples := range []int{1, 4, 8, 16, 32, 64, 128} {
				if sub.Item(fmt.Sprintf("%d SPP", samples)).Checked(max(1, studio.Samples) == samples).Chosen() {
					studio.Samples = samples
					studio.Raytrace = true
					studio.Enabled = true
				}
			}
		})
		if menu.Item(i18n.T("重置")).Chosen() {
			*studio = model3d.StudioOptions{}
		}
	}).Disabled(window.model == nil)
	if !ready {
		button.Tooltip(i18n.T("请在设置的可选资源中下载 F3D"))
	}
	if studioRender(*view) {
		button.Background(c.Theme().SurfaceHover)
		ui.NumberInput(c.Key("frame-time"), &studio.Time, 0, 86400, .1).Width(100).Height(28).Label(i18n.T("动画时间（秒）")).Tooltip(i18n.T("动画时间（秒）"))
	}
	if *view != previous {
		mf.render(window)
	}
}

func (mf *model3DFeature) exportFrame(window *model3DWindow) {
	if window.exporting || window.lastFrame == nil {
		return
	}
	window.exporting = true
	frame := image.NewRGBA(window.lastFrame.Bounds())
	draw.Draw(frame, frame.Bounds(), window.lastFrame, image.Point{}, draw.Src)
	parent, _ := window.win.(*mygo.Window)
	mf.host.backgroundResult(func() func() {
		file, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: parent, Title: i18n.T("导出 PNG"), DefaultPath: "preview.png", Filters: []mygo.FileFilter{{Name: "PNG", Extensions: []string{"png"}}}})
		if err == nil && file != "" {
			var data bytes.Buffer
			if err = png.Encode(&data, frame); err == nil {
				err = fsutil.WriteFileAtomic(file, data.Bytes(), 0644)
			}
		}
		return func() {
			window.exporting = false
			if err != nil && !window.closed {
				window.err = err.Error()
				mf.redraw(window)
			}
		}
	})
}
