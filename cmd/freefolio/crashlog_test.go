package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime/debug"
	"testing"
)

func TestInstallCrashLogCreatesAndTruncatesOversizedLog(t *testing.T) {
	dir := t.TempDir()
	// Register after t.TempDir so LIFO cleanup releases the runtime crashFD
	// handle before TempDir removes crash.log on Windows.
	t.Cleanup(func() { _ = debug.SetCrashOutput(nil, debug.CrashOptions{}) })

	logPath := filepath.Join(dir, "crash.log")
	if err := installCrashLog(dir); err != nil {
		t.Fatalf("installCrashLog: %v", err)
	}
	if _, err := os.Stat(logPath); err != nil {
		t.Fatalf("expected crash.log to exist: %v", err)
	}

	// Oversized logs are truncated on the next launch so disk usage stays bounded.
	big := bytes.Repeat([]byte("x"), maxCrashLogBytes+128)
	if err := os.WriteFile(logPath, big, 0o600); err != nil {
		t.Fatalf("seed big crash.log: %v", err)
	}
	if err := installCrashLog(dir); err != nil {
		t.Fatalf("re-installCrashLog: %v", err)
	}
	info, err := os.Stat(logPath)
	if err != nil {
		t.Fatalf("stat truncated crash.log: %v", err)
	}
	if info.Size() != 0 {
		t.Fatalf("expected oversized crash.log to be truncated, got %d bytes", info.Size())
	}
}
