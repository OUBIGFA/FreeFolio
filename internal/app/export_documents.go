package app

import (
	"bytes"
	"errors"
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"image"
	"image/jpeg"
	"image/png"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/docx"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/pdfdoc"
	"github.com/OUBIGFA/FreeFolio/internal/tex"
	"github.com/OUBIGFA/FreeFolio/internal/watermark"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
)

type documentExportHost interface {
	preferences() *prefs.Prefs
	showPublishing(*document, string)
	documentForExport(*document) *model.Document
	sectionExportSnapshot(*document, *model.Document) func() (*model.Document, map[string]string, error)
	paperIsDark() bool
	backgroundResult(func() func())
	refreshTree()
	cachedRemoteImagePath(string) string
	exportWatermark() watermark.Settings
}

type documentExports struct {
	host       documentExportHost
	open, busy bool
	popup      appFloatingState
	err        string
	files      []string
	width      int
	appearance string
	cancel     *atomic.Bool
	copyTo     *ui.Services
}

func (x *documentExports) eligible(d *document) bool {
	return d != nil && d.loadErr == nil && !d.isPDF() && !d.isMDZ()
}

func (x *documentExports) start(d *document, kind string) {
	if x.busy || !x.eligible(d) {
		return
	}
	d.ed.UnmarkText()
	doc := x.host.documentForExport(d).Clone()
	expandSections := x.host.sectionExportSnapshot(d, doc)
	sp := *d.space
	sp.ExternalFiles = maps.Clone(sp.ExternalFiles)
	source := &document{space: &sp, rel: d.rel}
	dir := filepath.Dir(d.fullPath())
	title := d.title()
	dark := x.host.paperIsDark()
	if x.appearance == "light" {
		dark = false
	}
	if x.appearance == "dark" {
		dark = true
	}
	theme := documentTheme(dark)
	pg := pageStyle(dark)
	width := x.width
	if width == 0 {
		width = 820
	}
	remotePath := x.host.cachedRemoteImagePath
	cancel := &atomic.Bool{}
	x.cancel = cancel
	copyTo := x.copyTo
	x.copyTo = nil
	// Image files carry the export watermark; a copy to the clipboard does
	// not, as copies of board pictures do not.
	mark := x.host.exportWatermark()
	if copyTo != nil {
		mark = watermark.Settings{}
	}
	x.open, x.busy, x.err, x.files = true, true, "", nil
	var board *whiteboard.Scene
	if d.board != nil {
		board = d.board.Scene.Clone()
	}
	latinFont := x.host.preferences().LatinFont
	x.host.backgroundResult(func() func() {
		var files []string
		doc, sectionAssets, err := expandSections()
		var clipboard []byte
		var assetErr error
		loadBytes := func(url string) ([]byte, error) {
			data, e := func() ([]byte, error) {
				if full := sectionAssets[url]; full != "" {
					return os.ReadFile(full)
				}
				if isRemoteImage(url) {
					return os.ReadFile(remotePath(url))
				}
				full, e := source.localImage(url)
				if e != nil {
					return nil, e
				}
				return os.ReadFile(full)
			}()
			if e != nil {
				assetErr = errors.Join(assetErr, fmt.Errorf("%s: %w", url, e))
			}
			return data, e
		}
		media := func(data []byte) (*docx.RenderedMedia, error) {
			cfg, _, e := image.DecodeConfig(bytes.NewReader(data))
			if e != nil {
				return nil, e
			}
			return &docx.RenderedMedia{Data: data, WidthDIP: float32(cfg.Width), HeightDIP: float32(cfg.Height)}, nil
		}
		loadImage := func(url string) (result *docx.RenderedMedia, err error) {
			defer func() {
				if err != nil {
					assetErr = errors.Join(assetErr, fmt.Errorf("%s: %w", url, err))
				}
			}()
			data, e := loadBytes(url)
			if e != nil {
				return nil, e
			}
			res := decodeImageData(data, true)
			if res.Bitmap == nil {
				return nil, errors.New("image cannot be decoded")
			}
			var out bytes.Buffer
			if e = png.Encode(&out, func() image.Image {
				if im, _, e := image.Decode(bytes.NewReader(data)); e == nil {
					return im
				}
				w, h := res.Bitmap.Size()
				return ui.Render(func(c *ui.Context) { ui.Image(c, res.Bitmap).Size(float32(w), float32(h)) }, w, h, 1)
			}()); e != nil {
				return nil, e
			}
			return media(out.Bytes())
		}
		boardImage := func(raw string, isURL bool) (result *docx.RenderedMedia, err error) {
			defer func() {
				if err != nil {
					assetErr = errors.Join(assetErr, err)
				}
			}()
			if isURL {
				data, e := loadBytes(raw)
				if e != nil {
					return nil, e
				}
				raw = string(data)
			}
			s, e := whiteboard.Decode(raw)
			if e != nil {
				return nil, e
			}
			data, e := editor.BoardPNG(s, editor.BoardOptions{ResolveFile: func(f *whiteboard.FileData) ([]byte, error) { return loadBytes(f.Path) }})
			if e != nil {
				return nil, e
			}
			return media(data)
		}
		publish := func(data []byte, ext string, part int) error {
			if assetErr != nil {
				return assetErr
			}
			if cancel.Load() {
				return docx.ErrCancelled
			}
			if copyTo != nil {
				if part > 0 {
					return errors.New("the document needs several images; export it as files")
				}
				clipboard = data
				return nil
			}
			name := title
			if part > 0 {
				name = fmt.Sprintf("%s %d", title, part+1)
			}
			rel, e := createNumbered(dir, "", name, ext, data)
			if e == nil {
				files = append(files, filepath.Join(dir, rel))
			}
			return e
		}
		if err != nil {
			return func() { x.busy = false; x.err = err.Error() }
		}
		if kind == "docx" {
			opts := docx.Options{LatinFont: latinFont, Title: title, Cancelled: cancel.Load, ShowPageNumbers: true, MathOMML: tex.ToOMML, LoadImage: loadImage, RenderWhiteboardPNG: boardImage}
			opts.LexCode = func(code, lang string) [][]docx.CodeToken {
				runs := editor.LexCodeForDOCX(code, lang, pg)
				out := make([][]docx.CodeToken, len(runs))
				for i, row := range runs {
					for _, t := range row {
						out[i] = append(out[i], docx.CodeToken{Text: t.Text, Color: t.Color, HasCol: t.HasCol, Bold: t.Bold, Italic: t.Italic})
					}
				}
				return out
			}
			opts.RenderMermaidPNG = func(src string) (*docx.RenderedMedia, error) {
				b, w, h, e := editor.RenderMermaidPNG(src, float32(width), theme, pg, 2)
				return &docx.RenderedMedia{Data: b, WidthDIP: w, HeightDIP: h}, e
			}
			opts.RenderMathPNG = func(src string, display bool) (*docx.RenderedMedia, error) {
				b, w, h, e := editor.RenderMathPNG(src, display, 0, float32(width), theme, pg, 2)
				return &docx.RenderedMedia{Data: b, WidthDIP: w, HeightDIP: h}, e
			}
			opts.LoadCoverPNG = func(cover string, y float64) (*docx.RenderedMedia, error) {
				var raw image.Image
				if !strings.HasPrefix(cover, "gradient:") {
					b, e := loadBytes(cover)
					if e != nil {
						return nil, e
					}
					raw, _, e = image.Decode(bytes.NewReader(b))
					if e != nil {
						return nil, e
					}
				}
				b, w, h, e := editor.RenderCoverPNG(cover, y, raw, float32(width), 220, pg, 2)
				return &docx.RenderedMedia{Data: b, WidthDIP: w, HeightDIP: h}, e
			}
			opts.RenderPDFPreviewPNG = func(url string) (*docx.RenderedMedia, string, error) {
				clean, _, _ := strings.Cut(url, "#")
				b, e := loadBytes(clean)
				if e != nil {
					return nil, "", e
				}
				p, e := pdfdoc.OpenBytes(b)
				if e != nil {
					return nil, "", e
				}
				defer p.Close()
				im, e := p.RenderPage(0, width, 0)
				if e != nil {
					return nil, "", e
				}
				var out bytes.Buffer
				e = png.Encode(&out, im)
				if e != nil {
					return nil, "", e
				}
				m, e := media(out.Bytes())
				return m, filepath.Base(clean), e
			}
			if board != nil {
				raw, e := board.Encode()
				if e != nil {
					err = e
				} else {
					b := model.NewBlock("code", raw)
					b.Language = "excalidraw"
					doc.Blocks = []*model.Block{b}
				}
			}
			if err == nil {
				var data []byte
				data, err = docx.Export(doc, opts)
				if err == nil {
					err = publish(data, ".docx", 0)
				}
			}
		} else {
			load := func(url string) editor.ImageResource {
				b, e := loadBytes(url)
				if e != nil {
					return editor.ImageResource{Problem: editor.ImageMissing}
				}
				return decodeImageData(b, true)
			}
			if board != nil {
				raw, e := board.Encode()
				if e != nil {
					err = e
				} else {
					b := model.NewBlock("code", raw)
					b.Language = "excalidraw"
					doc.Blocks = []*model.Block{b}
				}
			}
			if err == nil {
				plan := editor.PlanLongImage(editor.FromOwnedDocument(doc), editor.LongImageOptions{Editor: editor.Options{Width: float32(width), Theme: theme, Page: pg, LoadImage: load, BoardOptions: editor.BoardOptions{ResolveFile: func(f *whiteboard.FileData) ([]byte, error) { return loadBytes(f.Path) }}}, Scale: 2})
				if plan.Err != nil {
					err = plan.Err
				}
				if copyTo != nil && len(plan.Parts) > 1 {
					err = errors.New("the document needs several images; export it as files")
				}
				for i := range plan.Parts {
					if err != nil {
						break
					}
					if cancel.Load() {
						err = docx.ErrCancelled
						break
					}
					var im image.Image = plan.RenderPart(i)
					if im, err = editor.ApplyWatermark(im, mark); err != nil {
						break
					}
					var out bytes.Buffer
					ext := ".png"
					if kind == "jpeg" {
						ext = ".jpg"
						err = jpeg.Encode(&out, im, &jpeg.Options{Quality: 92})
					} else {
						err = png.Encode(&out, im)
					}
					if err == nil {
						err = publish(out.Bytes(), ext, i)
					}
				}
			}
		}
		return func() {
			x.busy = false
			x.files = files
			if err != nil {
				x.err = err.Error()
			}
			if err == nil && copyTo != nil {
				copyTo.WriteClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, clipboard))))
				x.open = false
			}
			x.host.refreshTree()
		}
	})
}

