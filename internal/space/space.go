// Package space models FreeFolio's spaces: separate worlds of Markdown files,
// each with its own folder, name, icon and color, as Arc's spaces keep
// separate sets of tabs. The package knows nothing of the UI.
package space

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"path"
	"slices"
	"strings"
)

// Space is one workspace: a folder of Markdown files and how it looks.
// Split remembers one space's document group. Empty paths are empty panes.
type Split struct {
	Panes    []SplitPane `json:"panes"`
	Active   int         `json:"active"`
	Vertical bool        `json:"vertical,omitempty"`
	Shown    bool        `json:"shown,omitempty"`
}
type SplitPane struct {
	Space string  `json:"space,omitempty"`
	Path  string  `json:"path,omitempty"`
	Share float32 `json:"share"`
}

type Space struct {
	Split *Split `json:"split,omitempty"`
	ID    string `json:"id"`
	Name  string `json:"name"`
	// Icon is a short glyph shown in the space switcher, usually an emoji;
	// empty with a Symbol, or for a space without an icon.
	Icon string `json:"icon"`
	// Symbol is the Lucide name of the space's glyph, chosen on the Icon
	// tab of the icon picker, as Cra keeps Arc's symbols beside its emoji
	// (never both). It wins over Icon.
	Symbol string `json:"symbol,omitempty"`
	// Image is the file name, in the configuration folder's space-icons,
	// of a picture the user chose as the glyph (version 11). It wins over
	// Symbol and Icon.
	Image string `json:"image,omitempty"`
	// Color is the space's main hex color (#RRGGBB), the first of its
	// theme's; spaces saved before themes have only this.
	Color string `json:"color"`
	// Theme is how the space paints the window; nil for a space saved
	// before themes, which ThemeOf makes from Color.
	Theme *Theme `json:"theme,omitempty"`
	// Root is the absolute path of the folder holding the space's files.
	Root string `json:"root"`
	// ExternalFiles maps the built-in external space's local names to the
	// explicitly opened absolute files. Root holds only private metadata.
	ExternalFiles map[string]string `json:"externalFiles,omitempty"`
	// Pinned is what version 3 kept of the space's pinned documents; Load
	// moves it to State.Favorites, which every space shows.
	Pinned []string `json:"pinned,omitempty"`
	// Pins are the documents and folders pinned at the top of the space's
	// list, above its line, as Arc's pinned tabs and folders: paths in
	// order.
	Pins []string `json:"pins,omitempty"`
	// PinsCollapsed folds the pinned section away, as a click on Arc's
	// space header does: only the pin holding the open document shows.
	PinsCollapsed bool                   `json:"pinsCollapsed,omitempty"`
	FolderStyles  map[string]FolderStyle `json:"folderStyles,omitempty"`
	// TopFolders are the folders fixed at the top of their folder in the
	// sidebar's list, by the pin a folder row shows on hover (version 19).
	// Unlike Pins they stay in the list, ahead of their siblings.
	TopFolders []string `json:"topFolders,omitempty"`
	// LastOpen is the document shown when the space was left; LastAt the
	// index of its top-level block at the top of the view then, where
	// reading picks up (version 12).
	LastOpen string `json:"lastOpen,omitempty"`
	LastAt   int    `json:"lastAt,omitempty"`
	// NoteListFolder is the chosen list scope, independent of LastOpen:
	// empty lists all folders, "." lists the root, otherwise a relative folder.
	NoteListFolder string `json:"noteListFolder,omitempty"`
	// Expanded lists the folders open in the sidebar.
	Expanded []string `json:"expanded,omitempty"`
	// Order is the order the sidebar shows each folder's files and
	// folders in, by the folder's path ("" for the root) and their names,
	// as dragging them leaves it. What a list leaves out follows it, in
	// the folder's own order.
	Order map[string][]string `json:"order,omitempty"`
	// SortBy is how every folder of the space sorts in the sidebar: ""
	// for the order dragging leaves, "name", or "modified" (newest first).
	// One choice for the whole space (version 13), so no folder silently
	// keeps an order of its own.
	SortBy string `json:"sortBy,omitempty"`
	// LegacySort is the per-folder Sort of versions 8 to 12; migrate turns
	// its root entry into SortBy and drops it.
	LegacySort map[string]string `json:"sort,omitempty"`
	// AttachmentsDir is the folder the space keeps attachments in, as a
	// slash-separated path relative to Root (version 14). Empty keeps the
	// older arrangement: an assets folder beside each document.
	AttachmentsDir string `json:"attachmentsDir,omitempty"`
	// These locations belong to this machine's space registry, never to a note.
	// Previously selected roots remain readable for cross-volume links after switching the save target.
	AttachmentReadRoots []string `json:"attachmentReadRoots,omitempty"`
	SharedAttachments   string   `json:"sharedAttachments,omitempty"`
	BesideNote          bool     `json:"attachmentsBesideNote,omitempty"`
	PerDocAssets        bool     `json:"perDocAssets,omitempty"`
	OriginalFiles       []string `json:"originalFiles,omitempty"`
}

