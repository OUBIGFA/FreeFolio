package editor

import (
	"bytes"
	"image"
	"image/png"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

type pictureEdit struct {
	open, annotating, focus      bool
	id, original, draft, problem string
	popup                        floatingPopupState
	drawing                      *ImageAnnotation
	cropper                      *Editor
	references                   *pictureReferences
}

type pictureReferences struct {
	busy   bool
	status string
}

func (v *pictureEdit) checkReferences(check func(string, func(bool, error))) {
	// Completion belongs to this request even if another picture has opened.
	result := &pictureReferences{busy: true, status: i18n.T("正在检查图片引用")}
	v.references = result
	check(v.original, func(found bool, err error) {
		result.busy = false
		switch {
		case err != nil:
			result.status = i18n.T("未能查完所有引用，保存时保留原图")
		case found:
			result.status = i18n.T("其他文件可能引用同名图片，保存时保留原图")
		default:
			result.status = i18n.T("未找到其他同名引用，保存时保留原图")
		}
	})
}

func (v *pictureEdit) startCrop() error {
	raw, err := v.drawing.PNG()
	if err != nil {
		return err
	}
	bitmap, err := ui.DecodeBitmap(raw)
	if err != nil {
		return err
	}
	w, h := bitmap.Size()
	v.cropper = &Editor{}
	v.cropper.openCropper(v.id, v.original, bitmap)
	v.cropper.cropImage = func(_, _ string, r image.Rectangle) {
		crop := &whiteboard.ImageCrop{X: float64(r.Min.X), Y: float64(r.Min.Y), Width: float64(r.Dx()), Height: float64(r.Dy()), NaturalWidth: float64(w), NaturalHeight: float64(h)}
		drawing, err := NewImageAnnotation(raw, crop, whiteboard.Point{1, 1})
		if err != nil {
			v.problem = err.Error()
			return
		}
		v.drawing, v.problem = drawing, ""
	}
	return nil
}

func (e *Editor) editPicture(id, src string, annotate bool, o Options) {
	v := &e.pictureEdit
	*v = pictureEdit{open: true, id: id, original: src, draft: src, focus: true, annotating: annotate}
	if !annotate {
		return
	}
	data, err := o.ReadPicture(src)
	if err == nil {
		v.drawing, err = NewImageAnnotation(data, nil, whiteboard.Point{1, 1})
	}
	if err != nil {
		v.problem = err.Error()
	}
}
func (v *pictureEdit) transform(mode int) error {
	raw, err := v.drawing.PNG()
	if err != nil {
		return err
	}
	src, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dw, dh := w, h
	if mode == 0 {
		dw, dh = h, w
	}
	out := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := range h {
		for x := range w {
			dx, dy := h-1-y, x
			if mode == 1 {
				dx, dy = w-1-x, y
			} else if mode == 2 {
				dx, dy = x, h-1-y
			}
			out.Set(dx, dy, src.At(x, y))
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, out); err != nil {
		return err
	}
	drawing, err := NewImageAnnotation(buf.Bytes(), nil, whiteboard.Point{1, 1})
	if err == nil {
		v.drawing = drawing
	}
	return err
}
func (e *Editor) pictureEditor(c *ui.Context, o Options) {
	v := &e.pictureEdit
	if !v.open {
		if v.drawing != nil {
			*v = pictureEdit{}
		}
		return
	}
	if v.cropper != nil {
		if v.cropper.cropper.open && !e.ReadOnly {
			v.cropper.page = e.page
			v.cropper.cropView(c)
			return
		}
		v.cropper = nil
	}
	w, h := c.Size()
	floatingDialog(c, "picture-edit", &v.open, &v.popup, e.page.Scrim, func(backdrop, panel ui.Element, drag func(string, func())) {
		if !v.annotating {
			w = min(w, 644)
			h = min(h, 394)
		}
		panel.Size(max(200, w-48), max(140, h-48)).Padding(16).Gap(12).Radius(12).Background(c.Theme().Background).Border(1, c.Theme().Border)
		closeView := func() { v.open = false; e.RequestFocus = true }
		ui.Row(c).Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
			if v.annotating && v.drawing != nil {
				if chrome.Button(c, i18n.T("裁剪")).Disabled(e.ReadOnly || v.drawing.Composing()).Clicked() {
					if err := v.startCrop(); err != nil {
						v.problem = err.Error()
					}
				}
				for i, label := range []string{i18n.T("向右旋转"), i18n.T("水平翻转"), i18n.T("垂直翻转")} {
					if chrome.Button(c, label).Disabled(e.ReadOnly || v.drawing.Composing()).Clicked() {
						if err := v.transform(i); err != nil {
							v.problem = err.Error()
						}
					}
				}
				ui.Spacer(c)
				if chrome.PrimaryButton(c, i18n.T("另存为新附件")).Disabled(e.ReadOnly || o.SavePicture == nil || v.drawing.Composing()).Clicked() {
					data, err := v.drawing.PNG()
					if err == nil {
						err = o.SavePicture(v.id, v.original, data)
					}
					if err != nil {
						v.problem = err.Error()
					} else {
						closeView()
					}
				}
			} else {
				ui.Text(c, i18n.T("图片路径")).FontWeight(600).Grow(1)
				if !v.annotating && chrome.Button(c, i18n.T("复制路径")).Clicked() {
					c.Services().WriteClipboard(v.draft)
				}
			}
			if chrome.Button(c, i18n.T("关闭")).Clicked() {
				closeView()
			}
		})
		if v.problem != "" {
			ui.Text(c, v.problem).TextColor(c.Theme().Danger)
		}
		if v.annotating {
			if v.drawing != nil {
				if o.CheckPicture != nil {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						if chrome.Button(c, i18n.T("检查其他引用")).Disabled(v.references != nil && v.references.busy).Clicked() {
							v.checkReferences(o.CheckPicture)
						}
						if v.references != nil {
							ui.Text(c, v.references.status).Grow(1).MinWidth(0).FontSize(13)
						}
					})
				}
				ImageAnnotationView(c, v.drawing, e.ReadOnly, closeView)
			}
			return
		}
		in := chrome.TextInput(c.Key("path"), &v.draft).Height(32).Label(i18n.T("图片路径"))
		if v.focus {
			v.focus = false
			in.Focus()
		}
		dest := strings.TrimSpace(v.draft)
		var res ImageResource
		if dest != "" && o.LoadImage != nil {
			res = o.LoadImage(dest)
		}
		if res.Bitmap != nil {
			ui.Box(c).Grow(1).MinHeight(0).Draw(func(p *ui.Painter, r ui.Rect) { p.Image(res.Bitmap, r, ui.Contain) })
		} else if !res.Loading {
			ui.Text(c, i18n.T("找不到图片，检查路径后重试")).TextColor(c.Theme().Danger)
		}
		if !e.ReadOnly {
			valid := dest != "" && dest != v.original && !strings.ContainsAny(dest, "\r\n") && res.Bitmap != nil
			if (chrome.PrimaryButton(c, i18n.T("应用")).Disabled(!valid).Clicked() || in.Submitted()) && valid {
				if e.ReplaceImage(v.id, v.original, dest) {
					closeView()
				} else {
					v.problem = i18n.T("图片已变化，请重新打开")
				}
			}
		}
	})
}

// PictureViewer lets cards use the same annotation tools without opening a document.
type PictureViewer struct{ editor *Editor }

func (v *PictureViewer) Open(src string, data []byte) {
	v.editor = New("")
	v.editor.editPicture("", src, true, Options{ReadPicture: func(string) ([]byte, error) { return data, nil }})
}
func (v *PictureViewer) View(c *ui.Context, save func(string, string, []byte) error, check func(string, func(bool, error))) {
	if v.editor == nil {
		return
	}
	if !v.editor.pictureEdit.open {
		v.editor = nil
		return
	}
	v.editor.page = pageOf(Page{}, c.Theme())
	v.editor.pictureEditor(c, Options{SavePicture: save, CheckPicture: check})
}