func (x *documentExports) menu(c *ui.Context, m *ui.Menu, d *document) {
	if !x.eligible(d) {
		return
	}
	if m.Item(i18n.T("带排版复制")).Chosen() {
		x.host.showPublishing(d, "publish")
	}
	if m.Item(i18n.T("分享图片与海报")).Chosen() {
		x.host.showPublishing(d, "image")
	}
	if m.Item(i18n.T("导出 Word 文档")).Disabled(x.busy).Chosen() {
		x.start(d, "docx")
	}
	m.Submenu(i18n.T("导出长图片"), func(sub *ui.Menu) {
		for _, width := range []int{480, 820, 1080} {
			if sub.Item(fmt.Sprintf("%d px", width)).Checked(x.width == width || x.width == 0 && width == 820).Chosen() {
				x.width = width
			}
		}
		for _, v := range []struct{ id, label string }{{"", "当前主题"}, {"light", "浅色"}, {"dark", "深色"}} {
			if sub.Item(i18n.T(v.label)).Checked(x.appearance == v.id).Chosen() {
				x.appearance = v.id
			}
		}
		sub.Separator()
		if sub.Item("PNG").Chosen() {
			x.start(d, "png")
		}
		if sub.Item("JPEG").Chosen() {
			x.start(d, "jpeg")
		}
	})
	if c != nil && m.Item(i18n.T("复制为长图片")).Disabled(x.busy).Chosen() {
		services := c.Services()
		x.copyTo = &services
		x.start(d, "png")
	}
}

