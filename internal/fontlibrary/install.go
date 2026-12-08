package fontlibrary

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"

	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"golang.org/x/image/font/sfnt"
)

// Install adds verified fonts to the current user's OS font collection. It
// never replaces a file belonging to another installer or needs administrator rights.
func Install(cache string, font Font) error {
	dir, err := systemFontDir()
	if err != nil {
		return err
	}
	return installFiles(cache, font, dir, registerSystemFont)
}

func installFiles(cache string, font Font, dir string, register func(string, string) error) error {
	for _, file := range font.Files {
		data, err := Read(cache, file)
		if err != nil {
			return err
		}
		parsed, err := sfnt.Parse(data)
		if err != nil {
			return err
		}
		name, err := parsed.Name(nil, sfnt.NameIDFull)
		if err != nil || name == "" {
			return fmt.Errorf("font has no full name")
		}
		sum := sha256.Sum256(data)
		path := filepath.Join(dir, fmt.Sprintf("FreeFolio-%x.ttf", sum[:12]))
		old, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil && !bytes.Equal(old, data) {
			return fmt.Errorf("installed font file differs: %s", path)
		}
		if os.IsNotExist(err) {
			if err := fsutil.WriteFileAtomic(path, data, 0644); err != nil {
				return err
			}
		}
		if err := register(path, name); err != nil {
			return err
		}
	}
	return nil
}

// SystemInstalled checks the persistent system registration as well as the bytes.
func SystemInstalled(cache string, font Font) bool {
	dir, err := systemFontDir()
	if err != nil {
		return false
	}
	for _, file := range font.Files {
		data, err := Read(cache, file)
		if err != nil {
			return false
		}
		parsed, err := sfnt.Parse(data)
		if err != nil {
			return false
		}
		name, err := parsed.Name(nil, sfnt.NameIDFull)
		if err != nil {
			return false
		}
		sum := sha256.Sum256(data)
		path := filepath.Join(dir, fmt.Sprintf("FreeFolio-%x.ttf", sum[:12]))
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, data) || !systemFontRegistered(path, name) {
			return false
		}
	}
	return len(font.Files) > 0
}
