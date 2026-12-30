package agent

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestSpendLimitDoesNotRetry(t *testing.T) {
	for _, code := range []string{"contract_spend_limit_reached", "enforced_spend_limit_reached", "rate_limit_exceeded"} {
		body := `{"error":{"message":"limit","details":{"error_code":"` + code + `"}}}`
		err := apiError(&http.Response{StatusCode: 429, Body: io.NopCloser(strings.NewReader(body))})
		if Retryable(err) != (code == "rate_limit_exceeded") {
			t.Fatalf("%s: %v", code, err)
		}
	}
}

func TestPrivateServiceAndSameOriginRedirect(t *testing.T) {
	for _, base := range []string{"http://192.168.1.10:11434", "http://10.0.0.5:8000/v1", "http://[fd00::1]/v1"} {
		if err := (Settings{BaseURL: base, Model: "local"}).Check(); err != nil {
			t.Fatal(base, err)
		}
	}
	for _, base := range []string{"http://example.org", "http://192.168.1.10.example.org", "http://169.254.169.254"} {
		if (Settings{BaseURL: base, Model: "test"}).CheckService() != ErrBadAddress {
			t.Fatal(base)
		}
	}
	start, _ := http.NewRequest(http.MethodPost, "https://example.org/v1", nil)
	client := sessionHTTPClient(http.DefaultClient)
	for _, target := range []string{"https://other.example.org/v1", "http://example.org/v1", "https://example.org:8443/x", "https://example.org/new"} {
		next, _ := http.NewRequest(http.MethodGet, target, nil)
		err := client.CheckRedirect(next, []*http.Request{start})
		if (err == nil) != (target == "https://example.org/new") {
			t.Fatal(target, err)
		}
	}
	for _, reason := range []string{"context_window_exceeded", "model_context_window_exceeded", "context_length_exceeded"} {
		if !IsContextOverflow(completionError(reason)) {
			t.Fatal(reason)
		}
	}
	if IsContextOverflow(completionError("length")) {
		t.Fatal("output length is not input overflow")
	}
}
