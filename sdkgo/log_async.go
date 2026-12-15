package sdk

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"sync"
	"time"
)

// Bound bytes, not just the number of records. At most one batch is in flight
// and one is being filled. Reserve the last quarter for warnings and errors.
const logBatchLimit = 1 << 20

// Both formatters share a FIFO. Choose priority from the record, not by
// parsing its encoded text. Only encoded bytes cross the goroutine boundary:
// neither request contexts nor mutable slog.Any values are retained.
type priorityHandler struct {
	regular, urgent slog.Handler
}

func (h priorityHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.regular.Enabled(ctx, level) // Both handlers use the same level.
}

func (h priorityHandler) Handle(ctx context.Context, r slog.Record) error {
	if r.Level >= slog.LevelWarn {
		return h.urgent.Handle(ctx, r)
	}
	return h.regular.Handle(ctx, r)
}

func (h priorityHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return priorityHandler{h.regular.WithAttrs(slices.Clone(attrs)), h.urgent.WithAttrs(attrs)}
}

func (h priorityHandler) WithGroup(name string) slog.Handler {
	return priorityHandler{h.regular.WithGroup(name), h.urgent.WithGroup(name)}
}

type logSink struct {
	queue  *logQueue
	urgent bool
}

type logQueue struct {
	out io.Writer

	mu       sync.Mutex
	pending  []byte
	dropped  uint64
	draining bool
	waiter   chan struct{}
}

// Each handler writes one complete line. Never wait for the underlying writer,
// even if it is stalled and the reserved space is exhausted.
func (s logSink) Write(p []byte) (int, error) {
	limit := logBatchLimit
	if !s.urgent {
		limit -= logBatchLimit / 4
	}
	q := s.queue
	q.mu.Lock()
	if len(p) > limit-len(q.pending) {
		q.dropped++
	} else {
		q.pending = append(q.pending, p...)
	}
	if !q.draining {
		q.draining = true
		go q.drain()
	}
	q.mu.Unlock()
	return len(p), nil
}

// Swap buffers under the lock, then write outside it. A burst shares one
// worker; the worker exits when idle, including after logger replacement.
func (q *logQueue) drain() {
	var batch []byte
	for {
		q.mu.Lock()
		waiter, dropped := q.waiter, q.dropped
		q.waiter, q.dropped = nil, 0
		if len(q.pending) == 0 && dropped == 0 {
			q.draining = false
			if cap(batch) > cap(q.pending) {
				q.pending = batch[:0]
			}
			q.mu.Unlock()
			if waiter != nil {
				close(waiter)
			}
			return
		}
		batch, q.pending = q.pending, batch[:0]
		q.mu.Unlock()

		if len(batch) != 0 {
			if n, err := q.out.Write(batch); err != nil || n != len(batch) {
				fmt.Fprintf(os.Stderr, "airgate: log write failed (%d/%d bytes): %v\n", n, len(batch), err)
			}
		}
		if dropped > 0 {
			fmt.Fprintf(os.Stderr, "airgate: dropped %d log records (queue byte limit)\n", dropped)
		}
		if waiter != nil {
			close(waiter)
		}
	}
}

// flush waits for records accepted before the call, not for future producers.
func (q *logQueue) flush(ctx context.Context) error {
	q.mu.Lock()
	if !q.draining {
		q.mu.Unlock()
		return nil
	}
	if q.waiter == nil {
		q.waiter = make(chan struct{})
	}
	done := q.waiter
	q.mu.Unlock()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// FlushLogs waits up to two seconds for pending async output on shutdown.
// A stuck output pipe must not prevent the process from exiting.
func FlushLogs() {
	formatMu.RLock()
	q := stdoutQueue
	formatMu.RUnlock()
	if q != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = q.flush(ctx)
	}
}
