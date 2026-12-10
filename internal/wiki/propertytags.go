package wiki

import (
	"strings"

	"go.yaml.in/yaml/v3"
)

func IsTagProperty(key string) bool {
	return strings.EqualFold(key, "tags") || strings.EqualFold(key, "tag")
}

// PropertyTag is an explicitly assigned YAML value. Spaces, numbers and
// punctuation are part of its name, irrespective of inline hashtag syntax.
func PropertyTag(raw string) string {
	name := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "#"))
	if strings.ContainsAny(name, "\n\r\x00") {
		return ""
	}
	return name
}

// AssignedTags reads scalar values and scalar list items in the two recognized
// top-level properties. The original YAML, including comments, stays untouched.
func AssignedTags(raw string) ([]string, bool) {
	var doc yaml.Node
	if yaml.Unmarshal([]byte(raw), &doc) != nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, false
	}
	var tags []string
	fields := doc.Content[0].Content
	for i := 0; i+1 < len(fields); i += 2 {
		if !IsTagProperty(fields[i].Value) {
			continue
		}
		n := fields[i+1]
		if n.Kind == yaml.AliasNode {
			n = n.Alias
		}
		values := []*yaml.Node{n}
		if n.Kind == yaml.SequenceNode {
			values = n.Content
		}
		for _, v := range values {
			if v.Kind == yaml.AliasNode {
				v = v.Alias
			}
			if v.Kind == yaml.ScalarNode && v.ShortTag() != "!!null" {
				if name := PropertyTag(v.Value); name != "" {
					tags = append(tags, name)
				}
			}
		}
	}
	return tags, true
}
