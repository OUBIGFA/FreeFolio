package prefs

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/watermark"
)

// Version 36 preferences load with exports unmarked, and the watermark
// round-trips.
func TestWatermarkMigrationAndRoundTrip(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "prefs.json")}
	if err := os.WriteFile(s.Path, []byte(`{"version": 36, "fontSize": 18}`), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := s.Load()
	if err != nil || p.Version != CurrentVersion || p.FontSize != 18 || p.Watermark != (watermark.Settings{}) {
		t.Fatalf("migrated %+v %v", p, err)
	}
	p.Watermark = watermark.Settings{Enabled: true, Text: "me", Position: "top-left", Size: 30, Opacity: 0.8, Dark: true}
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	q, err := s.Load()
	if err != nil || q.Watermark != p.Watermark {
		t.Fatalf("round trip %+v %v", q.Watermark, err)
	}
}
