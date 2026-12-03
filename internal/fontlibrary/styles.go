package fontlibrary

import (
	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/fontscan"
	"golang.org/x/image/font/sfnt"
	"os"
	"slices"
	"strings"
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
	counts := map[string]int{}
	for _, f := range fonts {
		if f.Aspect.Style != font.StyleItalic {
			counts[f.Family]++
		}
	}
	var faces []NamedFace
	for _, entry := range fonts {
		if counts[entry.Family] < 2 || entry.Aspect.Style == font.StyleItalic {
			continue
		}
		f, e := os.Open(entry.Location.File)
		if e != nil {
			continue
		}
		collection, e := sfnt.ParseCollectionReaderAt(f)
		if e == nil {
			ft, e := collection.Font(int(entry.Location.Index))
			if e == nil {
				var buf sfnt.Buffer
				name, _ := ft.Name(&buf, sfnt.NameIDFamily)
				style, _ := ft.Name(&buf, sfnt.NameID(17))
				if name != "" && style != "" && FamilyKey(name) != entry.Family && entry.Location.Index == 0 {
					weight := NamedWeight(style, int(entry.Aspect.Weight))
					faces = append(faces, NamedFace{entry.Family, name, style, entry.Location.File, weight})
				}
			}
		}
		f.Close()
	}
	return faces, nil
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
