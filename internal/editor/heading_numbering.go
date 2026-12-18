package editor

import (
	"strconv"

	"github.com/OUBIGFA/FreeFolio/internal/document"
)

// headingNumbers follows the document order, including headings inside folded
// sections. A level jump creates a single child of the closest preceding parent.
func headingNumbers(doc *document.Document) map[string]string {
	if !doc.HeadingNumbering {
		return nil
	}
	numbers := make(map[string]string)
	first := 0
	if doc.HasPageTitle() {
		first = 1
	}
	var levels, counts [6]int
	depth := 0
	for _, block := range doc.Blocks[first:] {
		if block.Kind != "heading" || block.VisibleText() == "" {
			continue
		}
		level := min(6, max(1, block.Level))
		for depth > 0 && levels[depth-1] >= level {
			depth--
		}
		levels[depth] = level
		counts[depth]++
		clear(counts[depth+1:])
		depth++
		var number [32]byte
		label := number[:0]
		for i, count := range counts[:depth] {
			if i > 0 {
				label = append(label, '.')
			}
			label = strconv.AppendInt(label, int64(count), 10)
		}
		numbers[block.ID] = string(label)
	}
	return numbers
}

// SetHeadingNumbering updates the document setting from an editor command.
func (e *Editor) SetHeadingNumbering(enabled bool) {
	if !e.ReadOnly {
		e.Engine.SetHeadingNumbering(enabled)
		e.sync()

	}
}

func (e *Editor) outlineHeadingLabel(item outlineItem) string {
	if number := e.layoutInputs.headingNumbers[item.id]; number != "" {
		return number + " " + item.text
	}
	return item.text
}

func headingNumberInset(number string, headingSize float32) float32 {
	return (float32(len(number))*0.65 + 0.35) * headingSize
}

func (e *Editor) numberLabel(r row, indent int) string {
	if n, ok := e.layoutInputs.listNumbers[r.leaf.Block.ID]; ok {
		return n.label(n.ordinal)
	}
	return listNumber(max(1, r.number), indent) + "."
}
