package app

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/mdz"
	"os"
)

type mdzSaved struct {
	archive   *mdz.Archive
	revisions map[string]uint64
	digest    [32]byte
	size, mod int64
	err       error
}

func (m *mdzState) pageDirty(path string) bool {
	ed := m.editors[path]
	rev, ok := m.saved[path]
	return ed != nil && ok && rev != ed.Revision()
}
func (m *mdzState) dirty() bool {
	for path := range m.editors {
		if m.pageDirty(path) {
			return true
		}
	}
	return false
}

// Only replace changed pages. A late completion acknowledges exactly the
// revisions captured before the write, including pages no longer visible.
func (d *document) savePackage(force bool, post func(func())) error {
	m := d.mdz
	if !m.dirty() {
		return nil
	}
	full, err := resolveFile(d.space, d.rel)
	if err != nil {
		d.saveErr = err
		return err
	}
	res := &mdzSaved{revisions: map[string]uint64{}}
	var opts mdz.ModifyOptions
	for path, ed := range m.editors {
		if !m.pageDirty(path) {
			continue
		}
		doc := ed.Committed()
		if err := doc.Validate(); err != nil {
			d.saveErr = err
			return err
		}
		res.revisions[path] = ed.Revision()
		opts.WriteFiles = append(opts.WriteFiles, mdz.File{Path: path, Data: []byte(editor.ExportMarkdown(doc))})
	}
	archive, expected := m.archive, m.digest
	write := func() error {
		data, err := archive.BuildModified(opts)
		if err != nil {
			return err
		}
		next, err := mdz.OpenBytes(data)
		if err != nil {
			return err
		}
		defer fsutil.Exclusive()()
		disk, err := os.ReadFile(full)
		if !force && errors.Is(err, os.ErrNotExist) {
			return errMissing
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if !force && sha256.Sum256(disk) != expected {
			return errConflict
		}
		if err := fsutil.WriteFileAtomic(full, data, 0644); err != nil {
			return err
		}
		res.archive = next
		res.digest = sha256.Sum256(data)
		res.size = int64(len(data))
		if info, err := os.Stat(full); err == nil {
			res.mod = info.ModTime().UnixNano()
		}
		return nil
	}
	if post == nil {
		res.err = write()
		d.applyPackage(res)
		return res.err
	}
	ch := make(chan asyncSaveResult, 1)
	d.saving = true
	d.saveDone = ch
	go func() {
		res.err = write()
		ch <- asyncSaveResult{mdz: res}
		post(d.pollAsyncSave)
	}()
	return nil
}
func (d *document) applyPackage(res *mdzSaved) {
	d.conflict, d.missing = errors.Is(res.err, errConflict), errors.Is(res.err, errMissing)
	d.saveErr = res.err
	if res.err != nil {
		d.failedVersion = d.version
		return
	}
	m := d.mdz
	_ = m.archive.Close()
	m.archive, m.digest = res.archive, res.digest
	for path, rev := range res.revisions {
		m.saved[path] = rev
	}
	m.trimEditors()
	d.mdzSize, d.mdzModNano = res.size, res.mod
	d.diskText = fmt.Sprintf("mdz:%d:%d", res.mod, res.size)
}