func (x *documentExports) view(c *ui.Context) {
	if !x.open {
		return
	}
	w, _ := c.Size()
	t := c.Theme()
	var closeFn func()
	if !x.busy {
		closeFn = func() { x.open = false }
	}
	styledFloatingModal(c, "document-export", &x.open, &x.popup, func(drag func(string, func()), pin func(string)) {
		ui.Column(c).Width(min(440, max(240, w-88))).Gap(16).Children(func() {
			modalHeader(c, "export-head", iconDownload, i18n.T("导出文档"), drag, pin, nil, closeFn)
			if x.busy {
				modalBanner(c, "export-busy", i18n.T("正在导出文档"), "accent", nil)
				ui.Row(c).Justify(ui.End).Children(func() {
					if chrome.Button(c, i18n.T("取消")).Clicked() {
						x.cancel.Store(true)
					}
				})
				return
			}
			if x.err != "" {
				modalBanner(c, "export-err", x.err, "danger", nil)
			}
			if len(x.files) > 0 {
				modalCard(c, "export-files").Gap(4).Children(func() {
					for _, file := range x.files {
						row := ui.ButtonBase(c.Key(file)).Height(34).Padding(0, 8).Radius(controlRadius).
							Gap(8).AlignItems(ui.Center).Justify(ui.Start).Focusable().Cursor(ui.CursorPointer).Label(filepath.Base(file)).Tooltip(file)
						if row.Hovered() {
							row.Background(t.SurfaceHover)
						}
						row.Children(func() {
							ui.Icon(c, iconFile).FontSize(14).TextColor(t.TextMuted).Shrink(0)
							ui.Text(c, filepath.Base(file)).FontSize(13).SingleLine().Grow(1).MinWidth(0)
						})
						if row.Clicked() {
							mygo.Shell.ShowItemInFolder(file)
						}
					}
				})
			}
			ui.Row(c).Justify(ui.End).Children(func() {
				if chrome.Button(c, i18n.T("关闭")).Clicked() {
					x.open = false
				}
			})
		})
	})
}
