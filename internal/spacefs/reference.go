package spacefs

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

func (f *FS) ListFiles(dir string, offset int) (string, error) {
	if f.selection() != nil || hidden(dir) || offset < 0 {
		return "", vault.ErrOutside
	}
	full := f.Root
	if dir != "" {
		resolved, err := vault.Resolve(f.Root, dir)
		if err != nil {
			return "", err
		}
		full = resolved
	}
	entries, err := os.ReadDir(full)
	if err != nil {
		return "", errors.New("cannot list the requested reference folder")
	}
	var result strings.Builder
	count := 0
	for _, entry := range entries {
		if hidden(entry.Name()) || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		if count >= offset {
			if count-offset >= 200 || result.Len() >= MaxReadChars {
				fmt.Fprintf(&result, "More entries: use offset %d", count)
				break
			}
			result.WriteString(entry.Name())
			if entry.IsDir() {
				result.WriteByte('/')
			}
			result.WriteByte('\n')
		}
		count++
	}
	return result.String(), nil
}

func (f *FS) ReadReference(rel string, start, end int) (string, error) {
	if f.selection() != nil || hidden(rel) {
		return "", vault.ErrOutside
	}
	full, err := vault.Resolve(f.Root, rel)
	if err != nil {
		return "", err
	}
	// Markdown reads as the space reader shows it; a database, whiteboard
	// or any other text file as typed, its source, which the reader would
	// only summarize; a PDF or converted file as the reader converts it.
	if vault.IsMarkdown(rel) || strings.EqualFold(path.Ext(rel), ".arcmd") || vault.IsPDF(rel) || vault.IsMDZ(rel) || vault.IsConverted(rel) {
		return f.Read(rel, start, end)
	}
	info, err := os.Stat(full)
	if err != nil || !info.Mode().IsRegular() {
		return "", ErrNotDocument
	}
	file, err := os.Open(full)
	if err != nil {
		return "", ErrNotDocument
	}
	defer file.Close()
	const maxTextBytes = 8 << 20
	data, err := io.ReadAll(io.LimitReader(file, maxTextBytes+1))
	if err != nil || len(data) > maxTextBytes || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return "", errors.New("unrecognized format: only UTF-8 text up to 8 MiB can be read")
	}
	page := Page{Lines: strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")}
	return page.readLines(rel, start, end)
}
