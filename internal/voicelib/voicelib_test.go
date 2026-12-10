package voicelib

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// wav16 is a mono 16-bit PCM WAV of the given length at 16 kHz.
func wav16(seconds float64) []byte {
	frames := int(seconds * 16000)
	data := make([]byte, 44+frames*2)
	copy(data, "RIFF")
	binary.LittleEndian.PutUint32(data[4:], uint32(len(data)-8))
	copy(data[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(data[16:], 16)
	binary.LittleEndian.PutUint16(data[20:], 1)
	binary.LittleEndian.PutUint16(data[22:], 1)
	binary.LittleEndian.PutUint32(data[24:], 16000)
	binary.LittleEndian.PutUint32(data[28:], 32000)
	binary.LittleEndian.PutUint16(data[32:], 2)
	binary.LittleEndian.PutUint16(data[34:], 16)
	copy(data[36:], "data")
	binary.LittleEndian.PutUint32(data[40:], uint32(frames*2))
	return data
}

func TestLibraryAddRenameRemove(t *testing.T) {
	lib := Library{Dir: filepath.Join(t.TempDir(), "voices")}
	if vs, err := lib.List(); err != nil || len(vs) != 0 {
		t.Fatalf("empty library: %v %v", vs, err)
	}
	a, err := lib.Add("  旁白   老王 ", wav16(5))
	if err != nil {
		t.Fatal(err)
	}
	if a.Name != "旁白 老王" || a.Seconds < 4.99 || a.Seconds > 5.01 {
		t.Fatalf("voice %+v", a)
	}
	if _, err := lib.Add("旁白 老王", wav16(3)); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("duplicate name: %v", err)
	}
	if _, err := lib.Add("坏文件", []byte("not a wav")); err == nil {
		t.Fatal("invalid recording accepted")
	}
	if _, err := lib.Add("", wav16(1)); !errors.Is(err, ErrName) {
		t.Fatalf("empty name: %v", err)
	}
	b, err := lib.Add("Alice", wav16(2))
	if err != nil {
		t.Fatal(err)
	}
	vs, _ := lib.List()
	if len(vs) != 2 || vs[0].ID != b.ID && vs[0].Created < vs[1].Created {
		t.Fatalf("list %+v", vs)
	}
	if err := lib.Rename(b.ID, "alice"); err != nil {
		t.Fatal(err)
	}
	if err := lib.Rename(b.ID, "旁白 老王"); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("rename onto another voice: %v", err)
	}
	data, v, err := lib.Read(a.ID)
	if err != nil || v.Name != "旁白 老王" || len(data) != len(wav16(5)) {
		t.Fatalf("read %v %+v", err, v)
	}
	var trashed string
	if err := lib.Remove(a.ID, func(p string) error { trashed = p; return os.Remove(p) }); err != nil {
		t.Fatal(err)
	}
	if trashed != lib.Path(a) {
		t.Fatalf("trashed %q", trashed)
	}
	if _, err := lib.Get(a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("removed voice still there: %v", err)
	}
	// A failing trash keeps the voice.
	if err := lib.Remove(b.ID, func(string) error { return errors.New("no trash") }); err == nil {
		t.Fatal("remove ignored the trash failure")
	}
	if _, err := lib.Get(b.ID); err != nil {
		t.Fatal("voice lost when trash failed")
	}
}
