package sdk

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

// Hold stdout indefinitely, rather than relying on timing a particular disk.
type stalledLogOutput struct {
	started chan struct{}
	resume  chan struct{}
	writes  int
	buf     bytes.Buffer
}

func (w *stalledLogOutput) Write(p []byte) (int, error) {
	w.writes++
	if w.writes == 1 {
		close(w.started)
		<-w.resume
	}
	return w.buf.Write(p)
}

func TestAsyncLoggerDoesNotWaitForOutput(t *testing.T) {
	for _, format := range []string{"text", "json"} {
		t.Run(format, func(t *testing.T) {
			out := &stalledLogOutput{started: make(chan struct{}), resume: make(chan struct{})}
			resume := sync.OnceFunc(func() { close(out.resume) })
			old := slog.Default()
			formatMu.Lock()
			previous, oldFormat := stdoutQueue, currentFormat
			q := &logQueue{out: out}
			stdoutQueue = q
			formatMu.Unlock()
			defer func() {
				resume()
				FlushLogs()
				slog.SetDefault(old)
				formatMu.Lock()
				stdoutQueue, currentFormat = previous, oldFormat
				formatMu.Unlock()
			}()

			InitAsyncLogger("core", "debug", format)
			logger := slog.Default().With("request_id", "test-id")
			done := make(chan struct{})
			go func() {
				logger.Debug("api_key_cache_miss")
				<-out.started
				value := map[string]string{"state": "before"}
				logger.WithGroup("routing").Info("selected", "value", value)
				value["state"] = "after"
				logger.Error("native_execution_failed")
				close(done)
			}()
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Fatal("request logging waited for the blocked writer")
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if err := q.flush(ctx); !errors.Is(err, context.Canceled) {
				t.Fatalf("flush while stalled: %v", err)
			}
			resume()
			FlushLogs()
			if out.writes != 2 {
				t.Fatalf("expected two batches, got %d", out.writes)
			}
			lines := strings.Split(strings.TrimSpace(out.buf.String()), "\n")
			if len(lines) != 3 || !strings.Contains(lines[1], "before") || strings.Contains(lines[1], "after") {
				t.Fatalf("invalid snapshot: %q", lines)
			}
			for i, msg := range []string{"api_key_cache_miss", "selected", "native_execution_failed"} {
				if !strings.Contains(lines[i], msg) || !strings.Contains(lines[i], "test-id") || !strings.Contains(lines[i], "core") {
					t.Fatalf("missing message or attributes: %q", lines[i])
				}
				if format == "json" {
					var fields map[string]any
					if err := json.Unmarshal([]byte(lines[i]), &fields); err != nil || fields["msg"] != msg {
						t.Fatalf("invalid JSON: %q", lines[i])
					}
				}
			}
		})
	}
}

func TestAsyncLogQueueReservesSpaceAndBoundsBytes(t *testing.T) {
	out := &stalledLogOutput{started: make(chan struct{}), resume: make(chan struct{})}
	q := &logQueue{out: out}
	regular, urgent := logSink{queue: q}, logSink{queue: q, urgent: true}
	_, _ = regular.Write([]byte("first\n"))
	<-out.started
	_, _ = regular.Write(bytes.Repeat([]byte{'a'}, logBatchLimit*3/4))
	_, _ = regular.Write([]byte("drop-me\n"))
	_, _ = urgent.Write([]byte("keep-error\n"))
	_, _ = urgent.Write(bytes.Repeat([]byte{'b'}, logBatchLimit))
	q.mu.Lock()
	dropped, size := q.dropped, len(q.pending)
	q.mu.Unlock()
	close(out.resume)
	if err := q.flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	if size > logBatchLimit || dropped != 2 || !bytes.HasSuffix(out.buf.Bytes(), []byte("keep-error\n")) || bytes.Contains(out.buf.Bytes(), []byte("drop-me")) {
		t.Fatalf("queue size=%d dropped=%d; expected complete records and reserved error space", size, dropped)
	}
}

func TestConcurrentLogFlush(t *testing.T) {
	var out bytes.Buffer
	q := &logQueue{out: &out}
	sink := logSink{queue: q}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 100 {
				_, _ = sink.Write([]byte("record\n"))
				if err := q.flush(t.Context()); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	if got := out.String(); got != strings.Repeat("record\n", 800) {
		t.Fatalf("incomplete output: %d bytes", len(got))
	}
}
