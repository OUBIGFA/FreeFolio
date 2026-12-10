package search

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

type measuredCache struct {
	*bytes.Reader
	bytesRead int
	reads     int
}

// This fixture writes the previous public cache layout independently of the
// current writer. Migration must retain text without reopening source notes.
func TestLegacyCacheMigratesWithoutReextractingUnchangedPDF(t *testing.T) {
	oldBudget := inlineTextBudget
	inlineTextBudget = 256
	t.Cleanup(func() { inlineTextBudget = oldBudget })
	root, cache := t.TempDir(), filepath.Join(t.TempDir(), "search-cache.bin")
	text := "Cached 中文 [[Target]] #body\n" + strings.Repeat("body ", 100)
	write(t, root, "Note.pdf", text)
	file := filepath.Join(root, "Note.pdf")
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	var raw bytes.Buffer
	put := func(v any) {
		if err := binary.Write(&raw, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	str := func(s string) { put(uint32(len(s))); raw.WriteString(s) }
	raw.WriteString(cacheMagic)
	put(uint32(4))
	put(uint64(123))
	put(uint32(1))
	for _, s := range []string{"work", "Note.pdf", file, "📄"} {
		str(s)
	}
	for _, s := range []string{"Target", "body", "chosen"} {
		put(uint32(1))
		str(s)
	}
	put(info.Size())
	put(info.ModTime().Unix())
	put(int32(info.ModTime().Nanosecond()))
	str(text)
	if err := os.WriteFile(cache, raw.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadCache(cache)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := loaded.TextOf("work", "Note.pdf"); !ok || got != text {
		t.Fatal("previous cache cannot supply full text before migration")
	}
	roots := []Root{{Space: "work", Path: root}}
	extract := func(_, _ string) (Extracted, error) {
		t.Fatal("migration re-extracted an unchanged source note")
		return Extracted{}, nil
	}
	upgraded, changed := RefreshToCache(loaded, roots, cache, extract, nil)
	if !changed || upgraded.legacyCache {
		t.Fatal("background refresh did not upgrade the old cache")
	}
	current, err := LoadCache(cache)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := current.Summaries("work"), loaded.Summaries("work"); !reflect.DeepEqual(got, want) {
		t.Fatal("migration changed list metadata")
	}
	if got, ok := current.TextOf("work", "Note.pdf"); !ok || got != text {
		t.Fatal("migration changed body text")
	}
	if same, changed := RefreshToCache(current, roots, cache, extract, nil); changed || same != current {
		t.Fatal("unchanged current cache was rewritten")
	}
}

func TestCompactCacheRejectsInvalidBodyBounds(t *testing.T) {
	k := key{"work", "Note.md"}
	ix := &Index{entries: map[key]*entry{k: {space: k.space, path: k.path, text: "body"}}, order: []key{k}}
	file := filepath.Join(t.TempDir(), "search-cache.bin")
	if err := SaveCache(file, ix); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"footer", "offset", "length", "count", "truncated"} {
		t.Run(kind, func(t *testing.T) {
			data := bytes.Clone(raw)
			switch kind {
			case "footer":
				binary.LittleEndian.PutUint64(data[len(data)-8:], uint64(len(data)))
			case "offset":
				binary.LittleEndian.PutUint64(data[len(data)-20:], uint64(cacheHeadLen+1))
			case "length":
				binary.LittleEndian.PutUint32(data[len(data)-12:], ^uint32(0))
			case "count":
				binary.LittleEndian.PutUint32(data[len(cacheMagic)+12:], 0)
			case "truncated":
				data = data[:len(data)-4]
			}
			if _, err := loadCache(file, bytes.NewReader(data), int64(len(data)), false); err == nil {
				t.Fatal("accepted corrupt cache")
			}
		})
	}
}

func (r *measuredCache) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	r.bytesRead += n
	r.reads++
	return n, err
}

func (r *measuredCache) ReadAt(p []byte, off int64) (int, error) {
	n, err := r.Reader.ReadAt(p, off)
	r.bytesRead += n
	r.reads++
	return n, err
}

func TestSmallCacheReadsBodiesInOneBatch(t *testing.T) {
	ix := &Index{entries: map[key]*entry{}}
	for i := range 100 {
		k := key{"work", fmt.Sprintf("Note-%03d.md", i)}
		ix.order = append(ix.order, k)
		ix.entries[k] = &entry{space: k.space, path: k.path, text: "small note"}
	}
	file := filepath.Join(t.TempDir(), "search-cache.bin")
	if err := SaveCache(file, ix); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	source := &measuredCache{Reader: bytes.NewReader(raw)}
	loaded, err := loadCache(file, source, int64(len(raw)), false)
	if err != nil {
		t.Fatal(err)
	}
	if source.reads > 4 {
		t.Errorf("small cache issued %d reads; expected header, footer, bodies and metadata", source.reads)
	}
	if got, ok := loaded.TextOf("work", "Note-099.md"); !ok || got != "small note" {
		t.Fatal("small cache lost in-memory text")
	}
}

// Cold startup needs list metadata immediately, but must not read every note's
// body just to reach the next record. Measure actual reads, not elapsed time.
func TestCacheRestoreReadsOnlyMetadata(t *testing.T) {
	const count = 800
	text := "Preview 中文 [[Target]] #body\n" + strings.Repeat("text ", 2000) + "tail-needle"
	ix := &Index{entries: map[key]*entry{}}
	for i := range count {
		k := key{"work", fmt.Sprintf("Note-%04d.md", i)}
		links, tags := extractEntryMeta(text)
		ix.order = append(ix.order, k)
		ix.entries[k] = &entry{space: k.space, path: k.path, file: k.path, text: text,
			snippet: summarySnippet(text), links: links, tags: tags, propertyTags: []string{"chosen"},
			metaReady: true, size: int64(len(text)), mod: time.Unix(123, 456)}
	}
	file := filepath.Join(t.TempDir(), "search-cache.bin")
	if err := SaveCache(file, ix); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	source := &measuredCache{Reader: bytes.NewReader(raw)}
	loaded, err := loadCache(file, source, int64(len(raw)), false)
	if err != nil {
		t.Fatal(err)
	}
	if source.bytesRead > 1<<20 {
		t.Errorf("restoring %d notes read %d bytes of %d; list metadata must stay under 1 MiB", count, source.bytesRead, len(raw))
	}
	if got, want := loaded.Summaries("work"), ix.Summaries("work"); !reflect.DeepEqual(got, want) {
		t.Fatal("cache restore changed list previews, dates or assigned tags")
	}
	if got, ok := loaded.TextOf("work", "Note-0000.md"); !ok || got != text {
		t.Fatal("deferred body read lost text beyond the preview")
	}
	if got := loaded.Search("tail-needle", nil, count); len(got) != count {
		t.Fatalf("full-text search returned %d results, want %d", len(got), count)
	}
}

// A large cache's list comes from its list file: the launch never opens the
// cache, which the antivirus scans in full whenever its verdict went stale.
// Bodies still come from the cache, checked by its generation; a cache
// written before list files gains one on its first load.
func TestLargeCacheLoadsFromListFile(t *testing.T) {
	oldBudget := inlineTextBudget
	inlineTextBudget = 1 << 10
	t.Cleanup(func() { inlineTextBudget = oldBudget })
	text := "Preview 中文 [[Target]] #body\n" + strings.Repeat("text ", 600) + "tail-needle"
	ix := &Index{entries: map[key]*entry{}}
	for i := range 20 {
		k := key{"work", fmt.Sprintf("Note-%02d.md", i)}
		links, tags := extractEntryMeta(text)
		ix.order = append(ix.order, k)
		ix.entries[k] = &entry{space: k.space, path: k.path, file: k.path, text: text,
			snippet: summarySnippet(text), links: links, tags: tags, metaReady: true,
			size: int64(len(text)), mod: time.Unix(123, 456)}
	}
	file := filepath.Join(t.TempDir(), "search-cache.bin")
	if err := SaveCache(file, ix); err != nil {
		t.Fatal(err)
	}
	list := listCachePath(file)
	cacheInfo, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	listInfo, err := os.Stat(list)
	if err != nil {
		t.Fatalf("no list file: %v", err)
	}
	if listInfo.Size() >= cacheInfo.Size()/10 {
		t.Fatalf("list file %d bytes of the cache's %d", listInfo.Size(), cacheInfo.Size())
	}
	loaded, err := LoadCache(file)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := loaded.Summaries("work"), ix.Summaries("work"); !reflect.DeepEqual(got, want) {
		t.Fatal("list file changed list previews, dates or tags")
	}
	if got, ok := loaded.TextOf("work", "Note-07.md"); !ok || got != text {
		t.Fatal("body read through the list file's index lost text")
	}

	// The list never reads the cache: one of the cache's size that is not a
	// cache at all still lists, and only its bodies go missing.
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, make([]byte, len(raw)), 0o600); err != nil {
		t.Fatal(err)
	}
	unread, err := LoadCache(file)
	if err != nil || len(unread.Summaries("work")) != 20 {
		t.Fatalf("list file read the cache: %v", err)
	}
	if _, ok := unread.TextOf("work", "Note-07.md"); ok {
		t.Fatal("body read past a cache of another generation")
	}

	// A cache without a list file loads as before and gains one.
	if err := os.WriteFile(file, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(list); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCache(file); err != nil {
		t.Fatal(err)
	}
	again, err := loadListCache(file)
	if err != nil || len(again.Summaries("work")) != 20 {
		t.Fatalf("first load wrote no list file: %v", err)
	}
}
