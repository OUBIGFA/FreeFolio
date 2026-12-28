package app

import (
	"path"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/space"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

// undoTimeout is how long the toast offering to undo a file operation
// shows: longer than a plain message, to read and reach.
const undoTimeout = 6 * time.Second

// offerUndo shows a toast saying what a file operation did, title, to
// name, with 撤销 to take it back; undo runs on the main thread.
func (a *App) offerUndo(title, name string, undo func()) {
	a.undos = append(a.undos, fileUndoToast(title, name, undo))
}

func fileUndoToast(title, name string, undo func()) ui.Toast {
	desc := ""
	if name != "" {
		desc = docName(vault.Title(name))
	}
	return ui.Toast{
		ID:          "undo:" + title + ":" + name,
		Title:       title,
		Description: desc,
		Timeout:     undoTimeout,
		Action:      i18n.T("撤销"),
		OnAction:    undo,
	}
}

// folderName names a folder of sp for people: the space's name for its
// root.
func folderName(sp *space.Space, dir string) string {
	if dir == "" {
		return sp.Name
	}
	return path.Base(dir)
}
