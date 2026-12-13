package app

// The code blocks a reader opened by hand stay open the next time the
// document is read, in this session or after a restart. They live in
// code-folds.json of the configuration folder, by the document's path and
// each block's editor.CodeKey, so the document itself never changes.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
)

// maxCodeFoldDocs bounds the documents kept; the oldest go first.
const maxCodeFoldDocs = 300

type codeFoldEntry struct {
	Open []string  `json:"open"`
	At   time.Time `json:"at"`
}

type codeFoldStore struct {
	path string
	docs map[string]codeFoldEntry
}

// codeFoldStore reads the kept folds the first time they are needed; a file
// that cannot be read starts empty.
func (a *App) codeFoldStore() *codeFoldStore {
	if a.codeFolds == nil {
		s := &codeFoldStore{path: filepath.Join(a.cfg.ConfigDir, "code-folds.json")}
		if data, err := os.ReadFile(s.path); err == nil {
			_ = json.Unmarshal(data, &s.docs)
		}
		if s.docs == nil {
			s.docs = map[string]codeFoldEntry{}
		}
		a.codeFolds = s
	}
	return a.codeFolds
}

// codeFoldKey is the store's key for the document d, or "" for one without
// a file.
func codeFoldKey(d *document) string {
	if p := d.shownPath(); p != "" {
		return placeKey(p)
	}
	return ""
}

// keptCodeFolds are the code blocks of d opened by hand when it was last
// read.
func (a *App) keptCodeFolds(d *document) []string {
	if key := codeFoldKey(d); key != "" {
		return a.codeFoldStore().docs[key].Open
	}
	return nil
}

// noteCodeFolds keeps the code blocks of d opened by hand now.
func (a *App) noteCodeFolds(d *document, open []string) {
	key := codeFoldKey(d)
	if key == "" {
		return
	}
	s := a.codeFoldStore()
	old, seen := s.docs[key]
	if slices.Equal(old.Open, open) {
		return
	}
	if len(open) == 0 {
		if !seen {
			return
		}
		delete(s.docs, key)
	} else {
		s.docs[key] = codeFoldEntry{Open: open, At: time.Now().UTC()}
	}
	if err := s.save(); err != nil && !errors.Is(err, os.ErrNotExist) {
		a.notify("无法记住代码块的展开状态；%v", err)
	}
}

// syncCodeFolds follows the text of d's code blocks opened by hand once d is
// saved, so an edited block is found again by what it says now.
func (a *App) syncCodeFolds(d *document) {
	if d == nil || d.loadErr != nil || d.ed == nil || d.dirty() {
		return
	}
	rev := d.ed.Revision()
	if d.codeFoldRev == rev {
		return
	}
	d.codeFoldRev = rev
	if keys, ok := d.ed.CodeFoldKeys(); ok && (len(keys) > 0 || len(a.keptCodeFolds(d)) > 0) {
		a.noteCodeFolds(d, keys)
	}
}

func (s *codeFoldStore) save() error {
	for len(s.docs) > maxCodeFoldDocs {
		oldest, at := "", time.Time{}
		for k, v := range s.docs {
			if oldest == "" || v.At.Before(at) {
				oldest, at = k, v.At
			}
		}
		delete(s.docs, oldest)
	}
	data, err := json.Marshal(s.docs)
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(s.path, data, 0o600)
}
