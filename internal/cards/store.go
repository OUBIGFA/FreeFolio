package cards

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/pinyin"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

// SpaceRef describes a space whose card directory can be indexed.
type SpaceRef struct {
	ID   string
	Name string
	Root string
}

type cachedFile struct {
	root    string
	modTime time.Time
	size    int64
	card    Card
}

// Index maintains an incremental, mtime-cached snapshot of all knowledge cards
// across one or more spaces. RefreshSnapshot, WithSaved, and WithoutRel treat
// existing snapshots as immutable so background refreshes can run safely while
// the UI reads the previous snapshot.
type Index struct {
	files map[string]cachedFile // key: spaceID + "\x00" + relPath
	cards []Card
}

// NewIndex creates an empty card index.
func NewIndex() *Index {
	return &Index{files: map[string]cachedFile{}}
}

// Refresh scans each space's "卡片/" directory, re-parsing only files whose
// modification time or size changed, and removes entries for deleted files.
func (idx *Index) Refresh(spaces []SpaceRef) {
	next, _ := RefreshSnapshot(idx, spaces)
	if next != nil && next != idx {
		idx.files = next.files
		idx.cards = next.cards
	}
}

// RefreshSnapshot scans spaces incrementally and returns a fresh immutable
// Index snapshot without mutating prev. changed reports visible changes. A scan that only
// verifies the stamp of a local save can return a new index with changed=false.
func RefreshSnapshot(prev *Index, spaces []SpaceRef) (*Index, bool) {
	return RefreshSnapshotForced(prev, spaces, nil, false)
}

// RefreshSnapshotForced behaves like RefreshSnapshot and forces a disk re-read
// for any entry whose key (spaceID + "\x00" + relPath) appears in forceKeys, or
// for every file when forceAll is true. This guarantees same-size external
// rewrites reported by a file watcher are never masked by unchanged metadata.
func RefreshSnapshotForced(prev *Index, spaces []SpaceRef, forceKeys map[string]bool, forceAll bool) (*Index, bool) {
	if prev == nil {
		prev = NewIndex()
	}
	nextFiles := make(map[string]cachedFile, len(prev.files))
	changed, verified := false, false

	for _, sp := range spaces {
		if strings.TrimSpace(sp.Root) == "" {
			continue
		}
		dir, err := vault.Resolve(sp.Root, DirName)
		if err != nil {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, ent := range entries {
			if !ent.Type().IsRegular() || strings.HasPrefix(ent.Name(), ".") {
				continue
			}
			ext := strings.ToLower(path.Ext(ent.Name()))
			if (ext != ".md" && ext != ".markdown") || vault.IsDatabase(ent.Name()) {
				continue
			}
			info, err := ent.Info()
			if err != nil || info.IsDir() {
				continue
			}
			rel := DirName + "/" + ent.Name()
			key := sp.ID + "\x00" + rel

			cached, ok := prev.files[key]
			forced := forceAll || forceKeys[key]
			sameDisk := ok && !forced &&
				!cached.modTime.IsZero() &&
				cached.root == sp.Root &&
				cached.modTime.Equal(info.ModTime()) &&
				cached.size == info.Size()
			if !sameDisk {
				raw, err := os.ReadFile(filepath.Join(dir, ent.Name()))
				if err != nil {
					continue
				}
				card := Parse(rel, string(raw), info.ModTime())
				card.SpaceID = sp.ID
				card.SpaceName = sp.Name
				old := cached
				cached = cachedFile{
					root:    sp.Root,
					modTime: info.ModTime(),
					size:    info.Size(),
					card:    card,
				}
				if !ok || cached.card.digest != old.card.digest ||
					cached.card.SpaceName != old.card.SpaceName ||
					cached.root != old.root ||
					!cached.modTime.Equal(old.card.Modified) {
					changed = true
				} else {
					// The UI already published this save. Retain its verified
					// disk stamp without waking or remounting card views.
					verified = verified || old.modTime.IsZero() || cached.size != old.size
				}
			} else if cached.card.SpaceName != sp.Name {
				cached.card.SpaceName = sp.Name
				changed = true
			}
			nextFiles[key] = cached
		}
	}
	changed = changed || len(nextFiles) != len(prev.files)
	if !changed && !verified {
		return prev, false
	}
	return indexFromFiles(nextFiles), changed
}

func indexFromFiles(files map[string]cachedFile) *Index {
	all := make([]Card, 0, len(files))
	for _, f := range files {
		all = append(all, f.card)
	}
	sortCardsNewestFirst(all)
	return &Index{files: files, cards: all}
}

func sortCardsNewestFirst(all []Card) {
	slices.SortFunc(all, func(a, b Card) int {
		at, bt := cardSortTime(a), cardSortTime(b)
		if bt.After(at) {
			return 1
		}
		if at.After(bt) {
			return -1
		}
		if cmp := strings.Compare(a.Title, b.Title); cmp != 0 {
			return cmp
		}
		if cmp := strings.Compare(a.SpaceID, b.SpaceID); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.RelPath, b.RelPath)
	})
}

