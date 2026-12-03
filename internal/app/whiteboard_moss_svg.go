package app

import (
	"fmt"
	"path"

	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/svgasset"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
	"github.com/egoist/mygo"
)

func (wa *whiteboardAIFeature) pickReferenceAudio(d *document, id string) {
	if d == nil || d.board == nil || d.ed.ReadOnly || wa.host.window() == nil {
		return
	}
	e := d.board.Scene.ElementByID(id)
	if e == nil || e.Locked {
		return
	}
	wa.host.backgroundResult(func() func() {
		files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: wa.host.window(), Title: i18n.T("选择参考音频"), Filters: []mygo.FileFilter{{Name: i18n.T("音频"), Extensions: []string{"wav", "flac", "mp3"}}}})
		if err != nil {
			return func() { wa.host.notify("%v", err) }
		}
		if len(files) == 0 {
			return func() {}
		}
		data, err := readBoardBytes(files[0], 64<<20)
		if err == nil {
			data, err = speechReferenceWAV(data)
		}
		return func() {
			if d.closed.Load() || d.ed.ReadOnly || d.board.ReadOnly {
				return
			}
			e := d.board.Scene.ElementByID(id)
			if e == nil || e.Locked {
				return
			}
			n := whiteboard.AINodeOf(e)
			if n == nil || n.Connection != "local-moss" {
				return
			}
			if err != nil {
				wa.host.notify("%v", err)
				return
			}
			wa.host.backgroundResult(func() func() {
				asset, err := wa.host.writeAssetFor(d, path.Dir(d.rel), "voice-reference.wav", data)
				return func() {
					if d.closed.Load() {
						return
					}
					if err == nil {
						err = d.board.SetAIReferenceAudio(id, asset)
					}
					if err != nil {
						wa.host.notify("%v", err)
					} else {
						wa.host.boardChanged(d)
					}
				}
			})
		}
	})
}

func (wa *whiteboardAIFeature) copySVG(d *document, rel string, read func(string) ([]byte, error), done func(string, error)) {
	wa.host.backgroundResult(func() func() {
		b, err := read(rel)
		if err == nil {
			err = svgasset.Validate(b)
		}
		return func() {
			if d.closed.Load() {
				return
			}
			if err != nil {
				done("", fmt.Errorf("%s: %w", i18n.T("无法复制 SVG"), err))
			} else {
				done(string(b), nil)
			}
		}
	})
}
