package mdz

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

const officialRoundTripManifestJSON = `{
  "spec": {
    "name": "mdzip-spec",
    "version": "1.2.0",
    "x-negotiated": [
      "1.1.0",
      "1.2.0"
    ]
  },
  "producer": {
    "application": {
      "name": "fixture-generator",
      "version": "1.0.0",
      "x-build": {
        "channel": "test",
        "number": 42
      }
    }
  },
  "author": {
    "name": "Fixture Author",
    "x-orcid": null
  },
  "title": "Round-trip preservation fixture",
  "mode": "document",
  "entryPoint": "index.md",
  "language": "en",
  "x-unknown-string": "keep me",
  "x-unknown-number": 3.5,
  "x-unknown-boolean": false,
  "x-unknown-null": null,
  "x-unknown-array": [
    1,
    "two",
    true,
    null,
    {
      "three": 3
    }
  ],
  "x-unknown-object": {
    "nested": {
      "deeper": [
        {
          "a": 1
        },
        {
          "b": [
            false,
            null
          ]
        }
      ]
    },
    "empty": {},
    "emptyList": []
  },
  "profiles": [
    {
      "id": "https://example.com/profiles/report",
      "version": "0.1.0",
      "x-hint": "simulates a future field"
    }
  ]
}
`

func buildRoundTripFixtureZIP(t *testing.T) ([]byte, map[string][]byte) {
	t.Helper()
	largeAgents := []byte("# Large AGENTS\n\n" + strings.Repeat("Preserve untouched AGENTS.md content byte-for-byte.\n", 600))
	customBin := make([]byte, 512)
	for i := range customBin {
		customBin[i] = byte((i*37 + 13) & 0xff)
	}
	entries := map[string][]byte{
		"manifest.json":               []byte(officialRoundTripManifestJSON),
		"AGENTS.md":                   []byte("# Agents\nRoot support instructions kept verbatim.\n"),
		"data/table.csv":              []byte("id,name,score\r\n1,alpha,10\r\n2,beta,20\r\n"),
		"docs/AGENTS.md":              []byte("# Nested Agents\nSubdirectory support instructions.\n"),
		"docs/guide.md":               []byte("# Guide\r\n\r\nUntouched CRLF guide document.\r\n"),
		"extensions/custom-state.bin": customBin,
		"index.md":                    []byte("# Round-trip Fixture\n\nSee [guide](docs/guide.md).\n"),
		"large/AGENTS.md":             largeAgents,
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	keys := make([]string, 0, len(entries))
	for k := range entries {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		hdr := &zip.FileHeader{
			Name:     k,
			Method:   zip.Deflate,
			Modified: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		}
		hdr.SetMode(0o644)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatalf("CreateHeader(%s): %v", k, err)
		}
		if _, err := w.Write(entries[k]); err != nil {
			t.Fatalf("Write(%s): %v", k, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	return buf.Bytes(), entries
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func readRawZIPEntries(t *testing.T, raw []byte) map[string][]byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("zip.NewReader: %v", err)
	}
	out := make(map[string][]byte, len(zr.File))
	for _, zf := range zr.File {
		rc, err := zf.Open()
		if err != nil {
			t.Fatalf("open %q: %v", zf.Name, err)
		}
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read %q: %v", zf.Name, err)
		}
		out[zf.Name] = data
	}
	return out
}

func lookupJSONPointer(t *testing.T, root any, ptr string) (any, bool) {
	t.Helper()
	if ptr == "" {
		return root, true
	}
	if !strings.HasPrefix(ptr, "/") {
		t.Fatalf("invalid JSON pointer %q", ptr)
	}
	cur := root
	for _, seg := range strings.Split(ptr[1:], "/") {
		seg = strings.ReplaceAll(strings.ReplaceAll(seg, "~1", "/"), "~0", "~")
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		val, exists := m[seg]
		if !exists {
			return nil, false
		}
		cur = val
	}
	return cur, true
}

func assertPreservedRoundTrip(t *testing.T, label string, savedRaw []byte, origEntries map[string][]byte, changed, removed []string) {
	t.Helper()
	arc, err := OpenBytes(savedRaw)
	if err != nil {
		t.Fatalf("%s: OpenBytes after save failed: %v", label, err)
	}
	defer func() { _ = arc.Close() }()
	if arc.EntryPoint() != "index.md" {
		t.Fatalf("%s: EntryPoint = %q, want index.md", label, arc.EntryPoint())
	}

	gotEntries := readRawZIPEntries(t, savedRaw)
	var origManifest, gotManifest any
	if err := json.Unmarshal(origEntries["manifest.json"], &origManifest); err != nil {
		t.Fatalf("unmarshal orig manifest: %v", err)
	}
	if err := json.Unmarshal(gotEntries["manifest.json"], &gotManifest); err != nil {
		t.Fatalf("%s: unmarshal saved manifest: %v", label, err)
	}

	// Verify all Spec §6.3 unknown top-level and nested manifest values survive identically.
	preservedPointers := []string{
		"/spec/x-negotiated",
		"/producer/application/x-build",
		"/author/x-orcid",
		"/x-unknown-string",
		"/x-unknown-number",
		"/x-unknown-boolean",
		"/x-unknown-null",
		"/x-unknown-array",
		"/x-unknown-object",
		"/profiles",
	}
	for _, ptr := range preservedPointers {
		want, okW := lookupJSONPointer(t, origManifest, ptr)
		got, okG := lookupJSONPointer(t, gotManifest, ptr)
		if !okW || !okG || !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: manifest pointer %s = (%v, %v), want (%v, %v)", label, ptr, got, okG, want, okW)
		}
	}

	// Verify every untouched entry matches original path, byte length, and SHA-256.
	for name, origData := range origEntries {
		if name == "manifest.json" {
			continue
		}
		if slices.Contains(removed, name) {
			if _, exists := gotEntries[name]; exists {
				t.Fatalf("%s: removed entry %q still exists in archive", label, name)
			}
			continue
		}
		gotData, exists := gotEntries[name]
		if !exists {
			t.Fatalf("%s: expected entry %q missing after save", label, name)
		}
		if slices.Contains(changed, name) {
			continue
		}
		if len(gotData) != len(origData) || sha256Hex(gotData) != sha256Hex(origData) {
			t.Fatalf("%s: untouched entry %q changed (len %d->%d, sha256 %s->%s)",
				label, name, len(origData), len(gotData), sha256Hex(origData), sha256Hex(gotData))
		}
	}
}

