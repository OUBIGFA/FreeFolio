package editor

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
	"github.com/OUBIGFA/FreeFolio/internal/document"
	"golang.org/x/net/html"
	"strings"
)

type PublishOptions struct {
	Theme     *ui.Theme
	Page      Page
	LoadImage func(string) ([]byte, string, error)
}

// PublishHTML builds a separate, self-contained publishing copy. It does not
// modify documents or upload images. The caller explicitly publishes assets.
func PublishHTML(original *document.Document, options PublishOptions) (string, error) {
	if original == nil {
		return "", errors.New("no document")
	}
	doc := original.Clone()
	if options.Theme == nil {
		options.Theme = ui.LightTheme()
	}
	var failure error
	imageURL := func(source string) string {
		if failure != nil {
			return ""
		}
		if strings.HasPrefix(source, "data:image/") {
			return source
		}
		if options.LoadImage == nil {
			failure = fmt.Errorf("image cannot be read: %s", source)
			return ""
		}
		data, mime, err := options.LoadImage(source)
		if err != nil {
			failure = err
			return ""
		}
		if !strings.HasPrefix(mime, "image/") {
			failure = errors.New("attachment is not an image")
			return ""
		}
		return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
	}
	var convert func([]*document.Block)
	convert = func(blocks []*document.Block) {
		for _, block := range blocks {
			if block.Kind == "image" {
				block.URL = imageURL(block.URL)
			}
			if block.Kind == "code" && strings.EqualFold(block.Language, "mermaid") || block.Kind == "math" {
				var data []byte
				var err error
				if block.Kind == "math" {
					data, _, _, err = RenderMathPNG(block.Text(), true, 18, 700, options.Theme, options.Page, 2)
				} else {
					data, _, _, err = RenderMermaidPNG(block.Text(), 700, options.Theme, options.Page, 2)
				}
				if err != nil {
					failure = err
					return
				}
				block.Kind = "image"
				block.URL = "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
				block.Runs = nil
				block.Language = ""
			}
			convert(block.Children)
		}
	}
	convert(doc.Blocks)
	if failure != nil {
		return "", failure
	}
	// The generic exporter rejects data URLs intentionally. Publishing only
	// emits data URLs from the trusted byte conversion above.
	var inject func([]*document.Block)
	images := map[string]string{}
	next := 0
	inject = func(blocks []*document.Block) {
		for _, block := range blocks {
			if block.Kind == "image" && strings.HasPrefix(block.URL, "data:image/") {
				key := fmt.Sprintf("https://freefolio.invalid/publish/%d.png", next)
				next++
				images[key] = block.URL
				block.URL = key
			}
			inject(block.Children)
		}
	}
	inject(doc.Blocks)
	body := ExportHTMLPage(doc, HTMLTheme{Light: HTMLStyle{Theme: options.Theme, Page: options.Page}, Dark: HTMLStyle{Theme: options.Theme, Page: options.Page}})
	for key, value := range images {
		body = strings.ReplaceAll(body, key, value)
	}
	node, err := html.Parse(strings.NewReader("<section>" + body + "</section>"))
	if err != nil {
		return "", err
	}
	styles := map[string]string{"section": "font-family:Arial,sans-serif;font-size:16px;line-height:1.8;color:#181818;word-break:break-word", "p": "margin:0 0 16px", "h1": "font-size:28px;margin:28px 0 16px;font-weight:600", "h2": "font-size:23px;margin:24px 0 12px;font-weight:600", "h3": "font-size:19px;margin:20px 0 12px;font-weight:600", "blockquote": "margin:16px 0;padding:12px 16px;border-left:3px solid #777;background:#f3f3f3", "pre": "white-space:pre-wrap;padding:16px;background:#f3f3f3;border-radius:8px;font-size:13px", "code": "font-family:monospace", "table": "border-collapse:collapse;width:100%;margin:16px 0", "td": "border:1px solid #ccc;padding:8px", "th": "border:1px solid #ccc;padding:8px;background:#eee", "img": "max-width:100%;height:auto;display:block;margin:16px auto", "a": "color:#176749;text-decoration:underline"}
	colors := map[string]string{"comment": "#6a737d", "keyword": "#a626a4", "string": "#248437", "number": "#985f0d", "type": "#986801", "function": "#4078f2"}
	var section *html.Node
	var inline func(*html.Node)
	inline = func(n *html.Node) {
		if n.Type == html.TextNode && n.Parent != nil {
			literal := false
			for parent := n.Parent; parent != nil; parent = parent.Parent {
				if parent.Data == "code" || parent.Data == "pre" {
					literal = true
					break
				}
			}
			if !literal {
				offset := 0
				changed := false
				for _, token := range inlineTokens(n.Data) {
					if token.note != "" || token.image != "" {
						continue
					}
					data, w, h, e := RenderMathPNG(token.source, false, 16, 700, options.Theme, options.Page, 2)
					if e != nil {
						failure = e
						return
					}
					if token.start > offset {
						n.Parent.InsertBefore(&html.Node{Type: html.TextNode, Data: n.Data[offset:token.start]}, n)
					}
					picture := &html.Node{Type: html.ElementNode, Data: "img", Attr: []html.Attribute{{Key: "src", Val: "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)}, {Key: "alt", Val: token.source}, {Key: "style", Val: fmt.Sprintf("display:inline-block;vertical-align:middle;width:%gpx;height:%gpx;margin:0 2px", w, h)}}}
					n.Parent.InsertBefore(picture, n)
					offset = token.end
					changed = true
				}
				if changed {
					if offset < len(n.Data) {
						n.Parent.InsertBefore(&html.Node{Type: html.TextNode, Data: n.Data[offset:]}, n)
					}
					n.Parent.RemoveChild(n)
					return
				}
			}
		}
		if n.Type == html.ElementNode {
			if n.Data == "section" {
				section = n
			}
			style := styles[n.Data]
			var attrs []html.Attribute
			for _, a := range n.Attr {
				if n.Data == "img" && a.Key == "src" && !strings.HasPrefix(a.Val, "data:image/") {
					a.Val = imageURL(a.Val)
				}
				if a.Key == "class" {
					for token, color := range colors {
						if a.Val == "freefolio-tok-"+token {
							style += ";color:" + color
						}
					}
					continue
				}
				if a.Key == "style" {
					style += ";" + a.Val
				} else {
					attrs = append(attrs, a)
				}
			}
			if style != "" {
				attrs = append(attrs, html.Attribute{Key: "style", Val: style})
			}
			n.Attr = attrs
		}
		for c := n.FirstChild; c != nil; {
			next := c.NextSibling
			inline(c)
			c = next
		}
	}
	inline(node)
	if failure != nil {
		return "", failure
	}
	if section == nil {
		return "", errors.New("publishing layout is empty")
	}
	var out bytes.Buffer
	if err = html.Render(&out, section); err != nil {
		return "", err
	}
	return out.String(), nil
}
