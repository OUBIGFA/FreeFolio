// Package svgasset validates generated vector attachments without executing XML
// or fetching resources. The original vector content is preserved on success.
package svgasset

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"strings"
)

// IsSVG reports whether b begins with an XML/SVG text document rather than a
// binary raster image whose metadata chunks (such as C2PA manifests) may embed
// an inline <svg> icon.
func IsSVG(b []byte) bool {
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	b = bytes.TrimLeft(b, " \t\r\n")
	if len(b) == 0 || b[0] != '<' {
		return false
	}
	head := b[:min(len(b), 1024)]
	if bytes.IndexByte(head, 0) >= 0 {
		return false
	}
	lower := bytes.ToLower(head)
	for offset := 0; offset < len(lower); {
		idx := bytes.Index(lower[offset:], []byte("<svg"))
		if idx < 0 {
			return false
		}
		after := offset + idx + len("<svg")
		if after == len(lower) {
			return true
		}
		switch lower[after] {
		case ' ', '\t', '\r', '\n', '>', '/', ':':
			return true
		}
		offset = after
	}
	return false
}

func Validate(b []byte) error {
	if len(b) == 0 || len(b) > 8<<20 {
		return errors.New("SVG must contain 1 byte to 8 MiB")
	}
	d := xml.NewDecoder(bytes.NewReader(b))
	depth, nodes, roots := 0, 0, 0
	styleDepth := 0
	var style strings.Builder
	allowed := " svg g defs path rect circle ellipse line polyline polygon text tspan textPath title desc metadata linearGradient radialGradient stop clipPath mask pattern marker use symbol style filter feGaussianBlur feOffset feBlend feColorMatrix feComposite feFlood feMerge feMergeNode feDropShadow "
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if styleDepth != 0 {
				return errors.New("SVG styles must contain only CSS text")
			}
			if depth == 0 {
				roots++
				if roots != 1 || t.Name.Local != "svg" {
					return errors.New("expected one complete SVG root")
				}
			}
			depth++
			nodes++
			if depth > 128 || nodes > 100000 {
				return errors.New("SVG complexity exceeds limit")
			}
			if t.Name.Space != "" && t.Name.Space != "http://www.w3.org/2000/svg" {
				return errors.New("foreign SVG namespace")
			}
			if !strings.Contains(allowed, " "+t.Name.Local+" ") {
				return errors.New("unsupported or active SVG element: " + t.Name.Local)
			}
			if t.Name.Local == "style" {
				styleDepth = depth
				style.Reset()
			}
			for _, a := range t.Attr {
				k := strings.ToLower(a.Name.Local)
				v := strings.TrimSpace(a.Value)
				// xml:base can turn a fragment-only href into a remote URL.
				if strings.HasPrefix(k, "on") || k == "href" && !strings.HasPrefix(v, "#") || k == "src" || k == "base" && a.Name.Space == "http://www.w3.org/XML/1998/namespace" {
					return errors.New("SVG external references and events are not allowed")
				}
				if err := safeCSS(v); err != nil {
					return err
				}
			}
		case xml.EndElement:
			if depth == styleDepth {
				// Check the whole stylesheet: XML comments and CDATA may split
				// an external reference across several character-data tokens.
				if err := safeCSS(style.String()); err != nil {
					return err
				}
				styleDepth = 0
			}
			depth--
		case xml.Directive:
			return errors.New("SVG document directives are not allowed")
		case xml.ProcInst:
			if t.Target != "xml" {
				return errors.New("SVG processing instructions are not allowed")
			}
		case xml.CharData:
			if depth == 0 && strings.TrimSpace(string(t)) != "" {
				return errors.New("text outside SVG root")
			}
			if styleDepth != 0 {
				style.Write(t)
			}
		}
	}
	if roots != 1 || depth != 0 {
		return errors.New("incomplete SVG")
	}
	return nil
}
func safeCSS(v string) error {
	// Generated SVG does not need escaped CSS identifiers. Refuse them before
	// scanning so escaped url/import tokens cannot bypass the external-URL rule.
	if strings.Contains(v, `\`) {
		return errors.New("escaped SVG styles are not allowed")
	}
	lower := strings.ToLower(v)
	if strings.Contains(lower, "@import") || strings.Contains(lower, "javascript:") || strings.Contains(lower, "expression(") {
		return errors.New("active SVG styles are not allowed")
	}
	for {
		at := strings.Index(lower, "url(")
		if at < 0 {
			break
		}
		lower = lower[at+4:]
		end := strings.IndexByte(lower, ')')
		if end < 0 {
			return errors.New("invalid SVG URL")
		}
		target := strings.Trim(strings.TrimSpace(lower[:end]), "\"'")
		if !strings.HasPrefix(target, "#") {
			return errors.New("external SVG styles are not allowed")
		}
		lower = lower[end+1:]
	}
	return nil
}
