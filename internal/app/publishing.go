package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/clipper"
	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"github.com/OUBIGFA/FreeFolio/internal/watermark"
	"github.com/egoist/mygo/transfer"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type publishingHost interface {
	preferences() *prefs.Prefs
	documentForExport(*document) *model.Document
	sectionExportSnapshot(*document, *model.Document) func() (*model.Document, map[string]string, error)
	backgroundResult(func() func())
	appConfig() Config
	cachedRemoteImagePath(string) string
	trashItem(string) error
	exportWatermark() watermark.Settings
}
type publishingPanel struct {
	host                                                               publishingHost
	open, busy                                                         bool
	popup                                                              appFloatingState
	mode, template, title, subtitle, body, err, result, html, endpoint string
	doc                                                                *model.Document
	source                                                             *document
	width, fontSize                                                    int
	dark                                                               bool
	preview                                                            *ui.Bitmap
	previewEditor                                                      *editor.Editor
	previewImages                                                      map[string]editor.ImageResource
	image                                                              image.Image
	outputDir, builtKey                                                string
	cancel                                                             context.CancelFunc
}

func (p *publishingPanel) show(d *document, mode string) {
	if d == nil || d.ed == nil || d.loadErr != nil {
		return
	}
	p.doc = p.host.documentForExport(d).Clone()
	p.source = d
	p.outputDir = filepath.Dir(d.fullPath())
	p.builtKey = ""
	p.mode = mode
	p.open = true
	p.title = d.title()
	p.subtitle = ""
	p.body = p.doc.PlainText()
	p.width = 820
	p.fontSize = 18
	p.err = ""
	p.result = ""
	p.html = ""
	p.preview = nil
	p.image = nil
	p.template = "note"
	if mode == "poster" {
		p.template = "poster"
		p.width = 720
		p.fontSize = 24
	}
	if p.endpoint == "" {
		p.endpoint = "http://127.0.0.1:36677/upload"
	}
}

func (p *publishingPanel) build() {
	if p.busy || p.doc == nil {
		return
	}
	p.busy = true
	p.err = ""
	p.html = ""
	p.image = nil
	p.preview = nil
	doc := p.doc.Clone()
	expand := p.host.sectionExportSnapshot(p.source, doc)
	spaceCopy := *p.source.space
	source := &document{space: &spaceCopy, rel: p.source.rel}
	key := p.settingsKey()
	mode, template, title, subtitle, body, width, size, dark := p.mode, p.template, p.title, p.subtitle, p.body, p.width, p.fontSize, p.dark
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.host.backgroundResult(func() func() {
		doc, assets, err := expand()
		var htmlResult string
		var bitmap *ui.Bitmap
		var result image.Image
		load := func(u string) ([]byte, string, error) {
			var data []byte
			var e error
			if file := assets[u]; file != "" {
				data, e = os.ReadFile(file)
			} else if isRemoteImage(u) {
				file := p.host.cachedRemoteImagePath(u)
				if file != "" {
					data, e = os.ReadFile(file)
				} else {
					e = errors.New("network image is not saved locally; save it before publishing")
				}
			} else {
				var file string
				file, e = source.localImage(u)
				if e == nil {
					data, e = os.ReadFile(file)
				}
			}
			if e != nil {
				return nil, "", e
			}
			if len(data) > 20<<20 {
				return nil, "", errors.New("publishing image exceeds 20 MiB")
			}
			return data, http.DetectContentType(data), nil
		}
		if err == nil && ctx.Err() == nil {
			if mode == "publish" {
				htmlResult, err = editor.PublishHTML(doc, editor.PublishOptions{Theme: documentTheme(false), Page: pageStyle(false), LoadImage: load})
			} else if template == "poster" || template == "quote" || template == "code" {
				result, err = renderShareCard(template, title, subtitle, body, width, size, dark)
			} else {
				var imageErr error
				plan := editor.PlanLongImage(editor.FromOwnedDocument(doc), editor.LongImageOptions{Editor: editor.Options{Width: float32(width), FontSize: float32(size), Theme: documentTheme(dark), Page: pageStyle(dark), LoadImage: func(u string) editor.ImageResource {
					b, _, e := load(u)
					if e != nil {
						imageErr = e
						return editor.ImageResource{Problem: editor.ImageMissing}
					}
					return decodeImageData(b, true)
				}}, Scale: 1})
				err = plan.Err
				if imageErr != nil {
					err = imageErr
				}
				if err == nil {
					if len(plan.Parts) != 1 {
						err = errors.New("document needs several images; use the long-image export")
					} else {
						result = plan.RenderPart(0)
					}
				}
			}
		}
		if err == nil && result != nil {
			var buf bytes.Buffer
			err = png.Encode(&buf, result)
			if err == nil {
				bitmap, err = ui.DecodeBitmap(buf.Bytes())
			}
		}
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return func() {
			cancel()
			p.busy = false
			p.cancel = nil
			if err != nil {
				p.err = err.Error()
				return
			}
			p.html = htmlResult
			p.builtKey = key
			if htmlResult != "" {
				p.previewEditor = editor.FromDocument(&model.Document{Blocks: []*model.Block{model.NewBlock("raw", htmlResult)}})
				p.previewEditor.ReadOnly = true
				p.previewImages = map[string]editor.ImageResource{}
				for _, match := range publishingImage.FindAllStringSubmatch(htmlResult, -1) {
					parts := strings.SplitN(match[1], ",", 2)
					data, e := base64.StdEncoding.DecodeString(parts[1])
					if e == nil {
						p.previewImages[match[1]] = decodeImageData(data, true)
					}
				}
			}
			p.image = result
			p.preview = bitmap
		}
	})
}

