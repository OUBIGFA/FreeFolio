package freefolio

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestWhiteboardFileAssociation(t *testing.T) {
	var config struct {
		FileAssociations []struct {
			Ext  []string
			Role string
		}
	}
	if err := json.Unmarshal(manifest, &config); err != nil {
		t.Fatal(err)
	}
	for _, association := range config.FileAssociations {
		if slices.Contains(association.Ext, "excalidraw") && association.Role == "Editor" {
			return
		}
	}
	t.Fatal("installer does not register editable .excalidraw files")
}
