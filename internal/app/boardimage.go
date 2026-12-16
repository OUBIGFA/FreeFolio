package app

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"maps"
	"path"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/watermark"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// boardImageHost is what the whiteboard image windows need from the app.
type boardImageHost interface {
	backgroundResult(work func() func())
	boardFileReader(d *document) func(string) ([]byte, error)
	boardOptionsWith(theme *ui.Theme, d *document) editor.BoardOptions
	interfaceFont() string
	makeWindow(title string, view func(*ui.Context), close func() bool) windowHandle
	markSelfWrite(full string)
	retireClosedDocuments(candidates ...*document)
	exportWatermark() watermark.Settings
}

// boardImageFeature keeps the whiteboard image viewer and annotator windows.
type boardImageFeature struct {
	host    boardImageHost
	windows []*boardImageWindow
}

type boardImageWindow struct {
	exportPath                                     string
	sourceKey                                      string
	win                                            windowHandle
	doc                                            *document
	nodeID                                         string
	image                                          *editor.ImageAnnotation
	editing, loading, saving, closed, confirmClose bool
	pinned                                         bool
	confirmPopup                                   appFloatingState
	savedRevision                                  uint64
	err, message                                   string
}

// viewerPinButton renders the always-on-top toggle shared by floating image
// and 3D preview windows so both use the same size, spacing and accent state.
func viewerPinButton(c *ui.Context, key string, pinned bool) ui.Element {
	t := c.Theme()
	label := i18n.T("置顶窗口")
	if pinned {
		label = i18n.T("取消置顶")
	}
	return quietButton(c, key, func(b ui.Element) ui.Element {
		b = b.Size(30, 30).Padding(0).Center().Radius(controlRadius).
			Label(label).Tooltip(label).Checked(pinned)
		iconCol := t.TextMuted
		if pinned {
			b = b.Background(t.Accent.Alpha(0.10))
			iconCol = t.Accent
		}
		return b.Children(func() { ui.Icon(c, iconPin).FontSize(16).TextColor(iconCol) })
	})
}

func (bi *boardImageFeature) openBoardImage(d *document, id string, edit bool) {
	bi.openBoardImageAt(d, id, edit, -1)
}

// An explicit history index opens that original attachment without selecting
// it as the node's output. The viewer keeps its own immutable source key.
func (bi *boardImageFeature) openBoardImageAt(d *document, id string, edit bool, index int) {
	if d == nil || d.board == nil {
		return
	}
	e := d.board.Scene.ElementByID(id)
	n := whiteboard.AINodeOf(e)
	if n == nil {
		return
	}
	if edit && (d.ed.ReadOnly || e.Locked || d.board.AIRunning()) {
		return
	}
	var rel, dataURL string
	var crop *whiteboard.ImageCrop
	flip := whiteboard.Point{1, 1}
	if n.Role == whiteboard.AIImageInput {
		f := d.board.Scene.Files[e.FileID]
		if f == nil {
			return
		}
		rel, dataURL = f.Path, f.DataURL
		if e.Crop != nil {
			v := *e.Crop
			crop = &v
		}
		flip = e.Scale
	} else {
		out := n.Output()
		if index >= 0 {
			if !n.ImageHistory() || index >= len(n.Outputs) {
				return
			}
			out = &n.Outputs[index]
		}
		if out == nil || out.Kind != "image" {
			return
		}
		if index < 0 {
			rel = d.board.DisplayedAIImage(id)
		}
		if rel == "" {
			rel = out.Path
		}
	}
	key, _ := json.Marshal([]any{rel, dataURL, crop, flip})
	for _, w := range bi.windows {
		if w.doc == d && w.nodeID == id && w.sourceKey == string(key) && !w.closed {
			w.editing = w.editing || edit
			if w.win != nil {
				w.win.Focus()
			}
			return
		}
	}
	w := &boardImageWindow{doc: d, nodeID: id, sourceKey: string(key), editing: edit, loading: true}
	if n.ImageHistory() || n.Role == whiteboard.AICutout || n.Role == whiteboard.AIUpscale {
		w.exportPath = rel
	}
	bi.windows = append(bi.windows, w)
	w.win = bi.host.makeWindow(i18n.T("图片查看与标注"), func(c *ui.Context) { bi.boardImageView(c, w) }, func() bool { return bi.closeBoardImage(w) })
	watchViewerOutsidePress(w.win, func() { bi.dismissBoardImageOutside(w) })
	read := bi.host.boardFileReader(d)
	bi.host.backgroundResult(func() func() {
		var data []byte
		var err error
		if dataURL != "" {
			_, encoded, ok := strings.Cut(dataURL, ",")
			if !ok {
				err = errors.New(i18n.T("图片数据无效"))
			} else {
				data, err = base64.StdEncoding.DecodeString(encoded)
			}
		} else {
			data, err = read(rel)
		}
		var annotation *editor.ImageAnnotation
		if err == nil {
			annotation, err = editor.NewImageAnnotation(data, crop, flip)
		}
		return func() {
			if w.closed {
				return
			}
			w.loading = false
			if err != nil {
				w.err = err.Error()
			} else {
				w.image = annotation
				if w.editing {
					w.image.Board.Tool = editor.ToolFreedraw
				}
				w.image.Board.RequestFocus = true
			}
			bi.redrawBoardImage(w)
		}
	})
}