// Sorts are the ways a folder may sort, as menus offer them: its own order
// (""), by name, or newest first.
var Sorts = []string{"", "name", "modified"}

// CleanAttachmentsDir normalizes a folder to keep a space's attachments in
// and reports whether it stays inside the space. "" keeps the old
// arrangement (an assets folder beside each document), and "." keeps them at
// the space's root. Hidden folders (.git, .arcmd …) and node_modules are
// refused: they hold no attachments and the sidebar never shows them.
func CleanAttachmentsDir(dir string) (string, bool) {
	dir = strings.TrimSpace(strings.ReplaceAll(dir, `\`, "/"))
	if dir == "" {
		return "", true
	}
	if path.IsAbs(dir) || strings.ContainsAny(dir, `:\`+"\x00") {
		return "", false
	}
	clean := path.Clean(dir)
	if clean == "." {
		return ".", true
	}
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", false
	}
	for seg := range strings.SplitSeq(clean, "/") {
		if strings.HasPrefix(seg, ".") || seg == "node_modules" {
			return "", false
		}
	}
	return clean, true
}

// SetAttachmentsDir records the folder the space keeps attachments in. It
// reports false for a path that leaves the space.
func (s *Space) SetAttachmentsDir(dir string) bool {
	clean, ok := CleanAttachmentsDir(dir)
	if !ok {
		return false
	}
	s.AttachmentsDir, s.SharedAttachments, s.BesideNote = clean, "", false
	s.PerDocAssets = false
	return true
}

// SetSort sorts every folder of the space so; anything but "name" or
// "modified" is the order dragging leaves.
func (s *Space) SetSort(mode string) {
	if mode != "name" && mode != "modified" {
		mode = ""
	}
	s.SortBy = mode
}

// Arrange orders the names of the folder dir's files and folders as the
// space keeps them: those it lists first, in its order, then the rest in
// theirs.
func (s *Space) Arrange(dir string, names []string) []string {
	kept := s.Order[dir]
	if len(kept) == 0 {
		return names
	}
	have := make(map[string]bool, len(names))
	for _, n := range names {
		have[n] = true
	}
	out := make([]string, 0, len(names))
	listed := make(map[string]bool, len(kept))
	for _, n := range kept {
		if have[n] && !listed[n] {
			out = append(out, n)
			listed[n] = true
		}
	}
	for _, n := range names {
		if !listed[n] {
			out = append(out, n)
		}
	}
	return out
}

// Place puts name at index among the folder dir's names, shown now as
// shown, and keeps that order.
func (s *Space) Place(dir string, shown []string, name string, index int) {
	list := slices.DeleteFunc(slices.Clone(shown), func(n string) bool { return n == name })
	index = min(max(index, 0), len(list))
	// The order is kept for when the space sorts by hand again; a sorted
	// space goes on sorting, so a drag never changes the sort unasked.
	if s.Order == nil {
		s.Order = map[string][]string{}
	}
	s.Order[dir] = slices.Insert(list, index, name)
}

// parentOf splits rel into its folder ("" for the root) and its name.
func parentOf(rel string) (dir, name string) {
	if i := strings.LastIndexByte(rel, '/'); i >= 0 {
		return rel[:i], rel[i+1:]
	}
	return "", rel
}

// reorderRenamed follows a file or folder moved from one path to another
// in the order: in its folder its name changes in place; moved to another
// folder it leaves the old one's list (the mover places it in the new
// one); the lists of the folders inside it follow it.
func (s *Space) reorderRenamed(from, to string) {
	if len(s.Order) == 0 {
		return
	}
	fd, fn := parentOf(from)
	td, tn := parentOf(to)
	if list := s.Order[fd]; list != nil {
		if fd == td {
			for i, n := range list {
				if n == fn {
					list[i] = tn
				}
			}
		} else {
			s.Order[fd] = slices.DeleteFunc(list, func(n string) bool { return n == fn })
		}
	}
	re := renamer(from, to)
	for k, v := range s.Order {
		if under(k, from) {
			delete(s.Order, k)
			s.Order[re(k)] = v
		}
	}
}

// IsExpanded reports whether the folder at rel is open in the sidebar.
func (s *Space) IsExpanded(rel string) bool { return slices.Contains(s.Expanded, rel) }

// SetExpanded opens or closes the folder at rel in the sidebar.
func (s *Space) SetExpanded(rel string, open bool) {
	s.Expanded = slices.DeleteFunc(s.Expanded, func(p string) bool { return p == rel })
	if open {
		s.Expanded = append(s.Expanded, rel)
	}
}

// renamer follows a path under from to its place under to.
func renamer(from, to string) func(string) string {
	return func(p string) string {
		if p == from {
			return to
		}
		if strings.HasPrefix(p, from+"/") {
			return to + p[len(from):]
		}
		return p
	}
}

// under reports whether p is rel or inside it.
func under(p, rel string) bool { return p == rel || strings.HasPrefix(p, rel+"/") }

// Renamed follows a file or folder moved from one path to another in the
// open folders, LastOpen and the attachment folder.
func (s *Space) Renamed(from, to string) {
	s.reorderRenamed(from, to)
	re := renamer(from, to)
	if len(s.FolderStyles) > 0 {
		moved := make(map[string]FolderStyle, len(s.FolderStyles))
		for p, v := range s.FolderStyles {
			moved[re(p)] = v
		}
		s.FolderStyles = moved
	}
	if s.AttachmentsDir != "" {
		s.AttachmentsDir = re(s.AttachmentsDir)
	}
	for i, p := range s.Pins {
		s.Pins[i] = re(p)
	}
	for i, p := range s.TopFolders {
		s.TopFolders[i] = re(p)
	}
	for i, p := range s.Expanded {
		s.Expanded[i] = re(p)
	}
	s.LastOpen = re(s.LastOpen)
	s.NoteListFolder = re(s.NoteListFolder)
}

// IsPinned reports whether rel is pinned at the top of the space's list.
func (s *Space) IsPinned(rel string) bool { return slices.Contains(s.Pins, rel) }

// Pin pins rel at index among the pins, or moves it there.
func (s *Space) Pin(rel string, index int) {
	s.Unpin(rel)
	index = min(max(index, 0), len(s.Pins))
	s.Pins = slices.Insert(s.Pins, index, rel)
}

// Unpin unpins rel.
func (s *Space) Unpin(rel string) {
	s.Pins = slices.DeleteFunc(s.Pins, func(p string) bool { return p == rel })
}

// IsTopFolder reports whether the folder rel is fixed at the top of its
// folder's list.
func (s *Space) IsTopFolder(rel string) bool { return slices.Contains(s.TopFolders, rel) }

// SetTopFolder fixes the folder rel at the top of its folder's list, or
// lets it go back among its siblings.
func (s *Space) SetTopFolder(rel string, on bool) {
	s.TopFolders = slices.DeleteFunc(s.TopFolders, func(p string) bool { return p == rel })
	if on {
		s.TopFolders = append(s.TopFolders, rel)
	}
}

// Forget drops rel, and what is under it, from the open folders, LastOpen
// and the attachment folder, as after it is gone.
func (s *Space) Forget(rel string) {
	for p := range s.FolderStyles {
		if under(p, rel) {
			delete(s.FolderStyles, p)
		}
	}
	s.Pins = slices.DeleteFunc(s.Pins, func(p string) bool { return under(p, rel) })
	s.TopFolders = slices.DeleteFunc(s.TopFolders, func(p string) bool { return under(p, rel) })
	if s.AttachmentsDir != "" && under(s.AttachmentsDir, rel) {
		s.AttachmentsDir = ""
	}
	if dir, name := parentOf(rel); s.Order[dir] != nil {
		s.Order[dir] = slices.DeleteFunc(s.Order[dir], func(n string) bool { return n == name })
	}
	for k := range s.Order {
		if under(k, rel) {
			delete(s.Order, k)
		}
	}
	s.Expanded = slices.DeleteFunc(s.Expanded, func(p string) bool { return under(p, rel) })
	if under(s.LastOpen, rel) {
		s.LastOpen = ""
	}
	if under(s.NoteListFolder, rel) {
		s.NoteListFolder = ""
	}
}

// Favorite is a document pinned to the top of the sidebar, as Arc's
// favorites: every space shows the same ones, and switching spaces keeps
// an open favorite open.
type Favorite struct {
	// Space is the ID of the space holding the document, and Path its
	// slash-separated path in the space's folder.
	Space string `json:"space"`
	Path  string `json:"path"`
}

// FavoriteIndex is the place of the document among the favorites, or -1.
func (st *State) FavoriteIndex(spaceID, rel string) int {
	return slices.Index(st.Favorites, Favorite{spaceID, rel})
}

// IsFavorite reports whether the document is a favorite.
func (st *State) IsFavorite(spaceID, rel string) bool { return st.FavoriteIndex(spaceID, rel) >= 0 }

// ToggleFavorite pins the document at the end of the favorites, or unpins
// it.
func (st *State) ToggleFavorite(spaceID, rel string) {
	if i := st.FavoriteIndex(spaceID, rel); i >= 0 {
		st.Favorites = slices.Delete(st.Favorites, i, i+1)
		return
	}
	st.Favorites = append(st.Favorites, Favorite{spaceID, rel})
}

// MoveFavorite moves the favorite at index i to index to, clamped.
func (st *State) MoveFavorite(i, to int) {
	if i < 0 || i >= len(st.Favorites) {
		return
	}
	f := st.Favorites[i]
	st.Favorites = slices.Delete(st.Favorites, i, i+1)
	to = min(max(to, 0), len(st.Favorites))
	st.Favorites = slices.Insert(st.Favorites, to, f)
}

// Renamed follows a file or folder of the space with the ID moved from one
// path to another, in the space, the favorites and the bookmarks.
func (st *State) Renamed(spaceID, from, to string) {
	if s := st.Get(spaceID); s != nil {
		s.Renamed(from, to)
	}
	re := renamer(from, to)
	for i, f := range st.Recent {
		if f.Space == spaceID {
			st.Recent[i].Path = re(f.Path)
		}
	}
	for i, f := range st.Favorites {
		if f.Space == spaceID {
			st.Favorites[i].Path = re(f.Path)
		}
	}
	for i, b := range st.Bookmarks {
		if b.Space == spaceID {
			st.Bookmarks[i].Path = re(b.Path)
		}
	}
}

// Forget drops rel of the space with the ID, and what is under it, from the
// space, the favorites and the bookmarks, as after it is gone.
func (st *State) Forget(spaceID, rel string) {
	if s := st.Get(spaceID); s != nil {
		s.Forget(rel)
	}
	st.Favorites = slices.DeleteFunc(st.Favorites, func(f Favorite) bool { return f.Space == spaceID && under(f.Path, rel) })
	st.Bookmarks = slices.DeleteFunc(st.Bookmarks, func(b Bookmark) bool { return b.Space == spaceID && under(b.Path, rel) })
	st.Recent = slices.DeleteFunc(st.Recent, func(f Favorite) bool { return f.Space == spaceID && under(f.Path, rel) })
}

// MovedAcross follows a file or folder that moved from the path from of
// the space with the ID fromID to the path to of the space toID: its
// favorites and bookmarks go with it, as do the open folders and the order inside a
// folder, and the space it left forgets it.
func (st *State) MovedAcross(fromID, from, toID, to string) {
	re := renamer(from, to)
	for i, f := range st.Recent {
		if f.Space == fromID && under(f.Path, from) {
			st.Recent[i] = Favorite{toID, re(f.Path)}
		}
	}
	src, dst := st.Get(fromID), st.Get(toID)
	if src != nil && dst != nil {
		for p, fs := range src.FolderStyles {
			if under(p, from) {
				dst.SetFolderStyle(re(p), fs)
			}
		}
		for _, p := range src.Expanded {
			if under(p, from) {
				dst.SetExpanded(re(p), true)
			}
		}
		for k, names := range src.Order {
			if under(k, from) {
				if dst.Order == nil {
					dst.Order = map[string][]string{}
				}
				dst.Order[re(k)] = slices.Clone(names)
			}
		}
	}
	if src != nil {
		src.Forget(from)
	}
	for i, f := range st.Favorites {
		if f.Space == fromID && under(f.Path, from) {
			st.Favorites[i] = Favorite{toID, re(f.Path)}
		}
	}
	for i, b := range st.Bookmarks {
		if b.Space == fromID && under(b.Path, from) {
			st.Bookmarks[i].Space, st.Bookmarks[i].Path = toID, re(b.Path)
		}
	}
}

// migrate brings a state read from an older version up to date: version 3
// kept pins in each space, which become the favorites in space order;
// versions 8 to 12 sorted each folder apart, of which the root's choice
// becomes the space's ("manual" is the order dragging leaves).
func (st *State) migrate() {
	for _, s := range st.Spaces {
		if st.Version < 20 {
			s.FolderStyles = nil
		}
		if s.LegacySort != nil {
			s.SetSort(s.LegacySort[""])
			s.LegacySort = nil
		}
		if clean, ok := CleanAttachmentsDir(s.AttachmentsDir); ok {
			s.AttachmentsDir = clean
		} else {
			s.AttachmentsDir = ""
		}
		for _, rel := range s.Pinned {
			if !st.IsFavorite(s.ID, rel) {
				st.Favorites = append(st.Favorites, Favorite{s.ID, rel})
			}
		}
		s.Pinned = nil
		// Older versions kept only the last open document of each space.
		if st.Version < 17 && s.LastOpen != "" && !s.IsExternal() {
			st.RememberOpen(s.ID, s.LastOpen)
		}
		// Older registries did not retain the folder selection. Seed it once
		// from the last document; later explicit choices, including all, win.
		if st.Version < 18 && s.LastOpen != "" && !s.IsExternal() {
			s.NoteListFolder = path.Dir(s.LastOpen)
		}
	}
}

// Icons are the default glyphs of new spaces, in turn.
var Icons = []string{"🌱", "📚", "💼", "🎨", "🏠", "✈️", "💡", "🌊"}

// State is everything the store keeps: the spaces in their order and the
// active one.
type State struct {
	Version int      `json:"version"`
	Active  string   `json:"active"`
	Spaces  []*Space `json:"spaces"`
	// Favorites are the documents pinned to the top of the sidebar in
	// every space.
	Favorites []Favorite `json:"favorites,omitempty"`
	// FavoritesHintDismissed hides the card that stands for no favorites,
	// as its × leaves it.
	FavoritesHintDismissed bool `json:"favoritesHintDismissed,omitempty"`
	// Bookmarks are the places marked in documents, oldest first.
	Bookmarks []Bookmark `json:"bookmarks,omitempty"`
	// Recent is independent of the forward/back stack, newest last.
	Recent []Favorite `json:"recent,omitempty"`
}

// RememberOpen retains a bounded, unique list across sessions and split panes.
func (st *State) RememberOpen(spaceID, rel string) bool {
	if st.Get(spaceID) == nil || rel == "" {
		return false
	}
	f := Favorite{spaceID, rel}
	if len(st.Recent) > 0 && st.Recent[len(st.Recent)-1] == f {
		return false
	}
	st.Recent = slices.DeleteFunc(st.Recent, func(v Favorite) bool { return v == f })
	st.Recent = append(st.Recent, f)
	if len(st.Recent) > 100 {
		st.Recent = slices.Clone(st.Recent[len(st.Recent)-100:])
	}
	return true
}

// ClearRecent only removes this space's activity, never its documents.
func (st *State) ClearRecent(spaceID string) {
	st.Recent = slices.DeleteFunc(st.Recent, func(f Favorite) bool { return f.Space == spaceID })
}

// CurrentVersion is the version of the state's JSON format. Version 2
// added Space.Theme; a version 1 space reads as one without a theme.
// Version 3 added Space.Symbol; older spaces have only their Icon.
// Version 4 moved each space's Pinned to the State's Favorites, which every
// space shows. Version 5 added Space.Order, the order dragging leaves the
// sidebar in, and State.FavoritesHintDismissed; older states have neither.
// Version 6 added Space.Pins, what is pinned at the top of a space's list,
// and Space.PinsCollapsed. Version 7 added State.Bookmarks, the places
// marked in documents; older states have none. Version 8 added
// Space.Sort, folders sorted by name or time. Version 9 adds the built-in
// external space and its explicit ExternalFiles collection; older states
// acquire it on the first external open.
// Version 10 retires the external collection. Startup detaches its references.
// Version 11 lets a folder's Sort reach the folders it holds, with "manual"
// for one keeping its own order, and adds Space.Image, a picture as the
// space's icon; older states read unchanged.
// Version 12 adds Space.LastAt, where the last document was read to; an
// older state reads as read from the top.
// Version 13 replaces the per-folder Sort with Space.SortBy, one sort for
// the whole space; an older state keeps its root's sort.
// Version 14 adds an optional per-space attachment directory.
// Version 15 adds optional local attachment locations. Absent fields retain version 14 behavior.
// Version 16 adds optional per-note assets; existing spaces retain their location.
// Version 17 persists recent documents separately from navigation history.
// Version 18 persists the note list's selected folder in each space.
// Version 19 adds Space.TopFolders; older spaces fix none, so version 18
// migrates unchanged.
// Version 20 stores optional folder styles. Older folders use the theme.
const CurrentVersion = 20

// ErrNotFound reports a space ID the state does not have.
var ErrNotFound = errors.New("space: not found")

// Get returns the space with the ID, or nil.
func (st *State) Get(id string) *Space {
	for _, s := range st.Spaces {
		if s.ID == id {
			return s
		}
	}
	return nil
}

// ActiveSpace returns the active space, falling back to the first one, or
// nil when there are none.
func (st *State) ActiveSpace() *Space {
	if s := st.Get(st.Active); s != nil {
		return s
	}
	if len(st.Spaces) == 0 {
		return nil
	}
	st.Active = st.Spaces[0].ID
	return st.Spaces[0]
}

// SetActive makes the space with the ID active.
func (st *State) SetActive(id string) error {
	if st.Get(id) == nil {
		return ErrNotFound
	}
	st.Active = id
	return nil
}

// Add appends a space for the folder root, with the next icon and the
// next theme of NewTheme, and returns it.
func (st *State) Add(name, root string) *Space {
	n := len(st.Spaces)
	s := &Space{
		ID:   NewID(),
		Name: strings.TrimSpace(name),
		Icon: Icons[n%len(Icons)],
		Root: root,
	}
	if n == 0 {
		s.Icon = ""
		s.Symbol = "folder"
	}
	s.SetTheme(NewTheme(n))
	if s.Name == "" {
		s.Name = "Space"
	}
	st.Spaces = append(st.Spaces, s)
	return s
}

// Remove deletes the space with the ID from the state; its folder stays on
// disk. When it was active, the space before it becomes active.
func (st *State) Remove(id string) error {
	if id == ExternalID {
		return ErrBuiltIn
	}
	i := slices.IndexFunc(st.Spaces, func(s *Space) bool { return s.ID == id })
	if i < 0 {
		return ErrNotFound
	}
	st.Spaces = slices.Delete(st.Spaces, i, i+1)
	st.Favorites = slices.DeleteFunc(st.Favorites, func(f Favorite) bool { return f.Space == id })
	st.Bookmarks = slices.DeleteFunc(st.Bookmarks, func(b Bookmark) bool { return b.Space == id })
	st.ClearRecent(id)
	if st.Active == id {
		st.Active = ""
		if len(st.Spaces) > 0 {
			st.Active = st.Spaces[max(0, i-1)].ID
		}
	}
	return nil
}

// Move moves the space with the ID to index to, clamped to the list.
func (st *State) Move(id string, to int) error {
	i := slices.IndexFunc(st.Spaces, func(s *Space) bool { return s.ID == id })
	if i < 0 {
		return ErrNotFound
	}
	s := st.Spaces[i]
	st.Spaces = slices.Delete(st.Spaces, i, i+1)
	to = min(max(to, 0), len(st.Spaces))
	st.Spaces = slices.Insert(st.Spaces, to, s)
	return nil
}

// NewID returns a random ID of 12 hex digits.
func NewID() string {
	var b [6]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// SetIcon gives the space an emoji or a symbol, or neither, never both.
func (s *Space) SetIcon(emoji, symbol, image string) {
	if image != "" {
		emoji, symbol = "", ""
	}
	if symbol != "" {
		emoji = ""
	}
	s.Icon, s.Symbol, s.Image = emoji, symbol, image
}
