//go:build !windows

package fsutil

import "os"

func replaceFile(tmp, path string, _ os.FileInfo) error {
	return os.Rename(tmp, path)
}
