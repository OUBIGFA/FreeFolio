package app

import (
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/history"
)

func TestBuildInlineDiffBlocksChineseAndEnglish(t *testing.T) {
	lines := history.Diff(
		[]string{"The quick brown fox jumps over the lazy dog."},
		[]string{"The fast brown fox leaps over the lazy dog."},
	)
	blocks := buildInlineDiffBlocks(lines)
	if len(blocks) != 1 {
		t.Fatalf("expected 1 inline diff block, got %d", len(blocks))
	}
	var dels, ins []string
	for _, seg := range blocks[0].segments {
		switch seg.kind {
		case inlineDiffDel:
			dels = append(dels, seg.text)
		case inlineDiffIns:
			ins = append(ins, seg.text)
		}
	}
	if strings.Join(dels, "|") != "quick|jumps" || strings.Join(ins, "|") != "fast|leaps" {
		t.Fatalf("unexpected english diff spans: dels=%v ins=%v", dels, ins)
	}

	cjk := history.Diff(
		[]string{"我们的团队将会在下周评估计划。"},
		[]string{"团队将于下周重新评估计划。"},
	)
	cjkBlocks := buildInlineDiffBlocks(cjk)
	if len(cjkBlocks) != 1 {
		t.Fatalf("expected 1 CJK inline diff block, got %d", len(cjkBlocks))
	}
	var hasSame, hasDel, hasIns bool
	for _, seg := range cjkBlocks[0].segments {
		switch seg.kind {
		case inlineDiffSame:
			if strings.Contains(seg.text, "评估计划") {
				hasSame = true
			}
		case inlineDiffDel:
			hasDel = true
		case inlineDiffIns:
			hasIns = true
		}
	}
	if !hasSame || !hasDel || !hasIns {
		t.Fatalf("expected mixed same/del/ins segments for CJK rewrite: %+v", cjkBlocks[0].segments)
	}
}
