package docx

import (
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/document"
	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const inlineImagePlaceholder = "\ufffc"

// FreeFolio keeps inline pictures in Markdown runs. The exporter recognizes
// their syntax without changing the document model or persisted note content.
type inlineImage struct {
	URL, Alt      string
	Width, Height float32
}

var exportImageSyntax = regexp.MustCompile(`(?i)<img\b[^>]*>|!\[[^\]\n]*\]\(\s*(?:<[^>\n]+>|[^\s()]+)(?:\s+"[^"\n]*")?\s*\)`)
var exportMarkdownImage = regexp.MustCompile(`^!\[([^\]\n]*)\]\(\s*<?([^\s()<>]+)>?(?:\s+"[^"\n]*")?\s*\)$`)

func imageOfRun(r document.Run) inlineImage {
	if strings.HasPrefix(strings.ToLower(r.Text), "<img") {
		ctx := &xhtml.Node{Type: xhtml.ElementNode, Data: "div", DataAtom: atom.Div}
		nodes, err := xhtml.ParseFragment(strings.NewReader(r.Text), ctx)
		if err != nil || len(nodes) != 1 || nodes[0].DataAtom != atom.Img {
			return inlineImage{}
		}
		var out inlineImage
		for _, a := range nodes[0].Attr {
			switch a.Key {
			case "src":
				out.URL = a.Val
			case "alt":
				out.Alt = a.Val
			case "width":
				v, _ := strconv.ParseFloat(a.Val, 32)
				out.Width = float32(v)
			case "height":
				v, _ := strconv.ParseFloat(a.Val, 32)
				out.Height = float32(v)
			}
		}
		return out
	}
	if m := exportMarkdownImage.FindStringSubmatch(r.Text); len(m) > 0 {
		out := inlineImage{Alt: m[1], URL: m[2]}
		if alt, width, ok := strings.Cut(out.Alt, "|"); ok {
			if n, err := strconv.ParseFloat(width, 32); err == nil {
				out.Alt, out.Width = alt, float32(n)
			}
		}
		return out
	}
	return inlineImage{}
}

func isImageRun(r document.Run) bool { return imageOfRun(r).URL != "" }

func inlineImageRun(img inlineImage, style document.Style) document.Run {
	return document.Run{Text: fmt.Sprintf(`<img src="%s" alt="%s" width="%g" height="%g">`, html.EscapeString(img.URL), html.EscapeString(img.Alt), img.Width, img.Height), Style: style}
}

func splitImageRuns(runs []document.Run) []document.Run {
	var out []document.Run
	for _, r := range runs {
		if r.Style.Code || r.Style.Kbd || r.Style.Link != "" {
			out = append(out, r)
			continue
		}
		at := 0
		for _, m := range exportImageSyntax.FindAllStringIndex(r.Text, -1) {
			if m[0] > 0 && r.Text[m[0]-1] == '\\' {
				continue
			}
			part := document.Run{Text: r.Text[m[0]:m[1]], Style: r.Style}
			if !isImageRun(part) {
				continue
			}
			if at < m[0] {
				out = append(out, document.Run{Text: r.Text[at:m[0]], Style: r.Style})
			}
			out = append(out, part)
			at = m[1]
		}
		if at < len(r.Text) {
			out = append(out, document.Run{Text: r.Text[at:], Style: r.Style})
		}
	}
	return out
}

func hasPageTitle(d *document.Document) bool {
	return len(d.Blocks) > 0 && d.Blocks[0].Kind == "heading" && d.Blocks[0].Level == 1
}
