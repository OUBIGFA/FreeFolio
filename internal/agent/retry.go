package agent

import (
	"errors"
	"math"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Retry-After parsing and jittered exponential backoff adapted from OpenCode's
// model-retry policy (anomalyco/opencode, MIT, packages/core/src/model-retry.ts).

const (
	retryBaseDelay  = 2 * time.Second
	retryMaxGap     = 10 * time.Second
	maxRetryAfter   = 15 * time.Minute
	retryJitterSpan = 0.2 // ±20% jitter
)

// ParseRetryAfter extracts a bounded retry delay from Retry-After-Ms or
// Retry-After (seconds or HTTP-date) response headers.
func ParseRetryAfter(h http.Header, now time.Time) time.Duration {
	if h == nil {
		return 0
	}
	if ms := strings.TrimSpace(h.Get("retry-after-ms")); ms != "" {
		if v, err := strconv.ParseFloat(ms, 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) && v > 0 {
			return clampRetryAfter(time.Duration(math.Ceil(v)) * time.Millisecond)
		}
	}
	raw := strings.TrimSpace(h.Get("Retry-After"))
	if raw == "" {
		return 0
	}
	if secs, err := strconv.ParseFloat(raw, 64); err == nil && !math.IsNaN(secs) && !math.IsInf(secs, 0) {
		if secs <= 0 {
			return 0
		}
		return clampRetryAfter(time.Duration(math.Ceil(secs * float64(time.Second))))
	}
	if ts, err := http.ParseTime(raw); err == nil {
		if now.IsZero() {
			now = time.Now()
		}
		d := ts.Sub(now)
		if d <= 0 {
			return 0
		}
		return clampRetryAfter(d)
	}
	return 0
}

func clampRetryAfter(d time.Duration) time.Duration {
	if d <= 0 {
		return 0
	}
	if d > maxRetryAfter {
		return maxRetryAfter
	}
	return d
}

// RetryDelay computes the wait duration for retry attempt (0-based):
// exponential backoff from 2s capped at 10s with ±20% jitter, floored by any
// server-requested Retry-After duration on an APIError.
func RetryDelay(attempt int, err error) time.Duration {
	return retryDelayWithFactor(attempt, err, 1-retryJitterSpan+rand.Float64()*(2*retryJitterSpan))
}

func retryDelayWithFactor(attempt int, err error, jitter float64) time.Duration {
	if attempt < 0 {
		attempt = 0
	}
	shift := min(attempt, 10)
	base := min(retryBaseDelay<<shift, retryMaxGap)
	delay := time.Duration(math.Ceil(float64(base) * jitter))
	if delay <= 0 {
		delay = time.Second
	}
	var api *APIError
	if errors.As(err, &api) && api.RetryAfter > 0 {
		ra := clampRetryAfter(api.RetryAfter)
		if ra > delay {
			delay = ra
		}
	}
	return delay
}
