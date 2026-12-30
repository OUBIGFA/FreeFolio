package freefolio

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestEditableFileAssociations(t *testing.T) {
	var config struct {
		FileAssociations []struct {
			Ext  []string
			Role string
		}
	}
	if err := json.Unmarshal(manifest, &config); err != nil {
		t.Fatal(err)
	}
	for _, ext := range []string{"excalidraw", "mdz"} {
		editable := false
		for _, association := range config.FileAssociations {
			if association.Role == "Editor" && slices.Contains(association.Ext, ext) {
				editable = true
				break
			}
		}
		if !editable {
			t.Errorf("installer does not register editable .%s files", ext)
		}
	}
}
