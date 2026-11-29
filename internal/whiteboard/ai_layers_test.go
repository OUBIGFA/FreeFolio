package whiteboard

import (
	"encoding/json"
	"testing"
)

func TestLayerNodePortsAndPersistence(t *testing.T) {
	n := &AINode{V: 1, Role: AILayers, Connection: "comfyui-layers", Model: "ming-image-layer-int8", Params: AIParams{Layers: 6, LayerResolution: 1024}}
	if !n.AcceptsPrompt() || !n.ImageHistory() || n.Kind() != "image" || AIOutputType(AILayers) != AITypeImage {
		t.Fatal("layer node must retain image history and accept instructions")
	}
	slots := AISlots(n)
	if len(slots) != 2 || slots[0].Name != "image" || slots[0].Type != AITypeImage || slots[1].Name != "prompt" {
		t.Fatalf("wrong layer ports: %+v", slots)
	}
	outs := make([]AIOutput, 40)
	for i := range outs {
		outs[i] = AIOutput{Kind: "image", Path: "layer.png"}
	}
	n.AddOutputs(outs)
	if len(n.Outputs) != 40 {
		t.Fatal("layers silently truncated")
	}
	e := &Element{Kind: KindRectangle}
	if err := SetAINode(e, n); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	var restored Element
	json.Unmarshal(data, &restored)
	got := AINodeOf(&restored)
	if got == nil || got.Params.Layers != 6 || got.Params.LayerResolution != 1024 || len(got.Outputs) != 40 {
		t.Fatalf("lost layer settings: %+v", got)
	}
}

func TestMingMaskInputIsDisabled(t *testing.T) {
	n := &AINode{V: 1, Role: AIImage, Connection: "comfyui-ming", Model: "ming-image-0.2-int8"}
	for _, slot := range AISlots(n) {
		if slot.Name == "mask" && !slot.Disabled {
			t.Fatal("Ming mask must not schedule an ignored upstream")
		}
	}
}
