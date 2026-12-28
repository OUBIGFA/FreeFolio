package app

import (
	"bytes"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/localresource"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
)

func TestComfyModelTabsFilterByPurpose(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1400, 1000)
	a.openSettings(tabResources)
	a.resources.tab = 1
	tt.Frame()
	seen := make(map[string]bool)
	for _, group := range []struct {
		label string
		ids   []string
	}{
		{"图像生成", []string{"z-image-turbo-int8", "z-image-int8", "z-image-bf16", "z-image-gguf-q8", "qwen-image-2.1-turbo-int8", "qwen-image-2.1-int8", "ming-image-0.2-int8"}},
		{"抠图", []string{"rmbg3-fp8", "sa2va-internvl3-2b", "sa2va-qwen3-vl-4b"}},
		{"图层拆分", []string{"ming-image-layer-int8", "qwen-image-layered-fp8"}},
		{"图片转 SVG", []string{"unlimited-svg"}},
		{"3D 生成", []string{"hunyuan3d-2.1", "trellis2", "pixal3d"}},
	} {
		t.Run(group.label, func(t *testing.T) {
			found := false
			for _, node := range tt.AccessAll() {
				if node.Role == ui.RoleTab && node.Name == group.label {
					tt.ClickAt(node.Bounds.X+node.Bounds.W/2, node.Bounds.Y+node.Bounds.H/2)
					found = true
					break
				}
			}
			tt.Frame()
			if !found {
				t.Fatalf("missing model purpose tab %s", group.label)
			}
			for _, pack := range localresource.ComfyPacks {
				want := slices.Contains(group.ids, pack.ID)
				if tt.HasText(pack.Name) != want {
					t.Errorf("%s visible = %v, want %v", pack.ID, !want, want)
				}
				if want {
					if _, ok := tt.Access("下载 " + pack.Name); !ok {
						t.Errorf("missing download action for %s", pack.ID)
					}
					if seen[pack.ID] {
						t.Errorf("model %s appears in multiple groups", pack.ID)
					}
					seen[pack.ID] = true
				}
			}
			if !tt.HasText("ComfyUI 引擎（GPU 加速）") || !tt.HasText("硬件与保存位置") {
				t.Fatal("model group hides shared configuration")
			}
			if a.resources.busy != "" || a.resources.resourcesDownloading() || a.resources.comfyBusy || a.resources.comfyManager().Running() {
				t.Fatal("switching model groups starts resource or engine operations")
			}
		})
	}
	for _, pack := range localresource.ComfyPacks {
		if pack.ResourceTab() == 1 && !seen[pack.ID] {
			t.Errorf("model %s is missing from the purpose groups", pack.ID)
		}
	}
	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	if !tt.HasText("Unlimited-SVG") || tt.HasText("TRELLIS.2") {
		t.Fatal("arrow key did not switch the focused model purpose")
	}
	tt.Key(0, ui.KeyRight)
	// Returning from another resource page keeps the last selected purpose.
	a.resources.tab = 3
	tt.Frame()
	a.resources.tab = 1
	tt.Frame()
	if !tt.HasText("TRELLIS.2") || tt.HasText("Z-Image-Turbo (INT8)") {
		t.Fatal("returning to ComfyUI models lost the selected purpose")
	}
	// English labels overflow in a narrow window; keyboard navigation must
	// reveal the selected tab inside the horizontal viewport.
	t.Cleanup(func() { i18n.SetLanguage("zh-Hans") })
	i18n.SetLanguage("en")
	tt.SetLocale("en")
	tt.SetSize(900, 1000)
	tt.Frame()
	first, ok := tt.AccessByRole(ui.RoleTab, "Image Generation")
	if !ok {
		t.Fatal("missing translated model purpose")
	}
	tt.ClickAt(first.Bounds.X+first.Bounds.W/2, first.Bounds.Y+first.Bounds.H/2)
	tt.Key(0, ui.KeyEnd)
	tt.Frame()
	last, ok := tt.AccessByRole(ui.RoleTab, "3D generation")
	if !ok || last.Bounds.X+last.Bounds.W > 852 || !tt.HasText("TRELLIS.2") {
		t.Fatalf("last model purpose is not visible after keyboard navigation: %+v", last.Bounds)
	}
}

func TestComfyModelGroupsSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to inspect ComfyUI model groups")
	t.Cleanup(func() { i18n.SetLanguage("zh-Hans") })
	a, tt := newTestApp(t)
	a.resources.gpuChecked, a.resources.gpuDone = true, true
	a.openSettings(tabResources)
	a.resources.tab = 1
	for _, tc := range []struct {
		name, locale string
		group, width int
		dark         bool
	}{
		{"image", "zh-Hans", 0, 1400, false},
		{"cutout", "zh-Hans", 1, 1400, false},
		{"layers", "zh-Hans", 2, 1400, false},
		{"svg", "zh-Hans", 3, 1400, false},
		{"3d", "zh-Hans", 4, 1400, false},
		{"image-dark", "zh-Hans", 0, 1400, true},
		{"3d-narrow-en", "en", 4, 900, true},
	} {
		i18n.SetLanguage(tc.locale)
		tt.SetLocale(tc.locale)
		tt.SetSize(tc.width, 1000)
		tt.SetDark(tc.dark)
		a.resources.comfyModelTab = tc.group
		for range 3 {
			tt.Frame()
		}
		if tc.width == 900 {
			first, ok := tt.AccessByRole(ui.RoleTab, "Image Generation")
			if !ok {
				t.Fatal("missing first model purpose")
			}
			tt.ClickAt(first.Bounds.X+first.Bounds.W/2, first.Bounds.Y+first.Bounds.H/2)
			tt.Key(0, ui.KeyEnd)
			tt.Frame()
		}
		savePNG(t, filepath.Join(dir, "comfy-model-"+tc.name+".png"), tt)
	}
}

func TestOptionalResourcesChooseDirectoryAndDoNotAutoDownload(t *testing.T) {
	a, tester := newTestApp(t)
	a.openSettings(tabResources)
	tester.Frame()
	if !tester.HasText("BEN2") || !tester.HasText("BiRefNet HR Matting") {
		t.Fatal("missing cutout choices")
	}
	root := t.TempDir()
	a.resources.setResourceDirectory(root)
	tester.Frame()
	saved, err := a.prefStore.Load()
	if err != nil || saved.ResourceDir != root || a.resources.resourceDirectory() != root {
		t.Fatalf("resource directory not saved: %v %v", saved.ResourceDir, err)
	}
	files, err := filepath.Glob(filepath.Join(root, "*"))
	if err != nil || len(files) != 0 {
		t.Fatalf("choosing a folder downloaded files: %v", files)
	}
	for _, item := range localresource.Models {
		if _, ok := tester.Access("下载 " + item.Name); !ok {
			t.Fatalf("missing download action for %s", item.Name)
		}
	}
	a.resources.tab = 0
	tester.Frame()
	if upscale, ok := localresource.UpscaleRuntime(); ok {
		if !tester.HasText(upscale.Name) {
			t.Fatalf("missing upscale choice %s", upscale.Name)
		}
		if _, ok := tester.Access("下载 " + upscale.Name); !ok {
			t.Fatalf("missing download action for %s", upscale.Name)
		}
	}
	if remesh, ok := localresource.RemeshRuntime(); ok {
		if _, ok := tester.Access("下载 " + remesh.Name); !ok {
			t.Fatalf("missing download action for %s", remesh.Name)
		}
	}
	a.resources.tab = 1
	tester.Frame()
	if !tester.HasText("ComfyUI 引擎（GPU 加速）") {
		t.Fatal("missing ComfyUI engine section")
	}
	for _, pack := range localresource.ComfyPacks {
		a.resources.tab = pack.ResourceTab()
		a.resources.comfyModelTab = comfyModelGroup(pack)
		for i, base := range loraBaseModels {
			if pack.BaseModel == base {
				a.resources.loraBaseTab = i
			}
		}
		tester.Frame()
		if !tester.HasText(pack.Name) {
			t.Fatalf("missing ComfyUI pack %s", pack.Name)
		}
		if _, ok := tester.Access("下载 " + pack.Name); !ok {
			t.Fatalf("missing download action for %s", pack.Name)
		}
	}
	a.resources.setComfyDirectory(root)
	tester.Frame()
	saved, err = a.prefStore.Load()
	if err != nil || saved.ComfyUI.Dir != root {
		t.Fatalf("ComfyUI directory not saved: %+v %v", saved.ComfyUI, err)
	}
}

