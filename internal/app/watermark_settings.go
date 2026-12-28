package app

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"path/filepath"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/watermark"
	"github.com/egoist/mygo"
)

// watermarkPreviewState is the sample picture the watermark settings show,
// rendered in the background whenever the settings change.
type watermarkPreviewState struct {
	key     string
	bitmap  *ui.Bitmap
	err     string
	pending bool
}

// watermarkPositionLabels name watermark.Positions in the same order.
var watermarkPositionLabels = []string{"左上", "上方居中", "右上", "左侧居中", "正中", "右侧居中", "左下", "下方居中", "右下"}

// settingsWatermark is the export watermark: off by default; once on, a
// line of text or a picture goes onto every picture FreeFolio exports, at
// the corner, size and opacity set here.
func (a *App) settingsWatermark(c *ui.Context) {
	t := c.Theme()
	w := &a.prefs.Watermark
	settingsSection(c, i18n.T("导出水印"))
	settingsGroup(c, "watermark", func() {
		toggleRow(c, "watermark-on", i18n.T("为导出的图片添加水印"), i18n.T("用于白板导出 PNG 与 SVG、图片另存为、导出所选图片、长图与分享卡片，复制到剪贴板不加水印"), &w.Enabled, a.savePrefs)
		if !w.Enabled {
			return
		}
		n := w.Normalized()
		settingsSeparator(c)
		kind := 0
		if n.Kind == watermark.KindImage {
			kind = 1
		}
		settingRow(c, "watermark-kind", i18n.T("水印内容"), "", func() {
			segmentedChoice(c.Key("choice"), &kind, i18n.T("文字"), i18n.T("图片")).Label(i18n.T("水印内容"))
		})
		if next := []string{watermark.KindText, watermark.KindImage}[kind]; next != n.Kind {
			w.Kind = next
			a.savePrefs()
		}
		settingsSeparator(c)
		if kind == 0 {
			settingRow(c, "watermark-text", i18n.T("水印文字"), "", func() {
				before := w.Text
				chrome.TextInput(c.Key("text"), &w.Text).Placeholder(i18n.T("如作者名或网址")).Width(240).Label(i18n.T("水印文字"))
				if w.Text != before {
					a.savePrefs()
				}
			})
			settingsSeparator(c)
			dark := 0
			if w.Dark {
				dark = 1
			}
			settingRow(c, "watermark-ink", i18n.T("文字颜色"), "", func() {
				segmentedChoice(c.Key("choice"), &dark, i18n.T("浅色"), i18n.T("深色")).Label(i18n.T("文字颜色"))
			})
			if (dark == 1) != w.Dark {
				w.Dark = dark == 1
				a.savePrefs()
			}
		} else {
			detail := i18n.T("未选择图片")
			if w.Image != "" {
				detail = shortPath(w.Image)
			}
			settingDetailRow(c, "watermark-image", i18n.T("水印图片"), detail, func() {
				if chrome.Button(c.Key("pick"), i18n.T("选择图片")).Clicked() {
					a.pickWatermarkImage()
				}
			})
		}
		settingsSeparator(c)
		labels := make([]string, len(watermarkPositionLabels))
		chosen := ""
		for i, l := range watermarkPositionLabels {
			labels[i] = i18n.T(l)
			if watermark.Positions[i] == n.Position {
				chosen = labels[i]
			}
		}
		settingRow(c, "watermark-position", i18n.T("位置"), "", func() {
			chrome.Select(c.Key("select"), &chosen, labels).Width(160).Label(i18n.T("水印位置"))
		})
		for i, l := range labels {
			if l == chosen && watermark.Positions[i] != n.Position {
				w.Position = watermark.Positions[i]
				a.savePrefs()
			}
		}
		settingsSeparator(c)
		a.watermarkSlider(c, "watermark-size", i18n.T("大小（占图片宽度）"), n.Size, watermark.MinSize, watermark.MaxSize, func(v float64) { w.Size = v })
		settingsSeparator(c)
		a.watermarkSlider(c, "watermark-opacity", i18n.T("不透明度"), n.Opacity*100, watermark.MinOpacity*100, 100, func(v float64) { w.Opacity = v / 100 })
		settingsSeparator(c)
		a.watermarkPreviewRow(c, t)
	})
}

// watermarkSlider is a percentage slider row; set runs with the new value.
func (a *App) watermarkSlider(c *ui.Context, key, label string, value, lo, hi float64, set func(float64)) {
	settingRow(c, key, label, "", func() {
		v := value
		ui.Text(c, fmt.Sprintf("%.0f%%", v)).FontSize(13).TextColor(c.Theme().TextMuted).Width(44)
		ui.Slider(c.Key("slider"), &v, lo, hi).Width(200).Label(label)
		if v != value {
			set(v)
			a.savePrefs()
		}
	})
}

// watermarkPreviewRow shows the mark on a sample picture, re-rendered in the
// background when the settings change; a picture mark that cannot be read
// shows why here, before an export fails on it.
func (a *App) watermarkPreviewRow(c *ui.Context, t *ui.Theme) {
	s := a.prefs.Watermark
	p := &a.watermarkPreview
	key := fmt.Sprintf("%+v", s)
	if key != p.key && !p.pending {
		p.key, p.pending = key, true
		a.backgroundResult(func() func() {
			bitmap, err := renderWatermarkSample(s)
			return func() {
				p.pending = false
				p.bitmap, p.err = bitmap, ""
				if err != nil {
					p.bitmap, p.err = nil, err.Error()
				}
			}
		})
	}
	ui.Column(c.Key("watermark-preview")).Padding(16, 0).Gap(8).Children(func() {
		ui.Text(c, i18n.T("预览")).FontSize(13).TextColor(t.TextMuted)
		switch {
		case p.err != "":
			ui.Text(c, p.err).FontSize(13).TextColor(t.Danger)
		case p.bitmap != nil:
			ui.Image(c, p.bitmap).Width(320).Height(180).Radius(controlRadius).Label(i18n.T("水印预览"))
		case !s.Active():
			ui.Text(c, i18n.T("填写文字或选择图片后显示预览")).FontSize(13).TextColor(t.TextMuted)
		default:
			ui.Spinner(c).TextColor(t.Accent)
		}
	})
}

// renderWatermarkSample marks a 640×360 gradient, dark to light from left
// to right, so both text colours can be judged.
func renderWatermarkSample(s watermark.Settings) (*ui.Bitmap, error) {
	if !s.Active() {
		return nil, nil
	}
	sample := image.NewRGBA(image.Rect(0, 0, 640, 360))
	for x := range 640 {
		v := uint8(40 + x*180/640)
		for y := range 360 {
			sample.SetRGBA(x, y, color.RGBA{R: v, G: v + 10, B: v + 25, A: 255})
		}
	}
	marked, err := editor.ApplyWatermark(sample, s)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, marked); err != nil {
		return nil, err
	}
	return ui.DecodeBitmap(buf.Bytes())
}

// pickWatermarkImage chooses the picture mark: a PNG keeps its
// transparency, so a logo on a clear background suits it best.
func (a *App) pickWatermarkImage() {
	if a.win == nil {
		return
	}
	win := a.win
	go func() {
		files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: i18n.T("选择水印图片"), Filters: []mygo.FileFilter{{Name: i18n.T("图片"), Extensions: []string{"png", "jpg", "jpeg"}}}})
		windowUpdate(win)(func() {
			if err != nil {
				a.notify("%v", err)
				return
			}
			if len(files) > 0 {
				a.prefs.Watermark.Image = filepath.Clean(files[0])
				a.savePrefs()
			}
		})
	}()
}
