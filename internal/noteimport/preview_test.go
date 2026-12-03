package noteimport

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestPreviewDoesNotWriteAndRejectsChangedSource(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	put(t, src, "a.md", "![missing](gone.png)\n")
	plan, err := Prepare(context.Background(), src, dst, nil)
	if err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dst)
	if len(entries) != 0 || len(plan.Issues) == 0 {
		t.Fatalf("preview wrote or missed absent attachment: %+v", plan)
	}
	put(t, src, "a.md", "changed")
	if _, err := plan.Run(context.Background(), nil); err == nil {
		t.Fatal("stale preview accepted")
	}
}

func TestImportCancellationAndRetryPreserveCompletedFiles(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	put(t, src, "a.md", "first")
	put(t, src, "b.md", "second")
	plan, err := Prepare(context.Background(), src, dst, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	report, err := plan.Run(ctx, func(done, total int) {
		if done == 1 {
			cancel()
		}
	})
	if err != context.Canceled || report.Documents != 1 {
		t.Fatalf("cancel: %+v %v", report, err)
	}
	put(t, filepath.Join(dst, report.Folder), "a.md", "user edit")
	report, err = plan.Run(context.Background(), nil)
	if err != nil || report.Documents != 2 {
		t.Fatalf("retry: %+v %v", report, err)
	}
	b, _ := os.ReadFile(filepath.Join(dst, report.Folder, "a.md"))
	if string(b) != "user edit" {
		t.Fatal("retry replaced completed file")
	}
}

func TestRescanRecoversUnreadableSourceIntoSameImport(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	put(t, src, "note.md", "![image](missing.png)")
	p, err := Prepare(context.Background(), filepath.Join(src, "note.md"), dst, nil)
	if err != nil {
		t.Fatal(err)
	}
	first, err := p.Run(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	put(t, src, "missing.png", "image")
	p, err = p.Refresh(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	second, err := p.Run(context.Background(), nil)
	if err != nil || second.Folder != first.Folder || second.Documents != 1 || second.Attachments != 1 {
		t.Fatalf("%+v %v", second, err)
	}
}
