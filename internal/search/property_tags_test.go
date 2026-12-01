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