// Card text is measured before drawing; overflowing text is an actionable error,
// never an image that silently loses the end of a note.
func renderShareCard(template, title, subtitle, body string, width, size int, dark bool) (image.Image, error) {
	width = max(360, min(1600, width))
	size = max(12, min(40, size))
	height := width * 4 / 3
	if template == "quote" {
		height = width
	}
	if template == "code" {
		height = width * 3 / 4
	}
	font := "system-ui"
	if template == "code" {
		font = "monospace"
	}
	padding := float32(48)
	content := ui.ShapeText(body, ui.Font{Family: font, Size: float32(size), LineHeight: 1.6}, float32(width)-2*padding)
	_, textHeight := content.Size()
	_, titleHeight := ui.ShapeText(title, ui.Font{Family: "system-ui", Size: float32(size + 10), Weight: 600}, float32(width)-2*padding).Size()
	_, subtitleHeight := ui.ShapeText(subtitle, ui.Font{Family: "system-ui", Size: float32(size - 2)}, float32(width)-2*padding).Size()
	if textHeight+titleHeight+subtitleHeight+2*padding+60 > float32(height) {
		return nil, errors.New("text exceeds card height; shorten it or reduce font size")
	}
	t := documentTheme(dark)
	return ui.Render(func(c *ui.Context) {
		c.SetTheme(t)
		ui.Column(c).Fill().Background(t.Background).Padding(padding).Gap(20).Children(func() {
			ui.Text(c, title).FontSize(float32(size + 10)).FontWeight(600)
			if subtitle != "" {
				ui.Text(c, subtitle).FontSize(float32(size - 2)).TextColor(t.TextMuted)
			}
			ui.Text(c, body).Font(font).FontSize(float32(size)).LineHeight(1.6)
			ui.Spacer(c)
		})
	}, width, height, 1), nil
}

var publishingImage = regexp.MustCompile(`src="(data:image/[^" ]+)"`)

