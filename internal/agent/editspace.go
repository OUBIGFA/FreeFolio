package agent

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

// File operations a space-wide turn may stage besides text edits. They
// apply in order after the text edits of existing files and before new
// files are written.
const (
	FileDelete = "delete"
	FileMove   = "move"
	FileMkdir  = "mkdir"
)

// FileOp is a staged file operation: Path is the file or folder as the
// operations before it leave the space, To where a move takes it.
type FileOp struct {
	Kind     string
	Path, To string
}

// DirEntry is a file or folder a folder holds.
type DirEntry struct {
	Name string
	Dir  bool
}

// The snapshot keeps existing files' text by their path at the turn's
// start (original, current), new files by their path (created), and the
// file operations in order (ops). A path the model gives is mapped back
// through the operations to the file it names on disk (locate).

func within(p, root string) bool { return p == root || strings.HasPrefix(p, root+"/") }

// locate maps p, as the staged operations leave the space, to the path
// on disk at the turn's start: gone when an operation removed what was at
// p or moved it away, made when an operation created the folder p.
func (w *EditWorkspace) locate(p string) (origin string, gone, made bool) {
	for i := len(w.ops) - 1; i >= 0; i-- {
		op := w.ops[i]
		switch op.Kind {
		case FileDelete:
			if within(p, op.Path) {
				return "", true, false
			}
		case FileMove:
			if within(p, op.To) {
				p = op.Path + p[len(op.To):]
			} else if within(p, op.Path) {
				return "", true, false
			}
		case FileMkdir:
			if p == op.Path {
				return "", false, true
			}
		}
	}
	return p, false, false
}

// forward follows a path at the turn's start through the operations to
// where it is now; false when an operation removed it.
func (w *EditWorkspace) forward(p string) (string, bool) {
	for _, op := range w.ops {
		switch op.Kind {
		case FileDelete:
			if within(p, op.Path) {
				return "", false
			}
		case FileMove:
			if within(p, op.Path) {
				p = op.To + p[len(op.Path):]
			}
		}
	}
	return p, true
}

// implicitDir reports a folder that new files or staged operations put
// something in, which applying makes when it is missing.
func (w *EditWorkspace) implicitDir(p string) bool {
	pre := p + "/"
	for k := range w.created {
		if strings.HasPrefix(k, pre) {
			return true
		}
	}
	for _, op := range w.ops {
		target := op.To
		if op.Kind == FileMkdir {
			target = op.Path
		}
		if op.Kind != FileDelete && strings.HasPrefix(target, pre) {
			if _, gone, _ := w.locate(target); !gone {
				return true
			}
		}
	}
	return false
}

// exists reports what is at p as the turn leaves the space.
func (w *EditWorkspace) exists(ctx context.Context, p string) (isDir, ok bool, err error) {
	if _, ok := w.created[p]; ok {
		return false, true, nil
	}
	if w.implicitDir(p) {
		return true, true, nil
	}
	origin, gone, made := w.locate(p)
	switch {
	case made:
		return true, true, nil
	case gone:
		return false, false, nil
	case w.Stat == nil:
		_, ok := w.original[origin]
		return false, ok, nil
	}
	if _, ok := w.original[origin]; ok {
		return false, true, nil
	}
	ok, isDir, err = w.Stat(ctx, origin)
	return isDir, ok, err
}

// ensure loads the existing file at p, by its path at the turn's start,
// into the snapshot on first use.
func (w *EditWorkspace) ensure(ctx context.Context, p string) error {
	if _, ok := w.current[p]; ok || w.newPaths[p] || w.Load == nil {
		return nil
	}
	if w.Stat != nil {
		ok, dir, err := w.Stat(ctx, p)
		switch {
		case err != nil:
			return err
		case !ok:
			return fmt.Errorf("file not found: %s", p)
		case dir:
			return fmt.Errorf("%s is a folder; use list to see what it holds", p)
		}
	}
	content, err := w.Load(ctx, p)
	if err != nil {
		return err
	}
	if len(content) > 8<<20 || !utf8.ValidString(content) {
		return errors.New("editable files must be valid UTF-8 and at most 8 MiB")
	}
	w.original[p] = content
	w.current[p] = content
	return nil
}

// source finds the text at p: a file created this turn, or an existing
// file loaded on first use. It returns the snapshot key and whether the
// file is new.
func (w *EditWorkspace) source(ctx context.Context, p string) (string, bool, error) {
	if _, ok := w.created[p]; ok {
		return p, true, nil
	}
	origin, gone, made := w.locate(p)
	if gone {
		return "", false, fmt.Errorf("file not found: %s", p)
	}
	if made {
		return "", false, fmt.Errorf("%s is a folder; use list to see what it holds", p)
	}
	if err := w.ensure(ctx, origin); err != nil {
		return "", false, err
	}
	if _, ok := w.current[origin]; !ok {
		return "", false, fmt.Errorf("file not found: %s", p)
	}
	return origin, false, nil
}