func cardSortTime(c Card) time.Time {
	if !c.Created.IsZero() {
		return c.Created
	}
	return c.Modified
}

// All returns a read-only view of all indexed cards sorted newest first.
func (idx *Index) All() []Card {
	return idx.cards
}

// Filter criteria for querying the card index.
type Filter struct {
	SpaceID   string   // Empty means all spaces.
	Kind      string   // Empty means all kinds.
	Tags      []string // All specified tags must match.
	SourceKey string   // Matches Source.Path or Source.URL.
	Query     string   // Pinyin-aware search over title, body, tags and source.
}

// Query returns cards matching f in newest-first order.
func (idx *Index) Query(f Filter) []Card {
	tokens := strings.Fields(strings.ToLower(strings.TrimSpace(f.Query)))
	var out []Card
	for _, c := range idx.cards {
		if f.SpaceID != "" && c.SpaceID != f.SpaceID {
			continue
		}
		if f.Kind != "" && c.Kind != f.Kind {
			continue
		}
		if len(f.Tags) > 0 && !cardHasAllTags(c, f.Tags) {
			continue
		}
		if f.SourceKey != "" && !SourceMatches(c.Source, "", f.SourceKey) {
			continue
		}
		if len(tokens) > 0 && !cardMatchesTokens(c, tokens) {
			continue
		}
		out = append(out, c)
	}
	return out
}

// ForSource returns cards whose source matches the given space and path/URL,
// ordered by reading position (chapter/page) when available, otherwise newest
// first.
func (idx *Index) ForSource(spaceID, kind, pathOrURL string) []Card {
	var out []Card
	for _, c := range idx.cards {
		if kind != SourceURL && spaceID != "" && c.SourceSpaceID() != spaceID {
			continue
		}
		if !SourceMatches(c.Source, kind, pathOrURL) {
			continue
		}
		out = append(out, c)
	}
	slices.SortStableFunc(out, func(a, b Card) int {
		ao, bo := a.Source.SortOrder(), b.Source.SortOrder()
		switch {
		case ao >= 0 && bo >= 0 && ao != bo:
			return ao - bo
		case ao >= 0 && bo < 0:
			return -1
		case ao < 0 && bo >= 0:
			return 1
		}
		return 0
	})
	return out
}

// Tags returns all distinct tags across cards (optionally scoped to spaceID),
// sorted by usage count descending then name ascending.
func (idx *Index) Tags(spaceID string) []string {
	counts := map[string]int{}
	display := map[string]string{}
	for _, c := range idx.cards {
		if spaceID != "" && c.SpaceID != spaceID {
			continue
		}
		for _, t := range c.Tags {
			key := strings.ToLower(t)
			counts[key]++
			if _, ok := display[key]; !ok {
				display[key] = t
			}
		}
	}
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b string) int {
		if counts[a] != counts[b] {
			return counts[b] - counts[a]
		}
		return strings.Compare(display[a], display[b])
	})
	out := make([]string, len(keys))
	for i, k := range keys {
		out[i] = display[k]
	}
	return out
}

// SourceSummary summarizes a source referenced by one or more cards for filter
// dropdowns.
type SourceSummary struct {
	Key   string // Source.Path or Source.URL
	Kind  string
	Label string
	Count int
}

