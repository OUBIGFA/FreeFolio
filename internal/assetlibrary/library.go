// Package assetlibrary indexes existing local attachments without moving or deleting them.
package assetlibrary

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/database"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

type Request struct {
	Root   string
	Shared []string
	Files  []string
	Live   map[string]string
}
type Item struct {
	Path, Kind, Hash string
	Bytes            int64
	Modified         time.Time
	References, Tags []string
	Duplicates       int
}

var links = regexp.MustCompile(`!?\[[^\]\n]*\]\((?:<([^>]+)>|([^\s)]+))[^)]*\)|!\[\[([^\]|]+)(?:\|[^\]]*)?\]\]|(?:src|href)="([^"]+)"|"(?:path|url)"\s*:\s*"([^"]+)"`)

func Kind(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".svg", ".avif":
		return "image"
	case ".wav", ".mp3", ".flac", ".m4a", ".ogg":
		return "audio"
	case ".mp4", ".webm", ".mov":
		return "video"
	case ".pdf":
		return "pdf"
	default:
		return "file"
	}
}
func key(name string) string { return strings.ToLower(filepath.Clean(name)) }

// Scan uses exact resolved references; live documents replace their disk copy.
// Shared roots are only the directories already selected by the user.
func Scan(ctx context.Context, req Request) ([]Item, error) {
	items := map[string]*Item{}
	notes := map[string]string{}
	add := func(file string, info fs.FileInfo, shared bool) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(file))
		if !shared && (ext == ".md" || ext == ".arcmd" || strings.Contains(file, ".excalidraw")) {
			if live, ok := req.Live[file]; ok {
				notes[file] = live
			} else {
				b, e := os.ReadFile(file)
				if e != nil {
					return e
				}
				notes[file] = string(b)
			}
			return nil
		}
		// Generated models live in the workspace just like images. Keep all
		// supported result formats in the file category, including OBJ materials.
		modelAsset := slices.Contains([]string{".glb", ".obj", ".stl", ".usdz", ".fbx"}, ext) || strings.HasSuffix(strings.ToLower(file), ".obj.zip")
		if !shared && Kind(file) == "file" && !modelAsset {
			return nil
		}
		if _, ok := items[key(file)]; ok {
			return nil
		}
		f, err := os.Open(file)
		if err != nil {
			return err
		}
		h := sha256.New()
		_, err = io.Copy(h, f)
		f.Close()
		if err != nil {
			return err
		}
		items[key(file)] = &Item{Path: file, Kind: Kind(file), Hash: hex.EncodeToString(h.Sum(nil)), Bytes: info.Size(), Modified: info.ModTime()}
		return nil
	}
	roots := append([]string{req.Root}, req.Shared...)
	for index, root := range roots {
		if root == "" {
			continue
		}
		err := filepath.WalkDir(root, func(file string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if err = ctx.Err(); err != nil {
				return err
			}
			if d.Type()&os.ModeSymlink != 0 {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				if file != root && (strings.HasPrefix(d.Name(), ".") && d.Name() != ".assets" || d.Name() == "node_modules" || d.Name() == "_temp" || d.Name() == "credentials") {
					return filepath.SkipDir
				}
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			return add(file, info, index > 0)
		})
		if err != nil {
			return nil, err
		}
	}
	for _, file := range req.Files {
		info, err := os.Lstat(file)
		if err != nil {
			return nil, err
		}
		if err = add(file, info, true); err != nil {
			return nil, err
		}
	}
	for file, text := range req.Live {
		notes[file] = text
	}
	for file, text := range notes {
		var tags []string
		if fm, _, ok, _ := database.SplitFrontmatter(text); ok {
			for _, name := range []string{"tag", "tags"} {
				if v, ok := fm.Get(name); ok {
					tags = append(tags, v.List...)
					if v.Scalar != "" {
						tags = append(tags, v.Scalar)
					}
				}
			}
		}
		for _, m := range links.FindAllStringSubmatch(text, -1) {
			raw := ""
			for _, v := range m[1:] {
				if v != "" {
					raw = v
					break
				}
			}
			u, err := url.Parse(raw)
			if err != nil || u.Scheme != "" && u.Scheme != "file" {
				continue
			}
			ref := u.Path
			if u.Scheme == "file" && len(ref) > 2 && ref[0] == '/' && ref[2] == ':' {
				ref = ref[1:]
			}
			if !filepath.IsAbs(ref) {
				ref = filepath.Join(filepath.Dir(file), filepath.FromSlash(ref))
			}
			if item := items[key(ref)]; item != nil {
				if !slices.Contains(item.References, file) {
					item.References = append(item.References, file)
				}
				for _, tag := range tags {
					if !slices.Contains(item.Tags, tag) {
						item.Tags = append(item.Tags, tag)
					}
				}
			}
		}
	}
	counts := map[string]int{}
	for _, item := range items {
		counts[item.Hash]++
	}
	out := make([]Item, 0, len(items))
	for _, item := range items {
		item.Duplicates = counts[item.Hash]
		slices.Sort(item.References)
		out = append(out, *item)
	}
	slices.SortFunc(out, func(a, b Item) int { return strings.Compare(a.Path, b.Path) })
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("asset scan: %w", err)
	}
	return out, nil
}
