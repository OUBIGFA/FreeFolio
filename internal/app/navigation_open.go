package app

import (
	"sync/atomic"

	model "github.com/OUBIGFA/FreeFolio/internal/document"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

type navigationRequest struct {
	target         place
	cancelled      atomic.Bool
	changed, focus bool
}

// Larger files still load in the background, without a second in-memory copy.
const maxCachedMarkdownBytes = 1 << 20

func (p *navigationPanel) cancelOpen() {
	if p.opening != nil {
		p.opening.cancelled.Store(true)
		p.opening = nil
	}
}

// Keep only the last two parses for switching back and forth. No editor,
// undo history, or bitmap is retained. Each editor owns a mutable copy.
type parsedNote struct {
	target place
	doc    *model.Document
}

func (p *navigationPanel) rememberParse(note parsedNote) {
	if note.doc == nil {
		return
	}
	if p.recentNotes[0].target != note.target {
		p.recentNotes[1] = p.recentNotes[0]
	}
	p.recentNotes[0] = note
}

// prepareNavigation keeps the current editor usable while the target loads.
// Run the original navigation on the window thread so save prompts, history,
// split ownership and search positioning still happen in their normal order.
func (a *App) prepareNavigation(sp *space.Space, rel string, navigate func()) {
	panel := &a.navigation
	panel.cancelOpen()
	if sp == nil {
		return
	}
	post := a.runAsync
	if post == nil && a.win != nil {
		post = windowUpdate(a.win)
	}
	if post == nil || a.isShown(sp, rel) || a.windowOf(sp.ID, rel) != nil {
		navigate()
		return
	}
	resident := a.residentDocument(sp.ID, rel)
	var baseline string
	var source bool
	if resident != nil {
		// A pending save can change the target during leaveDocs. Do not
		// replace it with text read before that save.
		if resident.saving || resident.dirty() {
			navigate()
			return
		}
		baseline, source = resident.diskText, resident.source
	}
	snapshot := &space.Space{ID: sp.ID, Root: sp.Root}
	if sp.IsExternal() {
		snapshot.ExternalFiles = map[string]string{rel: sp.ExternalFiles[rel]}
	}
	req := &navigationRequest{target: place{sp.ID, rel}}
	panel.opening = req
	from, active, files, split := a.doc, a.state.ActiveSpace(), a.files, a.split
	var pane *splitPane
	if split != nil {
		pane = split.panes[split.active]
	}
	notes := panel.recentNotes
	go func() {
		if req.cancelled.Load() {
			return
		}
		text, err := readFile(snapshot, rel)
		if req.cancelled.Load() {
			return
		}
		result := documentPrefetch{spaceID: snapshot.ID, rel: rel, text: text, err: err}
		var note parsedNote
		if err == nil && (resident == nil || baseline != text) {
			switch {
			case vault.IsMarkdown(rel) && len(text) <= maxCachedMarkdownBytes:
				for _, n := range notes {
					if n.target == req.target && n.doc != nil && n.doc.ImportSource == text {
						note = n
						break
					}
				}
				if note.doc == nil {
					note = parsedNote{req.target, editor.ImportMarkdown(text)}
				}
				d := newTextDocument(snapshot, rel, text, source)
				result.loaded = d.initTextEditor(note.doc.Clone())
			case !vault.IsConverted(rel):
				result.loaded = openDocument(snapshot, rel, text, source)
			}
		}
		post(func() {
			// Unused results include targets already open in a split and
			// navigation declined by the save gate.
			defer func() { result.loaded.close() }()
			if panel.opening != req {
				return
			}
			panel.opening = nil
			if a.handoffClosed.Load() || a.state.Get(snapshot.ID) != sp || sp.Root != snapshot.Root ||
				sp.ExternalFiles[rel] != snapshot.ExternalFiles[rel] || a.state.ActiveSpace() != active ||
				a.doc != from || a.files != files || a.split != split || split != nil && split.panes[split.active] != pane || a.unsaved.open {
				return
			}
			if req.changed || a.residentDocument(sp.ID, rel) != resident ||
				resident != nil && (resident.diskText != baseline || resident.saving || resident.dirty()) {
				a.prepareNavigation(sp, rel, navigate)
				if req.focus {
					a.navigationFocusDocument()
				}
				return
			}
			panel.rememberParse(note)
			a.prefetch = &result
			defer func() { a.prefetch = nil }()
			navigate()
			if req.focus && a.isShown(sp, rel) {
				a.navigationFocusDocument()
			}
		})
	}()
}
