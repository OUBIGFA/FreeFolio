package localresource

import (
	"os"
	"path/filepath"
)

// HostInfo is what the machine offers optional resources besides its GPU:
// physical memory and the free space where resources are saved. A zero
// field means it could not be read on this platform.
type HostInfo struct {
	RAMBytes      uint64
	DiskFreeBytes uint64
	// DiskKnown tells a full disk (0 free) from one that could not be read.
	DiskKnown bool
}

// DetectHost reads physical memory and the space free to this user on the
// volume holding dir. A dir not created yet is measured at its nearest
// existing parent, as the resource folder is before the first download.
func DetectHost(dir string) HostInfo {
	info := HostInfo{RAMBytes: physicalMemory()}
	for d := filepath.Clean(dir); d != ""; {
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			info.DiskFreeBytes, info.DiskKnown = diskFree(d)
			break
		}
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	return info
}

// PackFit is how well a resource pack suits this machine.
type PackFit int

const (
	// FitUnknown: the pack states no GPU need, or the GPU could not be read.
	FitUnknown PackFit = iota
	// FitGood: the GPU has the stated memory and the disk has room.
	FitGood
	// FitLowVRAM: the GPU has less memory than the pack states it needs.
	FitLowVRAM
	// FitLowDisk: the files still to download do not fit on the disk.
	FitLowDisk
)

// Fit judges the pack against the detected GPU and host. need is the bytes
// still to download, its own files and missing dependencies; 0 when it is
// installed. Only measured facts count: the pack's stated minimum VRAM and
// its download size. Speed, quality and peak memory still depend on the
// card and are not guessed.
func (p ResourcePack) Fit(gpu GPUInfo, gpuFound bool, host HostInfo, need int64) PackFit {
	if need > 0 && host.DiskKnown && uint64(need) > host.DiskFreeBytes {
		return FitLowDisk
	}
	if p.MinVRAMGiB <= 0 || !gpuFound || gpu.VRAMMiB <= 0 {
		return FitUnknown
	}
	// nvidia-smi reports usable memory a little under the marketed size (a
	// 12 GB card shows 12282 MiB), so compare whole gibibytes as rounded.
	if gpu.VRAMGiB() < p.MinVRAMGiB {
		return FitLowVRAM
	}
	return FitGood
}
