package app

import (
	"errors"
	"fmt"
	"path"
	"sync"

	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/voicelib"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
	"github.com/egoist/mygo"
)

// voiceLibraryState caches the voice library for the speech settings, which
// list it every frame. Library calls run in the background, one at a time
// under mu, as two saves in a row both rewrite the index.
type voiceLibraryState struct {
	lib     voicelib.Library
	mu      sync.Mutex
	list    []voicelib.Voice
	loaded  bool
	loading bool
}

// voiceLibraryErr words the library's errors for the speech settings.
func voiceLibraryErr(err error) error {
	switch {
	case errors.Is(err, voicelib.ErrDuplicate):
		return errors.New(i18n.T("已有同名音色"))
	case errors.Is(err, voicelib.ErrName):
		return fmt.Errorf(i18n.T("音色名称需为 1 到 %d 个字"), voicelib.NameMax)
	}
	return err
}

// wireVoices connects a board's speech nodes to the voice library.
func (wa *whiteboardAIFeature) wireVoices(d *document, ai *editor.BoardAI) {
	ai.Voices = wa.boardVoices
	ai.UseVoice = func(nodeID, voiceID string) { wa.useVoice(d, nodeID, voiceID) }
	ai.SaveVoice = func(nodeID, name string, done func(error)) { wa.saveVoice(d, nodeID, name, done) }
	ai.PreviewVoice = wa.previewVoice
	ai.DeleteVoice = wa.deleteVoice
}

// boardVoices lists the cached library, loading it on first use.
func (wa *whiteboardAIFeature) boardVoices() []editor.BoardVoice {
	vs := wa.host.voiceLibrary()
	if !vs.loaded && !vs.loading {
		wa.reloadVoices(nil)
	}
	out := make([]editor.BoardVoice, len(vs.list))
	for i, v := range vs.list {
		out[i] = editor.BoardVoice{ID: v.ID, Name: v.Name, Seconds: v.Seconds}
	}
	return out
}

// voiceOp runs op on the library in the background, then reloads the list
// and hands op's result to done on the main thread.
func (wa *whiteboardAIFeature) voiceOp(op func(voicelib.Library) (func(), error), done func(error)) {
	vs := wa.host.voiceLibrary()
	wa.host.backgroundResult(func() func() {
		vs.mu.Lock()
		after, err := op(vs.lib)
		list, listErr := vs.lib.List()
		vs.mu.Unlock()
		return func() {
			if listErr == nil {
				vs.list, vs.loaded = list, true
			}
			vs.loading = false
			if err == nil && after != nil {
				after()
			}
			if err == nil {
				err = listErr
			}
			if done != nil {
				done(voiceLibraryErr(err))
			} else if err != nil {
				wa.host.notify("%v", voiceLibraryErr(err))
			}
		}
	})
}

func (wa *whiteboardAIFeature) reloadVoices(done func(error)) {
	wa.host.voiceLibrary().loading = true
	wa.voiceOp(func(voicelib.Library) (func(), error) { return nil, nil }, done)
}

// speechNode is the board's unlocked MOSS speech node id, which alone
// clones from reference audio.
func speechNode(d *document, id string) *whiteboard.AINode {
	if d == nil || d.closed.Load() || d.board == nil || d.ed.ReadOnly || d.board.ReadOnly {
		return nil
	}
	e := d.board.Scene.ElementByID(id)
	if e == nil || e.Locked {
		return nil
	}
	if n := whiteboard.AINodeOf(e); n != nil && n.Connection == "local-moss" {
		return n
	}
	return nil
}

// useVoice copies the library voice into the board's attachments, so the
// board keeps working without the library, and makes it the reference.
func (wa *whiteboardAIFeature) useVoice(d *document, nodeID, voiceID string) {
	if speechNode(d, nodeID) == nil {
		return
	}
	var data []byte
	var voice voicelib.Voice
	wa.voiceOp(func(lib voicelib.Library) (func(), error) {
		var err error
		data, voice, err = lib.Read(voiceID)
		if err != nil {
			return nil, err
		}
		asset, err := wa.host.writeAssetFor(d, path.Dir(d.rel), "voice-reference.wav", data)
		if err != nil {
			return nil, err
		}
		return func() {
			if speechNode(d, nodeID) == nil {
				return
			}
			if err := d.board.SetAIReferenceVoice(nodeID, asset, voice.Name); err != nil {
				wa.host.notify("%v", err)
				return
			}
			wa.host.boardChanged(d)
		}, nil
	}, nil)
}

// saveVoice adds the node's reference audio to the library under name and
// marks the node as using that voice.
func (wa *whiteboardAIFeature) saveVoice(d *document, nodeID, name string, done func(error)) {
	n := speechNode(d, nodeID)
	if n == nil || n.Params.ReferenceAudio == "" {
		done(errors.New(i18n.T("没有可保存的参考音频")))
		return
	}
	rel := n.Params.ReferenceAudio
	wa.voiceOp(func(lib voicelib.Library) (func(), error) {
		full, err := boardAttachmentPath(d, rel)
		if err != nil {
			return nil, err
		}
		data, err := readBoardBytes(full, 64<<20)
		if err != nil {
			return nil, err
		}
		v, err := lib.Add(name, data)
		if err != nil {
			return nil, err
		}
		return func() {
			if speechNode(d, nodeID) != nil {
				d.board.NameAIReferenceVoice(nodeID, v.Name)
				wa.host.boardChanged(d)
			}
		}, nil
	}, done)
}

func (wa *whiteboardAIFeature) previewVoice(voiceID string) {
	wa.voiceOp(func(lib voicelib.Library) (func(), error) {
		v, err := lib.Get(voiceID)
		if err != nil {
			return nil, err
		}
		p := lib.Path(v)
		return func() { mygo.Shell.OpenPath(p) }, nil
	}, nil)
}

func (wa *whiteboardAIFeature) deleteVoice(voiceID string) {
	wa.voiceOp(func(lib voicelib.Library) (func(), error) {
		return nil, lib.Remove(voiceID, wa.host.trashItem)
	}, nil)
}