// Sources returns distinct sources across cards (optionally scoped to spaceID).
func (idx *Index) Sources(spaceID string) []SourceSummary {
	byKey := map[string]*SourceSummary{}
	for _, c := range idx.cards {
		if spaceID != "" && c.SpaceID != spaceID {
			continue
		}
		key := c.Source.Path
		if c.Source.Kind == SourceURL {
			key = c.Source.URL
		}
		if strings.TrimSpace(key) == "" {
			continue
		}
		norm := strings.ToLower(strings.TrimSpace(key))
		s, ok := byKey[norm]
		if !ok {
			lbl := c.Source.DisplayLabel()
			if c.Source.Path != "" {
				base := path.Base(c.Source.Path)
				lbl = strings.TrimSuffix(base, path.Ext(base))
			}
			s = &SourceSummary{Key: key, Kind: c.Source.Kind, Label: lbl}
			byKey[norm] = s
		}
		s.Count++
	}
	out := make([]SourceSummary, 0, len(byKey))
	for _, s := range byKey {
		out = append(out, *s)
	}
	slices.SortFunc(out, func(a, b SourceSummary) int {
		if a.Count != b.Count {
			return b.Count - a.Count
		}
		return strings.Compare(a.Label, b.Label)
	})
	return out
}

// FindByID returns the card with the given ID, if indexed.
func (idx *Index) FindByID(id string) (Card, bool) {
	for _, c := range idx.cards {
		if c.ID == id {
			return c, true
		}
	}
	return Card{}, false
}

// UpdateSaved replaces one indexed file after an in-place save. The next
// scan verifies the disk stamp without re-reading the other spaces on click.
func (idx *Index) UpdateSaved(c Card) bool {
	key := c.SpaceID + "\x00" + c.RelPath
	for i, old := range idx.cards {
		if old.SpaceID == c.SpaceID && old.RelPath == c.RelPath && old.ID == c.ID {
			idx.cards[i] = c
			idx.files[key] = cachedFile{root: idx.files[key].root, card: c}
			return true
		}
	}
	return false
}

// WithSaved returns a fresh immutable Index snapshot containing saved (and
// removing oldRel when renamed). Existing snapshots remain untouched so
// background refreshes can run concurrently without data races.
func (idx *Index) WithSaved(saved Card, oldRel, root string) *Index {
	var files map[string]cachedFile
	if idx != nil {
		files = maps.Clone(idx.files)
	}
	if files == nil {
		files = make(map[string]cachedFile)
	}
	if oldRel != "" {
		delete(files, saved.SpaceID+"\x00"+oldRel)
	}
	// Verify the file on the next scan. A fresh stat could belong to
	// another writer that replaced the file immediately after Save.
	files[saved.SpaceID+"\x00"+saved.RelPath] = cachedFile{root: root, card: saved}
	return indexFromFiles(files)
}

// WithoutRel removes a card without changing any readers' snapshots.
func (idx *Index) WithoutRel(spaceID, rel string) *Index {
	if idx == nil {
		return nil
	}
	key := spaceID + "\x00" + rel
	if _, ok := idx.files[key]; !ok {
		return idx
	}
	files := maps.Clone(idx.files)
	delete(files, key)
	return indexFromFiles(files)
}