// publishImages invokes only a loopback PicGo-compatible server chosen by the
// user. Uploaded URLs replace publishing copies, never the source document.
func (p *publishingPanel) publishImages() {
	if p.busy || p.html == "" {
		return
	}
	u, err := url.Parse(p.endpoint)
	if err != nil || u.Scheme != "http" || !net.ParseIP(u.Hostname()).IsLoopback() || u.User != nil {
		p.err = i18n.T("请使用本机 PicGo HTTP 地址")
		return
	}
	content, endpoint := p.html, p.endpoint
	dir := filepath.Join(p.host.appConfig().ConfigDir, "publish-copies")
	p.busy = true
	p.err = ""
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.host.backgroundResult(func() func() {
		var paths []string
		var originals []string
		var err error
		for i, match := range publishingImage.FindAllStringSubmatch(content, -1) {
			if slicesContains(originals, match[1]) {
				continue
			}
			parts := strings.SplitN(match[1], ",", 2)
			data, e := base64.StdEncoding.DecodeString(parts[1])
			if e != nil {
				err = e
				break
			}
			if e = os.MkdirAll(dir, 0700); e != nil {
				err = e
				break
			}
			ext := ".png"
			if strings.Contains(parts[0], "jpeg") {
				ext = ".jpg"
			} else if strings.Contains(parts[0], "gif") {
				ext = ".gif"
			} else if strings.Contains(parts[0], "webp") {
				ext = ".webp"
			}
			file := filepath.Join(dir, fmt.Sprintf("publish-%d-%d%s", time.Now().UnixNano(), i, ext))
			if e = fsutil.CreateFileAtomic(file, data, 0600); e != nil {
				err = e
				break
			}
			paths = append(paths, file)
			originals = append(originals, match[1])
		}
		if err == nil && len(paths) > 0 {
			payload, _ := json.Marshal(map[string]any{"list": paths})
			req, e := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
			if e != nil {
				err = e
			} else {
				req.Header.Set("Content-Type", "application/json")
				client := &http.Client{Timeout: 2 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("upload redirect refused") }}
				resp, e := client.Do(req)
				if e != nil {
					err = e
				} else {
					var result struct {
						Success bool     `json:"success"`
						Result  []string `json:"result"`
					}
					e = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result)
					resp.Body.Close()
					if e != nil {
						err = e
					} else if resp.StatusCode != 200 || !result.Success || len(result.Result) != len(paths) {
						err = errors.New("image host did not confirm every image")
					} else {
						for i, target := range result.Result {
							parsed, e := url.Parse(target)
							if e != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
								err = errors.New("image host returned an invalid public URL")
								break
							}
							content = strings.ReplaceAll(content, originals[i], strings.ReplaceAll(target, "&", "&amp;"))
						}
					}
				}
			}
		}
		return func() {
			cancel()
			p.busy = false
			p.cancel = nil
			for _, file := range paths {
				if e := p.host.trashItem(file); e != nil && err == nil {
					err = e
				}
			}
			if err != nil {
				p.err = err.Error()
			} else {
				p.html = content
			}
		}
	})
}
func slicesContains(items []string, s string) bool {
	for _, item := range items {
		if item == s {
			return true
		}
	}
	return false
}

func (p *publishingPanel) save(kind string) {
	if p.busy || p.source == nil || p.builtKey != p.settingsKey() {
		return
	}
	var data []byte
	var err error
	ext := "." + kind
	if kind == "html" {
		data = []byte("<!doctype html><meta charset=\"utf-8\">" + p.html)
	} else {
		if p.image == nil {
			return
		}
		var out bytes.Buffer
		// The saved picture carries the export watermark; the preview
		// shows the card as it is.
		img, markErr := editor.ApplyWatermark(p.image, p.host.exportWatermark())
		switch {
		case markErr != nil:
			err = markErr
		case kind == "jpg":
			err = jpeg.Encode(&out, img, &jpeg.Options{Quality: 95})
		default:
			err = png.Encode(&out, img)
		}
		data = out.Bytes()
	}
	if err != nil {
		p.err = err.Error()
		return
	}
	dir := p.outputDir
	base := clipper.SafeDocTitle(p.title)
	if base == "" {
		base = "Share"
	}
	for i := 1; i < 10000; i++ {
		name := fmt.Sprintf("%s-share-%d%s", base, i, ext)
		file := filepath.Join(dir, name)
		err = fsutil.CreateFileAtomic(file, data, 0600)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			p.err = err.Error()
		} else {
			p.result = file
		}
		return
	}
}

