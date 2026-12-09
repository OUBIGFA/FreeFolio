package gitsync

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/sysproxy"
	"golang.org/x/net/http/httpproxy"
)

const (
	ProxySystem = "system"
	ProxyDirect = "direct"
	ProxyHTTP   = "http"
	ProxySOCKS  = "socks5"
)

// ProxySettings is shared by GitHub accounts and spaces on this machine.
// Keep the two endpoint drafts separate; never put credentials in git-sync.json.
type ProxySettings struct{ Mode, HTTPAddress, SOCKSAddress string }

func (p ProxySettings) SelectedMode() string {
	if p.Mode == "" {
		return ProxySystem
	}
	return p.Mode
}

func proxyAddress(mode, address string) (*url.URL, error) {
	address = strings.TrimSpace(address)
	if address == "" {
		return nil, errors.New(i18n.T("请填写代理地址"))
	}
	if !strings.Contains(address, "://") {
		address = mode + "://" + address
	}
	u, err := url.Parse(address)
	if err != nil {
		return nil, errProxyAddress
	}
	bareHost := u.Hostname() != "" && !strings.ContainsAny(u.Host, "\\ \t\r\n") && !strings.HasSuffix(u.Host, ":")
	bracketedIPv6 := !strings.Contains(u.Hostname(), ":") || strings.HasPrefix(u.Host, "[")
	hasExtras := u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != ""
	if !bareHost || !bracketedIPv6 || hasExtras {
		return nil, errProxyAddress
	}
	if mode == ProxySOCKS {
		if u.Scheme != "socks5" && u.Scheme != "socks5h" {
			return nil, errors.New(i18n.T("请选择 SOCKS5 代理地址"))
		}
		u.Scheme = "socks5h"
	} else if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New(i18n.T("请选择 HTTP 或 HTTPS 代理地址"))
	}
	if port := u.Port(); port != "" {
		n, e := strconv.Atoi(port)
		if e != nil || n < 1 || n > 65535 {
			return nil, errors.New(i18n.T("代理端口须在 1 到 65535 之间"))
		}
	} else if mode == ProxySOCKS {
		u.Host = net.JoinHostPort(u.Hostname(), "1080")
	}
	u.Path = ""
	return u, nil
}

var errProxyAddress error = translatedError("代理地址只接受主机和端口，可包含协议")

// Validate both stored addresses, but only require the selected one to exist.
func (p ProxySettings) selectedEndpoint() (*url.URL, error) {
	mode := p.SelectedMode()
	if mode != ProxySystem && mode != ProxyDirect && mode != ProxyHTTP && mode != ProxySOCKS {
		return nil, errors.New(i18n.T("未知的 GitHub 连接方式"))
	}
	var selected *url.URL
	for _, item := range []struct{ mode, address string }{{ProxyHTTP, p.HTTPAddress}, {ProxySOCKS, p.SOCKSAddress}} {
		if item.address != "" || mode == item.mode {
			u, err := proxyAddress(item.mode, item.address)
			if err != nil {
				return nil, err
			}
			if mode == item.mode {
				selected = u
			}
		}
	}
	return selected, nil
}

// Network is an immutable policy captured when a Git job starts. Each mode
// has its own HTTP connection pool so switching cannot reuse an old route.
type Network struct {
	mode      string
	endpoint  *url.URL
	transport *http.Transport
}
type networkKey struct{}
type bindingKey struct{}

var systemNetwork = newNetwork(ProxySystem, nil)

func (p ProxySettings) Network() (*Network, error) {
	u, err := p.selectedEndpoint()
	if err != nil {
		return nil, err
	}
	mode := p.SelectedMode()
	if mode == ProxySystem {
		return systemNetwork, nil
	}
	return newNetwork(mode, u), nil
}
func newNetwork(mode string, u *url.URL) *Network {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	switch mode {
	case ProxySystem:
		tr.Proxy = systemHTTPProxy
	case ProxyDirect:
		tr.Proxy = nil
	default:
		tr.Proxy = func(r *http.Request) (*url.URL, error) {
			if loopback(r.URL.Hostname()) {
				return nil, nil
			}
			return u, nil
		}
	}
	return &Network{mode: mode, endpoint: u, transport: tr}
}

// Mirror Git's ALL_PROXY fallback and standalone NO_PROXY rules for GitHub
// API and component downloads, using the same OS settings as native Git.
func systemHTTPProxy(r *http.Request) (*url.URL, error) {
	env := httpproxy.FromEnvironment()
	all := os.Getenv("ALL_PROXY")
	if all == "" {
		all = os.Getenv("all_proxy")
	}
	if env.HTTPProxy == "" {
		env.HTTPProxy = all
	}
	if env.HTTPSProxy == "" {
		env.HTTPSProxy = all
	}
	if env.HTTPProxy != "" || env.HTTPSProxy != "" {
		return env.ProxyFunc()(r.URL)
	}
	if env.NoProxy == "" {
		return sysproxy.Proxy(r)
	}
	cfg := sysproxy.SystemConfig()
	cfg.NoProxy = strings.Trim(cfg.NoProxy+","+env.NoProxy, ",")
	return cfg.ProxyFunc()(r.URL)
}
func loopback(host string) bool {
	return strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()
}
func (n *Network) Context(ctx context.Context) context.Context {
	if n == nil {
		n = systemNetwork
	}
	return context.WithValue(ctx, networkKey{}, n)
}
func networkFor(ctx context.Context) *Network {
	if n, ok := ctx.Value(networkKey{}).(*Network); ok {
		return n
	}
	return systemNetwork
}
func (n *Network) RoundTrip(r *http.Request) (*http.Response, error) { return n.transport.RoundTrip(r) }
func (n *Network) CloseIdleConnections() {
	if n != nil {
		n.transport.CloseIdleConnections()
	}
}

