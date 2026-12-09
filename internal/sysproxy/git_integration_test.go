package sysproxy_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/gitsync"
	"github.com/OUBIGFA/FreeFolio/internal/sysproxy"
)

// Only this CONNECT endpoint can reach the fixture. Both DNS and the test CA
// are independent of GitHub, user credentials, and the machine's proxy.
func TestGitHTTPSFollowsSystemProxy(t *testing.T) {
	const host = "notes.invalid"
	for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "all_proxy", "no_proxy", "GIT_CONFIG_COUNT", "GIT_SSL_NO_VERIFY"} {
		t.Setenv(key, "")
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
	t.Setenv("GCM_INTERACTIVE", "never")
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	run := func(dir string, args ...string) string {
		t.Helper()
		c := exec.CommandContext(ctx, git, args...)
		c.Dir = dir
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	bare, local := filepath.Join(base, "notes.git"), filepath.Join(base, "space")
	run(base, "init", "--bare", "-b", "main", bare)
	run(bare, "config", "http.receivepack", "true")
	run(base, "init", "-b", "main", local)
	run(local, "config", "user.name", "Fixture")
	run(local, "config", "user.email", "fixture@example.test")
	write := func(dir, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "note.md"), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(local, "first\n")
	run(local, "add", "note.md")
	run(local, "commit", "-m", "first")
	b := gitsync.Binding{Root: local, Remote: "origin", Branch: "main", URL: "https://" + host + "/notes.git"}
	run(local, "remote", "add", b.Remote, b.URL)
	// Trust only the fixture's TLS certificate for this repository.
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{host}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	ca := filepath.Join(base, "fixture.pem")
	if err = os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600); err != nil {
		t.Fatal(err)
	}
	run(local, "config", "http.sslCAInfo", ca)
	if runtime.GOOS == "windows" {
		run(local, "config", "http.schannelUseSSLCAInfo", "true")
	}
	mux := http.NewServeMux()
	mux.Handle("/", &cgi.Handler{Path: git, Args: []string{"http-backend"}, Env: []string{"GIT_PROJECT_ROOT=" + base, "GIT_HTTP_EXPORT_ALL=1", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull}})
	mux.HandleFunc("/notes.git/info/lfs/locks/verify", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.git-lfs+json")
		fmt.Fprint(w, `{"ours":[],"theirs":[]}`)
	})
	const asset = "fixture attachment\x00"
	var uploaded atomic.Bool
	mux.HandleFunc("/notes.git/info/lfs/objects/batch", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Operation string
			Objects   []struct {
				OID  string
				Size int64
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.Operation != "upload" || len(request.Objects) != 1 {
			http.Error(w, "unexpected LFS batch", 400)
			return
		}
		o := request.Objects[0]
		w.Header().Set("Content-Type", "application/vnd.git-lfs+json")
		fmt.Fprintf(w, `{"transfer":"basic","objects":[{"oid":%q,"size":%d,"actions":{"upload":{"href":"https://notes.invalid/lfs-upload"}}}]}`, o.OID, o.Size)
	})
	mux.HandleFunc("/lfs-upload", func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(io.LimitReader(r.Body, 128))
		if err != nil || r.Method != "PUT" || string(data) != asset {
			http.Error(w, "invalid LFS upload", 400)
			return
		}
		uploaded.Store(true)
		w.WriteHeader(200)
	})
	backend := httptest.NewUnstartedServer(mux)
	backend.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	backend.StartTLS()
	defer backend.Close()
	var tunnels atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || r.Host != host+":443" {
			http.Error(w, "unexpected destination", http.StatusForbidden)
			return
		}
		up, err := net.DialTimeout("tcp", backend.Listener.Addr().String(), time.Second)
		if err != nil {
			http.Error(w, "fixture offline", http.StatusBadGateway)
			return
		}
		defer up.Close()
		down, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer down.Close()
		tunnels.Add(1)
		fmt.Fprint(rw, "HTTP/1.1 200 Connection established\r\n\r\n")
		if err := rw.Flush(); err != nil {
			return
		}
		go func() { io.Copy(up, rw); up.Close() }()
		io.Copy(down, up)
	}))
	defer proxy.Close()
	sysproxy.UseSystemProxyForTest(t, sysproxy.Config{HTTPSProxy: proxy.URL})
	g := &gitsync.Git{Path: git, StateDir: filepath.Join(base, "state"), AllowLocal: true}
	if err := g.Push(ctx, local, b); err != nil {
		t.Fatalf("push through system proxy (%d tunnels): %v", tunnels.Load(), err)
	}
	if tunnels.Load() == 0 || run(bare, "show", "main:note.md") != "first" {
		t.Fatal("push did not reach the fixture through the proxy")
	}
	peer := filepath.Join(base, "peer")
	run(base, "clone", bare, peer)
	write(peer, "second\n")
	run(peer, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.test", "commit", "-am", "second")
	run(peer, "push")
	before := tunnels.Load()
	if pending, err := g.Pull(ctx, local, b); err != nil || pending != nil {
		t.Fatal(pending, err)
	}
	if tunnels.Load() <= before || run(local, "show", "HEAD:note.md") != "second" {
		t.Fatal("pull did not use the proxy")
	}
	before = tunnels.Load()
	files, err := g.ConfirmedFiles(ctx, local, b)
	if err != nil || files["note.md"] == "" || tunnels.Load() <= before {
		t.Fatalf("remote confirmation: %v %v", files, err)
	}
	broken, err := (gitsync.ProxySettings{Mode: gitsync.ProxyHTTP, HTTPAddress: "http://127.0.0.1:1"}).Network()
	if err != nil {
		t.Fatal(err)
	}
	before = tunnels.Load()
	_, err = g.ConfirmedFiles(broken.Context(ctx), local, b)
	broken.CloseIdleConnections()
	if err == nil || !strings.Contains(err.Error(), "Git ls-remote:") || tunnels.Load() != before {
		t.Fatal("failed explicit proxy fell back or lost its operation", err)
	}
	confirm := func(p gitsync.ProxySettings) {
		t.Helper()
		n, err := p.Network()
		if err != nil {
			t.Fatal(err)
		}
		defer n.CloseIdleConnections()
		files, err := g.ConfirmedFiles(n.Context(ctx), local, b)
		if err != nil || files["note.md"] == "" {
			t.Fatalf("%s confirmation: %v %v", p.Mode, files, err)
		}
	}
	// A native repository proxy still works when the OS bypasses the host.
	sysproxy.UseSystemProxyForTest(t, sysproxy.Config{HTTPSProxy: "http://127.0.0.1:1", NoProxy: host})
	run(local, "config", "remote.origin.proxy", proxy.URL)
	confirm(gitsync.ProxySettings{})
	// Explicit choices must take precedence over a conflicting Git proxy,
	// environment and NO_PROXY. A refusal must not fall through to direct.
	run(local, "config", "http.proxy", "http://127.0.0.1:1")
	run(local, "config", "http."+b.URL+".proxy", "http://127.0.0.1:1")
	run(local, "config", "remote.origin.proxy", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("NO_PROXY", "*")
	before = tunnels.Load()
	confirm(gitsync.ProxySettings{Mode: gitsync.ProxyHTTP, HTTPAddress: proxy.URL})
	if tunnels.Load() <= before {
		t.Fatal("custom HTTP proxy bypassed")
	}
	secure := httptest.NewUnstartedServer(proxy.Config.Handler)
	secure.TLS = backend.TLS.Clone()
	secure.StartTLS()
	defer secure.Close()
	run(local, "config", "http.proxySSLCAInfo", ca)
	before = tunnels.Load()
	confirm(gitsync.ProxySettings{Mode: gitsync.ProxyHTTP, HTTPAddress: secure.URL})
	if tunnels.Load() <= before {
		t.Fatal("custom HTTPS proxy bypassed")
	}
	socks, hits := fixtureSOCKS(t, host, backend.Listener.Addr().String())
	confirm(gitsync.ProxySettings{Mode: gitsync.ProxySOCKS, SOCKSAddress: socks})
	if hits.Load() == 0 {
		t.Fatal("SOCKS proxy did not receive the repository hostname")
	}
	t.Run("LFS", func(t *testing.T) {
		if _, err := exec.LookPath("git-lfs"); err != nil {
			t.Skip("Git LFS is unavailable")
		}
		n, err := (gitsync.ProxySettings{Mode: gitsync.ProxyHTTP, HTTPAddress: proxy.URL}).Network()
		if err != nil {
			t.Fatal(err)
		}
		defer n.CloseIdleConnections()
		job := n.Context(ctx)
		for file, data := range map[string]string{".gitattributes": "*.bin filter=lfs diff=lfs merge=lfs -text\n", "attachment.bin": asset} {
			if err = os.WriteFile(filepath.Join(local, file), []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
		}
		s, err := g.Inspect(job, local)
		if err != nil {
			t.Fatal(err)
		}
		if err = g.Commit(job, local, b, []string{".gitattributes", "attachment.bin"}, "attachment", s.Fingerprint); err != nil {
			t.Fatal(err)
		}
		if err = g.Push(job, local, b); err != nil || !uploaded.Load() {
			t.Fatal("LFS failed to upload through selected proxy", err)
		}
	})
	b.URL = backend.URL + "/notes.git"
	run(local, "remote", "set-url", b.Remote, b.URL)
	t.Setenv("NO_PROXY", "")
	before = tunnels.Load()
	confirm(gitsync.ProxySettings{Mode: gitsync.ProxyDirect})
	if tunnels.Load() != before {
		t.Fatal("direct connected to a proxy")
	}
	if run(local, "config", "--get", "remote.origin.proxy") != "http://127.0.0.1:1" {
		t.Fatal("connection selection rewrote Git configuration")
	}
}

// Accept a SOCKS5 CONNECT only for the synthetic repository, with DNS sent
// to the proxy. Forward exclusively to the local TLS fixture.
func fixtureSOCKS(t *testing.T, host, backend string) (string, *atomic.Int32) {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	var hits atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				c.SetDeadline(time.Now().Add(30 * time.Second))
				var h [5]byte
				if _, err := io.ReadFull(c, h[:2]); err != nil || h[0] != 5 {
					return
				}
				if _, err := io.CopyN(io.Discard, c, int64(h[1])); err != nil {
					return
				}
				if _, err := c.Write([]byte{5, 0}); err != nil {
					return
				}
				if _, err := io.ReadFull(c, h[:]); err != nil || h[0] != 5 || h[1] != 1 || h[3] != 3 {
					return
				}
				dst := make([]byte, int(h[4])+2)
				if _, err := io.ReadFull(c, dst); err != nil || string(dst[:len(dst)-2]) != host || binary.BigEndian.Uint16(dst[len(dst)-2:]) != 443 {
					return
				}
				up, err := net.DialTimeout("tcp", backend, time.Second)
				if err != nil {
					return
				}
				defer up.Close()
				if _, err = c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0}); err != nil {
					return
				}
				hits.Add(1)
				go func() { io.Copy(up, c); up.Close() }()
				io.Copy(c, up)
			}()
		}
	}()
	return ln.Addr().String(), &hits
}
