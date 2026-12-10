package localresource

import (
	"path/filepath"
	"runtime"
	"testing"
)

// A pack fits by its stated VRAM against the GPU and by what is left to
// download against the free disk; nothing is guessed when either is unknown.
func TestPackFit(t *testing.T) {
	pack := ResourcePack{MinVRAMGiB: 10}
	card := func(mib int) GPUInfo { return GPUInfo{Name: "NVIDIA", VRAMMiB: mib} }
	roomy := HostInfo{DiskFreeBytes: 100 << 30, DiskKnown: true}
	cases := []struct {
		name  string
		pack  ResourcePack
		gpu   GPUInfo
		found bool
		host  HostInfo
		need  int64
		want  PackFit
	}{
		{"12 GB card as nvidia-smi reports it", pack, card(12282), true, roomy, 8 << 30, FitGood},
		{"8 GB card", pack, card(8192), true, roomy, 8 << 30, FitLowVRAM},
		{"disk too small comes first", pack, card(24576), true, HostInfo{DiskFreeBytes: 1 << 30, DiskKnown: true}, 8 << 30, FitLowDisk},
		{"installed needs no disk", pack, card(24576), true, HostInfo{DiskKnown: true}, 0, FitGood},
		{"no GPU detected", pack, GPUInfo{}, false, roomy, 8 << 30, FitUnknown},
		{"CPU pack states no VRAM", ResourcePack{}, card(4096), true, roomy, 1 << 30, FitUnknown},
		{"unreadable disk is not full", pack, card(12282), true, HostInfo{}, 8 << 30, FitGood},
	}
	for _, c := range cases {
		if got := c.pack.Fit(c.gpu, c.found, c.host, c.need); got != c.want {
			t.Errorf("%s: fit %d, want %d", c.name, got, c.want)
		}
	}
}

// The resource folder may not exist before the first download: its disk is
// read at the nearest existing parent.
func TestDetectHostMeasuresMissingFolder(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("host detection is not implemented on " + runtime.GOOS)
	}
	h := DetectHost(filepath.Join(t.TempDir(), "not", "yet", "resources"))
	if h.RAMBytes == 0 || !h.DiskKnown || h.DiskFreeBytes == 0 {
		t.Fatalf("host %+v", h)
	}
}
