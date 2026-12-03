package agent

import (
	"net/http"
	"testing"
)

func TestOpenCodeHeadersNeverReachOtherHosts(t *testing.T) {
	for _, address := range []string{"https://opencode.ai/v1/chat/completions", "https://opencode.ai.evil.test/v1/chat/completions", "https://example.com/v1/responses"} {
		req, _ := http.NewRequest(http.MethodPost, address, nil)
		applyOpenCodeHeaders(req, "ses_stable")
		if got := req.Header.Get("x-opencode-session"); (got == "ses_stable") != (req.URL.Hostname() == "opencode.ai") {
			t.Fatal(address, got)
		}
	}
}