func (bi *boardImageFeature) redrawBoardImage(w *boardImageWindow) {
	if win, ok := w.win.(*mygo.Window); ok {
		win.Update(func() {})
	}
}

// saveBoardImageCopy saves the original picture, or with the export
// watermark when one is set: a marked JPEG stays JPEG and anything else
// becomes PNG, so the suggested name takes the extension it will have.
func saveBoardImageCopy(rel string, read func(string) ([]byte, error), choose func(string) (string, error), mark watermark.Settings) error {
	name := path.Base(unescapeImagePath(rel))
	if mark.Active() {
		if ext := strings.ToLower(path.Ext(name)); ext != ".png" && ext != ".jpg" && ext != ".jpeg" {
			name = strings.TrimSuffix(name, path.Ext(name)) + ".png"
		}
	}
	dest, err := choose(name)
	if err != nil || dest == "" {
		return err
	}
	data, err := read(rel)
	if err != nil {
		return err
	}
	if data, _, err = editor.WatermarkFile(data, mark); err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(dest, data, 0644)
}

func (bi *boardImageFeature) saveBoardImageAs(parent *mygo.Window, rel string, read func(string) ([]byte, error), done func(error)) {
	title := i18n.T("图片另存为")
	mark := bi.host.exportWatermark()
	bi.host.backgroundResult(func() func() {
		err := saveBoardImageCopy(rel, read, func(name string) (string, error) {
			return mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: parent, Title: title, DefaultPath: name})
		}, mark)
		return func() { done(err) }
	})
}

func (bi *boardImageFeature) dismissBoardImageOutside(w *boardImageWindow) {
	// Only passive unpinned viewing dismisses automatically. Pinned windows,
	// annotation and save sessions keep their window open.
	if !w.closed && !w.pinned && !w.editing && !w.saving && !w.confirmClose && w.win != nil {
		w.win.Close()
	}
}
func (w *boardImageWindow) dirty() bool {
	return w.image != nil && (w.image.Composing() || w.image.Board.Revision() != w.savedRevision)
}
func (bi *boardImageFeature) closeBoardImage(w *boardImageWindow) bool {
	if w.saving {
		return false
	}
	if w.dirty() {
		w.confirmClose = true
		bi.redrawBoardImage(w)
		return false
	}
	w.closed = true
	for i, x := range bi.windows {
		if x == w {
			bi.windows = append(bi.windows[:i], bi.windows[i+1:]...)
			break
		}
	}
	bi.host.retireClosedDocuments(w.doc)
	return true
}
func (bi *boardImageFeature) discardBoardImage(w *boardImageWindow) {
	w.image.DiscardComposition()
	w.savedRevision = w.image.Board.Revision()
	w.confirmClose = false
	if w.win != nil {
		w.win.Close()
	}
}

