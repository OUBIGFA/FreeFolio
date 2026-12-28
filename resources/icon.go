// Package resources contains the platform icons derived from the FreeFolio logo.
package resources

import (
	"bytes"
	_ "embed"
	"encoding/binary"
)

// Icon is the application icon used by native windows.
//
//go:embed icon.png
var Icon []byte

//go:embed icon.ico
var iconSet []byte

// IconPNG returns a pre-scaled PNG from the application icon, or nil
// when this display needs a size not included in the ICO directory.
func IconPNG(size int) []byte {
	if len(iconSet) < 6 || size <= 0 || size > 256 {
		return nil
	}
	count := int(binary.LittleEndian.Uint16(iconSet[4:]))
	for i := 0; i < count; i++ {
		pos := 6 + 16*i
		if pos+16 > len(iconSet) {
			break
		}
		entry := iconSet[pos : pos+16]
		if entry[0] != byte(size) || entry[1] != byte(size) {
			continue
		}
		start := uint64(binary.LittleEndian.Uint32(entry[12:]))
		end := start + uint64(binary.LittleEndian.Uint32(entry[8:]))
		if end <= uint64(len(iconSet)) && bytes.HasPrefix(iconSet[start:end], []byte("\x89PNG\r\n\x1a\n")) {
			return iconSet[start:end]
		}
	}
	return nil
}
