package search

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"
)

func TestCacheStreamsLargeTextAndRejectsTrailingBytes(t *testing.T) {
	dir := t.TempDir()
	text := strings.Repeat("chapter text\n", 100_000)
	k := key{"s", "Big.md"}
	ix := &Index{
		entries: map[key]*entry{
			k: {
				file:  filepath.Join(dir, "Big.md"),
				text:  text,
				size:  int64(len(text)),
				mod:   time.Unix(1, 0),
				space: "s",
				path:  "Big.md",
			},
		},
		order: []key{k},
	}
	cachePath := filepath.Join(dir, "search-cache.bin")
	if err := SaveCache(cachePath, ix); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadCache(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	got := loaded.entries[k]
	if got == nil {
		t.Fatal("large text entry missing from the cache")
	}
	if got.text != text {
		t.Fatalf("large text did not survive the cache: %d bytes", len(got.text))
	}

	data, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, 0)
	if err := os.WriteFile(cachePath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCache(cachePath); err == nil {
		t.Fatal("expected LoadCache to reject trailing bytes")
	}
}

func TestSearchUTF8ZeroCopyAndLiveOverlay(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "A.md", "第一行标题\n第二行包含 Windows Direct3D 11 纹理与 [[B]] 链接 #Perf/GPU\n第三行结尾")
	write(t, dir, "B.md", "普通笔记内容")
	roots := []Root{{Space: "s", Path: dir}}
	base := Refresh(nil, roots, func(_, s string) (Extracted, error) { return Extracted{Text: s}, nil })

	hits := base.SearchMulti("direct3d 纹理", nil, 5)
	if len(hits) != 1 || hits[0].Path != "A.md" {
		t.Fatalf("SearchMulti hits = %+v", hits)
	}
	gotMatch := hits[0].Snippet[hits[0].Match[0]:hits[0].Match[1]]
	if !strings.EqualFold(gotMatch, "Direct3D") && gotMatch != "纹理" {
		t.Fatalf("unexpected snippet match %q in %q", gotMatch, hits[0].Snippet)
	}

	over := base.WithLive([]Live{
		{Space: "s", Path: "B.md", Text: "未保存修改包含 Direct3D 纹理"},
		{Space: "s", Path: "NewUnsaved.md", Text: "新建未落盘 Direct3D 纹理"},
	})
	if over.Len() != 3 {
		t.Fatalf("expected overlay Len() == 3, got %d", over.Len())
	}
	if txt, ok := over.TextOf("s", "B.md"); !ok || !strings.Contains(txt, "未保存修改") {
		t.Fatalf("expected overlay TextOf B.md, got %q (%v)", txt, ok)
	}
	if txt, _ := base.TextOf("s", "B.md"); txt != "普通笔记内容" {
		t.Fatalf("base index mutated by WithLive: %q", txt)
	}
	liveHits := over.SearchMulti("direct3d 纹理", nil, 10)
	if len(liveHits) != 3 {
		t.Fatalf("expected 3 hits across base + modified + unsaved live docs, got %+v", liveHits)
	}
}

// An extractor may return a frontmatter icon or a short searchable caption
// sliced from a much larger Markdown file. Check ownership directly so the
// regression does not depend on GC timing or platform memory counters.
func TestIndexReleasesExtractionBuffers(t *testing.T) {
	const icon = "📄"
	const caption = "caption"
	dir := t.TempDir()
	write(t, dir, "Note.md", "icon: "+icon+" "+caption+strings.Repeat(" ", 64<<10))
	roots := []Root{{Space: "sp", Path: dir}}
	for _, mode := range []string{"memory", "inline", "spilled"} {
		t.Run(mode, func(t *testing.T) {
			var srcIcon, srcText string
			extract := func(_, source string) (Extracted, error) {
				srcIcon = source[len("icon: ") : len("icon: ")+len(icon)]
				srcText = source[len("icon: ")+len(icon)+1:][:len(caption)]
				return Extracted{Icon: srcIcon, Text: srcText}, nil
			}
			if mode == "spilled" {
				budget := inlineTextBudget
				inlineTextBudget = 1
				t.Cleanup(func() { inlineTextBudget = budget })
			}
			var path string
			if mode != "memory" {
				path = filepath.Join(t.TempDir(), "search-cache.bin")
			}
			ix, _ := RefreshToCache(nil, roots, path, extract, nil)
			gotIcon := ix.Icon("sp", "Note.md")
			gotText, ok := ix.TextOf("sp", "Note.md")
			if !ok || gotText != caption || gotIcon != icon {
				t.Fatalf("indexed icon %q and text %q, found %t", gotIcon, gotText, ok)
			}
			if unsafe.StringData(gotIcon) == unsafe.StringData(srcIcon) {
				t.Error("indexed icon retains its source buffer")
			}
			if unsafe.StringData(gotText) == unsafe.StringData(srcText) {
				t.Error("indexed text retains its source buffer")
			}
		})
	}
}