func (bi *boardImageFeature) saveBoardImage(w *boardImageWindow, generate bool) {
	if w.image == nil || w.saving {
		return
	}
	d := w.doc
	source := d.board.Scene.ElementByID(w.nodeID)
	if d.closed.Load() || d.ed.ReadOnly || source == nil || source.IsDeleted || source.Locked || d.board.AIRunning() {
		w.err = i18n.T("原节点已删除、锁定或白板为只读")
		return
	}
	snap, err := w.image.Snapshot()
	if err != nil {
		w.err = err.Error()
		return
	}
	w.saving = true
	w.err = ""
	revision := w.image.Board.Revision()
	closeAfter := w.confirmClose
	spaceCopy := *d.space
	spaceCopy.ExternalFiles = maps.Clone(d.space.ExternalFiles)
	target := &document{space: &spaceCopy, rel: d.rel}
	bi.host.backgroundResult(func() func() {
		png, err := snap.PNG()
		var rel string
		var cfg image.Config
		var written string
		if err == nil {
			cfg, _, err = image.DecodeConfig(bytes.NewReader(png))
		}
		if err == nil {
			rel, err = writeAssetForTarget(target, path.Dir(target.rel), "annotated-image.png", png, func(full string) { written = full })
		}
		return func() {
			w.saving = false
			if written != "" {
				bi.host.markSelfWrite(written)
			}
			if w.closed {
				return
			}
			if err != nil {
				w.err = err.Error()
				bi.redrawBoardImage(w)
				return
			}
			source := d.board.Scene.ElementByID(w.nodeID)
			if d.ed.ReadOnly || source == nil || source.IsDeleted || source.Locked || d.board.AIRunning() || d.rel != target.rel || d.space.Root != target.space.Root {
				w.err = i18n.T("白板状态已变化，标注副本已保留在附件中") + " " + rel
				bi.redrawBoardImage(w)
				return
			}
			_, _, err = d.board.AddAnnotatedReference(w.nodeID, rel, cfg.Width, cfg.Height, generate, bi.host.boardOptionsWith(nil, d))
			if err != nil {
				w.err = err.Error()
			} else {
				w.savedRevision = revision
				w.message = i18n.T("标注参考图已加入白板；原图保留")
				if generate {
					w.message = i18n.T("标注参考图已连接到新生图节点；填写指令后点击运行节点")
				}
			}
			w.confirmClose = false
			bi.redrawBoardImage(w)
			if err == nil && closeAfter && w.win != nil {
				w.win.Close()
			}
		}
	})
}

