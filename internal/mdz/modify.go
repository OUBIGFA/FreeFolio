package mdz

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// ManifestPatch updates recognized manifest.json fields while preserving all
// unrecognized top-level and nested JSON fields (Spec §6.3, §14.1).
// Nil fields leave the corresponding manifest member untouched.
type ManifestPatch struct {
	Title       *string
	Mode        *string
	EntryPoint  *string
	Language    *string
	Description *string
	Version     *string
	License     *string
	Cover       *string
	Keywords    *[]string
	Spec        *SpecInfo
	Producer    *ProducerInfo
	Author      *Person
	Modified    *Timestamp
}

// ModifyOptions configures surgical modification of an existing .mdz archive
// in accordance with MDZip Specification §14.1.
type ModifyOptions struct {
	// WriteFiles adds new entries or replaces existing entries by path.
	// Markdown files are validated as UTF-8 and written with LF line endings.
	WriteFiles []File

	// DeletePaths removes entries by path. Removing the resolved entryPoint is
	// rejected unless Manifest.EntryPoint explicitly moves it.
	DeletePaths []string

	// Manifest applies optional field updates merged into the existing
	// manifest.json without dropping unknown fields.
	Manifest *ManifestPatch

	// ModTime sets ZIP modification timestamps for rewritten/added entries and
	// the automatic manifest.modified timestamp. Defaults to time.Now().UTC().
	ModTime time.Time

	// KeepModified skips automatically updating manifest.modified when true
	// (unless Manifest.Modified is explicitly provided).
	KeepModified bool
}