func TestDiskBackedCacheSearchBacklinksTagsAndIncrementalRefresh(t *testing.T) {
	prevBudget := inlineTextBudget
	inlineTextBudget = 2048
	t.Cleanup(func() { inlineTextBudget = prevBudget })

	dir := t.TempDir()
	cachePath := filepath.Join(t.TempDir(), "search-cache.bin")
	pad := strings.Repeat("普通知识库段落用于触发磁盘外置缓存路径。\n", 40)

	write(t, dir, "Alpha.md", "🚀\n"+pad+"这里提到关键特性 QuantumCache 以及链接 [[Beta]] 和标签 #Work/2026 #Perf")
	write(t, dir, "Beta.md", pad+"关于 Beta 的详细说明，包含 #Perf 标签")
	write(t, dir, "Gamma.md", pad+"第三篇文档同时链接 [[Beta|别名]] 与 [[Alpha#节]]，含关键字 QuantumCache 和 #Archive")

	reads := 0
	extract := func(_, content string) (Extracted, error) {
		reads++
		icon := ""
		if strings.HasPrefix(content, "🚀\n") {
			icon = "🚀"
			content = strings.TrimPrefix(content, "🚀\n")
		}
		return Extracted{Text: content, Icon: icon}, nil
	}
	roots := []Root{{Space: "sp", Path: dir}}

	ix, changed := RefreshToCache(nil, roots, cachePath, extract, nil)
	if !changed || ix.Len() != 3 || reads != 3 {
		t.Fatalf("cold RefreshToCache: changed=%v len=%d reads=%d", changed, ix.Len(), reads)
	}
	if ix.cachePath != cachePath || ix.cacheGen == 0 {
		t.Fatalf("expected disk-backed index for >2KiB corpus, got cachePath=%q gen=%d", ix.cachePath, ix.cacheGen)
	}
	for _, k := range ix.order {
		e := ix.entries[k]
		if !e.diskBacked || e.text != "" {
			t.Fatalf("expected entry %v text spilled to disk, diskBacked=%v textLen=%d", k, e.diskBacked, len(e.text))
		}
	}

	verify := func(label string, idx *Index) {
		t.Helper()
		if !idx.Has("sp", "Alpha.md") || idx.Has("sp", "Missing.md") {
			t.Fatalf("%s: Has mismatch", label)
		}
		if got := idx.Icon("sp", "Alpha.md"); got != "🚀" {
			t.Fatalf("%s: Icon = %q, want 🚀", label, got)
		}
		if txt, ok := idx.TextOf("sp", "Beta.md"); !ok || !strings.Contains(txt, "Beta 的详细说明") {
			t.Fatalf("%s: TextOf(Beta) = %q, %v", label, txt, ok)
		}
		if hits := idx.Search("QuantumCache", nil, 10); len(hits) != 2 {
			t.Fatalf("%s: Search(QuantumCache) = %+v, want 2 hits", label, hits)
		}
		if hits := idx.SearchMulti("QuantumCache 别名", nil, 10); len(hits) != 1 || hits[0].Path != "Gamma.md" {
			t.Fatalf("%s: SearchMulti = %+v, want Gamma.md", label, hits)
		}
		if bl := idx.Backlinks("Beta", Live{Space: "sp", Path: "Beta.md"}, nil); len(bl) != 2 {
			t.Fatalf("%s: Backlinks(Beta) = %+v, want 2 hits", label, bl)
		}
		if bl := idx.Backlinks("Alpha", Live{Space: "sp", Path: "Alpha.md"}, nil); len(bl) != 1 || bl[0].Path != "Gamma.md" {
			t.Fatalf("%s: Backlinks(Alpha) = %+v, want Gamma.md", label, bl)
		}
		if tagged := idx.Tagged("work", nil); len(tagged) != 1 || tagged[0].Path != "Alpha.md" {
			t.Fatalf("%s: Tagged(work) = %+v, want Alpha.md", label, tagged)
		}
		tags := idx.Tags(nil)
		if len(tags) != 3 || tags[0].Name != "Perf" || tags[0].Count != 2 {
			t.Fatalf("%s: Tags = %+v", label, tags)
		}
	}

	verify("cold-RefreshToCache", ix)

	// Unchanged RefreshToCache reuses the exact snapshot with zero file reads.
	reads = 0
	ixSame, changedSame := RefreshToCache(ix, roots, cachePath, extract, nil)
	if changedSame || ixSame != ix || reads != 0 {
		t.Fatalf("unchanged RefreshToCache: changed=%v samePtr=%v reads=%d", changedSame, ixSame == ix, reads)
	}

	// Reloading from disk keeps text off-heap and preserves all query features.
	loaded, err := LoadCache(cachePath)
	if err != nil {
		t.Fatalf("LoadCache: %v", err)
	}
	for _, k := range loaded.order {
		e := loaded.entries[k]
		if !e.diskBacked || e.text != "" {
			t.Fatalf("LoadCache did not keep %v disk-backed: diskBacked=%v textLen=%d", k, e.diskBacked, len(e.text))
		}
	}
	verify("LoadCache", loaded)

	// WithLive overlays unsaved edits over a disk-backed snapshot without loading disk text.
	over := loaded.WithLive([]Live{{Space: "sp", Path: "Beta.md", Text: "实时未保存编辑 QuantumCache [[Alpha]] #LiveOnly"}})
	if hits := over.Search("QuantumCache", nil, 10); len(hits) != 3 {
		t.Fatalf("WithLive Search = %+v, want 3 hits", hits)
	}
	if bl := over.Backlinks("Alpha", Live{Space: "sp", Path: "Alpha.md"}, nil); len(bl) != 2 {
		t.Fatalf("WithLive Backlinks(Alpha) = %+v, want 2 hits", bl)
	}
	if tagged := over.Tagged("LiveOnly", nil); len(tagged) != 1 || tagged[0].Path != "Beta.md" {
		t.Fatalf("WithLive Tagged(LiveOnly) = %+v", tagged)
	}

	// Incremental update: editing 1 file reads only that file and streams unchanged texts from disk cache.
	reads = 0
	write(t, dir, "Beta.md", pad+"更新后的 Beta 文档，新增 UpdatedNeedle 关键词与 [[Alpha]] #Perf")
	if err := os.Chtimes(filepath.Join(dir, "Beta.md"), time.Now().Add(2*time.Second), time.Now().Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	ixNext, changedNext := RefreshToCache(loaded, roots, cachePath, extract, nil)
	if !changedNext || reads != 1 || ixNext.cacheGen == loaded.cacheGen {
		t.Fatalf("incremental RefreshToCache: changed=%v reads=%d sameGen=%v", changedNext, reads, ixNext.cacheGen == loaded.cacheGen)
	}
	if hits := ixNext.Search("UpdatedNeedle", nil, 10); len(hits) != 1 || hits[0].Path != "Beta.md" {
		t.Fatalf("incremental Search(UpdatedNeedle) = %+v", hits)
	}
	if bl := ixNext.Backlinks("Alpha", Live{Space: "sp", Path: "Alpha.md"}, nil); len(bl) != 2 {
		t.Fatalf("incremental Backlinks(Alpha) = %+v, want 2 hits", bl)
	}

	// Missing cache file triggers clean self-healing rebuild on next RefreshToCache.
	if err := os.Remove(cachePath); err != nil {
		t.Fatal(err)
	}
	reads = 0
	healed, changedHealed := RefreshToCache(ixNext, roots, cachePath, extract, nil)
	if !changedHealed || reads != 3 {
		t.Fatalf("self-heal RefreshToCache: changed=%v reads=%d", changedHealed, reads)
	}
	if hits := healed.Search("UpdatedNeedle", nil, 10); len(hits) != 1 {
		t.Fatalf("healed Search = %+v", hits)
	}
}
