package editor

import "github.com/OUBIGFA/FreeFolio/internal/document"

// Width changes do not change folded structure. Reuse folded and foldable
// lookups while the model is unchanged, relying on Engine's leaf index rather
// than duplicating every leaf struct in another map.
type layoutInputs struct {
	headingNumbers map[string]string
	listNumbers    map[string]hierarchicalListNumber
	doc            *document.Document
	revision       uint64
	hidden         map[string]string
	foldable       map[string]bool
}

func (in *layoutInputs) refresh(engine *document.Engine, revision uint64, ready bool) {
	doc := engine.Doc
	if ready && in.doc == doc && in.revision == revision {
		return
	}
	in.doc, in.revision = doc, revision
	in.hidden, in.foldable = engine.HiddenBlocks(), doc.FoldableBlocks()
	in.headingNumbers = headingNumbers(doc)
	in.listNumbers = hierarchicalListNumbers(doc)
}
