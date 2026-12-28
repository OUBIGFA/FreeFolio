package app

import (
	"errors"
	"os"

	"github.com/OUBIGFA/FreeFolio/internal/prefs"
	"github.com/OUBIGFA/FreeFolio/internal/space"
)

// Navigation changes only view state. Snapshot it before dispatch so disk
// flushes do not block rapid switches and back-to-back writes coalesce.
func (a *App) saveNavigationState() {
	post := a.runAsync
	if post == nil && a.win != nil {
		post = windowUpdate(a.win)
	}
	if post == nil {
		a.saveState()
		return
	}
	a.captureSplits()
	raw, err := space.MarshalState(a.state)
	if err != nil {
		a.notify("保存空间设置失败；%v", err)
		return
	}
	a.stateSaveMu.Lock()
	a.stateSavePending = raw
	if a.stateSaveRunning {
		a.stateSaveMu.Unlock()
		return
	}
	a.stateSaveRunning = true
	done := make(chan struct{})
	a.stateSaveDone = done
	store := a.store
	a.stateSaveMu.Unlock()
	go func() {
		for {
			a.stateSaveMu.Lock()
			next := a.stateSavePending
			a.stateSavePending = nil
			if next == nil {
				a.stateSaveRunning = false
				close(done) // A synchronous save/quit must never wait for a UI callback.
				a.stateSaveMu.Unlock()
				return
			}
			a.stateSaveMu.Unlock()
			if err := store.SaveRaw(next); err != nil {
				post(func() { a.notify("保存空间设置失败；%v", err) })
			}
		}
	}()
}

func (a *App) waitNavigationSave() {
	for {
		a.stateSaveMu.Lock()
		done := a.stateSaveDone
		running := a.stateSaveRunning
		a.stateSaveMu.Unlock()
		if !running || done == nil {
			return
		}
		<-done
	}
}

// View-only preference toggles snapshot prefs.json on the UI thread and flush
// serially in the background so Windows fsync does not stall interactions.
func (a *App) savePrefsAsync() {
	if a.prefsBroken {
		a.notify("偏好设置文件无法读取，修改不会保存")
		return
	}
	post := a.runAsync
	if post == nil && a.win != nil {
		post = windowUpdate(a.win)
	}
	if post == nil {
		a.savePrefs()
		return
	}
	raw, err := prefs.Marshal(a.prefs)
	if err != nil {
		a.notify("保存偏好设置失败；%v", err)
		return
	}
	a.prefsSaveMu.Lock()
	a.prefsSavePending = raw
	if a.prefsSaveRunning {
		a.prefsSaveMu.Unlock()
		return
	}
	a.prefsSaveRunning = true
	done := make(chan struct{})
	a.prefsSaveDone = done
	store := a.prefStore
	a.prefsSaveMu.Unlock()
	go func() {
		for {
			a.prefsSaveMu.Lock()
			next := a.prefsSavePending
			a.prefsSavePending = nil
			if next == nil {
				a.prefsSaveRunning = false
				close(done)
				a.prefsSaveMu.Unlock()
				return
			}
			a.prefsSaveMu.Unlock()
			if err := store.SaveRaw(next); err != nil {
				post(func() { a.notify("保存偏好设置失败；%v", err) })
			}
		}
	}()
}

func (a *App) waitPrefsSave() {
	for {
		a.prefsSaveMu.Lock()
		done := a.prefsSaveDone
		running := a.prefsSaveRunning
		a.prefsSaveMu.Unlock()
		if !running || done == nil {
			return
		}
		<-done
	}
}

// Resume the existing board immediately, then validate its saved contents.
// Saves still compare against disk, and edits made during the check become a
// conflict rather than being replaced by the background result.
func (a *App) resumeResidentBoard(sp *space.Space) bool {
	post := a.runAsync
	if post == nil && a.win != nil {
		post = windowUpdate(a.win)
	}
	d := a.residentDocument(sp.ID, sp.LastOpen)
	if post == nil || d == nil || d.board == nil || d.loadErr != nil {
		return false
	}
	a.doc = d
	a.open(d.rel) // Preserve navigation history without rereading the same file.
	d.boardCheck++
	check, baseline, rel := d.boardCheck, d.diskText, d.rel
	snapshot := treeSpaceSnapshot(sp)
	go func() {
		text, err := readFile(snapshot, rel)
		var loaded *document
		if err == nil && text != baseline {
			loaded = openDocument(snapshot, rel, text, false)
		}
		post(func() {
			if d.closed.Load() || !a.isResidentDocument(d) || d.rel != rel || d.space.Root != snapshot.Root || d.boardCheck != check || d.diskText != baseline || d.saving {
				if loaded != nil {
					loaded.close()
				}
				return
			}
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					if d.dirty() {
						d.missing, d.conflict = true, false
					} else {
						a.withDocument(d, a.closeMissing)
					}
				} else {
					a.notify("打开 %s 失败；%v", d.title(), err)
				}
				return
			}
			d.missing = false
			if loaded == nil {
				d.conflict = false
				return
			}
			if d.dirty() {
				d.conflict, d.diskNow = true, text
				loaded.close()
				return
			}
			loaded.space, loaded.ed.Scroll = d.space, d.ed.Scroll
			a.replaceReferences(d, loaded)
		})
	}()
	return true
}
