package editor

import (
	"context"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

// Two nodes started one after the other run at once, each stoppable alone.
func TestBoardAINodesOfSeparateRunsRunAtOnce(t *testing.T) {
	f := &fakeAI{}
	o := f.options(t)
	started := make(chan string, 4)
	release := make(chan struct{})
	prepare := o.AI.Prepare
	o.AI.Prepare = func() (*BoardAIRunner, error) {
		r, err := prepare()
		if err != nil {
			return nil, err
		}
		media := r.Media
		r.Media = func(ctx context.Context, job BoardAIJob, p func(string)) ([]BoardAIMedia, error) {
			started <- job.NodeID
			select {
			case <-release:
			case <-ctx.Done():
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return media(ctx, job, p)
		}
		return r, nil
	}
	updates := make(chan func(), 64)
	o.Dispatch = func(fn func()) { updates <- fn }
	b := NewBoard(whiteboard.NewScene())
	first := b.AddAINode(whiteboard.AIImage, whiteboard.Point{0, 0}, o)
	second := b.AddAINode(whiteboard.AIImage, whiteboard.Point{600, 0}, o)
	third := b.AddAINode(whiteboard.AIImage, whiteboard.Point{1200, 0}, o)
	for _, id := range []string{first, second, third} {
		b.updateAINode(o, id, func(n *whiteboard.AINode) { n.Instruction = "cat " + id })
	}
	b.RunAI([]string{first}, false, false, o)
	b.RunAI([]string{second}, false, false, o)
	b.RunAI([]string{third}, false, false, o)
	if err := b.LastError(); err != nil {
		t.Fatalf("second run refused: %v", err)
	}
	waiting := map[string]bool{}
	for len(waiting) < 3 {
		select {
		case id := <-started:
			waiting[id] = true
		case <-time.After(5 * time.Second):
			t.Fatalf("nodes did not run at once: %v", waiting)
		}
	}
	b.RunAI([]string{first}, false, false, o)
	if b.LastError() == nil {
		t.Fatal("a running node started twice")
	}
	b.StopAINode(third)
	close(release)
	deadline := time.After(5 * time.Second)
	for b.AIRunning() {
		select {
		case fn := <-updates:
			fn()
		case <-deadline:
			t.Fatal("runs did not finish")
		}
	}
	for _, id := range []string{first, second} {
		if n := whiteboard.AINodeOf(b.Scene.ElementByID(id)); n.Output() == nil {
			t.Fatalf("node %s has no result", id)
		}
	}
	if r := b.ai.runs[third]; r == nil || r.status != "stopped" {
		t.Fatalf("stopped node: %+v", r)
	}
}
