//go:build !windows

package fsutil

import (
	"os"
	"time"
)

// No portable birth time exists in FileInfo; do not mislabel modification time.
func CreatedTime(info os.FileInfo) time.Time { return time.Time{} }
