package app

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"
)

// FreeFolio keeps one instance per configuration folder with a lock of its
// own rather than MyGo's RequestSingleInstanceLock, which ties both halves
// of the handoff to the process's life:
//
//   - MyGo's socket takes a later launch's command line until its event loop
//     has stopped, so a launch during a quit was handed to an instance that
//     could no longer show a window, and nothing opened.
//   - MyGo's lock is released only once Windows has destroyed the process.
//     A graphics driver's thread can hold that up for a minute after
//     FreeFolio has finished (seen with NVIDIA's D3D11 driver in a kernel
//     wait that TerminateProcess cannot end), and the next launch waited.
//
// Here an instance takes handoffs only over its authenticated IPC, which
// refuses them from the start of a quit (handoffClosed), and the lock is
// released as soon as the instance's own shutdown is done.

// instanceLockName is the lock file in the configuration folder.
const instanceLockName = "instance.lock"

// instanceWaitLog is how long a launch waits for an ending instance before
// it says so in the lifecycle log.
const instanceWaitLog = 10 * time.Second

// ClaimInstance makes this process FreeFolio's instance for cfg, or hands
// args to the instance running: handedOff reports that one took them. While
// another instance holds the lock, starting or ending, it waits, offering
// args again in case that instance turns out to stay. release gives the
// lock up; call it once the shutdown is done.
func ClaimInstance(cfg Config, args []string, workingDir string) (release func(), handedOff bool, err error) {
	if cfg.ConfigDir == "" {
		return func() {}, false, nil
	}
	if err := os.MkdirAll(cfg.ConfigDir, 0o700); err != nil {
		return nil, false, err
	}
	f, err := os.OpenFile(filepath.Join(cfg.ConfigDir, instanceLockName), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false, err
	}
	start, said := time.Now(), false
	for delay := 10 * time.Millisecond; ; delay = min(2*delay, 200*time.Millisecond) {
		if TryActivateRunningInstance(cfg, args, workingDir) {
			f.Close()
			return nil, true, nil
		}
		ok, err := tryControlLock(f)
		if err != nil {
			f.Close()
			return nil, false, err
		}
		if ok {
			if waited := time.Since(start); waited > 100*time.Millisecond {
				logLifecycle(cfg, "launch waited %s for the previous instance", waited.Round(time.Millisecond))
			}
			return func() { unlockControl(f); f.Close() }, false, nil
		}
		if !said && time.Since(start) > instanceWaitLog {
			said = true
			logLifecycle(cfg, "launch still waiting for the instance holding %s", instanceLockName)
		}
		time.Sleep(delay)
	}
}

// lifecycleLogName keeps the launches' and quits' timings, which tell where
// a slow relaunch waited. It is cut back once it grows past lifecycleLogMax.
const (
	lifecycleLogName = "lifecycle.log"
	lifecycleLogMax  = 64 << 10
)

// logLifecycle appends a timestamped line about this process to the
// lifecycle log; failures are ignored, as the log only helps diagnosis.
func logLifecycle(cfg Config, format string, a ...any) {
	if cfg.ConfigDir == "" {
		return
	}
	path := filepath.Join(cfg.ConfigDir, lifecycleLogName)
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if info, err := os.Stat(path); err == nil && info.Size() > lifecycleLogMax {
		flags = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	}
	f, err := os.OpenFile(path, flags, 0o600)
	if err != nil {
		log.Printf("lifecycle log: %v", err)
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s pid %d: %s\n", time.Now().Format("2006-01-02 15:04:05.000"), os.Getpid(), fmt.Sprintf(format, a...))
}

// LogLifecycle records a step of the launch or the quit (logLifecycle).
func LogLifecycle(cfg Config, format string, a ...any) { logLifecycle(cfg, format, a...) }
