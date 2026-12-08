package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A launch while the instance runs hands its files over; one during its quit
// is refused, waits for the lock instead of vanishing, and takes it as soon
// as the ending instance releases it.
func TestClaimInstanceWaitsForEndingInstance(t *testing.T) {
	a, _ := newTestApp(t)
	release, handedOff, err := ClaimInstance(a.cfg, nil, "")
	if err != nil || handedOff {
		t.Fatalf("first claim: handedOff=%v err=%v", handedOff, err)
	}
	if err := a.startAgentIPC(); err != nil {
		t.Fatal(err)
	}
	defer a.stopAgentIPC()
	var got []string
	a.activateHook = func(args []string, _ string) { got = args }
	if _, handedOff, err := ClaimInstance(a.cfg, []string{"Welcome.md"}, "/work"); err != nil || !handedOff || len(got) != 1 {
		t.Fatalf("running instance: handedOff=%v err=%v args=%v", handedOff, err, got)
	}

	// The instance quits: the next launch must neither hand over nor start.
	got = nil
	a.handoffClosed.Store(true)
	type claim struct {
		release   func()
		handedOff bool
		err       error
	}
	done := make(chan claim, 1)
	go func() {
		r, h, err := ClaimInstance(a.cfg, []string{"Welcome.md"}, "/work")
		done <- claim{r, h, err}
	}()
	select {
	case c := <-done:
		t.Fatalf("launch during a quit did not wait: %+v", c)
	case <-time.After(300 * time.Millisecond):
	}
	if got != nil {
		t.Fatalf("quitting instance took the launch's files: %v", got)
	}
	// Its shutdown done, the instance releases the lock while its process
	// may still be ending; the waiting launch becomes the instance.
	released := time.Now()
	release()
	c := <-done
	if c.err != nil || c.handedOff {
		t.Fatalf("launch after release: %+v", c)
	}
	if wait := time.Since(released); wait > time.Second {
		t.Fatalf("launch took %s after the release", wait)
	}
	c.release()
	raw, err := os.ReadFile(filepath.Join(a.cfg.ConfigDir, lifecycleLogName))
	if err != nil || !strings.Contains(string(raw), "launch waited") {
		t.Fatalf("lifecycle log %q (%v)", raw, err)
	}
}
