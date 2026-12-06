package fontlibrary

import (
	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/fontscan"
	"os"
	"path/filepath"
	"testing"
)

func TestWeightsUseActualFacesAndKeepFamilies(t *testing.T) {
	got := FaceWeights([]fontscan.Footprint{
		{Family: "opposans", Aspect: font.Aspect{Weight: 300, Style: font.StyleNormal}},
		{Family: "opposans", Aspect: font.Aspect{Weight: 700, Style: font.StyleNormal}},
		{Family: "opposans", Aspect: font.Aspect{Weight: 700, Style: font.StyleItalic}},
		{Family: "other", Aspect: font.Aspect{Weight: 400, Style: font.StyleNormal}},
	})
	if len(got["opposans"]) != 2 || got["opposans"][0] != 300 || got["opposans"][1] != 700 {
		t.Fatal(got)
	}
}

func TestTypographicWeightOverridesLegacyRegular(t *testing.T) {
	for style, want := range map[string]int{"Light": 300, "Regular": 400, "Medium": 500, "Bold": 700, "Heavy": 900} {
		if got := NamedWeight(style, 400); got != want {
			t.Fatalf("%s = %d", style, got)
		}
	}
}

func TestInstalledStylesCachesNamedFaces(t *testing.T) {
	cache := t.TempDir()
	weights1, faces1, err := InstalledStyles(cache)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(cache, namedFacesCacheFile)); err != nil {
		t.Fatalf("expected named faces cache file: %v", err)
	}
	weights2, faces2, err := InstalledStyles(cache)
	if err != nil {
		t.Fatal(err)
	}
	if len(weights1) != len(weights2) || len(faces1) != len(faces2) {
		t.Fatalf("cached styles mismatch: weights %d vs %d, faces %d vs %d", len(weights1), len(weights2), len(faces1), len(faces2))
	}
}