func TestOptionalResourcesChangeDirectoryMigratesFiles(t *testing.T) {
	a, tester := newTestApp(t)
	oldDir := t.TempDir()
	newDir := t.TempDir()

	a.resources.setResourceDirectory(oldDir)
	tester.Frame()

	// Seed a known ComfyUI pack file with exact size plus an unrelated user file.
	pack := localresource.ComfyPacks[1] // sa2va-internvl3-2b
	pf := pack.Files[0]                 // added_tokens.json (881 bytes, no SHA required)
	payload := bytes.Repeat([]byte("A"), int(pf.Size))
	oldPackFile := filepath.Join(oldDir, filepath.FromSlash(pf.RelPath))
	if err := os.MkdirAll(filepath.Dir(oldPackFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldPackFile, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := localresource.WriteComfyExtraModelPaths(oldDir); err != nil {
		t.Fatal(err)
	}
	unrelated := filepath.Join(oldDir, "keep-me.txt")
	if err := os.WriteFile(unrelated, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}

	a.resources.setResourceDirectory(newDir)
	tester.Frame()

	if a.resources.err != nil {
		t.Fatalf("migration failed: %v", a.resources.err)
	}
	if a.resources.busy != "" {
		t.Fatalf("resources still busy after headless migration: %q", a.resources.busy)
	}
	saved, err := a.prefStore.Load()
	if err != nil || saved.ResourceDir != newDir || a.resources.resourceDirectory() != newDir {
		t.Fatalf("resource directory not updated after migration: saved=%q current=%q err=%v", saved.ResourceDir, a.resources.resourceDirectory(), err)
	}
	if _, err := os.Stat(oldPackFile); !os.IsNotExist(err) {
		t.Fatalf("old resource file still exists: %v", err)
	}
	newPackFile := filepath.Join(newDir, filepath.FromSlash(pf.RelPath))
	got, err := os.ReadFile(newPackFile)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("migrated resource mismatch: err=%v", err)
	}
	yamlData, err := os.ReadFile(filepath.Join(newDir, "comfyui", "extra_model_paths.yaml"))
	if err != nil || !strings.Contains(string(yamlData), filepath.ToSlash(filepath.Join(newDir, "comfyui"))) {
		t.Fatalf("new extra_model_paths.yaml invalid: err=%v\n%s", err, string(yamlData))
	}
	if gotKeep, err := os.ReadFile(unrelated); err != nil || string(gotKeep) != "keep" {
		t.Fatalf("unrelated file was affected: err=%v", err)
	}
}

func TestBoardCutoutIncludesRMBG3FP8AndSa2VA(t *testing.T) {
	a, _ := newTestApp(t)
	a.resources.comfyCaps = &localresource.ComfyCapabilities{
		Device:      "NVIDIA GeForce RTX 3080 Ti",
		VRAMMiB:     12288,
		RMBG3Native: true,
		RMBG3Models: []string{"RMBG-3.0-fp8.safetensors"},
		Sa2VANode:   "XJSa2VAImageSegmentationV2",
	}
	models := a.boardAI.boardAIModels(whiteboard.AICutout)
	want := map[string]bool{
		"comfyui-rmbg3\x00rmbg3-fp8":                    false,
		"comfyui-sa2va\x00ByteDance/Sa2VA-InternVL3-2B": false,
		"comfyui-sa2va\x00ByteDance/Sa2VA-Qwen3-VL-4B":  false,
	}
	for _, m := range models {
		k := m.Connection + "\x00" + m.Model
		if _, ok := want[k]; ok {
			want[k] = true
		}
	}
	for k, ok := range want {
		if !ok {
			t.Fatalf("missing AICutout model %q in %+v", k, models)
		}
	}
}

func TestBoardUpscaleAndImageIncludeSeedVR2ZImageAndQwenImage(t *testing.T) {
	a, _ := newTestApp(t)
	a.resources.comfyCaps = &localresource.ComfyCapabilities{
		Device:          "NVIDIA GeForce RTX 3080 Ti",
		VRAMMiB:         12288,
		SeedVR2Native:   true,
		SeedVR2Models:   []string{"seedvr2_7b_sharp_int8_convrot.safetensors"},
		ZImageNative:    true,
		ZImageModels:    []string{"z_image_turbo_int8_convrot.safetensors"},
		QwenImageNative: true,
		QwenImageModels: []string{"qwen_image_2.1_turbo_int8_convrot.safetensors"},
	}
	var hasSeedVR2 bool
	for _, m := range a.boardAI.boardAIModels(whiteboard.AIUpscale) {
		if m.Connection == "comfyui-seedvr2" && m.Model == "seedvr2-7b-sharp-int8" {
			hasSeedVR2 = true
		}
	}
	if !hasSeedVR2 {
		t.Fatal("missing SeedVR2 7B Sharp in AIUpscale models")
	}
	var hasZImage, hasQwen bool
	for _, m := range a.boardAI.boardAIModels(whiteboard.AIImage) {
		if m.Connection == "comfyui-zimage" && m.Model == "z-image-turbo-int8" {
			hasZImage = true
		}
		if m.Connection == "comfyui-qwen-image" && m.Model == "qwen-image-2.1-turbo-int8" {
			hasQwen = true
		}
	}
	if !hasZImage || !hasQwen {
		t.Fatalf("missing ComfyUI image models: zimage=%v qwen=%v", hasZImage, hasQwen)
	}
}

func TestOptionalResourcesSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set FREEFOLIO_SNAPSHOT to render optional resources settings")
	a, tt := newTestApp(t)
	tt.SetSize(1240, 820)
	a.resources.gpuChecked = true
	a.resources.gpuDone = true
	a.resources.gpuFound = true
	a.resources.gpu = localresource.GPUInfo{Name: "NVIDIA GeForce RTX 3080 Ti", VRAMMiB: 12288}
	a.resources.comfyCaps = &localresource.ComfyCapabilities{
		Device:        "NVIDIA GeForce RTX 3080 Ti",
		VRAMMiB:       12288,
		RMBG3Native:   true,
		RMBG3Models:   []string{"RMBG-3.0-fp8.safetensors"},
		Sa2VANode:     "XJSa2VAImageSegmentationV2",
		UpscaleModels: []string{"4x-UltraSharp.pth"},
	}
	a.openSettings(tabResources)
	for range 4 {
		tt.Frame()
	}
	outPath := filepath.Join(dir, fmt.Sprintf("settings-%s.png", tabResources))
	file, err := os.Create(outPath)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestSettingsTabsHaveIcons(t *testing.T) {
	for _, tab := range settingsTabs() {
		if settingsIcons[tab.icon] == nil {
			t.Fatalf("settings tab %q (%s) is missing icon %q", tab.id, tab.label, tab.icon)
		}
	}
}

// Resource rows mark whether they suit this machine from the detected GPU
// and the resource folder's free space; the overview shows memory and disk.
func TestResourceRowsMarkMachineFit(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetSize(1400, 1600)
	a.resources.gpuChecked, a.resources.gpuDone, a.resources.gpuFound = true, true, true
	a.resources.gpu = localresource.GPUInfo{Name: "NVIDIA GeForce RTX 4060", VRAMMiB: 8188}
	a.openSettings(tabResources)
	a.resources.tab = 1
	settle(tt)
	if !a.resources.machineKnown {
		t.Fatal("memory and disk were not read with the inspection")
	}
	if !tt.HasText("内存与磁盘") {
		t.Fatalf("overview misses memory and disk: %q", tt.Texts())
	}
	if got := hostSummary(localresource.HostInfo{RAMBytes: 32 << 30, DiskFreeBytes: 120 << 30, DiskKnown: true}); got != "内存 32 GB · 资源目录剩余 120.00 GiB" {
		t.Fatalf("summary %q", got)
	}
	if got := hostSummary(localresource.HostInfo{}); got != "内存未知 · 资源目录剩余空间未知" {
		t.Fatalf("unknown summary %q", got)
	}
	a.resources.machine = localresource.HostInfo{RAMBytes: 32 << 30, DiskFreeBytes: 500 << 30, DiskKnown: true}
	tt.Frame()
	if !tt.HasText("适合本机") || !tt.HasText("显存不足") {
		t.Fatalf("8 GB card should fit some image models and not others: %q", tt.Texts())
	}
	a.resources.machine.DiskFreeBytes = 1 << 20
	tt.Frame()
	if !tt.HasText("磁盘空间不足") {
		t.Fatal("a full disk is not marked")
	}
}
