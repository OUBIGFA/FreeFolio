package cards

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"hash/crc32"
	"os"
	"path/filepath"
)

// Keep this disposable cache independent of the Markdown format. The digest
// includes unknown frontmatter and is needed to recognize watcher echoes.
type cacheEntry struct {
	Root   string
	Size   int64
	Card   Card
	Digest [sha256.Size]byte
}

type diskCache struct {
	Version  int
	Checksum uint32
	Entries  json.RawMessage
}

const cacheVersion = 1

// SaveCache publishes a complete snapshot by renaming a private temporary file.
func SaveCache(path string, ix *Index) error {
	entries := make([]cacheEntry, 0, len(ix.files))
	for _, c := range ix.cards {
		f := ix.files[c.SpaceID+"\x00"+c.RelPath]
		if !f.modTime.IsZero() {
			entries = append(entries, cacheEntry{f.root, f.size, c, c.digest})
		}
	}
	data, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".cards-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(diskCache{cacheVersion, crc32.ChecksumIEEE(data), data})
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

// LoadCache only seeds the next directory scan. A removed or relocated
// space must never inherit cached cards from its previous root.
func LoadCache(path string, spaces []SpaceRef) (*Index, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("cards: expected a regular cache file")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cache diskCache
	if err := json.Unmarshal(raw, &cache); err != nil {
		return nil, err
	}
	if cache.Version != cacheVersion || cache.Checksum != crc32.ChecksumIEEE(cache.Entries) {
		return nil, errors.New("cards: invalid or incompatible index cache")
	}
	var entries []cacheEntry
	if err := json.Unmarshal(cache.Entries, &entries); err != nil {
		return nil, err
	}
	active := make(map[string]SpaceRef, len(spaces))
	for _, sp := range spaces {
		active[sp.ID] = sp
	}
	files := make(map[string]cachedFile, len(entries))
	for _, e := range entries {
		c := e.Card
		sp, ok := active[c.SpaceID]
		if !ok || sp.Root == "" || sp.Root != e.Root || !IsCardPath(c.RelPath) {
			continue
		}
		c.SpaceName, c.digest = sp.Name, e.Digest
		files[c.SpaceID+"\x00"+c.RelPath] = cachedFile{root: e.Root, modTime: c.Modified, size: e.Size, card: c}
	}
	return indexFromFiles(files), nil
}