func TestModifyRoundTripSpecFlows(t *testing.T) {
	baseZIP, origEntries := buildRoundTripFixtureZIP(t)
	t1 := time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 4, 1, 10, 5, 0, 0, time.UTC)

	// Flow 1: Open and save without an edit, repeated twice.
	t.Run("flow1_save_without_changes_twice", func(t *testing.T) {
		cur := baseZIP
		for pass, ts := range []time.Time{t1, t2} {
			arc, err := OpenBytes(cur)
			if err != nil {
				t.Fatalf("pass %d OpenBytes: %v", pass+1, err)
			}
			next, err := arc.BuildModified(ModifyOptions{ModTime: ts})
			_ = arc.Close()
			if err != nil {
				t.Fatalf("pass %d BuildModified: %v", pass+1, err)
			}
			assertPreservedRoundTrip(t, "flow1", next, origEntries, nil, nil)
			reopened, err := OpenBytes(next)
			if err != nil {
				t.Fatalf("pass %d reopen: %v", pass+1, err)
			}
			if m := reopened.Manifest(); m == nil || m.Modified == nil || m.Modified.When != ts.Format(time.RFC3339) {
				t.Fatalf("pass %d modified = %+v, want %s", pass+1, m, ts.Format(time.RFC3339))
			}
			_ = reopened.Close()
			cur = next
		}
	})

	// Flow 2: Change recognized manifest fields (including nested objects), repeated twice.
	t.Run("flow2_change_manifest_field_twice", func(t *testing.T) {
		cur := baseZIP
		title1 := "Edited title"
		title2 := "Edited title 2"
		for pass, title := range []string{title1, title2} {
			arc, err := OpenBytes(cur)
			if err != nil {
				t.Fatalf("pass %d OpenBytes: %v", pass+1, err)
			}
			tVal := title
			next, err := arc.BuildModified(ModifyOptions{
				Manifest: &ManifestPatch{
					Title: &tVal,
					Producer: &ProducerInfo{
						Application: &ToolInfo{Version: "1.1.0"},
					},
					Author: &Person{Email: "author@example.com"},
				},
				ModTime: t1.Add(time.Duration(pass) * time.Minute),
			})
			_ = arc.Close()
			if err != nil {
				t.Fatalf("pass %d BuildModified: %v", pass+1, err)
			}
			assertPreservedRoundTrip(t, "flow2", next, origEntries, nil, nil)
			reopened, err := OpenBytes(next)
			if err != nil {
				t.Fatalf("pass %d reopen: %v", pass+1, err)
			}
			m := reopened.Manifest()
			if m.Title != title || m.Author.Name != "Fixture Author" || m.Author.Email != "author@example.com" ||
				m.Producer.Application.Name != "fixture-generator" || m.Producer.Application.Version != "1.1.0" {
				t.Fatalf("pass %d unexpected merged manifest: %+v", pass+1, m)
			}
			_ = reopened.Close()
			cur = next
		}
	})

	// Flow 3: Edit document content (append to index.md), repeated twice.
	t.Run("flow3_edit_text_twice", func(t *testing.T) {
		cur := baseZIP
		for pass, extra := range []string{"\nAppended line 1.\r\n", "\nAppended line 2.\n"} {
			arc, err := OpenBytes(cur)
			if err != nil {
				t.Fatalf("pass %d OpenBytes: %v", pass+1, err)
			}
			oldMD, err := arc.ReadMarkdown("index.md")
			if err != nil {
				t.Fatalf("pass %d ReadMarkdown: %v", pass+1, err)
			}
			next, err := arc.BuildModified(ModifyOptions{
				WriteFiles: []File{{Path: "index.md", Data: []byte(oldMD + extra)}},
				ModTime:    t1.Add(time.Duration(pass) * time.Minute),
			})
			_ = arc.Close()
			if err != nil {
				t.Fatalf("pass %d BuildModified: %v", pass+1, err)
			}
			assertPreservedRoundTrip(t, "flow3", next, origEntries, []string{"index.md"}, nil)
			got := readRawZIPEntries(t, next)
			if bytes.Contains(got["index.md"], []byte("\r")) {
				t.Fatalf("pass %d edited index.md must use LF endings, got %q", pass+1, string(got["index.md"]))
			}
			// Untouched docs/guide.md must retain its original CRLF bytes untouched.
			if !bytes.Contains(got["docs/guide.md"], []byte("\r\n")) {
				t.Fatalf("pass %d untouched docs/guide.md lost original CRLF", pass+1)
			}
			cur = next
		}
	})

	// Flow 4: Add a resource (images/added.png), repeated twice.
	t.Run("flow4_add_resource_twice", func(t *testing.T) {
		pngBytes := []byte("\x89PNG\r\n\x1a\nfake-png-payload")
		cur := baseZIP
		for pass, name := range []string{"images/added.png", "images/added-2.png"} {
			arc, err := OpenBytes(cur)
			if err != nil {
				t.Fatalf("pass %d OpenBytes: %v", pass+1, err)
			}
			next, err := arc.BuildModified(ModifyOptions{
				WriteFiles: []File{{Path: name, Data: pngBytes}},
				ModTime:    t1.Add(time.Duration(pass) * time.Minute),
			})
			_ = arc.Close()
			if err != nil {
				t.Fatalf("pass %d BuildModified: %v", pass+1, err)
			}
			assertPreservedRoundTrip(t, "flow4", next, origEntries, nil, nil)
			reopened, err := OpenBytes(next)
			if err != nil {
				t.Fatalf("pass %d reopen: %v", pass+1, err)
			}
			var foundInfo EntryInfo
			found := false
			for _, ei := range reopened.Entries() {
				if ei.Path == name {
					foundInfo = ei
					found = true
					break
				}
			}
			if !found || foundInfo.Method != zip.Store {
				t.Fatalf("pass %d added PNG info = (%+v, %v), want Store", pass+1, foundInfo, found)
			}
			_ = reopened.Close()
			cur = next
		}
	})

	// Flow 5: Remove a recognized resource (docs/guide.md) and update index.md, repeated twice.
	t.Run("flow5_remove_resource_twice", func(t *testing.T) {
		cur := baseZIP
		for pass := range 2 {
			arc, err := OpenBytes(cur)
			if err != nil {
				t.Fatalf("pass %d OpenBytes: %v", pass+1, err)
			}
			var del []string
			if pass == 0 {
				del = []string{"docs/guide.md"}
			}
			next, err := arc.BuildModified(ModifyOptions{
				WriteFiles:  []File{{Path: "index.md", Data: []byte("# Round-trip Fixture\n\nGuide removed.\n")}},
				DeletePaths: del,
				ModTime:     t1.Add(time.Duration(pass) * time.Minute),
			})
			_ = arc.Close()
			if err != nil {
				t.Fatalf("pass %d BuildModified: %v", pass+1, err)
			}
			assertPreservedRoundTrip(t, "flow5", next, origEntries, []string{"index.md"}, []string{"docs/guide.md"})
			cur = next
		}
	})
}

