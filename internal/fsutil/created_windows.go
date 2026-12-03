//go:build windows

package fsutil

import (
	"os"
	"syscall"
	"time"
)

// CreatedTime returns filesystem birth time when the platform supplies it.
func CreatedTime(info os.FileInfo) time.Time {
	if data, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
		return time.Unix(0, data.CreationTime.Nanoseconds())
	}
	return time.Time{}
}
