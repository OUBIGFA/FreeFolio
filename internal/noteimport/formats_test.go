package noteimport

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestENEXImportPreservesMetadataResourcesAndTasks(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	put(t, src, "book.enex", `<?xml version="1.0"?><en-export><note><title>例子</title><created>20260101T120000Z</created><tag>研究</tag><content><![CDATA[<en-note><div>Hello <b>world</b></div><en-todo checked="true"/>Task<en-media type="text/plain" hash="900150983cd24fb0d6963f7d28e17f72"/></en-note>]]></content><resource><data encoding="base64">YWJj</data><mime>text/plain</mime><resource-attributes><file-name>a.txt</file-name></resource-attributes></resource></note></en-export>`)
	r, err := Import(filepath.Join(src, "book.enex"), dst)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dst, r.Folder, "例子.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"研究", "2026-01-01", "**world**", "[x]", "a.txt"} {
		if !strings.Contains(string(b), part) {
			t.Fatalf("missing %s in %s", part, b)
		}
	}
	if r.Documents != 1 || r.Attachments != 1 {
		t.Fatal(r)
	}
}

func TestFlomoHTMLImportCreatesSeparateMemos(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	put(t, src, "flomo.html", `<html><body><div class="memo"><div class="time">2026-01-01 12:00:00</div><div class="content"><p>First #work</p></div></div><div class="memo"><div class="time">2026-01-02 12:00:00</div><div class="content"><p>Second</p></div></div></body></html>`)
	r, err := Import(filepath.Join(src, "flomo.html"), dst)
	if err != nil {
		t.Fatal(err)
	}
	if r.Documents != 2 {
		t.Fatal(r)
	}
}

func TestJEXImportResolvesNotebookAndNoteLinks(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	var data bytes.Buffer
	tw := tar.NewWriter(&data)
	for name, content := range map[string]string{"folder.md": "Book\n\nid: folder\ntype_: 2\n", "one.md": "First\n\n[Other](:/two)\n\nid: one\nparent_id: folder\ntype_: 1\n", "two.md": "Second\n\nBody\n\nid: two\nparent_id: folder\ntype_: 1\n"} {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: int64(len(content))})
		tw.Write([]byte(content))
	}
	tw.Close()
	name := filepath.Join(src, "notes.jex")
	os.WriteFile(name, data.Bytes(), 0600)
	r, err := Import(name, dst)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dst, r.Folder, "Book", "First.md"))
	if err != nil || !strings.Contains(string(b), "Second.md") {
		t.Fatal(string(b), err)
	}
}

func TestNotionHTMLImportKeepsHierarchy(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	put(t, src, "Pages/Note.html", "<html><body><article><h1>Title</h1><p>Content <a href=\"Other.html\">other</a></p></article></body></html>")
	put(t, src, "Pages/Other.html", "<html><body><article><p>Other</p></article></body></html>")
	r, err := Import(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dst, r.Folder, "Pages", "Note.md"))
	if err != nil || !strings.Contains(string(b), "Other.md") {
		t.Fatal(string(b), err)
	}
}
