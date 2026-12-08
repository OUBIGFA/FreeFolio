package fontlibrary

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/image/font/gofont/goregular"
)

func TestSystemInstallVerifiesAndRegistersTrueTypeFile(t *testing.T) {
	cache, target := t.TempDir(), t.TempDir()
	file := File{Name: "test.ttf", Bytes: int64(len(goregular.TTF)), SHA256: fmt.Sprintf("%x", sha256.Sum256(goregular.TTF))}
	if err := os.WriteFile(filepath.Join(cache, file.Name), goregular.TTF, 0600); err != nil {
		t.Fatal(err)
	}
	font := Font{Files: []File{file}}
	calls := 0
	register := func(path, name string) error {
		calls++
		data, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(data, goregular.TTF) || filepath.Dir(path) != target || name == "" {
			t.Fatalf("invalid system font registration %s %s: %v", path, name, err)
		}
		return nil
	}
	if err := installFiles(cache, font, target, register); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatal("font was not registered")
	}
	registrationErr := errors.New("registration failed")
	if err := installFiles(cache, font, target, func(string, string) error { return registrationErr }); !errors.Is(err, registrationErr) {
		t.Fatal("registration failure was reported as success", err)
	}
	if err := os.WriteFile(filepath.Join(cache, file.Name), []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := installFiles(cache, font, target, register); err == nil || calls != 1 {
		t.Fatal("unverified font installed")
	}
	files, err := os.ReadDir(target)
	if err != nil || len(files) != 1 {
		t.Fatal("verified install lost", err)
	}
}
