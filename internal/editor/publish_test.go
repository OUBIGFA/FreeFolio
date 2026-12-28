package editor

import (
	"errors"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"strings"
	"testing"
)

func TestPublishHTMLInlinesStylesAndRendersDiagrams(t *testing.T) {
	d := ImportMarkdown("# Title\n\n```go\nvar answer = 42\n```\n\n```mermaid\nflowchart LR\n A --> B\n```\n\n![x](photo.png)")
	out, err := PublishHTML(d, PublishOptions{Theme: ui.LightTheme(), LoadImage: func(s string) ([]byte, string, error) { return []byte("picture"), "image/png", nil }})
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"style=", "data:image/png;base64,", "Title"} {
		if !strings.Contains(out, part) {
			t.Fatal(part, out)
		}
	}
	if strings.Contains(out, "flowchart LR") || strings.Contains(out, "class=\"freefolio-tok") {
		t.Fatal("unrendered output", out)
	}
	if d.Blocks[2].Kind != "code" {
		t.Fatal("source modified")
	}
}
func TestPublishHTMLStopsOnMissingImage(t *testing.T) {
	_, err := PublishHTML(ImportMarkdown("![x](missing.png)"), PublishOptions{LoadImage: func(string) ([]byte, string, error) { return nil, "", errors.New("missing") }})
	if err == nil {
		t.Fatal("missing image silently published")
	}
}

func TestPublishInlineMathAndManyImages(t *testing.T) {
	text := "Formula $x^2$ and `literal $x$`\n\n"
	for i := 0; i < 12; i++ {
		text += "![x](photo.png)\n\n"
	}
	out, err := PublishHTML(ImportMarkdown(text), PublishOptions{Theme: ui.LightTheme(), LoadImage: func(string) ([]byte, string, error) { return []byte("photo"), "image/png", nil }})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "freefolio.invalid") || strings.Contains(out, "Formula $x^2$") {
		t.Fatal(out)
	}
	if !strings.Contains(out, "literal $x$") {
		t.Fatal("code math was changed")
	}
	if strings.Count(out, "data:image/png;base64,") != 13 {
		t.Fatal("lost image or formula")
	}
}
