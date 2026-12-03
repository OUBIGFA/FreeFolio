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
