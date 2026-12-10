package app

import (
	"cmp"
	"path"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var strCmpLogicalW = windows.NewLazySystemDLL("shlwapi.dll").NewProc("StrCmpLogicalW")

// compareModifiedFiles follows Explorer's Date modified column. Only the sort
// key loses subsecond precision; the filesystem and search cache keep it.
func compareModifiedFiles(aPath string, aTime time.Time, bPath string, bTime time.Time, oldestFirst bool) int {
	if d := cmp.Compare(aTime.Unix(), bTime.Unix()); d != 0 {
		if oldestFirst {
			return d
		}
		return -d
	}
	// Explorer breaks date ties by the full filename in ascending shell order,
	// including embedded numbers and the current Windows language's collation.
	a, errA := windows.UTF16PtrFromString(path.Base(aPath))
	b, errB := windows.UTF16PtrFromString(path.Base(bPath))
	if errA != nil || errB != nil {
		return 0 // Invalid cached names cannot be passed to the shell.
	}
	r, _, _ := strCmpLogicalW.Call(uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(b)))
	return int(int32(r))
}
