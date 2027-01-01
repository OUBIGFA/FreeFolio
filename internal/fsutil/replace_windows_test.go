package fsutil

import (
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"

	"golang.org/x/sys/windows"
)

func TestAtomicWriteDuringWindowsRead(t *testing.T) {
	for _, mode := range []string{"released", "held", "edited"} {
		t.Run(mode, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "Items.db.md")
			if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
				t.Fatal(err)
			}
			name, err := windows.UTF16PtrFromString(path)
			if err != nil {
				t.Fatal(err)
			}
			// Simulate a reader which permits writes but not replacement.
			h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if h != windows.InvalidHandle {
					windows.CloseHandle(h)
				}
			}()
			synctest.Test(t, func(t *testing.T) {
				done := make(chan error, 1)
				go func() { done <- WriteFileAtomic(path, []byte("new"), 0600) }()
				synctest.Wait()
				want := "old"
				if mode == "edited" {
					want = "external edit"
					if err := os.WriteFile(path, []byte(want), 0600); err != nil {
						t.Fatal(err)
					}
				}
				if mode != "held" {
					if err := windows.CloseHandle(h); err != nil {
						t.Fatal(err)
					}
					h = windows.InvalidHandle
				}
				if err := <-done; (err == nil) != (mode == "released") {
					t.Fatalf("unexpected write result: %v", err)
				}
				if mode == "released" {
					want = "new"
				}
				if got, err := os.ReadFile(path); err != nil || string(got) != want {
					t.Fatalf("file = %q, %v, want %q", got, err, want)
				}
			})
		})
	}
}
