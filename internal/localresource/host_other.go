//go:build !windows && !linux && !darwin

package localresource

func physicalMemory() uint64 { return 0 }

func diskFree(string) (uint64, bool) { return 0, false }
