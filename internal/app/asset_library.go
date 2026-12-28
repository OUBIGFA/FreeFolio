package app

import (
	"context"
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/assetlibrary"
	"github.com/OUBIGFA/FreeFolio/internal/chrome"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/egoist/mygo"
	"golang.org/x/image/draw"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type assetLibraryHost interface {
	boardChanged(*document)
	persistAttachmentLocations(*space.Space) error
	spaces() *space.State
	activeDocument() *document
	residentDocuments() []*document
	backgroundResult(func() func())
	insertLibraryAsset(*document, string)
	openSystemFile(string) bool
}

func libraryCanInsert(d *document) bool {
	return acceptsAttachments(d) || d != nil && d.board != nil && d.loadErr == nil && !d.ed.ReadOnly && !d.board.ReadOnly
}

func (a *assetLibrary) insertBoard(d *document, file string) {
	if !libraryCanInsert(d) {
		return
	}
	a.host.backgroundResult(func() func() {
		data, err := readBoardBytes(file, 32<<20)
		return func() {
			if err != nil {
				a.err = err.Error()
				a.open = true
				return
			}
			if d.closed.Load() || !libraryCanInsert(d) {
				return
			}
			old := d.space.OriginalFiles
			if !slices.Contains(old, file) {
				d.space.OriginalFiles = append(slices.Clone(old), file)
				if err := a.host.persistAttachmentLocations(d.space); err != nil {
					d.space.OriginalFiles = old
					a.err = err.Error()
					a.open = true
					return
				}
			}
			if err := d.board.InsertImageReference(data, attachmentReference(d.fullPath(), file), d.board.ViewCenter()); err != nil {
				a.err = err.Error()
				a.open = true
				return
			}
			a.host.boardChanged(d)
		}
	})
}

type assetLibrary struct {
	host               assetLibraryHost
	open, busy         bool
	popup              appFloatingState
	query, kind, err   string
	spaceID            string
	recent, duplicates bool
	items              []assetlibrary.Item
	thumbs             map[string]*ui.Bitmap
	pending            map[string]bool
	scroll             ui.ScrollState
	generation         uint64
	cancel             context.CancelFunc
}

func (a *assetLibrary) show() {
	sp := a.host.spaces().ActiveSpace()
	if sp == nil || sp.IsExternal() {
		return
	}
	a.open = true
	if a.busy && a.spaceID == sp.ID {
		return
	}
	if a.cancel != nil {
		a.cancel()
	}
	req := assetlibrary.Request{Root: sp.Root, Shared: slices.Clone(sp.AttachmentReadRoots), Files: slices.Clone(sp.OriginalFiles), Live: map[string]string{}}
	if sp.SharedAttachments != "" && !slices.Contains(req.Shared, sp.SharedAttachments) {
		req.Shared = append(req.Shared, sp.SharedAttachments)
	}
	for _, d := range a.host.residentDocuments() {
		if d.space.ID == sp.ID && d.loadErr == nil {
			if d.board != nil {
				text, err := d.board.Scene.Encode()
				if err == nil {
					req.Live[d.fullPath()] = text
				}
			} else {
				req.Live[d.fullPath()] = editor.ExportMarkdown(d.committedForRead())
			}
		}
	}
	if a.spaceID != sp.ID {
		a.items, a.err, a.spaceID = nil, "", sp.ID
		a.thumbs = nil
		a.scroll = ui.ScrollState{}
	}
	a.busy = true
	a.generation++
	generation := a.generation
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.host.backgroundResult(func() func() {
		items, err := assetlibrary.Scan(ctx, req)
		return func() {
			cancel()
			if generation != a.generation {
				return
			}
			a.busy, a.err, a.cancel = false, "", nil
			// Reuse decoded images only while the scanned content is unchanged.
			thumbs := make(map[string]*ui.Bitmap, len(a.thumbs))
			for _, item := range items {
				if bmp := a.thumbs[item.Hash]; bmp != nil {
					thumbs[item.Hash] = bmp
				}
			}
			a.items = items
			a.thumbs = thumbs
			a.pending = map[string]bool{}
			if err != nil {
				a.err = err.Error()
			}
		}
	})
}

func (a *assetLibrary) thumbnail(item assetlibrary.Item) *ui.Bitmap {
	if item.Kind != "image" {
		return nil
	}
	if bmp, ok := a.thumbs[item.Hash]; ok {
		return bmp
	}
	if a.busy || a.pending[item.Path] {
		return nil
	}
	if a.pending == nil {
		a.pending = map[string]bool{}
	}
	a.pending[item.Path] = true
	generation := a.generation
	a.host.backgroundResult(func() func() {
		var bmp *ui.Bitmap
		f, err := os.Open(item.Path)
		if err == nil {
			cfg, _, err := image.DecodeConfig(f)
			if err == nil && int64(cfg.Width)*int64(cfg.Height) <= 80_000_000 {
				_, err = f.Seek(0, 0)
				if err == nil {
					if im, _, e := image.Decode(f); e == nil {
						w, h := cfg.Width, cfg.Height
						if max(w, h) > 224 {
							scale := 224.0 / float64(max(w, h))
							w = max(1, int(float64(w)*scale))
							h = max(1, int(float64(h)*scale))
						}
						thumb := image.NewRGBA(image.Rect(0, 0, w, h))
						draw.ApproxBiLinear.Scale(thumb, thumb.Bounds(), im, im.Bounds(), draw.Over, nil)
						bmp = ui.NewBitmap(thumb)
					}
				}
			}
			f.Close()
		}
		return func() {
			if generation == a.generation {
				if a.thumbs == nil {
					a.thumbs = map[string]*ui.Bitmap{}
				}
				a.thumbs[item.Hash] = bmp
				delete(a.pending, item.Path)
			}
		}
	})
	return nil
}

func (a *assetLibrary) view(c *ui.Context) {
	if !a.open {
		return
	}
	w, h := c.Size()
	loading := a.busy && a.items == nil && a.err == ""
	t := c.Theme()
	modalW := min(900, max(240, w-88))
	kindLabel := i18n.T("全部")
	kindChoices := []struct{ id, label string }{{"", "全部"}, {"image", "图片"}, {"audio", "音频"}, {"video", "视频"}, {"pdf", "PDF"}, {"file", "文件"}}
	for _, v := range kindChoices {
		if v.id == a.kind {
			kindLabel = i18n.T(v.label)
			break
		}
	}
	styledFloatingModal(c, "asset-library", &a.open, &a.popup, func(drag func(string, func()), pin func(string)) {
		ui.Column(c).Width(modalW).MaxHeight(max(220, h-88)).Gap(16).Children(func() {
			modalHeader(c, "asset-head", iconImage, i18n.T("附件素材库"), drag, pin, func() {
				if a.busy && !loading {
					ui.Box(c).Size(28, 28).Center().Children(func() {
						ui.Spinner(c).Size(16, 16).TextColor(t.Accent).Label(i18n.T("正在扫描附件"))
					})
				} else if iconButton(c, "asset-refresh", iconReload, i18n.T("刷新"), i18n.T("刷新"), a.busy).Size(28, 28).Clicked() {
					a.show()
				}
			}, func() { a.open = false })
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				chrome.TextInput(c, &a.query).Placeholder(i18n.T("按名称或标签筛选")).Label(i18n.T("按名称或标签筛选")).Grow(1).MinWidth(0)
				chrome.MenuButton(c.Key("asset-kind"), kindLabel, func(m *ui.Menu) {
					for _, v := range kindChoices {
						if m.Item(i18n.T(v.label)).Checked(a.kind == v.id).Chosen() {
							a.kind = v.id
						}
					}
				}).Label(i18n.T("类型"))
			})
			ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
				chrome.InlineSwitch(c, &a.recent, i18n.T("最近 30 天"))
				chrome.InlineSwitch(c, &a.duplicates, i18n.T("仅显示相同文件"))
			})
			if a.err != "" {
				modalBanner(c, "asset-err", a.err, "danger", nil)
			}
			var filtered []assetlibrary.Item
			for _, item := range a.items {
				if a.kind != "" && a.kind != item.Kind || a.recent && time.Since(item.Modified) > 30*24*time.Hour || a.duplicates && item.Duplicates < 2 {
					continue
				}
				if q := strings.ToLower(strings.TrimSpace(a.query)); q != "" && !strings.Contains(strings.ToLower(filepath.Base(item.Path)+" "+strings.Join(item.Tags, " ")), q) {
					continue
				}
				filtered = append(filtered, item)
			}
			if loading {
				modalCard(c, "asset-loading").Children(func() {
					ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
						ui.Spinner(c).TextColor(t.Accent)
						ui.Text(c, i18n.T("正在扫描附件")).FontSize(13).TextColor(t.TextMuted)
					})
				})
			} else if len(filtered) == 0 {
				modalCard(c, "asset-empty").Children(func() {
					hasFilter := strings.TrimSpace(a.query) != "" || a.kind != "" || a.recent || a.duplicates
					ui.Column(c).Padding(24, 12).Gap(12).AlignItems(ui.Center).Children(func() {
						ui.Text(c, i18n.T("没有符合条件的附件")).FontSize(13).TextColor(t.TextMuted).TextAlign(ui.Center)
						if hasFilter {
							if chrome.Button(c.Key("asset-clear-filters"), i18n.T("清除筛选")).Clicked() {
								a.query, a.kind, a.recent, a.duplicates = "", "", false, false
							}
						}
					})
				})
			} else {
				// The cards share the grid's width beside its scrollbar gutter,
				// so no column-wide strip stays empty on the right.
				gridW := modalW - scrollbarGutter
				columns := max(1, int((gridW+12)/204))
				cardW := (gridW - float32(12*(columns-1))) / float32(columns)
				rows := (len(filtered) + columns - 1) / columns
				ui.Scroll(c.Key("asset-grid")).Grow(1).MinHeight(0).MaxHeight(max(160, h-280)).PaddingEnd(scrollbarGutter).TrackScroll(&a.scroll).Children(func() {
					first := min(max(0, rows-1), max(0, int(a.scroll.Y/228)-1))
					last := min(rows, first+int(h/228)+3)
					ui.Box(c).Height(float32(first * 228))
					for r := first; r < last; r++ {
						ui.Row(c.Key(r)).Height(228).Gap(12).Children(func() {
							for col := 0; col < columns; col++ {
								index := r*columns + col
								if index >= len(filtered) {
									break
								}
								item := filtered[index]
								ui.Column(c.Key(item.Path)).Width(cardW).Background(t.Surface).Radius(12).Padding(12).Gap(8).Clip().Children(func() {
									ui.Box(c).Height(104).Background(t.Background).Radius(controlRadius).Center().Clip().Children(func() {
										if bmp := a.thumbnail(item); bmp != nil {
											ui.Image(c, bmp).MaxWidth(cardW - 24).MaxHeight(104)
										} else {
											ui.Text(c, strings.ToUpper(filepath.Ext(item.Path))).FontSize(12).FontWeight(500).TextColor(t.TextMuted)
										}
									})
									ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
										baseName := filepath.Base(item.Path)
										nameText := ui.Text(c, baseName).FontSize(13).FontWeight(500).SingleLine().Grow(1).MinWidth(0)
										if item.Path != baseName || nameText.Truncated() {
											nameText.Tooltip(item.Path)
										}
										if item.Duplicates > 1 {
											settingsBadge(c, fmt.Sprintf("%d", item.Duplicates), "")
										}
									})
									ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
										if chrome.Button(c, i18n.T("插入")).Height(28).Disabled(a.busy || !libraryCanInsert(a.host.activeDocument())).Clicked() {
											a.host.insertLibraryAsset(a.host.activeDocument(), item.Path)
											a.open = false
										}
										ui.Spacer(c)
										chrome.Menu(c, iconButton(c, "refs", iconEllipsis, i18n.T("引用位置"), i18n.T("引用位置"), a.busy).Size(28, 28).Role(ui.RoleMenuButton).Shrink(0), func(m *ui.Menu) {
											if len(item.References) == 0 {
												m.Item(i18n.T("没有引用")).Disabled(true)
											}
											for _, ref := range item.References {
												if m.Item(filepath.Base(ref)).Subtitle(ref).Chosen() {
													a.open = false
													a.host.openSystemFile(ref)
												}
											}
											m.Separator()
											if strings.EqualFold(filepath.Ext(item.Path), ".glb") && m.Item(i18n.T("预览 3D")).Chosen() {
												a.host.openSystemFile(item.Path)
											}
											if m.Item(i18n.T("在文件夹中显示")).Chosen() {
												mygo.Shell.ShowItemInFolder(item.Path)
											}
										})
									})
								})
							}
						})
					}
					ui.Box(c).Height(float32(max(0, rows-last) * 228))
				})
			}
			ui.Row(c).Shrink(0).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Text(c, fmt.Sprintf(i18n.T("%d 个附件"), len(filtered))).FontSize(12).TextColor(t.TextMuted)
				ui.Spacer(c)
				if chrome.Button(c, i18n.T("关闭")).Clicked() {
					a.open = false
				}
			})
		})
	})
	if !a.open && a.cancel != nil {
		a.cancel()
		a.generation++
		a.cancel, a.busy = nil, false
	}
}
