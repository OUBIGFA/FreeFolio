package agent

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"net/url"
	"strings"
)

func newSessionID() string {
	var data [16]byte
	_, _ = rand.Read(data[:])
	return "ses_" + hex.EncodeToString(data[:])
}
func openCodeSession(base, session string) string {
	u, err := url.Parse(base)
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host != "opencode.ai" && !strings.HasSuffix(host, ".opencode.ai") {
		return ""
	}
	if session == "" {
		return newSessionID()
	}
	return session
}

// Provider-specific headers are scoped to the destination, not all requests
// sharing a connection. The same conversation ID survives provider recreation.
func applyOpenCodeHeaders(req *http.Request, session string) {
	if session == "" || openCodeSession(req.URL.String(), session) == "" {
		return
	}
	req.Header.Set("x-opencode-session", session)
	req.Header.Set("User-Agent", "FreeFolio")
}

func sessionHTTPClient(client *http.Client) *http.Client {
	copy := *client
	previous := copy.CheckRedirect
	copy.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > 0 && (!strings.EqualFold(req.URL.Host, via[0].URL.Host) || req.URL.Scheme != via[0].URL.Scheme || req.URL.User != nil) {
			return http.ErrUseLastResponse
		}
		if openCodeSession(req.URL.String(), "check") == "" {
			req.Header.Del("x-opencode-session")
		}
		if previous != nil {
			return previous(req, via)
		}
		if len(via) >= 10 {
			return http.ErrUseLastResponse
		}
		return nil
	}
	return &copy
}