func (p *publishingPanel) view(c *ui.Context) {
	if !p.open {
		return
	}
	w, h := c.Size()
	t := c.Theme()
	ready := p.builtKey != "" && p.builtKey == p.settingsKey() && !p.busy
	templateChoices := []struct{ id, label string }{{"note", "完整笔记"}, {"poster", "海报"}, {"quote", "摘录卡片"}, {"code", "代码卡片"}}
	templateLabel := i18n.T("完整笔记")
	for _, v := range templateChoices {
		if v.id == p.template {
			templateLabel = i18n.T(v.label)
			break
		}
	}
	titleText := i18n.T("分享图片与海报")
	headIcon := iconImage
	if p.mode == "publish" {
		titleText = i18n.T("带排版复制")
		headIcon = iconCopy
	}
	styledFloatingModal(c, "publishing", &p.open, &p.popup, func(drag func(string, func()), pin func(string)) {
		ui.Column(c).Width(min(960, max(240, w-88))).MaxHeight(max(220, h-88)).Gap(16).Children(func() {
			modalHeader(c, "publishing-head", headIcon, titleText, drag, pin, nil, func() { p.open = false })
			ui.Scroll(c.Key("publishing-body")).Grow(1).MinHeight(0).PaddingEnd(scrollbarGutter).Gap(12).Children(func() {
				modalCard(c, "publishing-config").Children(func() {
					ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
						chrome.TextInput(c.Key("title"), &p.title).Label(i18n.T("标题")).Grow(1).MinWidth(0)
						if p.mode != "publish" {
							chrome.MenuButton(c.Key("template"), templateLabel, func(m *ui.Menu) {
								for _, v := range templateChoices {
									if m.Item(i18n.T(v.label)).Checked(p.template == v.id).Chosen() {
										p.template = v.id
										p.preview = nil
										p.image = nil
									}
								}
							}).Label(i18n.T("版式模板"))
						} else if chrome.Button(c, i18n.T("生成预览")).Disabled(p.busy).Shrink(0).Clicked() {
							p.build()
						}
					})
					if p.mode != "publish" {
						ui.Row(c).Gap(12).Wrap().AlignItems(ui.Center).Children(func() {
							chrome.MenuButton(c.Key("pub-width"), fmt.Sprintf("%d px", p.width), func(m *ui.Menu) {
								for _, v := range []int{480, 720, 1080} {
									if m.Item(fmt.Sprintf("%d px", v)).Checked(p.width == v).Chosen() {
										p.width = v
									}
								}
							}).Label(i18n.T("宽度"))
							chrome.MenuButton(c.Key("pub-size"), fmt.Sprintf("%d px", p.fontSize), func(m *ui.Menu) {
								for _, v := range []int{14, 18, 24, 32} {
									if m.Item(fmt.Sprintf("%d px", v)).Checked(p.fontSize == v).Chosen() {
										p.fontSize = v
									}
								}
							}).Label(i18n.T("字号"))
							chrome.InlineSwitch(c, &p.dark, i18n.T("深色"))
							ui.Spacer(c)
							if chrome.Button(c, i18n.T("生成预览")).Disabled(p.busy).Clicked() {
								p.build()
							}
						})
						if p.template != "note" {
							chrome.TextInput(c.Key("subtitle"), &p.subtitle).Label(i18n.T("副标题")).Placeholder(i18n.T("副标题"))
							ui.TextArea(c.Key("body"), &p.body).Height(104).Label(i18n.T("卡片正文"))
						}
					}
				})
				if p.busy {
					modalCard(c, "publishing-busy").Children(func() {
						ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
							ui.Spinner(c).TextColor(t.Accent)
							ui.Text(c, i18n.T("正在生成预览")).FontSize(13).TextColor(t.TextMuted).Grow(1)
							if chrome.Button(c, i18n.T("取消")).Clicked() && p.cancel != nil {
								p.cancel()
							}
						})
					})
				}
				if p.preview != nil {
					bw, bh := p.preview.Size()
					modalCard(c, "publishing-preview").Children(func() {
						// The body already scrolls; a nested scroll would clip the card
						// against the footer and trap the wheel.
						ui.Column(c.Key("preview")).AlignItems(ui.Center).Children(func() {
							imgW := min(float32(600), max(240, w-120))
							ui.Image(c, p.preview).Width(imgW).Height(imgW * float32(bh) / float32(bw))
						})
					})
				}
				if p.html != "" {
					if p.previewEditor != nil {
						// The publishing copy has fixed light-paper colors. Its native
						// preview must use the same paper even when the app is dark.
						paper := documentTheme(false)
						modalCard(c, "publishing-html-preview").Background(paper.Background).Children(func() {
							ui.Themed(c.Key("html-preview"), paper).MinHeight(140).MaxHeight(max(160, h-420)).Children(func() {
								editor.View(c, p.previewEditor, editor.Options{
									Width: min(880, max(240, w-120)), Column: -1, Theme: paper, Page: pageStyle(false),
									NoStickyTableHeaders: p.host.preferences().NoStickyTableHeaders,
									LoadImage:            func(u string) editor.ImageResource { return p.previewImages[u] },
								})
							})
						})
					}
					modalCard(c, "publishing-picgo").Children(func() {
						ui.Text(c, i18n.T("本地图片已嵌入副本，公众号等平台可能需要公开图片地址")).FontSize(12).TextColor(t.TextMuted)
						ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
							chrome.TextInput(c.Key("picgo"), &p.endpoint).Label("PicGo").Grow(1).MinWidth(0)
							if chrome.Button(c, i18n.T("上传图片并替换发布副本链接")).Disabled(p.busy).Shrink(0).Clicked() {
								p.publishImages()
							}
						})
						ui.Text(c, i18n.T("上传后图片可被公开访问，原笔记不会修改")).FontSize(12).TextColor(t.TextMuted)
					})
				}
				if p.err != "" {
					modalBanner(c, "publishing-err", p.err, "danger", nil)
				}
				if p.result != "" {
					modalBanner(c, "publishing-result", p.result, "success", nil)
				}
			})
			ui.Row(c).Shrink(0).Gap(12).AlignItems(ui.Center).Children(func() {
				if chrome.Button(c, i18n.T("关闭")).Clicked() {
					p.open = false
				}
				ui.Spacer(c)
				if p.mode == "publish" {
					if chrome.Button(c, i18n.T("导出发布 HTML")).Disabled(p.html == "" || !ready).Clicked() {
						p.save("html")
					}
					if chrome.PrimaryButton(c, i18n.T("复制排版内容")).Disabled(p.html == "" || !ready).Clicked() {
						c.Services().WriteClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.HTML, []byte(p.html)), transfer.Bytes(transfer.Text, []byte(p.doc.PlainText())))))
					}
				} else {
					for _, kind := range []string{"png", "jpg"} {
						if chrome.Button(c, strings.ToUpper(kind)).Disabled(p.image == nil || !ready).Clicked() {
							p.save(kind)
						}
					}
					if chrome.PrimaryButton(c, i18n.T("复制图片")).Disabled(p.image == nil || !ready).Clicked() {
						var b bytes.Buffer
						if err := png.Encode(&b, p.image); err != nil {
							p.err = err.Error()
						} else {
							c.Services().WriteClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, b.Bytes()))))
						}
					}
				}
			})
		})
	})
}

func (p *publishingPanel) settingsKey() string {
	return fmt.Sprintf("%s\x00%s\x00%s\x00%s\x00%s\x00%d/%d/%t", p.mode, p.template, p.title, p.subtitle, p.body, p.width, p.fontSize, p.dark)
}
