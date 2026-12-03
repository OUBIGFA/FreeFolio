package localresource

import (
	"strings"
	"testing"
)

func TestMossSVGResourcesAreCompleteAndPinned(t *testing.T) {
	for _, id := range []string{"moss-tts-nano", "unlimited-svg"} {
		p, ok := ComfyPack(id)
		if !ok {
			t.Fatalf("missing optional resource %s", id)
		}
		plan, err := PackDownload(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range plan.Files {
			if f.Size <= 0 || len(f.SHA) != 64 || !strings.HasPrefix(f.URL, "https://") || strings.Contains(f.URL, "/main/") {
				t.Fatalf("unverified resource %+v", f)
			}
		}
		if id == "moss-tts-nano" && p.ResourceTab() != 4 {
			t.Fatal("speech not in audio tab")
		}
	}
}
