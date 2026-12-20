package model3d

import "testing"

func TestScultaSettingsUseOfficialDefaultsAndRanges(t *testing.T) {
	values, err := (ScultaOptions{}).Values()
	if err != nil {
		t.Fatal(err)
	}
	if values.Format != "glb" || values.CAD != "none" || values.Drawing != "none" || values.Unit != "m" || values.Dialect != "pipe" || values.Profile != "general" || values.Pivot != "origin" || values.Size != 512 || values.MaxSteps != 6 || values.Critique == nil || !*values.Critique {
		t.Fatalf("unexpected Sculta defaults: %+v", values)
	}
	if _, err := (ScultaOptions{Format: "fbx"}).Values(); err == nil {
		t.Fatal("unsupported output format accepted")
	}
	if _, err := (ScultaOptions{Unit: "yard"}).Values(); err == nil {
		t.Fatal("unsupported unit accepted")
	}
	if _, err := (ScultaOptions{View: "bottom"}).Values(); err == nil {
		t.Fatal("unsupported render view accepted")
	}
	if _, err := (ScultaOptions{Size: 32}).Values(); err == nil {
		t.Fatal("undersized render accepted")
	}
	if _, err := (ThreeOptions{Format: "step"}).Values(); err == nil {
		t.Fatal("Three.js accepted a Sculta-only format")
	}
	if got, err := (ScultaOptions{CAD: "step", Format: "glb"}).Values(); err != nil || got.CAD != "step" || !got.StrictEnabled() || !got.SceneEnabled() {
		t.Fatalf("Sculta STEP settings: %+v, %v", got, err)
	}
	disabled := false
	if got := (ScultaOptions{Strict: &disabled, Scene: &disabled}); got.StrictEnabled() || got.SceneEnabled() {
		t.Fatalf("Sculta explicit false switches ignored: %+v", got)
	}
}
