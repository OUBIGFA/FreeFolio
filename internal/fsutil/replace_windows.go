package fsutil

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// A reader without FILE_SHARE_DELETE can briefly block an atomic replace.
// Retry only that rename, never remove the original or write it in place.
func replaceFile(tmp, path string, previous os.FileInfo) error {
	err := os.Rename(tmp, path)
	if err == nil || previous == nil || !previous.Mode().IsRegular() || previous.Mode().Perm()&0200 == 0 {
		return err
	}
	for delay := time.Millisecond; delay <= 16*time.Millisecond; delay *= 2 {
		if !errors.Is(err, windows.ERROR_ACCESS_DENIED) && !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
			break
		}
		time.Sleep(delay)
		current, statErr := os.Lstat(path)
		if statErr != nil || current.Mode() != previous.Mode() || current.Size() != previous.Size() ||
			!current.ModTime().Equal(previous.ModTime()) || !os.SameFile(previous, current) {
			break
		}
		if err = os.Rename(tmp, path); err == nil {
			break
		}
	}
	return err
}
