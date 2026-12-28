package app

import (
	"bytes"
	"errors"
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"image"
	"maps"
	"net/url"
	"os"
	"path"
	"slices"
	"strings"
	"sync"

	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
)

// Map image destinations in the editor's document model. Code examples and normal links are left intact.
func mapNotePictures(doc *model.Document, change func(string) string) {
	doc.MapImages(change)
	for _, leaf := range doc.Leaves() {
		b := leaf.Block
		if b.Kind == "code" || b.Kind == "raw" || b.Kind == "image" {
			continue
		}
		for i := range b.Runs {
			r := &b.Runs[i]
			if !r.Style.Code && !r.Style.Kbd && r.Style.Link == "" {
				r.Text = editor.MapInlinePictureURLs(r.Text, change)
			}
		}
	}
}

func (r *remoteImages) pictureBytes(raw string) ([]byte, string, error) {
	data, err := os.ReadFile(r.cachePath(raw))
	if err != nil {
		data, err = r.download(raw)
	}
	if err != nil {
		return nil, "", err
	}
	if len(data) > remoteImageLimit {
		return nil, "", errors.New(i18n.T("图片超过大小限制"))
	}
	ext := ""
	if cfg, format, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
		if cfg.Height <= 0 || cfg.Width <= 0 || int64(cfg.Width) > (32<<20)/int64(cfg.Height) {
			return nil, "", errors.New(i18n.T("图片超过大小限制"))
		}
		if _, _, err = image.Decode(bytes.NewReader(data)); err != nil {
			return nil, "", err
		}
		ext = format
	} else if isSVGData(data) {
		if _, err := ui.ParseSVG(data); err == nil {
			ext = "svg"
		}
	}
	if ext == "" {
		return nil, "", errors.New(i18n.T("无法识别图片格式"))
	}
	if ext == "jpeg" {
		ext = "jpg"
	}
	u, _ := url.Parse(raw)
	name := "image"
	if u != nil {
		if b := path.Base(u.Path); b != "" && b != "." && b != "/" {
			name = strings.TrimSuffix(b, path.Ext(b))
		}
	}
	return data, name + "." + ext, nil
}

// Work on a snapshot of the destination. Recheck the live editor before applying a single undo step.
func (a *attachmentFeature) localizeRemotePictures(d *document) {
	if !acceptsAttachments(d) || d.localizingImages || d.ed.Composing() {
		return
	}
	urls := map[string]bool{}
	mapNotePictures(d.ed.Committed().Clone(), func(s string) string {
		if isRemoteImage(s) && !isVideoFile(s) && !isVideoEmbed(s) {
			urls[s] = true
		}
		return s
	})
	if len(urls) == 0 {
		a.host.notify("没有需要保存的网络图片")
		return
	}
	root, name, err := fileLocation(d.space, d.rel)
	if err != nil {
		a.host.notify("引用文件失败，%v", err)
		return
	}
	sp := *d.space
	sp.ExternalFiles = maps.Clone(sp.ExternalFiles)
	target := &document{rel: d.rel, space: &sp}
	list := slices.Sorted(maps.Keys(urls))
	d.localizingImages = true
	type result struct {
		ref, file string
		err       error
	}
	a.host.backgroundResult(func() func() {
		results := make([]result, len(list))
		jobs := make(chan int)
		var wg sync.WaitGroup
		for range min(3, len(list)) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range jobs {
					data, filename, err := a.host.webPictureBytes(list[i])
					if err == nil {
						results[i].ref, err = writeAssetForTarget(target, path.Dir(target.rel), filename, data, func(full string) { results[i].file = full })
					}
					results[i].err = err
				}
			}()
		}
		for i := range list {
			jobs <- i
		}
		close(jobs)
		wg.Wait()
		return func() {
			d.localizingImages = false
			saved := map[string]string{}
			var failed []string
			for i, r := range results {
				if r.err != nil {
					failed = append(failed, fmt.Sprintf("%s (%v)", list[i], r.err))
					continue
				}
				a.host.markSelfWrite(r.file)
				saved[list[i]] = r.ref
			}
			curRoot, curName, err := fileLocation(d.space, d.rel)
			if err != nil || curRoot != root || curName != name || d.closed.Load() || !acceptsAttachments(d) || d.ed.Composing() {
				a.host.notify("文档状态已改变，已下载的图片保存在附件目录")
				return
			}
			if len(saved) > 0 {
				d.ed.Engine.Edit(func() {
					mapNotePictures(d.ed.Doc, func(s string) string {
						if v, ok := saved[s]; ok {
							return v
						}
						return s
					})
				})
			}
			if len(failed) > 0 {
				a.host.notify("已保存 %d 张图片，%d 张失败：%s", len(saved), len(failed), failed[0])
			} else {
				a.host.notify("已保存 %d 张网络图片", len(saved))
			}
		}
	})
}
