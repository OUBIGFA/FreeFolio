package agent

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/sysproxy"
)

var errPublicWeb = errors.New("web_fetch requires a public HTTP or HTTPS address without credentials")

func publicWebIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && ip.Zone() == "" && !sharedAddressSpace.Contains(ip) && !reservedIPv4.Contains(ip) && !thisNetwork.Contains(ip)
}

var sharedAddressSpace = netip.MustParsePrefix("100.64.0.0/10")
var reservedIPv4 = netip.MustParsePrefix("240.0.0.0/4")
var thisNetwork = netip.MustParsePrefix("0.0.0.0/8")

func checkWebURL(u *url.URL) error {
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if u.User != nil || (u.Scheme != "https" && u.Scheme != "http") || host == "" {
		return errPublicWeb
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if !publicWebIP(ip) {
			return errPublicWeb
		}
	} else if !strings.Contains(host, ".") || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".home.arpa") {
		return errPublicWeb
	}
	return nil
}

// The direct transport checks the actual socket destination after DNS resolution.
// A configured system proxy is trusted to resolve public hostnames on its side.
type webTransport struct{ direct, proxied *http.Transport }

func newWebClient() *http.Client {
	direct := http.DefaultTransport.(*http.Transport).Clone()
	direct.Proxy = nil
	dialer := &net.Dialer{Timeout: 12 * time.Second, KeepAlive: 30 * time.Second, ControlContext: func(_ context.Context, _, address string, _ syscall.RawConn) error {
		dest, err := netip.ParseAddrPort(address)
		if err != nil || !publicWebIP(dest.Addr()) {
			return errPublicWeb
		}
		return nil
	}}
	direct.DialContext = dialer.DialContext
	proxied := http.DefaultTransport.(*http.Transport).Clone()
	proxied.Proxy = sysproxy.Proxy
	return &http.Client{Transport: webTransport{direct, proxied}, Timeout: 35 * time.Second}
}

func publicWebHost(ctx context.Context, host string) error {
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return err
	}
	if len(ips) == 0 {
		return errPublicWeb
	}
	for _, ip := range ips {
		if !publicWebIP(ip) {
			return errPublicWeb
		}
	}
	return nil
}

func (t webTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// RoundTrip also sees every redirect, before any request is issued to it.
	if err := checkWebURL(req.URL); err != nil {
		return nil, err
	}
	proxy, err := sysproxy.Proxy(req)
	if err != nil {
		return nil, err
	}
	if proxy == nil {
		return t.direct.RoundTrip(req)
	}
	if err := publicWebHost(req.Context(), req.URL.Hostname()); err != nil {
		return nil, err
	}
	return t.proxied.RoundTrip(req)
}