func (w *EditWorkspace) text(key string, created bool) string {
	if created {
		return w.created[key]
	}
	return w.current[key]
}

func (w *EditWorkspace) setText(key string, created bool, s string) {
	if created {
		w.created[key] = s
	} else {
		w.current[key] = s
	}
}

// writable checks p may change: in a space-wide turn any path of the space
// but its hidden folders, else only the paths the turn was given.
func (w *EditWorkspace) writable(p string) error {
	if w.Stat != nil {
		rel := p
		if _, r, ok := OwnerOf(w.Others, p); ok {
			if r == "" {
				return fmt.Errorf("%s is a space's folder, which stays in place", p)
			}
			rel = r
		}
		for _, seg := range strings.Split(rel, "/") {
			if strings.HasPrefix(seg, ".") || seg == "node_modules" {
				return fmt.Errorf("%s is in a hidden folder, which this space keeps out of reach", p)
			}
		}
		return nil
	}
	if _, ok := w.original[p]; ok || w.newPaths[p] {
		return nil
	}
	if _, ok := w.created[p]; ok {
		return nil
	}
	return fmt.Errorf("%s is outside the user's writable scope", p)
}

// roomFor checks a new file or folder at p has folders, not files, above it.
func (w *EditWorkspace) roomFor(ctx context.Context, p string) error {
	for dir := path.Dir(p); dir != "."; dir = path.Dir(dir) {
		isDir, ok, err := w.exists(ctx, dir)
		if err != nil {
			return err
		}
		if ok && !isDir {
			return fmt.Errorf("%s is a file, so %s cannot be created in it", dir, p)
		}
		if ok {
			return nil
		}
	}
	return nil
}

// write sets the whole text of p, creating it when it does not exist.
func (w *EditWorkspace) write(ctx context.Context, p, content string) error {
	if err := w.writable(p); err != nil {
		return err
	}
	if _, ok := w.created[p]; ok {
		w.created[p] = content
		return nil
	}
	if w.Stat == nil {
		if w.newPaths[p] {
			w.created[p] = content
			return nil
		}
		if err := w.ensure(ctx, p); err != nil {
			return err
		}
		w.current[p] = content
		return nil
	}
	isDir, ok, err := w.exists(ctx, p)
	switch {
	case err != nil:
		return err
	case ok && isDir:
		return fmt.Errorf("%s is a folder", p)
	case ok:
		key, created, err := w.source(ctx, p)
		if err != nil {
			return err
		}
		w.setText(key, created, content)
		return nil
	}
	if strings.EqualFold(path.Ext(p), ".arcmd") {
		return errors.New("new documents use Markdown (.md); .arcmd files are not created as text")
	}
	if err := w.roomFor(ctx, p); err != nil {
		return err
	}
	w.created[p] = content
	return nil
}

// remove stages deleting the file or folder at p.
func (w *EditWorkspace) remove(ctx context.Context, p string) (string, error) {
	if err := w.writable(p); err != nil {
		return "", err
	}
	dropped := 0
	for k := range w.created {
		if within(k, p) {
			delete(w.created, k)
			dropped++
		}
	}
	_, ok, err := w.exists(ctx, p)
	if err != nil {
		return "", err
	}
	if !ok {
		if dropped > 0 {
			return fmt.Sprintf("Dropped %s, which this turn had created.", p), nil
		}
		return "", fmt.Errorf("file or folder not found: %s", p)
	}
	// Edits of files the deletion takes away have nothing left to apply to.
	for k := range w.current {
		if now, live := w.forward(k); live && within(now, p) {
			delete(w.current, k)
			delete(w.original, k)
		}
	}
	w.ops = append(w.ops, FileOp{Kind: FileDelete, Path: p})
	return fmt.Sprintf("Staged deleting %s; after review it goes to the recycle bin.", p), nil
}

// move stages moving or renaming the file or folder at from to to.
func (w *EditWorkspace) move(ctx context.Context, from, to string) (string, error) {
	if err := w.writable(from); err != nil {
		return "", err
	}
	if err := w.writable(to); err != nil {
		return "", err
	}
	if from == to {
		return "", errors.New("the source and destination are the same")
	}
	if within(to, from) {
		return "", fmt.Errorf("%s cannot move into itself", from)
	}
	if _, ok, err := w.exists(ctx, from); err != nil {
		return "", err
	} else if !ok {
		return "", fmt.Errorf("file or folder not found: %s", from)
	}
	if _, ok, err := w.exists(ctx, to); err != nil {
		return "", err
	} else if ok {
		return "", fmt.Errorf("%s already exists", to)
	}
	if err := w.roomFor(ctx, to); err != nil {
		return "", err
	}
	// New files go where they are moved, as they are written last.
	for k, v := range w.created {
		if within(k, from) {
			delete(w.created, k)
			w.created[to+k[len(from):]] = v
		}
	}
	if _, ok, err := w.exists(ctx, from); err != nil {
		return "", err
	} else if ok {
		w.ops = append(w.ops, FileOp{Kind: FileMove, Path: from, To: to})
	}
	return fmt.Sprintf("Staged moving %s to %s.", from, to), nil
}

