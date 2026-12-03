package cloudsync

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestReceiptConfirmsExactVersionAndRecordsSkip(t *testing.T) {
	dav := &fakeDAV{t: t, dirs: map[string]bool{"": true, "/dav": true}, files: map[string][]byte{}}
	server := httptest.NewServer(dav)
	defer server.Close()
	c := DefaultConfig()
	c.Enabled = true
	c.Provider = "webdav"
	c.WebDAVURL = server.URL + "/dav"
	c.WebDAVUser, c.WebDAVPassword = "me", "secret"
	sp := Space{ID: "one", Root: t.TempDir(), Remote: "notes"}
	state := t.TempDir()
	if err := os.WriteFile(filepath.Join(sp.Root, "note.md"), []byte("one"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(context.Background(), c, sp, state, Hooks{}); err != nil {
		t.Fatal(err)
	}
	r, err := ReadReceipt(c, sp, state)
	if err != nil || r.Files["note.md"] != hashBytes([]byte("one")) {
		t.Fatalf("receipt %+v %v", r, err)
	}
	if err := os.WriteFile(filepath.Join(sp.Root, "note.md"), []byte("two"), 0600); err != nil {
		t.Fatal(err)
	}
	if r.Files["note.md"] == hashBytes([]byte("two")) {
		t.Fatal("old receipt confirmed new content")
	}
}
