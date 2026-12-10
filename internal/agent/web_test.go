package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type webResponse func(http.ResponseWriter, *http.Request)

func (f webResponse) RoundTrip(r *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	f(w, r)
	resp := w.Result()
	resp.Request = r
	return resp, nil
}

func TestWebReadArticlesLinksPostMediaAndContinuation(t *testing.T) {
	articleHits := 0
	client := &http.Client{Transport: webResponse(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Errorf("unexpected authenticated or non-read request")
		}
		switch r.URL.Host + r.URL.Path {
		case "news.example/start":
			http.Redirect(w, r, "https://news.example/posts/full", 302)
		case "news.example/posts/full":
			articleHits++
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprintf(w, "<html><head><title>Report</title></head><body><nav>SKIP-NAV</nav><article><h1>Report</h1><p>%s</p><p>Last sentence. <a href='related'>Follow up</a></p></article></body></html>", strings.Repeat("中文报告。", 1400))
		case "api.fxtwitter.com/2/status/10":
			fmt.Fprint(w, `{"code":200,"status":{"id":"10","author":{"name":"Alice","screen_name":"alice"},"text":"Introduction","article":{"title":"Field report","content":{"blocks":[{"text":"First section"},{"text":"Final section"}]}},"media":{"all":[{"type":"video","url":"https://media.example/a.mp4"}]}}}`)
		case "api.fxtwitter.com/2/status/11":
			w.WriteHeader(http.StatusNotFound)
		case "r.jina.ai/https://93.184.216.34/app":
			fmt.Fprint(w, `{"code":200,"data":{"httpStatus":200,"title":"Rendered","content":"Text after JavaScript"}}`)
		case "r.jina.ai/https://93.184.216.34/private":
			fmt.Fprint(w, `{"code":200,"data":{"httpStatus":403,"content":"Access denied"}}`)
		case "r.jina.ai/https://93.184.216.34/share":
			fmt.Fprint(w, `{"code":200,"data":{"httpStatus":200,"finalUrl":"https://x.com/i/jf/onboarding/web?mode=login","content":"Sign in"}}`)
		default:
			t.Errorf("unexpected destination %s", r.URL)
			w.WriteHeader(404)
		}
	})}
	tool := webTool(client)
	read := func(args string) (string, error) { return tool.Run(context.Background(), json.RawMessage(args)) }
	first, err := read(`{"url":"https://news.example/start"}`)
	if err != nil || !strings.Contains(first, "https://news.example/posts/full") || !strings.Contains(first, "中文报告") || !strings.Contains(first, "offset 6000") || strings.Contains(first, "SKIP-NAV") {
		t.Fatalf("first page: %v, length %d", err, len(first))
	}
	second, err := read(`{"url":"https://news.example/start","offset":6000}`)
	if err != nil || !strings.Contains(second, "Last sentence") || !strings.Contains(second, "https://news.example/posts/related") || articleHits != 1 {
		t.Fatalf("article continuation: %v, hits %d", err, articleHits)
	}
	post, err := read(`{"url":"https://x.com/i/web/status/10/video/1"}`)
	for _, want := range []string{"https://x.com/i/web/status/10/video/1", "@alice", "Field report", "First section\n\nFinal section", "https://media.example/a.mp4"} {
		if err != nil || !strings.Contains(post, want) {
			t.Fatalf("post lacks %s: %s %v", want, post, err)
		}
	}
	if _, err = read(`{"url":"https://twitter.com/a/status/11"}`); err == nil {
		t.Fatal("deleted post reported success")
	}
	if rendered, err := read(`{"url":"https://93.184.216.34/app","rendered":true}`); err != nil || !strings.Contains(rendered, "Text after JavaScript") {
		t.Fatal(rendered, err)
	}
	if _, err := read(`{"url":"https://93.184.216.34/private","rendered":true}`); err == nil {
		t.Fatal("origin denial reported as readable")
	}
	if _, err := read(`{"url":"https://93.184.216.34/share","rendered":true}`); err != errXLogin {
		t.Fatalf("login page returned as an article: %v", err)
	}
}

func TestWebReaderRejectsPrivateDestinations(t *testing.T) {
	for _, raw := range []string{"file:///note.md", "http://127.0.0.1:8080/", "http://[::ffff:127.0.0.1]/", "http://169.254.169.254/", "http://100.64.1.2/", "https://secret@example.com/", "http://printer.local/"} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := (webTransport{}).RoundTrip(&http.Request{URL: u}); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}