// FindByRel returns the card matching spaceID and space-relative path.
func (idx *Index) FindByRel(spaceID, rel string) (Card, bool) {
	clean := strings.TrimPrefix(path.Clean(strings.ReplaceAll(rel, `\`, "/")), "/")
	if f, ok := idx.files[spaceID+"\x00"+clean]; ok {
		return f.card, true
	}
	for _, c := range idx.cards {
		if (spaceID == "" || c.SpaceID == spaceID) && strings.EqualFold(c.RelPath, clean) {
			return c, true
		}
	}
	return Card{}, false
}

// Save writes a new or updated card under spaceRoot/卡片/. When updating an
// existing card whose title changed, Save also renames the file and returns the
// previous relative path so callers can rewrite embeds.
func Save(spaceRoot string, c Card) (saved Card, oldRel string, err error) {
	if strings.TrimSpace(spaceRoot) == "" {
		return Card{}, "", fmt.Errorf("empty space root")
	}
	if c.ID == "" {
		c.ID = NewID()
	}
	if c.Created.IsZero() {
		c.Created = time.Now()
	}
	if strings.TrimSpace(c.Title) == "" {
		c.Title = DefaultTitle(c.Body, c.Source)
	}
	if !ValidKind(c.Kind) {
		c.Kind = InferKind(c.Body, c.Source)
	}
	c.Tags = normalizeTags(c.Tags)

	desiredStem := SafeFileName(c.Title)
	oldRel = c.RelPath
	content := Format(c)
	var oldFull string
	if oldRel != "" {
		if !IsCardPath(oldRel) || !vault.IsMarkdown(oldRel) {
			return Card{}, "", fmt.Errorf("invalid card path %q", oldRel)
		}
		oldFull, err = vault.Resolve(spaceRoot, oldRel)
		if err != nil {
			return Card{}, "", err
		}
		raw, err := os.ReadFile(oldFull)
		if err != nil {
			return Card{}, "", err
		}
		original := Parse(oldRel, string(raw), time.Time{})
		if original.ID != c.ID || c.digest != ([32]byte{}) && !c.MatchesContent(string(raw)) {
			return Card{}, "", fmt.Errorf("card at %q has changed", oldRel)
		}
		// A numbered filename may be the result of a title collision. Editing
		// the body must keep links to that filename valid.
		if strings.EqualFold(desiredStem, SafeFileName(original.Title)) || strings.EqualFold(desiredStem, vault.Title(oldRel)) {
			if err := vault.Write(spaceRoot, oldRel, content); err != nil {
				return Card{}, "", err
			}
			c.RelPath = oldRel
		} else {
			c.RelPath = ""
		}
	}
	if c.RelPath == "" {
		c.RelPath, err = vault.CreateFile(spaceRoot, DirName, desiredStem, ".md", content)
		if err != nil {
			return Card{}, "", err
		}
	}
	targetRel := c.RelPath
	targetFull := filepath.Join(spaceRoot, filepath.FromSlash(targetRel))
	if oldRel != "" && oldRel != targetRel {
		if err := os.Remove(oldFull); err != nil {
			return Card{}, "", errors.Join(err, os.Remove(targetFull))
		}
	}
	info, _ := os.Stat(targetFull)
	mod := time.Now()
	if info != nil {
		mod = info.ModTime()
	}
	saved = Parse(targetRel, content, mod)
	saved.SpaceID = c.SpaceID
	saved.SpaceName = c.SpaceName
	return saved, oldRel, nil
}

// UpdateSourcePath rewrites source.path in every card under spaceRoot/卡片/
// matching oldRel (either exact file match or folder prefix oldRel/) to newRel.
// It returns the number of cards updated.
func (sp SpaceRef) UpdateSourcePath(sourceSpaceID, oldRel, newRel string) (int, error) {
	if strings.TrimSpace(sp.Root) == "" {
		return 0, nil
	}
	from := strings.TrimPrefix(path.Clean(strings.ReplaceAll(oldRel, `\`, "/")), "/")
	to := strings.TrimPrefix(path.Clean(strings.ReplaceAll(newRel, `\`, "/")), "/")
	if from == "" || from == "." || from == to {
		return 0, nil
	}
	dir, err := vault.Resolve(sp.Root, DirName)
	if err != nil {
		return 0, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	updated := 0
	for _, ent := range entries {
		if !ent.Type().IsRegular() || strings.HasPrefix(ent.Name(), ".") {
			continue
		}
		ext := strings.ToLower(path.Ext(ent.Name()))
		if (ext != ".md" && ext != ".markdown") || vault.IsDatabase(ent.Name()) {
			continue
		}
		full := filepath.Join(dir, ent.Name())
		raw, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		info, _ := ent.Info()
		mod := time.Now()
		if info != nil {
			mod = info.ModTime()
		}
		c := Parse(DirName+"/"+ent.Name(), string(raw), mod)
		c.SpaceID = sp.ID
		if c.ParseError != "" || c.Source.Path == "" || c.SourceSpaceID() != sourceSpaceID {
			continue
		}
		srcPath := strings.TrimPrefix(path.Clean(strings.ReplaceAll(c.Source.Path, `\`, "/")), "/")
		var nextPath string
		switch {
		case strings.EqualFold(srcPath, from):
			nextPath = to
		case len(srcPath) > len(from)+1 && strings.EqualFold(srcPath[:len(from)+1], from+"/"):
			nextPath = to + srcPath[len(from):]
		default:
			continue
		}
		c.Source.Path = nextPath
		if err := fsutil.WriteFileAtomic(full, []byte(Format(c)), 0o644); err != nil {
			return updated, err
		}
		updated++
	}
	return updated, nil
}

func cardHasAllTags(c Card, want []string) bool {
	for _, w := range want {
		found := false
		for _, t := range c.Tags {
			if strings.EqualFold(t, w) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func cardMatchesTokens(c Card, tokens []string) bool {
	haystack := strings.Join([]string{
		c.Title,
		c.Body,
		strings.Join(c.Tags, " "),
		c.Source.DisplayLabel(),
		c.Source.Path,
		c.Source.URL,
	}, " ")
	for _, tok := range tokens {
		if !pinyin.ContainsToken(haystack, tok) {
			return false
		}
	}
	return true
}
