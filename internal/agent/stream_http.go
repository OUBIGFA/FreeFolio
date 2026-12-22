package agent

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"time"
)

// Streaming transport and idle-timeout defaults follow mature Go AI SDK practice
// (openai-go's 10-minute ResponseHeaderTimeout with no wall-clock http.Client.Timeout,
// paired with an inter-chunk read watchdog so active multi-minute reasoning or 3D
// modeling streams are never severed while genuinely silent streams still fail fast).
const (
	streamDialTimeout   = 30 * time.Second
	streamDialKeepAlive = 30 * time.Second
	streamH2ReadIdle    = 30 * time.Second
	streamH2PingTimeout = 15 * time.Second
	streamTLSHandshake  = 15 * time.Second
	streamIdleLimit     = 10 * time.Minute
	geminiIdleLimit     = streamIdleLimit
)

var (
	// ErrStreamIdle reports that an AI stream sent neither response headers nor
	// any stream bytes for streamIdleLimit.
	ErrStreamIdle = errors.New("the model sent no response or stream update for 10 minutes")
	// ErrGeminiIdle aliases ErrStreamIdle so callers do not special-case protocols.
	ErrGeminiIdle = ErrStreamIdle
)

var defaultStreamClient = &http.Client{
	Transport: newStreamTransport(),
}

func newStreamTransport() http.RoundTripper {
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return http.DefaultTransport
	}
	tr := base.Clone()
	dialer := &net.Dialer{Timeout: streamDialTimeout, KeepAlive: streamDialKeepAlive}
	tr.DialContext = dialer.DialContext
	tr.TLSHandshakeTimeout = streamTLSHandshake
	tr.ResponseHeaderTimeout = streamIdleLimit
	tr.HTTP2 = &http.HTTP2Config{
		SendPingTimeout: streamH2ReadIdle,
		PingTimeout:     streamH2PingTimeout,
	}
	return tr
}

// streamingHTTPClient returns a cloned client safe for long-lived streams: it
// preserves custom transports and redirect rules while ensuring no wall-clock
// http.Client.Timeout can abort an actively streaming response body.
func streamingHTTPClient(client *http.Client) *http.Client {
	base := client
	if base == nil {
		base = defaultStreamClient
	}
	cloned := sessionHTTPClient(base)
	cloned.Timeout = 0
	return cloned
}

type idleResetReader struct {
	reader io.Reader
	timer  *time.Timer
	limit  time.Duration
}

func (r idleResetReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	if n > 0 && r.timer != nil {
		r.timer.Reset(r.limit)
	}
	return n, err
}

// doStreamRequest executes any streaming AI request with a unified idle watchdog
// and zero wall-clock Client.Timeout so every current and future protocol shares
// the same lifecycle guarantees without per-protocol branches.
func doStreamRequest(
	ctx context.Context,
	client *http.Client,
	req *http.Request,
	read func(ctx context.Context, res *http.Response, body io.Reader) error,
) error {
	streamCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	idle := time.AfterFunc(streamIdleLimit, func() { cancel(ErrStreamIdle) })
	defer idle.Stop()

	res, err := streamingHTTPClient(client).Do(req.WithContext(streamCtx))
	if err != nil {
		if context.Cause(streamCtx) == ErrStreamIdle {
			return ErrStreamIdle
		}
		return err
	}
	defer res.Body.Close()
	idle.Reset(streamIdleLimit)

	body := idleResetReader{reader: res.Body, timer: idle, limit: streamIdleLimit}
	err = read(streamCtx, res, body)
	if context.Cause(streamCtx) == ErrStreamIdle {
		return ErrStreamIdle
	}
	return err
}