// BuildModified applies opts to the archive and returns the modified ZIP bytes.
func (a *Archive) BuildModified(opts ModifyOptions) ([]byte, error) {
	var buf bytes.Buffer
	if err := a.WriteModified(&buf, opts); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// WriteModified writes a modified copy of the archive to w, copying every
// untouched entry byte-for-byte via zip.Writer.Copy (including unrecognized
// files, directory entries, and skipped symlinks/special entries) and merging
// manifest.json updates without dropping unknown fields (Spec §6.3, §14.1).
func (a *Archive) WriteModified(w io.Writer, opts ModifyOptions) error {
	if a == nil {
		return fmt.Errorf("%w: nil archive", ErrZipInvalid)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || a.zr == nil {
		return fmt.Errorf("%w: archive is closed", ErrZipInvalid)
	}

	now := opts.ModTime.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}

	// 1. Validate and normalize WriteFiles.
	writesByNFC := make(map[string]File, len(opts.WriteFiles))
	for _, f := range opts.WriteFiles {
		nfc := normalizeNFC(f.Path)
		if err := ValidateEntryPath(nfc, false); err != nil {
			return err
		}
		if nfc == ManifestPath {
			return fmt.Errorf("%w: update manifest.json via ModifyOptions.Manifest", ErrDuplicatePath)
		}
		if _, dup := writesByNFC[nfc]; dup {
			return fmt.Errorf("%w: duplicate path %q", ErrDuplicatePath, nfc)
		}
		data := f.Data
		if IsMarkdownPath(nfc) {
			if !utf8.Valid(data) {
				return fmt.Errorf("%w: Markdown file %q is not valid UTF-8", ErrZipInvalid, nfc)
			}
			// Spec §12.2 / §14.1: write LF line endings in Markdown files we create or modify.
			data = normalizeLFBytes(data)
		}
		writesByNFC[nfc] = File{Path: nfc, Data: data}
	}

	// 2. Validate DeletePaths.
	deleteSet := make(map[string]bool, len(opts.DeletePaths))
	for _, rawPath := range opts.DeletePaths {
		trimmed := strings.TrimSuffix(rawPath, "/")
		nfc := normalizeNFC(trimmed)
		if err := ValidateEntryPath(nfc, false); err != nil {
			return err
		}
		if nfc == ManifestPath {
			return fmt.Errorf("%w: cannot delete manifest.json", ErrManifestInvalid)
		}
		if _, replaced := writesByNFC[nfc]; !replaced {
			deleteSet[nfc] = true
		}
	}

	// 3. Build post-modification path table to check conflicts and entryPoint integrity
	// before writing any output bytes.
	regularFilesNFC := make(map[string]bool, len(a.entries)+len(writesByNFC)+1)
	dirEntriesNFC := make(map[string]bool)
	dirPrefixes := make(map[string]bool)
	skippedRetainedNFC := make(map[string]bool)

	recordAncestors := func(nfc string) {
		for idx := strings.IndexByte(nfc, '/'); idx >= 0; {
			dirPrefixes[nfc[:idx]] = true
			next := strings.IndexByte(nfc[idx+1:], '/')
			if next < 0 {
				break
			}
			idx += 1 + next
		}
	}

	for _, zf := range a.zr.File {
		isDir := strings.HasSuffix(zf.Name, "/")
		trimmed := strings.TrimSuffix(zf.Name, "/")
		nfc := normalizeNFC(trimmed)
		if isSkippedEntryMode(zf.Mode()) {
			if deleteSet[nfc] {
				continue
			}
			skippedRetainedNFC[nfc] = true
			continue
		}
		if !isDir && nfc == ManifestPath {
			continue
		}
		if deleteSet[nfc] {
			continue
		}
		if isDir {
			dirEntriesNFC[nfc] = true
			dirPrefixes[nfc] = true
			recordAncestors(nfc)
			continue
		}
		regularFilesNFC[nfc] = true
		recordAncestors(nfc)
	}

	for nfc := range writesByNFC {
		if skippedRetainedNFC[nfc] {
			return fmt.Errorf("%w: %q collides with preserved non-regular entry", ErrDuplicatePath, nfc)
		}
		if dirEntriesNFC[nfc] || dirPrefixes[nfc] {
			return fmt.Errorf("%w: file %q conflicts with directory", ErrPathConflict, nfc)
		}
		regularFilesNFC[nfc] = true
		recordAncestors(nfc)
	}

	// Check every resulting regular file against every resulting directory prefix.
	for nfc := range regularFilesNFC {
		if dirPrefixes[nfc] {
			return fmt.Errorf("%w: file %q conflicts with directory", ErrPathConflict, nfc)
		}
	}

	// 4. Determine entryPoint and prepare manifest.json bytes (Spec §6.3, §14.1).
	var targetEP string
	if opts.Manifest != nil && opts.Manifest.EntryPoint != nil {
		ep := normalizeNFC(cleanSingleLeadingDotSlash(*opts.Manifest.EntryPoint))
		if ep == "" || ValidateEntryPath(ep, false) != nil || !IsMarkdownPath(ep) {
			return fmt.Errorf("%w: %q", ErrEntryPointInvalid, *opts.Manifest.EntryPoint)
		}
		if !regularFilesNFC[ep] {
			return fmt.Errorf("%w: %q not found in modified archive", ErrEntryPointMissing, ep)
		}
		targetEP = ep
	} else if a.entryPoint != "" {
		ep := normalizeNFC(a.entryPoint)
		if !regularFilesNFC[ep] {
			return fmt.Errorf("%w: cannot remove entryPoint %q", ErrEntryPointMissing, a.entryPoint)
		}
		targetEP = ep
	}

	writeManifest := a.hasManifest || targetEP != "" || opts.Manifest != nil
	var manifestBytes []byte
	if writeManifest {
		var baseRaw []byte
		if a.hasManifest {
			baseRaw = a.rawManifest
		}
		var err error
		manifestBytes, err = mergeManifestJSON(baseRaw, targetEP, opts.Manifest, now, !opts.KeepModified)
		if err != nil {
			return err
		}
	}

	// 5. Stream the modified ZIP archive, copying untouched entries verbatim.
	runWrite := func() error {
		zw := zip.NewWriter(w)
		writeEntry := func(entryPath string, data []byte) error {
			hdr := &zip.FileHeader{
				Name:     entryPath,
				Method:   compressionMethodFor(entryPath),
				Modified: now,
			}
			hdr.SetMode(0o644)
			ew, err := zw.CreateHeader(hdr)
			if err != nil {
				return err
			}
			_, err = ew.Write(data)
			return err
		}

		wroteManifest := false
		writtenNFC := make(map[string]bool, len(writesByNFC))

		for _, zf := range a.zr.File {
			isDir := strings.HasSuffix(zf.Name, "/")
			trimmed := strings.TrimSuffix(zf.Name, "/")
			nfc := normalizeNFC(trimmed)

			if isSkippedEntryMode(zf.Mode()) {
				if deleteSet[nfc] {
					continue
				}
				if err := zw.Copy(zf); err != nil {
					_ = zw.Close()
					return err
				}
				continue
			}
			if !isDir && nfc == ManifestPath {
				if writeManifest && !wroteManifest {
					if err := writeEntry(ManifestPath, manifestBytes); err != nil {
						_ = zw.Close()
						return err
					}
					wroteManifest = true
				}
				continue
			}
			if deleteSet[nfc] {
				continue
			}
			if isDir {
				if err := zw.Copy(zf); err != nil {
					_ = zw.Close()
					return err
				}
				continue
			}
			if f, replaced := writesByNFC[nfc]; replaced {
				if err := writeEntry(f.Path, f.Data); err != nil {
					_ = zw.Close()
					return err
				}
				writtenNFC[nfc] = true
				continue
			}
			if err := zw.Copy(zf); err != nil {
				_ = zw.Close()
				return err
			}
		}

		if writeManifest && !wroteManifest {
			if err := writeEntry(ManifestPath, manifestBytes); err != nil {
				_ = zw.Close()
				return err
			}
		}

		// Append newly added entries in deterministic path order.
		var added []File
		for nfc, f := range writesByNFC {
			if !writtenNFC[nfc] {
				added = append(added, f)
			}
		}
		slices.SortFunc(added, func(x, y File) int {
			return strings.Compare(x.Path, y.Path)
		})
		for _, f := range added {
			if err := writeEntry(f.Path, f.Data); err != nil {
				_ = zw.Close()
				return err
			}
		}

		return zw.Close()
	}

	if a.zipSrc != nil {
		return a.zipSrc.withOpen(runWrite)
	}
	return runWrite()
}

func mergeManifestJSON(raw []byte, defaultEntryPoint string, patch *ManifestPatch, now time.Time, touchModified bool) ([]byte, error) {
	top := make(map[string]json.RawMessage)
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &top); err != nil || top == nil {
			return nil, fmt.Errorf("%w: existing manifest.json is not a JSON object", ErrManifestInvalid)
		}
	}

	// Ensure newly synthesized or minimal manifests satisfy Spec §14.1 (spec.version + entryPoint)
	// without overwriting existing spec/entryPoint objects that may carry unknown nested fields.
	if _, hasSpec := top["spec"]; !hasSpec {
		if err := setJSONField(top, "spec", &SpecInfo{Name: SpecName, Version: SpecVersion}); err != nil {
			return nil, err
		}
	}
	if _, hasEP := top["entryPoint"]; !hasEP && defaultEntryPoint != "" {
		if err := setJSONField(top, "entryPoint", defaultEntryPoint); err != nil {
			return nil, err
		}
	}

	if patch != nil {
		if patch.Spec != nil {
			if err := mergeJSONObjectField(top, "spec", func(obj map[string]json.RawMessage) error {
				if patch.Spec.Name != "" {
					if err := setJSONField(obj, "name", patch.Spec.Name); err != nil {
						return err
					}
				}
				if patch.Spec.Version != "" {
					major, _, _, ok := parseSemver(patch.Spec.Version)
					if !ok {
						return fmt.Errorf("%w: invalid spec.version %q", ErrManifestInvalid, patch.Spec.Version)
					}
					if major > SupportedMajor {
						return fmt.Errorf("%w: spec.version %q (major %d > %d)", ErrVersionUnsupported, patch.Spec.Version, major, SupportedMajor)
					}
					if err := setJSONField(obj, "version", patch.Spec.Version); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				return nil, err
			}
		}
		if patch.Producer != nil {
			if err := mergeJSONObjectField(top, "producer", func(obj map[string]json.RawMessage) error {
				if patch.Producer.Application != nil {
					if err := mergeToolInfoField(obj, "application", patch.Producer.Application); err != nil {
						return err
					}
				}
				if patch.Producer.Core != nil {
					if err := mergeToolInfoField(obj, "core", patch.Producer.Core); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				return nil, err
			}
		}
		if patch.Author != nil {
			if err := mergePersonField(top, "author", patch.Author); err != nil {
				return nil, err
			}
		}
		if patch.Title != nil {
			if err := setOrDeleteStringField(top, "title", *patch.Title); err != nil {
				return nil, err
			}
		}
		if patch.Mode != nil {
			mode := *patch.Mode
			if mode != ModeDocument && mode != ModeProject {
				return nil, fmt.Errorf("%w: %q", ErrModeUnsupported, mode)
			}
			if err := setJSONField(top, "mode", mode); err != nil {
				return nil, err
			}
		}
		if patch.EntryPoint != nil {
			ep := normalizeNFC(cleanSingleLeadingDotSlash(*patch.EntryPoint))
			if ep == "" || ValidateEntryPath(ep, false) != nil || !IsMarkdownPath(ep) {
				return nil, fmt.Errorf("%w: %q", ErrEntryPointInvalid, *patch.EntryPoint)
			}
			if err := setJSONField(top, "entryPoint", ep); err != nil {
				return nil, err
			}
		}
		if patch.Language != nil {
			if err := setOrDeleteStringField(top, "language", *patch.Language); err != nil {
				return nil, err
			}
		}
		if patch.Description != nil {
			if err := setOrDeleteStringField(top, "description", *patch.Description); err != nil {
				return nil, err
			}
		}
		if patch.Version != nil {
			if err := setOrDeleteStringField(top, "version", *patch.Version); err != nil {
				return nil, err
			}
		}
		if patch.License != nil {
			if err := setOrDeleteStringField(top, "license", *patch.License); err != nil {
				return nil, err
			}
		}
		if patch.Cover != nil {
			cov := strings.TrimSpace(*patch.Cover)
			if cov == "" {
				delete(top, "cover")
			} else {
				cov = normalizeNFC(cleanSingleLeadingDotSlash(cov))
				if err := ValidateEntryPath(cov, false); err != nil {
					return nil, fmt.Errorf("%w: invalid cover %q", ErrPathInvalid, *patch.Cover)
				}
				if err := setJSONField(top, "cover", cov); err != nil {
					return nil, err
				}
			}
		}
		if patch.Keywords != nil {
			if len(*patch.Keywords) == 0 {
				delete(top, "keywords")
			} else if err := setJSONField(top, "keywords", *patch.Keywords); err != nil {
				return nil, err
			}
		}
		if patch.Modified != nil {
			when := patch.Modified.When
			if when == "" {
				when = now.Format(time.RFC3339)
			} else if !validRFC3339(when) {
				return nil, fmt.Errorf("%w: invalid modified.when %q", ErrManifestInvalid, when)
			}
			if err := mergeJSONObjectField(top, "modified", func(obj map[string]json.RawMessage) error {
				if err := setJSONField(obj, "when", when); err != nil {
					return err
				}
				if patch.Modified.By != nil {
					return mergePersonField(obj, "by", patch.Modified.By)
				}
				return nil
			}); err != nil {
				return nil, err
			}
			touchModified = false
		}
	}

	if touchModified {
		if err := mergeJSONObjectField(top, "modified", func(obj map[string]json.RawMessage) error {
			if err := setJSONField(obj, "when", now.Format(time.RFC3339)); err != nil {
				return err
			}
			// Drop any previous modifier attribution so an automated update
			// does not falsely claim an earlier author performed this edit,
			// while keeping any unrecognized x-* fields inside modified.
			delete(obj, "by")
			return nil
		}); err != nil {
			return nil, err
		}
	}

	out, err := marshalJSONNoEscapeIndent(top)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrManifestInvalid, err)
	}
	return normalizeLFBytes(out), nil
}

func mergeJSONObjectField(parent map[string]json.RawMessage, key string, fn func(obj map[string]json.RawMessage) error) error {
	var obj map[string]json.RawMessage
	if existing, ok := parent[key]; ok {
		var parsed map[string]json.RawMessage
		if err := json.Unmarshal(existing, &parsed); err == nil && parsed != nil {
			obj = parsed
		}
	}
	if obj == nil {
		obj = make(map[string]json.RawMessage)
	}
	if err := fn(obj); err != nil {
		return err
	}
	return setJSONField(parent, key, obj)
}

func mergeToolInfoField(parent map[string]json.RawMessage, key string, info *ToolInfo) error {
	return mergeJSONObjectField(parent, key, func(obj map[string]json.RawMessage) error {
		if info.Name != "" {
			if err := setJSONField(obj, "name", info.Name); err != nil {
				return err
			}
		}
		if info.Version != "" {
			if err := setJSONField(obj, "version", info.Version); err != nil {
				return err
			}
		}
		if info.URL != "" {
			if err := setJSONField(obj, "url", info.URL); err != nil {
				return err
			}
		}
		return nil
	})
}

func mergePersonField(parent map[string]json.RawMessage, key string, p *Person) error {
	return mergeJSONObjectField(parent, key, func(obj map[string]json.RawMessage) error {
		if p.Name != "" {
			if err := setJSONField(obj, "name", p.Name); err != nil {
				return err
			}
		}
		if p.Email != "" {
			if err := setJSONField(obj, "email", p.Email); err != nil {
				return err
			}
		}
		if p.URL != "" {
			if err := setJSONField(obj, "url", p.URL); err != nil {
				return err
			}
		}
		return nil
	})
}

func setOrDeleteStringField(dst map[string]json.RawMessage, key, val string) error {
	if val == "" {
		delete(dst, key)
		return nil
	}
	return setJSONField(dst, key, val)
}

func setJSONField(dst map[string]json.RawMessage, key string, val any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(val); err != nil {
		return fmt.Errorf("%w: encode %q: %v", ErrManifestInvalid, key, err)
	}
	dst[key] = json.RawMessage(bytes.TrimRight(buf.Bytes(), "\r\n"))
	return nil
}

func marshalJSONNoEscapeIndent(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
