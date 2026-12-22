package agent

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

type failingReader struct {
	data string
	sent bool
	err  error
}

func (r *failingReader) Read(p []byte) (int, error) {
	if !r.sent && len(r.data) > 0 {
		r.sent = true
		n := copy(p, r.data)
		return n, nil
	}
	return 0, r.err
}

func TestNativeSSETailCutCanRetryWithoutHidingMalformedEvents(t *testing.T) {
	consume := func(map[string]any) error { return nil }
	if err := readSSE(strings.NewReader("data: {\"type\":\"response."), consume); !errors.Is(err, ErrStreamCut) {
		t.Fatalf("tail cut = %v", err)
	}
	if err := readSSE(strings.NewReader("data: not-json\n\ndata: {}\n\n"), consume); err == nil || errors.Is(err, ErrStreamCut) {
		t.Fatalf("malformed complete event = %v", err)
	}
	h2Err := errors.New("http2: stream error: INTERNAL_ERROR")
	if err := readSSE(&failingReader{data: "data: {\"type\":\"response.output_text.delta\"}\n\n", err: h2Err}, consume); !errors.Is(err, ErrStreamCut) || !Retryable(err) {
		t.Fatalf("SSE reader error must wrap ErrStreamCut and be retryable, got %v", err)
	}
	if err := readJSONLines(&failingReader{data: "{}\n", err: io.ErrUnexpectedEOF}, consume); !errors.Is(err, ErrStreamCut) || !Retryable(err) {
		t.Fatalf("JSONL reader error must wrap ErrStreamCut and be retryable, got %v", err)
	}
}

type funcProvider func(Request, func(Delta)) (Response, error)

func (f funcProvider) Complete(_ context.Context, req Request, onDelta func(Delta)) (Response, error) {
	return f(req, onDelta)
}

func TestAgentRetriesStreamCutAfterReasoningOnlyAndContinuesPartialText(t *testing.T) {
	t.Run("retry-after-reasoning-only", func(t *testing.T) {
		attempts := 0
		ag := &Agent{
			Provider: funcProvider(func(req Request, onDelta func(Delta)) (Response, error) {
				attempts++
				if attempts == 1 {
					onDelta(Delta{Reasoning: "thinking..."})
					return Response{}, ErrStreamCut
				}
				onDelta(Delta{Text: "done"})
				return Response{Message: Message{Role: Assistant, Text: "done"}, FinishReason: "stop"}, nil
			}),
			Retries: 2,
			Wait:    func(context.Context, int) error { return nil },
		}
		res, err := ag.RunSession(context.Background(), []Message{{Role: User, Text: "build"}}, nil)
		if err != nil || res.FinalText() != "done" || attempts != 2 {
			t.Fatalf("got text=%q err=%v attempts=%d", res.FinalText(), err, attempts)
		}
	})

	t.Run("continue-after-partial-text", func(t *testing.T) {
		attempts := 0
		ag := &Agent{
			Provider: funcProvider(func(req Request, onDelta func(Delta)) (Response, error) {
				attempts++
				if attempts == 1 {
					onDelta(Delta{Text: "part1 = box(10, 10, 10)\n"})
					return Response{Message: Message{Role: Assistant, Text: "part1 = box(10, 10, 10)\n"}}, ErrStreamCut
				}
				onDelta(Delta{Text: "part2 = cyl(2, 5)"})
				return Response{Message: Message{Role: Assistant, Text: "part2 = cyl(2, 5)"}, FinishReason: "stop"}, nil
			}),
			Retries:          1,
			MaxContinuations: 2,
			Wait:             func(context.Context, int) error { return nil },
		}
		res, err := ag.RunSession(context.Background(), []Message{{Role: User, Text: "build"}}, nil)
		want := "part1 = box(10, 10, 10)\npart2 = cyl(2, 5)"
		if err != nil || res.FinalText() != want || attempts != 2 {
			t.Fatalf("got text=%q want=%q err=%v attempts=%d", res.FinalText(), want, err, attempts)
		}
	})
}
