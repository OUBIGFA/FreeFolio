package prefs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPropertyTypesMigrateAndRoundTrip(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "prefs.json")}
	if err := os.WriteFile(s.Path, []byte(`{"version":20,"fontSize":21,"sidebarLeft":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := s.Load()
	if err != nil || p.Version != CurrentVersion || p.FontSize != 21 || !p.SidebarLeft || p.PropertyTypes != nil {
		t.Fatalf("migration: %+v %v", p, err)
	}
	p.PropertyTypes = map[string]map[string]string{"work": {"due": "date", "score": "number"}}
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	loaded, err := s.Load()
	if err != nil || loaded.PropertyTypes["work"]["due"] != "date" || loaded.FontSize != 21 {
		t.Fatalf("round trip: %+v %v", loaded, err)
	}
}
