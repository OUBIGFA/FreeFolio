package gitsync

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExistingGitConfigDefaultsToSystem(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "git-sync.json")
	newCfg, err := LoadConfig(dir)
	if err != nil || newCfg.Proxy.Mode != ProxySystem {
		t.Fatal(newCfg, err)
	}
	legacy := `{"Version":1,"Spaces":{"work":{"Enabled":true,"Binding":{"Remote":"origin","Branch":"main","URL":"https://github.com/example/notes.git"},"Mode":"both","Plan":"interval","DailyTime":"08:30","IntervalMinutes":25,"MessageMode":"template","Template":"Notes"}}}`
	if err = os.WriteFile(file, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(dir)
	if err != nil || c.Proxy.Mode != ProxySystem || c.Version != 2 || !c.Spaces["work"].Enabled || c.Spaces["work"].IntervalMinutes != 25 {
		t.Fatal(c, err)
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != legacy {
		t.Fatal("loading migrated settings wrote to disk", err)
	}
	c.Proxy = ProxySettings{Mode: ProxySOCKS, HTTPAddress: "https://proxy.example:443", SOCKSAddress: "[::1]:1080"}
	if err = SaveConfig(dir, c); err != nil {
		t.Fatal(err)
	}
	got, err := LoadConfig(dir)
	if err != nil || got.Proxy != c.Proxy || *got.Spaces["work"] != *c.Spaces["work"] {
		t.Fatal(got, err)
	}
	for _, bad := range []ProxySettings{{Mode: "other"}, {Mode: ProxyHTTP}, {Mode: ProxyHTTP, HTTPAddress: "socks5://proxy.example:1080"}, {Mode: ProxySOCKS, SOCKSAddress: "server:70000"}, {Mode: ProxyDirect, HTTPAddress: "http://test:secret@proxy.example"}, {Mode: ProxyHTTP, HTTPAddress: "https://proxy.example/path"}} {
		c.Proxy = bad
		if err := SaveConfig(dir, c); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal("invalid route was saved or included a secret")
		}
	}
	if got, err := LoadConfig(dir); err != nil || got.Proxy.Mode != ProxySOCKS {
		t.Fatal("invalid input damaged the active route", err)
	}
}

func TestGitHubAPIAndCredentialProcessUseJobConnection(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Host != "api.invalid" || r.URL.Path != "/user" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"login":"fixture"}`)
	}))
	defer proxy.Close()
	t.Setenv("NO_PROXY", "*")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	n, err := (ProxySettings{Mode: ProxyHTTP, HTTPAddress: proxy.URL}).Network()
	if err != nil {
		t.Fatal(err)
	}
	defer n.CloseIdleConnections()
	ctx := n.Context(t.Context())
	c := NewGitHub(t.TempDir())
	var profile struct{ Login string }
	if err = c.request(ctx, "GET", "http://api.invalid/user", "", nil, &profile); err != nil || profile.Login != "fixture" {
		t.Fatal(profile, err)
	}
	m := fixtureManager(t, t.TempDir())
	out, err := m.run(ctx, "freefolio-fixture", false, "", "fixture-proxy")
	if err != nil || !strings.HasPrefix(string(out), proxy.URL+"\n") {
		t.Fatal("credential process did not receive the selected HTTP proxy", err)
	}
	socks, err := (ProxySettings{Mode: ProxySOCKS, SOCKSAddress: "[::1]:1080"}).Network()
	if err != nil {
		t.Fatal(err)
	}
	defer socks.CloseIdleConnections()
	out, err = m.run(socks.Context(t.Context()), "freefolio-fixture", false, "", "fixture-proxy")
	if err != nil || !strings.HasPrefix(string(out), "socks5://[::1]:1080\n") {
		t.Fatal("credential process did not receive the SOCKS5 URI supported by .NET", err)
	}
	if !strings.Contains(string(out), "127.0.0.1") {
		t.Fatal("credential loopback was not exempted")
	}
}
