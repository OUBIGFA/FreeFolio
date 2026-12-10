package search

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestPropertyTagsSurviveCacheAndLiveReplacement(t *testing.T) {
	root := t.TempDir()
	write(t, root, "Note.md", "body #inline")
	ix := Refresh(nil, []Root{{Space: "work", Path: root}}, func(_, text string) (Extracted, error) {
		return Extracted{Text: text, PropertyTags: []string{"Chosen", "chosen", "Second"}}, nil
	})
	want := []TagCount{{Name: "Chosen", Count: 1}, {Name: "Second", Count: 1}}
	if got := ix.PropertyTagsIn("work"); !reflect.DeepEqual(got, want) {
		t.Fatalf("assigned tags = %+v", got)
	}
	file := filepath.Join(t.TempDir(), "search-cache.bin")
	if err := SaveCache(file, ix); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadCache(file)
	if err != nil {
		t.Fatal(err)
	}
	if got := loaded.PropertyTagsIn("work"); !reflect.DeepEqual(got, want) {
		t.Fatalf("cached tags = %+v", got)
	}
	live := loaded.WithLive([]Live{{Space: "work", Path: "Note.md", Text: "body #newinline", PropertyTags: []string{"Fresh"}}})
	if got := live.PropertyTagsIn("work"); !reflect.DeepEqual(got, []TagCount{{Name: "Fresh", Count: 1}}) {
		t.Fatalf("live tags = %+v", got)
	}
	if got := loaded.PropertyTagsIn("work"); !reflect.DeepEqual(got, want) {
		t.Fatal("overlay changed disk snapshot")
	}
	if got := live.PropertyTagsIn("other"); len(got) != 0 {
		t.Fatalf("space leaked tags: %+v", got)
	}
	cleared := live.WithLive([]Live{{Space: "work", Path: "Note.md", Text: "body #inline"}})
	if got := cleared.PropertyTagsIn("work"); len(got) != 0 {
		t.Fatalf("cleared properties kept tags: %+v", got)
	}
	if got := cleared.Tags(nil); len(got) != 1 || got[0].Name != "inline" {
		t.Fatal("prose tag search changed")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	binary.LittleEndian.PutUint32(data[len(cacheMagic):], 2)
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCache(file); err == nil {
		t.Fatal("old cache without tag provenance accepted")
	}
}

func TestVersionFiveCacheRefreshesAssignedTagsOnce(t *testing.T) {
	root := t.TempDir()
	write(t, root, "Note.md", "---\ntags: [C++]\n---\nBody")
	cache := filepath.Join(t.TempDir(), "search-cache.bin")
	roots := []Root{{Space: "work", Path: root}}
	RefreshToCache(nil, roots, cache, func(_, _ string) (Extracted, error) { return Extracted{Text: "Body"}, nil }, nil)
	for _, path := range []string{cache, listCachePath(cache)} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		binary.LittleEndian.PutUint32(data[len(cacheMagic):], 5)
		if err = os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, large := range []bool{false, true} {
		old := inlineTextBudget
		if large {
			inlineTextBudget = 1
		}
		ix, err := LoadCache(cache)
		inlineTextBudget = old
		if err != nil || len(ix.Summaries("work")) != 1 {
			t.Fatal("old startup list", err)
		}
		calls := 0
		extract := func(_, _ string) (Extracted, error) {
			calls++
			return Extracted{Text: "Body", PropertyTags: []string{"C++"}}, nil
		}
		fresh := filepath.Join(t.TempDir(), "search-cache.bin")
		ix, changed := RefreshToCache(ix, roots, fresh, extract, nil)
		if !changed || calls != 1 || !reflect.DeepEqual(ix.PropertyTagsIn("work"), []TagCount{{Name: "C++", Count: 1}}) {
			t.Fatal("did not upgrade", large, changed, calls)
		}
		if _, changed = RefreshToCache(ix, roots, fresh, extract, nil); changed || calls != 1 {
			t.Fatal("repeated upgrade", large, calls)
		}
	}
}
