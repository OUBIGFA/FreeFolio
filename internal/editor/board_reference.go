package editor

import (
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

// BoardReference captures a visible text or picture without running upstream
// nodes. ReadImage is called off the UI thread by the receiving composer.
type BoardReference struct {
	ID, Text  string
	ReadImage func() (BoardExportImage, error)
}

func (b *Board) OneBotReferences(ids []string) []BoardReference {
	var refs []BoardReference
	seen := make(map[string]bool)
	pictures := 0
	for _, id := range ids {
		e := b.Scene.ElementByID(id)
		if e == nil || e.IsDeleted {
			continue
		}
		if read := b.imageReader(id, pictures+1, b.options); read != nil {
			refs = append(refs, BoardReference{ID: id, ReadImage: read})
			pictures++
			continue
		}
		var text string
		if n := b.aiNode(e); n != nil {
			if n.Role == whiteboard.AIPrompt {
				text = n.Instruction
			} else if out := n.Output(); out != nil && out.Kind == "text" {
				text = out.Text
			}
		} else {
			text = b.Scene.ElementText(e)
			if bound := e.BoundTextID(); bound != "" {
				id = bound
			}
		}
		if !seen[id] && strings.TrimSpace(text) != "" {
			refs = append(refs, BoardReference{ID: id, Text: text})
			seen[id] = true
		}
	}
	return refs
}
