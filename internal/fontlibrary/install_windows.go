package fontlibrary

import (
	"fmt"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const userFontsKey = `Software\Microsoft\Windows NT\CurrentVersion\Fonts`

// An installer-specific value preserves registrations owned by Windows or
// another application, even when the family has the same display name.
func systemFontValue(path string) string {
	return strings.TrimSuffix(filepath.Base(path), ".ttf") + " (TrueType)"
}

func systemFontDir() (string, error) {
	dir, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	return filepath.Join(dir, "Microsoft", "Windows", "Fonts"), err
}

func registerSystemFont(path, name string) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, userFontsKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	gdi := windows.NewLazySystemDLL("gdi32.dll")
	// Flags must be zero: FR_PRIVATE would hide the font from other applications.
	count, _, _ := gdi.NewProc("AddFontResourceExW").Call(uintptr(unsafe.Pointer(p)), 0, 0)
	if count == 0 {
		return fmt.Errorf("Windows could not register font %s", name)
	}
	if err := key.SetStringValue(systemFontValue(path), path); err != nil {
		gdi.NewProc("RemoveFontResourceExW").Call(uintptr(unsafe.Pointer(p)), 0, 0)
		return err
	}
	// Bound the broadcast so an unresponsive application cannot stall installation.
	var result uintptr
	windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW").Call(0xffff, 0x001d, 0, 0, 2, 1000, uintptr(unsafe.Pointer(&result)))
	return nil
}

func systemFontRegistered(path, name string) bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, userFontsKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	value, _, err := key.GetStringValue(systemFontValue(path))
	return err == nil && value == path
}
