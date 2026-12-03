package main

import (
	"os"
	"path/filepath"
	"runtime/debug"
)

const maxCrashLogBytes = 1 << 20 // 1 MiB

// installCrashLog configures Go's runtime crash output to append unhandled
// panics and fatal runtime errors to crash.log inside configDir so GUI builds
// without an attached console (such as Windows -H windowsgui) keep stack traces.
func installCrashLog(configDir string) error {
	if configDir == "" {
		return nil
	}
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(configDir, "crash.log")
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if info, err := os.Stat(path); err == nil && info.Size() > maxCrashLogBytes {
		flags = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	}
	f, err := os.OpenFile(path, flags, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	return debug.SetCrashOutput(f, debug.CrashOptions{})
}
