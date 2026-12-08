//go:build !windows

package fontlibrary

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

func systemFontDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Fonts"), nil
	}
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(base, "fonts", "freefolio"), nil
}

func registerSystemFont(path, name string) error {
	if runtime.GOOS == "darwin" {
		return nil
	} // macOS watches ~/Library/Fonts.
	return exec.Command("fc-cache", filepath.Dir(path)).Run()
}

func systemFontRegistered(path, name string) bool { return true }