// The same GitHub client also serves requests made before an account exists,
// including downloads of Git, LFS and GCM. Take the policy from that job.
type jobTransport struct{}

func (jobTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return networkFor(r.Context()).RoundTrip(r)
}

const localBypass = "localhost,127.0.0.1,127.0.0.0/8,::1"

func (n *Network) processEnv(env []string, target string, gcm bool) []string {
	var endpoints, bypasses []string
	filtered := make([]string, 0, len(env)+3)
	for _, entry := range env {
		k, v, _ := strings.Cut(entry, "=")
		switch strings.ToLower(k) {
		case "http_proxy", "https_proxy", "all_proxy":
			if v != "" {
				endpoints = append(endpoints, v)
			}
		case "no_proxy":
			if v != "" {
				bypasses = append(bypasses, v)
			}
		default:
			filtered = append(filtered, entry)
		}
	}
	var httpAddr, httpsAddr string
	switch n.mode {
	case ProxySystem:
		if len(endpoints) > 0 {
			return env
		}
		cfg := sysproxy.SystemConfig()
		if cfg.Empty() {
			return env
		}
		if cfg.NoProxy != "" {
			bypasses = append(bypasses, cfg.NoProxy)
		}
		cfg.NoProxy = strings.Join(bypasses, ",")
		// libcurl and GCM recognize a standalone wildcard. Appending hosts
		// to it would turn a request for universal bypass into a proxy route.
		for part := range strings.SplitSeq(cfg.NoProxy, ",") {
			if strings.TrimSpace(part) == "*" {
				return env
			}
		}
		// A bypassed primary destination needs no synthesized environment;
		// explicit native Git settings can still govern that repository.
		if u, err := url.Parse(target); err == nil && (u.Scheme == "https" || u.Scheme == "http") {
			if px, err := cfg.ProxyFunc()(u); err == nil && px == nil {
				return env
			}
		}
		httpAddr, httpsAddr = cfg.HTTPProxy, cfg.HTTPSProxy
		// Go and .NET send the destination name through SOCKS5. libcurl
		// uses the socks5h spelling for that same DNS behavior.
		if !gcm {
			httpAddr = proxyScheme(httpAddr, "socks5://", "socks5h://")
			httpsAddr = proxyScheme(httpsAddr, "socks5://", "socks5h://")
		} else {
			httpAddr = proxyScheme(httpAddr, "socks5h://", "socks5://")
			httpsAddr = proxyScheme(httpsAddr, "socks5h://", "socks5://")
		}
	case ProxyDirect:
		// GCM otherwise falls back to the .NET platform handler, which may
		// pick up Windows settings again. Give it the actual configured
		// proxy with an explicit bypass for all its GitHub OAuth endpoints.
		if gcm {
			cfg := sysproxy.SystemConfig()
			endpoint := cfg.HTTPSProxy
			if endpoint == "" && len(endpoints) > 0 {
				endpoint = endpoints[0]
			}
			if endpoint != "" {
				return append(filtered, "https_proxy="+endpoint, "no_proxy=github.com,"+localBypass)
			}
		}
		return append(filtered, "no_proxy=*")
	default:
		u := *n.endpoint
		if gcm && u.Scheme == "socks5h" {
			u.Scheme = "socks5"
		}
		httpAddr, httpsAddr = u.String(), u.String()
		bypasses = nil
	}
	if httpAddr != "" {
		filtered = append(filtered, "http_proxy="+httpAddr)
	}
	if httpsAddr != "" {
		filtered = append(filtered, "https_proxy="+httpsAddr)
	}
	return append(filtered, "no_proxy="+strings.Join(append(bypasses, localBypass), ","))
}

func proxyScheme(address, from, to string) string {
	if tail, ok := strings.CutPrefix(address, from); ok {
		return to + tail
	}
	return address
}

func bindNetwork(ctx context.Context, b Binding) context.Context {
	return context.WithValue(ctx, bindingKey{}, b)
}

// Explicit choices also override native http.<url>.proxy and remote.<name>.proxy.
// These options exist only for the command and its Git/LFS descendants.
func (n *Network) gitOptions(b Binding) []string {
	if n.mode == ProxySystem {
		return nil
	}
	value := ""
	if n.endpoint != nil {
		value = n.endpoint.String()
	}
	args := []string{"-c", "http.proxy=" + value}
	if u, err := url.Parse(b.URL); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
		if loopback(u.Hostname()) {
			value = ""
		}
		args = append(args, "-c", "http."+b.URL+".proxy="+value)
		if b.Remote != "" {
			args = append(args, "-c", "remote."+b.Remote+".proxy="+value)
		}
	}
	return args
}
