package model3d

import "testing"

func TestBobOptionsValuesAndValidation(t *testing.T) {
	defaults, err := (BobOptions{}).Values()
	if err != nil {
		t.Fatalf("default BobOptions failed: %v", err)
	}
	if defaults.Format != "glb" || !defaults.Scene || defaults.RenderMode != "png" || defaults.MaxSteps != 6 || !defaults.VisualReview || !defaults.IterativeEdit {
		t.Fatalf("unexpected defaults: %+v", defaults)
	}

	falseVal := false
	custom, err := (BobOptions{
		Format:        "STL",
		Scene:         &falseVal,
		RenderMode:    "gif",
		RenderSize:    "1280×720",
		SPP:           64,
		Frames:        16,
		FPS:           15,
		MaxSteps:      10,
		VisualReview:  &falseVal,
		IterativeEdit: &falseVal,
	}).Values()
	if err != nil {
		t.Fatalf("custom BobOptions failed: %v", err)
	}
	if custom.Format != "stl" || custom.Scene || custom.RenderMode != "gif" || custom.RenderWidth != 1280 || custom.RenderHeight != 720 || custom.SPP != 64 || custom.Frames != 16 || custom.FPS != 15 || custom.MaxSteps != 10 || custom.VisualReview || custom.IterativeEdit {
		t.Fatalf("unexpected custom values: %+v", custom)
	}

	invalid := []BobOptions{
		{Format: "fbx"},
		{RenderMode: "mp4"},
		{RenderSize: "32x32"},
		{RenderSize: "8000x800"},
		{RenderSize: "bad"},
		{SPP: -1},
		{SPP: 1000},
		{RenderMode: "gif", Frames: 1},
		{RenderMode: "gif", Frames: 200},
		{RenderMode: "gif", FPS: 90},
		{MaxSteps: -2},
		{MaxSteps: 20},
	}
	for idx, tc := range invalid {
		if _, err := tc.Values(); err == nil {
			t.Errorf("case %d (%+v): expected error", idx, tc)
		}
	}
}

func TestBobEvalReportHelpers(t *testing.T) {
	report := BobEvalReport{
		OK: true,
		Parts: map[string]BobPartReport{
			"cup":    {Faces: 120, Verts: 80, Watertight: true},
			"handle": {Faces: 60, Verts: 40, Watertight: false},
		},
	}
	if report.AllWatertight() {
		t.Fatal("expected AllWatertight false when handle is open")
	}
	if report.TotalFaces() != 180 || report.TotalVerts() != 120 {
		t.Fatalf("unexpected totals: faces=%d verts=%d", report.TotalFaces(), report.TotalVerts())
	}
	if leaky := report.NonWatertightParts(); len(leaky) != 1 || leaky[0] != "handle" {
		t.Fatalf("unexpected leaky parts: %v", leaky)
	}
}
