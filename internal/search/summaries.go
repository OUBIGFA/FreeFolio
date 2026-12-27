package search

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

// Summary is detached list metadata. Cached previews let a list reuse the
// index without reopening note bodies or the disk text cache.
type Summary struct {
	Space, Path, Snippet string
	Tags                 []string
	Modified             time.Time
	Created              time.Time
}

func (ix *Index) Summaries(spaceID string) []Summary {
	if ix == nil {
		return nil
	}
	capHint := 0
	if spaceID == "" {
		capHint = len(ix.order) + len(ix.extra)
	}
	result := make([]Summary, 0, capHint)
	add := func(k key, e *entry, snippet string) {
		if spaceID != "" && k.space != spaceID {
			return
		}
		if text, ok := ix.overlay[k]; ok {
			snippet = summarySnippet(text)
		}
		tags, over := ix.propertyOverlay[k]
		if !over && e != nil {
			tags = e.propertyTags
		}
		var mod time.Time
		if e != nil {
			mod = e.mod
		}
		result = append(result, Summary{Space: k.space, Path: k.path, Snippet: snippet, Tags: ownTags(tags), Modified: mod})
	}
	for _, k := range ix.order {
		if e := ix.entries[k]; e != nil {
			snippet := e.snippet
			if !e.metaReady {
				snippet = summarySnippet(e.text)
			}
			add(k, e, snippet)
		}
	}
	for _, k := range ix.extra {
		add(k, ix.entries[k], "")
	}
	return result
}

// The same bounded prefix is used for live text and disk cache previews.
// It keeps list startup independent of the length of individual note bodies.
const summaryPrefixBytes = 1024

func summarySnippet(text string) string {
	if len(text) > summaryPrefixBytes {
		text = text[:summaryPrefixBytes]
	}
	for len(text) > 0 && !utf8.ValidString(text) {
		text = text[:len(text)-1]
	}
	snippet := strings.Join(strings.Fields(text), " ")
	runes := []rune(snippet)
	if len(runes) > 180 {
		snippet = string(runes[:180]) + "…"
	}
	return strings.Clone(snippet)
}

// Browse searches in a single streamed scan instead of reopening the text cache
// for each document. All terms may match either the title or body.
func (ix *Index) Browse(spaceID, query string) []Summary {
	if ix == nil {
		return nil
	}
	var result []Summary
	terms := strings.Fields(strings.ToLower(query))
	if len(terms) == 0 {
		return ix.Summaries(spaceID)
	}
	add := func(space, path, text string) {
		if spaceID != "" && space != spaceID {
			return
		}
		if len(terms) > 0 {
			combined := strings.ToLower(vault.DisplayName(path) + " " + text)
			for _, term := range terms {
				if !strings.Contains(combined, term) {
					return
				}
			}
		}
		k := key{space, path}
		tags, over := ix.propertyOverlay[k]
		if !over {
			if e := ix.entries[k]; e != nil {
				tags = e.propertyTags
			}
		}
		result = append(result, Summary{Space: space, Path: path, Snippet: summarySnippet(text), Tags: ownTags(tags), Modified: ix.Modified(space, path)})
	}
	ix.eachScan(nil, add, func(space, path string, text []byte) { add(space, path, string(text)) })
	return result
}
