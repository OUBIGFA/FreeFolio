package chrome

import (
	"encoding/binary"
	"io/fs"
	"path"
	"strings"
	"testing"
)

func TestEmbeddedUIFontsHaveSTATWeightMatchingOS2(t *testing.T) {
	if stack := DefaultUIFont(); !strings.Contains(stack, "FreeFolio Latin") {
		t.Fatalf("unexpected default UI font stack: %q", stack)
	}
	entries, err := fs.ReadDir(interfaceFonts, "fonts")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, entry := range entries {
		if entry.IsDir() || path.Ext(entry.Name()) != ".ttf" {
			continue
		}
		data, err := interfaceFonts.ReadFile("fonts/" + entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		tables := sfntTables(t, entry.Name(), data)
		if _, variable := tables["fvar"]; variable {
			t.Fatalf("%s: expected a static face", entry.Name())
		}
		os2, ok := tables["OS/2"]
		if !ok || len(os2) < 6 {
			t.Fatalf("%s: missing OS/2 table", entry.Name())
		}
		weightClass := binary.BigEndian.Uint16(os2[4:6])
		stat, ok := tables["STAT"]
		if !ok {
			t.Fatalf("%s: missing STAT table", entry.Name())
		}
		wghts := statWeightValues(t, entry.Name(), stat)
		_, style, _ := strings.Cut(strings.TrimSuffix(entry.Name(), ".ttf"), "-")
		want := map[string]uint16{"Regular": 400, "Medium": 500, "SemiBold": 600}[style]
		if want == 0 || weightClass != want || len(wghts) != 1 || wghts[0] != float64(want) {
			t.Fatalf("%s: STAT wght %v, OS/2 usWeightClass %d, want %d", entry.Name(), wghts, weightClass, want)
		}
		checked++
	}
	if checked != 9 {
		t.Fatalf("expected 9 embedded UI font TTFs, checked %d", checked)
	}
}

func sfntTables(t *testing.T, name string, data []byte) map[string][]byte {
	t.Helper()
	if len(data) < 12 {
		t.Fatalf("%s: truncated sfnt header", name)
	}
	numTables := int(binary.BigEndian.Uint16(data[4:6]))
	out := make(map[string][]byte, numTables)
	for i := range numTables {
		rec := 12 + i*16
		if rec+16 > len(data) {
			t.Fatalf("%s: truncated table directory", name)
		}
		tag := string(data[rec : rec+4])
		off := int(binary.BigEndian.Uint32(data[rec+8 : rec+12]))
		length := int(binary.BigEndian.Uint32(data[rec+12 : rec+16]))
		if off+length > len(data) {
			t.Fatalf("%s: table %s out of range", name, tag)
		}
		out[tag] = data[off : off+length]
	}
	return out
}

func statWeightValues(t *testing.T, name string, stat []byte) []float64 {
	t.Helper()
	if len(stat) < 20 {
		t.Fatalf("%s: truncated STAT header", name)
	}
	designAxisSize := int(binary.BigEndian.Uint16(stat[4:6]))
	designAxisCount := int(binary.BigEndian.Uint16(stat[6:8]))
	designAxesOff := int(binary.BigEndian.Uint32(stat[8:12]))
	axisValueCount := int(binary.BigEndian.Uint16(stat[12:14]))
	offsetToAxisValueOffsets := int(binary.BigEndian.Uint32(stat[14:18]))
	wghtIdx := -1
	for i := range designAxisCount {
		pos := designAxesOff + i*designAxisSize
		if pos+4 > len(stat) {
			t.Fatalf("%s: truncated STAT design axis", name)
		}
		if string(stat[pos:pos+4]) == "wght" {
			wghtIdx = i
			break
		}
	}
	if wghtIdx < 0 {
		return nil
	}
	var out []float64
	for i := range axisValueCount {
		offPos := offsetToAxisValueOffsets + i*2
		if offPos+2 > len(stat) {
			t.Fatalf("%s: truncated STAT axis value offset", name)
		}
		avPos := offsetToAxisValueOffsets + int(binary.BigEndian.Uint16(stat[offPos:offPos+2]))
		if avPos+12 > len(stat) {
			t.Fatalf("%s: truncated STAT axis value table", name)
		}
		format := binary.BigEndian.Uint16(stat[avPos : avPos+2])
		if format != 1 && format != 2 && format != 3 {
			continue
		}
		axisIdx := int(binary.BigEndian.Uint16(stat[avPos+2 : avPos+4]))
		if axisIdx != wghtIdx {
			continue
		}
		raw := int32(binary.BigEndian.Uint32(stat[avPos+8 : avPos+12]))
		out = append(out, float64(raw)/65536.0)
	}
	return out
}