func TestModifyNoManifestArchives(t *testing.T) {
	t.Run("resolved_entry_adds_manifest_with_same_entrypoint", func(t *testing.T) {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for name, content := range map[string]string{
			"guide.md":   "# Sole Root\n\nHello.\n",
			"AGENTS.md":  "Support file.\n",
			"notes/a.md": "# Sub\n",
		} {
			w, _ := zw.Create(name)
			_, _ = w.Write([]byte(content))
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		arc, err := OpenBytes(buf.Bytes())
		if err != nil {
			t.Fatalf("OpenBytes: %v", err)
		}
		if arc.HasManifest() || arc.EntryPoint() != "guide.md" {
			t.Fatalf("HasManifest=%v EntryPoint=%q", arc.HasManifest(), arc.EntryPoint())
		}
		saved, err := arc.BuildModified(ModifyOptions{
			WriteFiles: []File{{Path: "guide.md", Data: []byte("# Sole Root\n\nEdited.\n")}},
			ModTime:    time.Date(2026, 4, 2, 12, 0, 0, 0, time.UTC),
		})
		_ = arc.Close()
		if err != nil {
			t.Fatalf("BuildModified: %v", err)
		}
		reopened, err := OpenBytes(saved)
		if err != nil {
			t.Fatalf("reopen: %v", err)
		}
		defer func() { _ = reopened.Close() }()
		if !reopened.HasManifest() || reopened.EntryPoint() != "guide.md" {
			t.Fatalf("expected synthesized manifest with guide.md, got hasManifest=%v ep=%q", reopened.HasManifest(), reopened.EntryPoint())
		}
		if m := reopened.Manifest(); m == nil || m.Spec == nil || m.Spec.Version != SpecVersion || m.Modified == nil {
			t.Fatalf("unexpected synthesized manifest: %+v", m)
		}
		if got, _ := reopened.ReadFile("AGENTS.md"); string(got) != "Support file.\n" {
			t.Fatalf("AGENTS.md lost: %q", string(got))
		}
	})

	t.Run("unresolved_archive_keeps_no_manifest", func(t *testing.T) {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for name, content := range map[string]string{
			"alpha.md": "# Alpha\n",
			"beta.md":  "# Beta\n",
		} {
			w, _ := zw.Create(name)
			_, _ = w.Write([]byte(content))
		}
		_ = zw.Close()

		arc, err := OpenBytes(buf.Bytes())
		if !errors.Is(err, ErrEntryPointUnresolved) {
			t.Fatalf("expected ErrEntryPointUnresolved, got %v", err)
		}
		saved, err := arc.BuildModified(ModifyOptions{
			WriteFiles: []File{{Path: "beta.md", Data: []byte("# Beta Edited\n")}},
		})
		_ = arc.Close()
		if err != nil {
			t.Fatalf("BuildModified: %v", err)
		}
		reopened, err := OpenBytes(saved)
		if !errors.Is(err, ErrEntryPointUnresolved) {
			t.Fatalf("expected unresolved archive to remain unresolved, got err=%v ep=%q", err, reopened.EntryPoint())
		}
		if reopened.HasManifest() {
			t.Fatalf("unresolved archive should not invent a manifest without explicit entryPoint")
		}
		got, err := reopened.ReadMarkdown("beta.md")
		if err != nil || got != "# Beta Edited\n" {
			t.Fatalf("beta.md = %q (err=%v)", got, err)
		}
		_ = reopened.Close()
	})
}

func TestModifyPreservesSkippedSymlinkEntry(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("index.md")
	_, _ = w.Write([]byte("# Doc\n"))
	symHdr := &zip.FileHeader{Name: "link-outside.md", Method: zip.Deflate}
	symHdr.SetMode(fs.ModeSymlink | 0o777)
	sw, _ := zw.CreateHeader(symHdr)
	_, _ = sw.Write([]byte("../../etc/passwd"))
	_ = zw.Close()

	// Save twice consecutively to confirm skipped symlink is never silently dropped.
	cur := buf.Bytes()
	for pass := range 2 {
		arc, err := OpenBytes(cur)
		if err != nil {
			t.Fatalf("pass %d OpenBytes: %v", pass+1, err)
		}
		if !slices.Equal(arc.SkippedEntries(), []string{"link-outside.md"}) {
			t.Fatalf("pass %d SkippedEntries = %v", pass+1, arc.SkippedEntries())
		}
		// Attempting to write over a retained skipped entry must fail.
		if _, err := arc.BuildModified(ModifyOptions{
			WriteFiles: []File{{Path: "link-outside.md", Data: []byte("hijack")}},
		}); !errors.Is(err, ErrDuplicatePath) {
			t.Fatalf("expected ErrDuplicatePath colliding with skipped symlink, got %v", err)
		}
		next, err := arc.BuildModified(ModifyOptions{
			WriteFiles: []File{{Path: "index.md", Data: []byte("# Doc Edited\n")}},
		})
		_ = arc.Close()
		if err != nil {
			t.Fatalf("pass %d BuildModified: %v", pass+1, err)
		}
		zr, err := zip.NewReader(bytes.NewReader(next), int64(len(next)))
		if err != nil {
			t.Fatalf("pass %d zip.NewReader: %v", pass+1, err)
		}
		foundSym := false
		for _, zf := range zr.File {
			if zf.Name == "link-outside.md" {
				foundSym = true
				if zf.Mode()&fs.ModeSymlink == 0 {
					t.Fatalf("pass %d symlink mode lost: %v", pass+1, zf.Mode())
				}
				rc, _ := zf.Open()
				target, _ := io.ReadAll(rc)
				_ = rc.Close()
				if string(target) != "../../etc/passwd" {
					t.Fatalf("pass %d symlink target changed: %q", pass+1, string(target))
				}
			}
		}
		if !foundSym {
			t.Fatalf("pass %d skipped symlink entry was silently dropped", pass+1)
		}
		cur = next
	}

	// Explicit DeletePaths removes the symlink when the caller opts in.
	arc, err := OpenBytes(cur)
	if err != nil {
		t.Fatal(err)
	}
	cleaned, err := arc.BuildModified(ModifyOptions{DeletePaths: []string{"link-outside.md"}})
	_ = arc.Close()
	if err != nil {
		t.Fatalf("explicit delete symlink failed: %v", err)
	}
	reopened, err := OpenBytes(cleaned)
	if err != nil {
		t.Fatal(err)
	}
	if len(reopened.SkippedEntries()) != 0 {
		t.Fatalf("expected symlink removed, got %v", reopened.SkippedEntries())
	}
	_ = reopened.Close()
}

func TestModifyDiskBackedAndValidationErrors(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.mdz")
	raw, orig := buildRoundTripFixtureZIP(t)
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	arc, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = arc.Close() }()

	// Cannot delete entryPoint.
	if _, err := arc.BuildModified(ModifyOptions{DeletePaths: []string{"index.md"}}); !errors.Is(err, ErrEntryPointMissing) {
		t.Fatalf("deleting entryPoint: got %v, want ErrEntryPointMissing", err)
	}
	// Cannot create file/dir conflict with existing "docs" directory.
	if _, err := arc.BuildModified(ModifyOptions{WriteFiles: []File{{Path: "docs", Data: []byte("bad")}}}); !errors.Is(err, ErrPathConflict) {
		t.Fatalf("file/dir conflict: got %v, want ErrPathConflict", err)
	}
	// Cannot write manifest.json directly via WriteFiles.
	if _, err := arc.BuildModified(ModifyOptions{WriteFiles: []File{{Path: "manifest.json", Data: []byte("{}")}}}); !errors.Is(err, ErrDuplicatePath) {
		t.Fatalf("manifest via WriteFiles: got %v, want ErrDuplicatePath", err)
	}
	// Cannot write invalid UTF-8 Markdown.
	if _, err := arc.BuildModified(ModifyOptions{WriteFiles: []File{{Path: "index.md", Data: []byte{0xff, 0xfe}}}}); !errors.Is(err, ErrZipInvalid) {
		t.Fatalf("invalid UTF-8: got %v, want ErrZipInvalid", err)
	}

	// Disk-backed WriteModified releases its handle cleanly so caller can replace the original path.
	modified, err := arc.BuildModified(ModifyOptions{
		WriteFiles: []File{{Path: "index.md", Data: []byte("# Disk Edited\n")}},
	})
	if err != nil {
		t.Fatalf("disk BuildModified: %v", err)
	}
	assertPreservedRoundTrip(t, "disk", modified, orig, []string{"index.md"}, nil)
	if err := os.WriteFile(path, modified, 0o644); err != nil {
		t.Fatalf("overwrite original file after disk-backed BuildModified failed: %v", err)
	}
}
