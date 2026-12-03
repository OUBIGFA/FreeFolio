package chatarchive

import (
	"strings"
	"testing"
)

func TestChatGPTBranchesAndMissingAttachments(t *testing.T) {
	data := []byte(`[{"id":"conv","title":"Research","mapping":{"root":{"id":"root","message":null},"u":{"id":"u","parent":"root","message":{"id":"u","author":{"role":"user"},"create_time":1,"content":{"parts":["Question"]}}},"a":{"id":"a","parent":"u","message":{"id":"a","author":{"role":"assistant"},"content":{"parts":["Answer A",{"asset_pointer":"file-service://missing.png"}]}}},"b":{"id":"b","parent":"u","message":{"id":"b","author":{"role":"assistant"},"content":{"parts":["Answer B"]}}}}}]`)
	items, err := Parse(data)
	if err != nil || len(items) != 1 {
		t.Fatalf("%+v %v", items, err)
	}
	md := items[0].Markdown()
	for _, want := range []string{"Question", "Answer A", "Answer B", "parent: u", "missing.png"} {
		if !strings.Contains(md, want) {
			t.Fatal(md)
		}
	}
	if len(items[0].Warnings) != 1 {
		t.Fatal(items[0].Warnings)
	}
}

func TestImportDoesNotDuplicateOrOverwriteEditedArchive(t *testing.T) {
	items, err := Parse([]byte(`{"id":"one","title":"Chat","messages":[{"id":"m1","role":"user","content":"hello"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	first, err := Import(dir, items)
	if err != nil || first.Created != 1 {
		t.Fatalf("%+v %v", first, err)
	}
	second, err := Import(dir, items)
	if err != nil || second.Skipped != 1 {
		t.Fatalf("%+v %v", second, err)
	}
	items[0].Messages = append(items[0].Messages, Message{ID: "m2", Role: "assistant", Text: "new"})
	third, err := Import(dir, items)
	if err != nil || third.Created != 1 || third.Files[0] == first.Files[0] {
		t.Fatalf("%+v %v", third, err)
	}
}
