package cloudsync

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestConfigMigrationPreservesBaselineWhileOtherServiceChanges(t *testing.T) {
	dir := t.TempDir()
	raw := []byte(`{"version":1,"provider":"webdav","webdavURL":"https://dav.example.com","webdavUser":"me","s3PathStyle":true}`)
	if err := os.WriteFile(filepath.Join(dir, "sync.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	// This is the v1 identity with its original empty S3 connection fields.
	sum := sha256.Sum256([]byte(strings.Join([]string{"webdav", "https://dav.example.com", "me", "", "", "", "", "", "true", "false"}, "\x00")))
	want := hex.EncodeToString(sum[:16])
	if cfg.TargetID() != want {
		t.Fatal("migration lost the existing baseline")
	}
	cfg.S3Endpoint, cfg.S3Region, cfg.S3Bucket = "https://s3.example.com", "auto", "notes"
	if cfg.TargetID() != want {
		t.Fatal("configuring S3 discarded the WebDAV baseline")
	}
	if err := SaveConfig(dir, cfg); err != nil {
		t.Fatal(err)
	}
	cfg, err = LoadConfig(dir)
	if err != nil || cfg.TargetID() != want {
		t.Fatal("migrated baseline did not survive restart", err)
	}
	cfg.Provider = "s3"
	s3Target := cfg.TargetID()
	cfg.WebDAVURL = "https://other.example.com"
	if s3Target == want || cfg.TargetID() != s3Target {
		t.Fatal("WebDAV changes affected the S3 baseline")
	}
}

func TestConfigMigratesSingleProviderWithoutEnablingAnother(t *testing.T) {
	for _, provider := range []string{"webdav", "s3"} {
		t.Run(provider, func(t *testing.T) {
			dir := t.TempDir()
			legacy := DefaultConfig()
			legacy.Version, legacy.Provider, legacy.Enabled = 1, provider, false
			raw, err := json.Marshal(legacy)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "sync.json"), raw, 0600); err != nil {
				t.Fatal(err)
			}
			loaded, err := LoadConfig(dir)
			if err != nil || loaded.Enabled {
				t.Fatal("migration changed the disabled state", err)
			}
			if err := SaveConfig(dir, loaded); err != nil {
				t.Fatal(err)
			}
			raw, err = os.ReadFile(filepath.Join(dir, "sync.json"))
			if err != nil {
				t.Fatal(err)
			}
			var stored struct {
				Version   int      `json:"version"`
				Providers []string `json:"providers"`
			}
			if err := json.Unmarshal(raw, &stored); err != nil {
				t.Fatal(err)
			}
			if stored.Version != 2 || !reflect.DeepEqual(stored.Providers, []string{provider}) {
				t.Fatalf("unexpected migrated providers: %+v", stored)
			}
		})
	}
}

func TestConfigRetainsMultipleOrNoProviders(t *testing.T) {
	for _, providers := range []string{`["webdav","s3"]`, `[]`} {
		t.Run(providers, func(t *testing.T) {
			dir := t.TempDir()
			raw := []byte(`{"version":2,"enabled":false,"provider":"webdav","providers":` + providers + `}`)
			if err := os.WriteFile(filepath.Join(dir, "sync.json"), raw, 0600); err != nil {
				t.Fatal(err)
			}
			cfg, err := LoadConfig(dir)
			if err != nil {
				t.Fatal(err)
			}
			if err := SaveConfig(dir, cfg); err != nil {
				t.Fatal(err)
			}
			raw, err = os.ReadFile(filepath.Join(dir, "sync.json"))
			if err != nil {
				t.Fatal(err)
			}
			var stored map[string]json.RawMessage
			if err := json.Unmarshal(raw, &stored); err != nil {
				t.Fatal(err)
			}
			var got, want []string
			if err := json.Unmarshal(stored["providers"], &got); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(providers), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("providers changed: got %v, want %v", got, want)
			}
		})
	}
}
