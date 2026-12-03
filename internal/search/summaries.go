package search

import (
	"strings"
	"time"
	"unicode/utf8"
)

// Summary is detached list metadata. Summaries may read the disk text cache;
// callers build it in the background and retain the resulting small strings.
type Summary struct {
	Space, Path, Snippet string
	Tags                 []string
	Modified             time.Time
	Created              time.Time
}

func (ix *Index) Summaries(spaceID string) []Summary {
	return ix.Browse(spaceID, "")
}

// Browse searches in a single streamed scan instead of reopening the text cache
// for each document. All terms may match either the title or body.
func (ix *Index) Browse(spaceID, query string) []Summary {
	if ix == nil {
		return nil
	}
	var result []Summary
	terms := strings.Fields(strings.ToLower(query))
	add := func(space, path, text string) {
		if spaceID != "" && space != spaceID {
			return
		}
		if len(terms) > 0 {
			combined := strings.ToLower(path + " " + text)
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
		text = strings.TrimSpace(text)
		// Bound processing and storage even when a note is very large.
		if len(text) > 1024 {
			text = text[:1024]
			for !utf8.ValidString(text) {
				text = text[:len(text)-1]
			}
		}
		snippet := strings.Join(strings.Fields(text), " ")
		runes := []rune(snippet)
		if len(runes) > 180 {
			snippet = string(runes[:180]) + "…"
		}
		result = append(result, Summary{Space: space, Path: path, Snippet: strings.Clone(snippet), Tags: ownTags(tags), Modified: ix.Modified(space, path)})
	}
	ix.eachScan(nil, add, func(space, path string, text []byte) { add(space, path, string(text)) })
	return result
}
