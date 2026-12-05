package whiteboard

import (
	"encoding/json"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"testing"
)

func Test3DCapabilitiesAndPersistence(t *testing.T) {
	e := NewAINode(AI3D, 0, 0)
	n := AINodeOf(e)
	n.Connection = "cloud"
	n.Model = "hy-3d-3.6"
	if !n.AcceptsPrompt() || n.Kind() != "3d" || AIOutputType(n.Role) != AIType3D {
		t.Fatal("3D capabilities missing")
	}
	slot, _ := AISlotByName(n, "image")
	if !slot.Disabled {
		t.Fatal("text mode consumed an image")
	}
	n.Params.Geometry.Input = "image"
	slot, _ = AISlotByName(n, "image")
	if slot.Disabled || n.AcceptsPrompt() {
		t.Fatal("image mode consumed text or disabled its image")
	}
	n.Connection = "comfyui-3d"
	n.Params.Geometry.Input = "text"
	if n.AcceptsPrompt() {
		t.Fatal("local geometry consumed text")
	}
	n.Task3D = &model3d.Task{ID: "pending", Hash: "hash", Connection: "cloud", Model: "hy-3d-3.6"}
	n.Outputs = []AIOutput{{Kind: "3d", Path: "assets/model.glb", MIME: "model/gltf-binary"}}
	if err := SetAINode(e, n); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(e)
	var restored Element
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	got := AINodeOf(&restored)
	if got.Task3D.ID != "pending" || got.Output().Path != "assets/model.glb" {
		t.Fatal("lost 3D metadata")
	}
}
