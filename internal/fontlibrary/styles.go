package fontlibrary

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/fontscan"
	"golang.org/x/image/font/sfnt"
)

// FaceWeights lists installed upright faces rather than advertising synthetic weights.
func FaceWeights(faces []fontscan.Footprint) map[string][]int {
	result := map[string][]int{}
	for _, face := range faces {
		if face.Aspect.Style == font.StyleItalic {
			continue
		}
		weight := int(face.Aspect.Weight)
		if weight < 1 || weight > 1000 {
			weight = 400
		}
		name := font.NormalizeFamily(face.Family)
		if !slices.Contains(result[name], weight) {
			result[name] = append(result[name], weight)
		}
	}
	for _, weights := range result {
		slices.Sort(weights)
	}
	return result
}

// InstalledWeights uses the font scanner's persistent metadata cache off the UI thread.
func InstalledWeights(cache string) (map[string][]int, error) {
	faces, err := fontscan.SystemFonts(nil, cache)
	if err != nil {
		return nil, err
	}
	return FaceWeights(faces), nil
}

// InstalledStyles scans system fonts once and returns both upright weights and
// legacy named faces, reusing cached per-file SFNT metadata when unchanged.
func InstalledStyles(cache string) (map[string][]int, []NamedFace, error) {
	faces, err := fontscan.SystemFonts(nil, cache)
	if err != nil {
		return nil, nil, err
	}
	return FaceWeights(faces), namedFacesFromScan(faces, cache), nil
}

func FamilyKey(name string) string { return font.NormalizeFamily(name) }

// NamedFace retains the face's legacy family and typographic subfamily. They
// disambiguate CJK font files whose OS/2 table incorrectly declares Regular.
type NamedFace struct {
	Family, Name, Style, File string
	Weight                    int
}

func InstalledNamedFaces(cache string) ([]NamedFace, error) {
	fonts, err := fontscan.SystemFonts(nil, cache)
	if err != nil {
		return nil, err
	}
	return namedFacesFromScan(fonts, cache), nil
}

const namedFacesCacheFile = "named-faces-v1.json"

type cachedNamedFaceEntry struct {
	Size    int64      `json:"size"`
	ModNano int64      `json:"mod_nano"`
	Face    *NamedFace `json:"face,omitempty"`
}

type namedFacesCache struct {
	Version int                             `json:"version"`
	Entries map[string]cachedNamedFaceEntry `json:"entries"`
}

func loadNamedFacesCache(cache string) map[string]cachedNamedFaceEntry {
	if cache == "" {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(cache, namedFacesCacheFile))
	if err != nil {
		return nil
	}
	var stored namedFacesCache
	if err := json.Unmarshal(data, &stored); err != nil || stored.Version != 1 || stored.Entries == nil {
		return nil
	}
	return stored.Entries
}

func saveNamedFacesCache(cache string, entries map[string]cachedNamedFaceEntry) {
	if cache == "" {
		return
	}
	data, err := json.Marshal(namedFacesCache{Version: 1, Entries: entries})
	if err != nil {
		return
	}
	_ = os.MkdirAll(cache, 0o755)
	_ = fsutil.WriteFileAtomic(filepath.Join(cache, namedFacesCacheFile), data, 0o644)
}

func namedFacesFromScan(fonts []fontscan.Footprint, cache string) []NamedFace {
	counts := map[string]int{}
	for _, f := range fonts {
		if f.Aspect.Style != font.StyleItalic {
			counts[f.Family]++
		}
	}
	prev := loadNamedFacesCache(cache)
	next := make(map[string]cachedNamedFaceEntry)
	dirty := prev == nil
	var faces []NamedFace
	for _, entry := range fonts {
		if counts[entry.Family] < 2 || entry.Aspect.Style == font.StyleItalic || entry.Location.Index != 0 {
			continue
		}
		file := entry.Location.File
		info, err := os.Stat(file)
		if err != nil {
			continue
		}
		size, modNano := info.Size(), info.ModTime().UnixNano()
		if cached, ok := prev[file]; ok && cached.Size == size && cached.ModNano == modNano {
			next[file] = cached
			if cached.Face != nil {
				faces = append(faces, *cached.Face)
			}
			continue
		}
		dirty = true
		var found *NamedFace
		f, e := os.Open(file)
		if e != nil {
			continue
		}
		collection, e := sfnt.ParseCollectionReaderAt(f)
		if e == nil {
			ft, e := collection.Font(0)
			if e == nil {
				var buf sfnt.Buffer
				name, _ := ft.Name(&buf, sfnt.NameIDFamily)
				style, _ := ft.Name(&buf, sfnt.NameID(17))
				if name != "" && style != "" && FamilyKey(name) != entry.Family {
					weight := NamedWeight(style, int(entry.Aspect.Weight))
					nf := NamedFace{entry.Family, name, style, file, weight}
					found = &nf
					faces = append(faces, nf)
				}
			}
		}
		f.Close()
		next[file] = cachedNamedFaceEntry{Size: size, ModNano: modNano, Face: found}
	}
	if cache != "" && (dirty || len(next) != len(prev)) {
		saveNamedFacesCache(cache, next)
	}
	return faces
}

// Typographic subfamily names take precedence when a face has legacy metadata.
func NamedWeight(style string, fallback int) int {
	switch strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(style, " ", ""), "-", "")) {
	case "thin":
		return 100
	case "extralight", "ultralight":
		return 200
	case "light":
		return 300
	case "regular", "normal", "book":
		return 400
	case "medium":
		return 500
	case "semibold", "demibold":
		return 600
	case "bold":
		return 700
	case "extrabold", "ultrabold":
		return 800
	case "black", "heavy":
		return 900
	}
	return fallback
}

// PDFTypeface resolves an installed upright face off the UI thread.
func PDFTypeface(family string) []byte {
	if family == "" {
		return nil
	}
	faces, err := fontscan.SystemFonts(nil, "")
	if err != nil {
		return nil
	}
	name := FamilyKey(family)
	for _, face := range faces {
		if FamilyKey(face.Family) == name && face.Location.Index == 0 && face.Aspect.Style != font.StyleItalic && int(face.Aspect.Weight) == 400 {
			if data, err := os.ReadFile(face.Location.File); err == nil {
				return data
			}
		}
	}
	return nil
}
