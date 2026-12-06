package svgasset

import "testing"

func TestSVGPreservesVectorAndRejectsActiveContent(t *testing.T) {
	good := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 80"><defs><linearGradient id="g"><stop offset="0" stop-color="red"/></linearGradient></defs><path fill="url(#g)" d="M0 0L10 10"/><text x="1" y="20">文字</text></svg>`)
	if err := Validate(good); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{`<svg>`, `<html/>`, `<svg><script>alert(1)</script></svg>`, `<svg onload="x"/>`, `<svg><image href="https://example.com/a.png"/></svg>`, `<svg><path fill="url(https://x)"/></svg>`, `<!DOCTYPE svg [<!ENTITY x SYSTEM "file:///a">]><svg/>`, `<svg/><svg/>`} {
		if err := Validate([]byte(s)); err == nil {
			t.Fatalf("accepted %s", s)
		}
	}
}

func TestSVGRejectsEscapedExternalStyles(t *testing.T) {
	for _, source := range []string{
		`<svg><style>@im\70ort "https://example.com/style.css";</style></svg>`,
		`<svg><path style="fill:u\72l(https://example.com/image.svg)"/></svg>`,
		`<svg><path fill="u\72l(https://example.com/image.svg)"/></svg>`,
		`<svg><style>@im<![CDATA[port]]> "https://example.com/style.css";</style></svg>`,
		`<svg><style>@im<style>port "https://example.com/style.css";</style></style></svg>`,
		`<svg xml:base="https://example.com/image.svg"><use href="#shape"/></svg>`,
	} {
		if err := Validate([]byte(source)); err == nil {
			t.Errorf("accepted external CSS reference: %s", source)
		}
	}
	if err := Validate([]byte(`<svg><text>C:\notes\file</text></svg>`)); err != nil {
		t.Fatalf("ordinary text was treated as CSS: %v", err)
	}
}

func TestIsSVGRejectsBinaryWithEmbeddedSVGMetadata(t *testing.T) {
	c2paPNG := append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), []byte(`c2pa.icon<svg xmlns="http://www.w3.org/2000/svg"></svg>`)...)
	if IsSVG(c2paPNG) {
		t.Fatal("PNG containing C2PA SVG metadata was misclassified as SVG")
	}
	for _, valid := range [][]byte{
		[]byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`),
		[]byte("\xEF\xBB\xBF\n  <?xml version=\"1.0\"?><SVG viewBox=\"0 0 10 10\"/>"),
		[]byte(`<!-- note --><svg width="10" height="10"></svg>`),
	} {
		if !IsSVG(valid) {
			t.Fatalf("valid SVG rejected: %q", string(valid))
		}
	}
	if IsSVG([]byte(`<html><svgfont/></html>`)) {
		t.Fatal("non-SVG tag matched as SVG")
	}
}
