package app

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
)

func TestBoardAIRunHistoryStorePersistsLatestTwenty(t *testing.T) {
	dir := t.TempDir()
	storePath := filepath.Join(dir, "board-ai-runs.json")
	now := time.Date(2026, 12, 21, 18, 0, 0, 0, time.Local)

	store := newBoardAIRunHistoryStore(storePath)
	store.now = func() time.Time { return now }

	records := make([]editor.BoardAIRunRecord, 0, 25)
	for i := 1; i <= 25; i++ {
		records = append(records, editor.BoardAIRunRecord{
			RunNumber: i,
			StartedAt: now.AddDate(0, -2, i),
			EndedAt:   now.AddDate(0, -2, i).Add(2 * time.Second),
			Steps:     []editor.BoardAIRunStepRecord{{NodeID: fmt.Sprintf("n%d", i), Title: fmt.Sprintf("任务 %d", i), Status: "done", Output: fmt.Sprintf("out %d", i)}},
		})
	}
	store.Save("board-a", records)

	// Reloading from disk keeps only the latest 20 entries regardless of age.
	reloaded := newBoardAIRunHistoryStore(storePath)
	reloaded.now = func() time.Time { return now }
	got := reloaded.Load("board-a")
	if len(got) != 20 || got[0].RunNumber != 6 || got[19].RunNumber != 25 {
		t.Fatalf("expected latest 20 records (6..25), got len=%d", len(got))
	}
	raw, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatalf("read pruned store file: %v", err)
	}
	if strings.Contains(string(raw), `"任务 1"`) || !strings.Contains(string(raw), `"任务 25"`) {
		t.Fatalf("disk store did not keep latest 20 entries: %s", raw)
	}
}

func TestQAMarkdownTableHeaderCentersByDefault(t *testing.T) {
	a, tt := newTestApp(t)
	a.qa.toggleQA()
	tt.Frame()
	qaAdvance(tt, 500*time.Millisecond)
	s := a.qa.qaSession(a.state.ActiveSpace().ID)
	turn := &qaTurn{question: "对比表头对齐"}
	turn.apply(agent.Event{Kind: agent.TextDelta, Text: "| 默认表头 | 左表头 |\n| --- | :--- |\n| 默认正文 | 左正文 |\n"})
	turn.answer = "| 默认表头 | 左表头 |\n| --- | :--- |\n| 默认正文 | 左正文 |\n"
	s.turns = []*qaTurn{turn}
	tt.Frame()
	qaAdvance(tt, 500*time.Millisecond)
	tt.Frame()
	for _, label := range []string{"默认表头", "左表头", "默认正文", "左正文"} {
		if !tt.HasText(label) {
			t.Fatalf("missing %q in OneBot table render, texts=%v", label, tt.Texts())
		}
	}
	defHeader, ok1 := tt.Find("默认表头")
	defBody, ok2 := tt.Find("默认正文")
	leftHeader, ok3 := tt.Find("左表头")
	leftBody, ok4 := tt.Find("左正文")
	if !ok1 || !ok2 || !ok3 || !ok4 {
		t.Fatalf("table cell bounds missing: %v %v %v %v", ok1, ok2, ok3, ok4)
	}
	img := tt.Image()
	inkSpan := func(r ui.Rect) (minX, maxX int, found bool) {
		b := img.Bounds()
		x0 := max(b.Min.X, int(r.X))
		x1 := min(b.Max.X, int(r.X+r.W))
		y0 := max(b.Min.Y, int(r.Y))
		y1 := min(b.Max.Y, int(r.Y+r.H))
		bg := img.RGBAAt(x0, y0)
		minX, maxX = x1, x0
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				c := img.RGBAAt(x, y)
				diff := absInt(int(c.R)-int(bg.R)) + absInt(int(c.G)-int(bg.G)) + absInt(int(c.B)-int(bg.B))
				if diff > 45 {
					found = true
					if x < minX {
						minX = x
					}
					if x > maxX {
						maxX = x
					}
				}
			}
		}
		return minX, maxX, found
	}
	_ = image.ZR
	dhMin, dhMax, okDH := inkSpan(defHeader)
	dbMin, _, okDB := inkSpan(defBody)
	lhMin, _, okLH := inkSpan(leftHeader)
	lbMin, _, okLB := inkSpan(leftBody)
	if !okDH || !okDB || !okLH || !okLB {
		t.Fatalf("could not sample rendered table text pixels: %v %v %v %v", okDH, okDB, okLH, okLB)
	}
	leftGap := dhMin - int(defHeader.X)
	rightGap := int(defHeader.X+defHeader.W) - dhMax
	if absInt(leftGap-rightGap) > 6 || dhMin <= dbMin+6 {
		t.Fatalf("default OneBot header pixels not centered: header=[%d,%d] in [%.0f,%.0f], bodyMin=%d", dhMin, dhMax, defHeader.X, defHeader.X+defHeader.W, dbMin)
	}
	if absInt(lhMin-lbMin) > 4 {
		t.Fatalf("explicit left OneBot header pixels not aligned with body: headerMin=%d bodyMin=%d", lhMin, lbMin)
	}
	if dir := os.Getenv("FREEFOLIO_SNAPSHOT"); dir != "" {
		savePNG(t, filepath.Join(dir, "qa-table-header-align.png"), tt)
	}
}
