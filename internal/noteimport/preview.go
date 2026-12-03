package noteimport

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

// Preview freezes converted bytes for review. Run verifies original inputs
// again and only creates files, so a reviewed plan cannot overwrite user edits.
type Preview struct {
	Source, Destination, Folder string
	Items                       []PreviewItem
	Issues                      []Issue
	originals                   map[string][32]byte
	completed                   map[string]bool
	canonicalize                func(string) (string, error)
}
type PreviewItem struct {
	Path      string
	Bytes     int
	Duplicate string
	Skip      bool
	data      []byte
}

func Prepare(ctx context.Context, src, dst string, canonicalize func(string) (string, error)) (*Preview, error) {
	s, err := openSource(src)
	if err != nil {
		return nil, err
	}
	absSource, _ := filepath.Abs(src)
	absDest, _ := filepath.Abs(dst)
	if rel, e := filepath.Rel(absSource, absDest); e == nil && (rel == "." || filepath.IsLocal(rel)) {
		return nil, errors.New("destination must be outside the source library")
	}
	p := &Preview{Source: src, Destination: dst, canonicalize: canonicalize, originals: map[string][32]byte{}, completed: map[string]bool{}}
	for _, file := range s.files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if data, e := s.read(file); e == nil {
			p.originals[file] = sha256.Sum256(data)
		}
	}
	var total int
	outputPaths := map[string]bool{}
	var report Report
	err = convertSource(s, func(rel string, data []byte) error {
		key := strings.ToLower(rel)
		if !safeName(rel) || outputPaths[key] {
			return fmt.Errorf("unsafe or duplicate converted path: %s", rel)
		}
		outputPaths[key] = true
		if err := ctx.Err(); err != nil {
			return err
		}
		total += len(data)
		if total > 512<<20 {
			return errors.New("preview exceeds 512 MiB")
		}
		item := PreviewItem{Path: rel, Bytes: len(data), data: data}
		if full, e := vault.Resolve(dst, rel); e == nil {
			if existing, e := os.ReadFile(full); e == nil && sha256.Sum256(existing) == sha256.Sum256(data) {
				item.Duplicate = rel
			}
		}
		p.Items = append(p.Items, item)
		return nil
	}, canonicalize, &report)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if total > 512<<20 {
		return nil, errors.New("preview exceeds 512 MiB")
	}
	p.Issues = report.Issues
	known := map[string]bool{}
	for _, item := range p.Items {
		known[item.Path] = true
	}
	for _, item := range p.Items {
		if !strings.EqualFold(path.Ext(item.Path), ".md") {
			continue
		}
		for _, match := range markdownResources.FindAllStringSubmatch(string(item.data), -1) {
			raw := ""
			for _, v := range match[1:] {
				if v != "" {
					raw = v
					break
				}
			}
			if strings.Contains(raw, ":") || strings.HasPrefix(raw, "#") {
				continue
			}
			raw, _, _ = strings.Cut(raw, "#")
			raw, _, _ = strings.Cut(raw, "|")
			ref := path.Clean(path.Join(path.Dir(item.Path), raw))
			if raw != "" && !known[ref] && !known[ref+".md"] {
				p.Issues = append(p.Issues, Issue{item.Path, "missing", "Referenced file is missing: " + raw})
			}
		}
	}
	return p, nil
}

// Refresh scans again without writing. Completed entries remain owned by the
// earlier run; newly readable or failed entries require another confirmation.
func (p *Preview) Refresh(ctx context.Context) (*Preview, error) {
	next, err := Prepare(ctx, p.Source, p.Destination, p.canonicalize)
	if err != nil {
		return nil, err
	}
	next.Folder = p.Folder
	for rel, done := range p.completed {
		next.completed[rel] = done
	}
	for _, old := range p.Items {
		if !p.completed[old.Path] {
			continue
		}
		found := false
		for i := range next.Items {
			if next.Items[i].Path == old.Path {
				next.Items[i] = old
				found = true
				break
			}
		}
		if !found {
			next.Items = append(next.Items, old)
		}
	}
	return next, nil
}

// Run continues only unfinished entries. A cancellation keeps completed files
// and the same destination folder for the next explicit retry.
func (p *Preview) Run(ctx context.Context, progress func(int, int)) (Report, error) {
	report := Report{Folder: p.Folder, Issues: append([]Issue(nil), p.Issues...)}
	if err := ctx.Err(); err != nil {
		return report, err
	}
	fresh, err := openSource(p.Source)
	if err != nil {
		return report, err
	}
	for file, hash := range p.originals {
		data, err := fresh.read(file)
		if err != nil || sha256.Sum256(data) != hash {
			return report, fmt.Errorf("source changed, scan again: %s", file)
		}
	}
	if p.Folder == "" {
		name := cleanTitle(strings.TrimSuffix(filepath.Base(p.Source), filepath.Ext(p.Source)))
		for i := 0; ; i++ {
			folder := name
			if i > 0 {
				folder = fmt.Sprintf("%s (%d)", name, i+1)
			}
			full, err := vault.Resolve(p.Destination, folder)
			if err != nil {
				return report, err
			}
			if err = os.Mkdir(full, 0755); errors.Is(err, os.ErrExist) {
				continue
			} else if err != nil {
				return report, err
			}
			p.Folder, report.Folder = folder, folder
			break
		}
	}
	var runErr error
	for _, item := range p.Items {
		if !item.Skip && !p.completed[item.Path] {
			if err := ctx.Err(); err != nil {
				runErr = err
				break
			}
			full, err := vault.Resolve(filepath.Join(p.Destination, p.Folder), item.Path)
			if err == nil {
				err = fsutil.CreateFileAtomic(full, item.data, 0644)
			}
			if err != nil {
				report.Issues = append(report.Issues, Issue{item.Path, "failed", err.Error()})
				continue
			}
			p.completed[item.Path] = true
		}
		if p.completed[item.Path] {
			if strings.EqualFold(path.Ext(item.Path), ".md") {
				report.Documents++
			} else {
				report.Attachments++
			}
		}
		if progress != nil {
			progress(report.Documents+report.Attachments, len(p.Items))
		}
	}
	var text strings.Builder
	fmt.Fprintf(&text, "# Import report\n\nDocuments: %d\n\nAttachments: %d\n\n", report.Documents, report.Attachments)
	for _, issue := range report.Issues {
		fmt.Fprintf(&text, "- %s: %s — %s\n", issue.Kind, issue.File, issue.Detail)
	}
	if runErr != nil {
		fmt.Fprintf(&text, "\nStopped: %s\n", runErr)
	}
	for i := 1; ; i++ {
		name := fmt.Sprintf("Import Report %d.md", i)
		full, err := vault.Resolve(filepath.Join(p.Destination, p.Folder), name)
		if err == nil {
			err = fsutil.CreateFileAtomic(full, []byte(text.String()), 0644)
		}
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return report, errors.Join(runErr, err)
		}
		report.ReportPath = path.Join(p.Folder, name)
		break
	}
	return report, runErr
}