func (bi *boardImageFeature) boardImageView(c *ui.Context, w *boardImageWindow) {
	c.Root().Font(bi.host.interfaceFont())
	t := c.Theme()
	c.Root().Background(t.Background)
	bar := c.TitleBar()
	d := w.doc
	source := d.board.Scene.ElementByID(w.nodeID)
	canEdit := !d.ed.ReadOnly && source != nil && !source.IsDeleted && !source.Locked && !d.board.AIRunning()

	pill := func(key, text string, bg, fg, border ui.Color) {
		b := ui.Row(c.Key(key)).Padding(4, 12).Radius(8).Background(bg).AlignItems(ui.Center).Shrink(0)
		if border != ui.Transparent {
			b.Border(1, border)
		}
		b.Children(func() {
			ui.Text(c, text).FontSize(11.5).FontWeight(500).TextColor(fg).SingleLine()
		})
	}

	ui.Column(c.Key("board-image-window")).Fill().Background(t.Background).Children(func() {
		ui.Row(c.Key("board-image-header")).Height(max(52, bar.Height)).Background(t.Surface).
			Padding(0, bar.Right+16, 0, bar.Left+16).Gap(16).AlignItems(ui.Center).DragWindow().Children(func() {
			ui.Row(c.Key("board-image-title-group")).Grow(1).MinWidth(0).Gap(16).AlignItems(ui.Center).Children(func() {
				badgeIcon := iconImage
				title := i18n.T("图片查看")
				if w.editing {
					badgeIcon = iconPencil
					title = i18n.T("图片标注")
				}
				ui.Box(c.Key("board-image-badge")).Size(28, 28).Radius(8).Shrink(0).Center().
					Background(t.Accent.Alpha(0.10)).Children(func() {
					ui.Icon(c, badgeIcon).FontSize(15).TextColor(t.Accent)
				})
				ui.Text(c, title).FontSize(14).FontWeight(600).SingleLine()
				if w.image != nil {
					pill("board-image-dims", fmt.Sprintf("%d × %d", w.image.Width, w.image.Height), t.Background, t.TextMuted, t.Border.Alpha(0.75))
				}
				if !canEdit {
					ui.Row(c.Key("board-image-readonly")).Padding(4, 12).Gap(8).Radius(8).Background(t.Background).AlignItems(ui.Center).Shrink(0).Children(func() {
						ui.Icon(c, iconLocked).FontSize(11).TextColor(t.TextMuted)
						ui.Text(c, i18n.T("只读")).FontSize(11.5).FontWeight(500).TextColor(t.TextMuted).SingleLine()
					})
				}
				if w.editing && w.dirty() {
					pill("board-image-dirty", i18n.T("未保存"), t.Accent.Alpha(0.12), t.Accent, ui.Transparent)
				}
			})
			ui.Row(c.Key("board-image-actions")).Shrink(0).Gap(12).AlignItems(ui.Center).Children(func() {
				if viewerPinButton(c, "board-image-pin", w.pinned).Clicked() {
					w.pinned = !w.pinned
					if w.win != nil {
						w.win.SetAlwaysOnTop(w.pinned)
					}
				}
				if !w.editing {
					if w.exportPath != "" && chrome.Button(c.Key("save-image-as"), i18n.T("另存为")).Label(i18n.T("图片另存为")).Disabled(w.saving || w.loading).Clicked() {
						w.saving, w.err = true, ""
						parent, _ := w.win.(*mygo.Window)
						bi.saveBoardImageAs(parent, w.exportPath, bi.host.boardFileReader(w.doc), func(err error) {
							w.saving = false
							if err != nil {
								w.err = fmt.Sprintf(i18n.T("另存为失败；%v"), err)
							}
							bi.redrawBoardImage(w)
						})
					}
					if chrome.PrimaryButton(c.Key("start-image-annotation"), i18n.T("标注图片")).Disabled(!canEdit || w.loading || w.image == nil).Clicked() {
						w.editing = true
						w.image.Board.Tool = editor.ToolFreedraw
						w.image.Board.RequestFocus = true
					}
				} else {
					if chrome.Button(c.Key("save-annotation-reference"), i18n.T("保存为参考图")).Disabled(!canEdit || w.saving || w.loading || w.image == nil).Clicked() {
						bi.saveBoardImage(w, false)
					}
					if chrome.PrimaryButton(c.Key("annotation-generate"), i18n.T("用于生图")).Disabled(!canEdit || w.saving || w.loading || w.image == nil).Clicked() {
						bi.saveBoardImage(w, true)
					}
				}
			})
			if win, ok := w.win.(*mygo.Window); ok && hasAppWindowControls() {
				windowButtons(c, win)
			}
		})

		ui.Box(c.Key("board-image-stage")).Grow(1).MinHeight(0).Background(imageStageBg(t)).Clip().Children(func() {
			if w.loading {
				ui.Column(c.Key("board-image-loading")).Fill().Center().Gap(16).Children(func() {
					ui.Spinner(c.Key("board-image-spinner")).TextColor(t.Accent).Label(i18n.T("正在加载图片"))
					ui.Text(c, i18n.T("正在加载图片")).FontSize(13).TextColor(t.TextMuted)
				})
				c.After(50 * time.Millisecond)
				return
			}
			if w.image == nil {
				ui.Column(c.Key("board-image-empty")).Fill().Center().Padding(36).Children(func() {
					ui.Column(c).MaxWidth(360).Padding(32).Gap(20).AlignItems(ui.Center).Background(t.Surface).Radius(panelRadius).Children(func() {
						ui.Box(c).Size(24, 24).Center().Children(func() {
							ui.Icon(c, iconAlert).FontSize(18).TextColor(t.Danger)
						})
						errText := w.err
						if errText == "" {
							errText = i18n.T("无法显示图片")
						}
						ui.Text(c, errText).FontSize(13).TextColor(t.Danger).LineHeight(1.45)
						if chrome.Button(c.Key("board-image-close-err"), i18n.T("关闭")).Clicked() && w.win != nil {
							w.win.Close()
						}
					})
				})
				return
			}

			var dismiss func()
			if !w.editing && !w.saving && w.win != nil {
				dismiss = func() { w.win.Close() }
			}
			editor.ImageAnnotationView(c, w.image, !w.editing || !canEdit || w.saving, dismiss)

			if w.saving || w.err != "" || w.message != "" {
				borderCol := t.Border
				switch {
				case w.err != "":
					borderCol = t.Danger.Alpha(0.55)
				case w.message != "":
					borderCol = t.Success.Alpha(0.5)
				}
				ui.Row(c.Key("board-image-status")).Absolute().Top(12).Right(12).MaxWidth(380).Padding(12, 20).Gap(12).
					AlignItems(ui.Center).Background(t.Surface).Border(1, borderCol).Radius(8).
					Shadow(0, 8, 24, 0, floatShadow(t)).Children(func() {
					switch {
					case w.saving:
						ui.Spinner(c.Key("board-image-save-spinner")).TextColor(t.Accent).Label(i18n.T("正在保存标注图片"))
						ui.Text(c, i18n.T("正在保存标注图片")).FontSize(12.5).Grow(1).MinWidth(0)
						c.After(50 * time.Millisecond)
					case w.err != "":
						ui.Icon(c, iconAlert).FontSize(14).TextColor(t.Danger).Shrink(0)
						ui.Text(c, w.err).FontSize(12.5).TextColor(t.Danger).Grow(1).MinWidth(0).LineHeight(1.4)
					default:
						ui.Icon(c, iconCheck).FontSize(14).TextColor(t.Success).Shrink(0)
						ui.Text(c, w.message).FontSize(12.5).TextColor(t.Text).Grow(1).MinWidth(0).LineHeight(1.4)
					}
					if !w.saving {
						if iconButton(c, "board-image-status-close", iconX, i18n.T("关闭"), i18n.T("关闭"), false).Size(22, 22).Clicked() {
							w.err = ""
							w.message = ""
						}
					}
				})
			}

			hint := i18n.T("滚轮缩放 · 拖动查看 · 按 Esc 关闭")
			if w.pinned {
				hint = i18n.T("滚轮缩放 · 拖动查看 · 窗口已置顶 · 按 Esc 关闭")
			} else if viewerOutsidePressSupported {
				hint = i18n.T("滚轮缩放 · 拖动查看 · 点击窗口外或按 Esc 关闭")
			}
			if w.editing {
				hint = i18n.T("滚轮缩放 · 拖动查看 · 标注后保存副本，原图不变")
			}
			if max(w.image.Width, w.image.Height) > 4096 {
				hint += " · " + i18n.T("导出上限 4096 像素")
			}
			ui.Row(c.Key("board-image-hint")).Absolute().Bottom(12).Right(12).Padding(8, 16).Radius(8).
				Background(t.Surface.Alpha(0.92)).AlignItems(ui.Center).Children(func() {
				ui.Text(c, hint).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
			})
		})
	})
	if w.confirmClose {
		styledFloatingModal(c, "annotation-unsaved", &w.confirmClose, &w.confirmPopup, func(drag func(string, func()), pin func(string)) {
			ui.Column(c).Width(380).Gap(20).Children(func() {
				ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
					drag("annotation-unsaved-drag", func() {
						ui.Box(c).Size(24, 24).Center().Shrink(0).Children(func() {
							ui.Icon(c, iconAlert).FontSize(17).TextColor(t.Warning)
						})
						ui.Text(c, i18n.T("标注尚未保存")).FontSize(16).FontWeight(600).Grow(1).MinWidth(0).SingleLine()
					})
					pin("annotation-unsaved-pin")
				})
				ui.Text(c, i18n.T("保存为参考图后关闭，或放弃这次标注")).FontSize(13).TextColor(t.TextMuted).LineHeight(1.5)
				ui.Row(c).Gap(12).Justify(ui.End).Children(func() {
					if chrome.Button(c, i18n.T("继续编辑")).Clicked() {
						w.confirmClose = false
					}
					if chrome.Button(c, i18n.T("放弃标注")).Clicked() {
						bi.discardBoardImage(w)
					}
					if chrome.PrimaryButton(c, i18n.T("保存并关闭")).Disabled(!canEdit || w.saving).Clicked() {
						bi.saveBoardImage(w, false)
					}
				})
			})
		})
	}
}
