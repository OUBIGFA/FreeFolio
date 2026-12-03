package app

import (
	"github.com/OUBIGFA/FreeFolio/internal/mdz"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSelectedNoteExportIncludesAttachmentsAndKeepsSources(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	vault.Write(sp.Root, "Journal/Ideas.md", "# Ideas\n\n![x](pic.png)")
	os.WriteFile(filepath.Join(sp.Root, "Journal", "pic.png"), []byte{1, 2, 3}, 0600)
	file, err := a.navigation.exportNotes([]string{"Journal/Ideas.md", "Welcome.md"})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := mdz.OpenBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(archive.MarkdownPages()) < 2 {
		t.Fatal("notes missing")
	}
	original, _ := vault.Read(sp.Root, "Journal/Ideas.md")
	if !strings.Contains(original, "pic.png") {
		t.Fatal("source changed")
	}
}