// mkdir stages creating the folder p.
func (w *EditWorkspace) mkdir(ctx context.Context, p string) (string, error) {
	if err := w.writable(p); err != nil {
		return "", err
	}
	isDir, ok, err := w.exists(ctx, p)
	switch {
	case err != nil:
		return "", err
	case ok && isDir:
		return fmt.Sprintf("%s already exists.", p), nil
	case ok:
		return "", fmt.Errorf("%s is a file", p)
	}
	if err := w.roomFor(ctx, p); err != nil {
		return "", err
	}
	w.ops = append(w.ops, FileOp{Kind: FileMkdir, Path: p})
	return fmt.Sprintf("Staged creating the folder %s.", p), nil
}

// list describes what the folder dir holds as the turn leaves the space;
// "" is the space's root.
func (w *EditWorkspace) list(ctx context.Context, dir string) (string, error) {
	entries := map[string]bool{}
	add := func(child string) error {
		isDir, ok, err := w.exists(ctx, child)
		if err == nil && ok {
			entries[path.Base(child)] = isDir
		}
		return err
	}
	join := func(name string) string {
		if dir == "" {
			return name
		}
		return dir + "/" + name
	}
	origin, onDisk := "", true
	if dir != "" {
		isDir, ok, err := w.exists(ctx, dir)
		switch {
		case err != nil:
			return "", err
		case !ok:
			return "", fmt.Errorf("folder not found: %s", dir)
		case !isDir:
			return "", fmt.Errorf("%s is a file; use read", dir)
		}
		var gone, made bool
		origin, gone, made = w.locate(dir)
		onDisk = !gone && !made
	}
	if onDisk && w.List != nil {
		disk, err := w.List(ctx, origin)
		if err != nil {
			return "", err
		}
		for _, e := range disk {
			if err := add(join(e.Name)); err != nil {
				return "", err
			}
		}
	}
	pre := ""
	if dir != "" {
		pre = dir + "/"
	}
	var targets []string
	for k := range w.created {
		targets = append(targets, k)
	}
	for _, op := range w.ops {
		switch op.Kind {
		case FileMove:
			targets = append(targets, op.To)
		case FileMkdir:
			targets = append(targets, op.Path)
		}
	}
	for _, t := range targets {
		if rest, ok := strings.CutPrefix(t, pre); ok && rest != "" {
			name, _, _ := strings.Cut(rest, "/")
			if err := add(join(name)); err != nil {
				return "", err
			}
		}
	}
	names := slices.Sorted(maps.Keys(entries))
	var b strings.Builder
	label := dir
	if label == "" {
		label = "(space root)"
	}
	fmt.Fprintf(&b, "%s holds %d entries", label, len(names))
	if len(w.ops) > 0 || len(w.created) > 0 {
		b.WriteString(", including changes staged this turn")
	}
	b.WriteString(":\n")
	for i, name := range names {
		if i == 1000 {
			fmt.Fprintf(&b, "… %d more\n", len(names)-i)
			break
		}
		if entries[name] {
			name += "/"
		}
		b.WriteString(name + "\n")
	}
	return b.String(), nil
}

// Changes are the staged edits of existing files and the new files, by path.
func (w *EditWorkspace) Changes() []FileChange {
	w.mu.Lock()
	defer w.mu.Unlock()
	var changes []FileChange
	for p, after := range w.current {
		if before := w.original[p]; before != after {
			changes = append(changes, FileChange{Path: p, Before: before, After: after})
		}
	}
	for p, after := range w.created {
		changes = append(changes, FileChange{Path: p, After: after, Created: true})
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Path < changes[j].Path })
	return changes
}

// Ops are the staged file operations, in order.
func (w *EditWorkspace) Ops() []FileOp {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.ops)
}

// restore puts back a state saved before a patch that failed.
type editState struct {
	original, current, created map[string]string
	ops                        []FileOp
}

func (w *EditWorkspace) save() editState {
	return editState{maps.Clone(w.original), maps.Clone(w.current), maps.Clone(w.created), slices.Clone(w.ops)}
}

func (w *EditWorkspace) restore(s editState) {
	w.original, w.current, w.created, w.ops = s.original, s.current, s.created, s.ops
}
