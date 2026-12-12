package execution

import "time"

// Timing is local to one upstream attempt, independent of chargeable usage.
// Zero means unobserved. FirstEvent and FirstToken share a monotonic origin
// immediately before the HTTP request or WebSocket dial (including the dial).
type Timing struct {
	WSDialMs     int64 `json:"ws_dial_ms,omitempty"`
	FirstEventMs int64 `json:"first_event_ms,omitempty"`
	FirstTokenMs int64 `json:"first_token_ms,omitempty"`
}

// Dialed records a completed WebSocket upgrade only, never an HTTP round trip.
func (t *Timing) Dialed(start time.Time) {
	t.WSDialMs = max(1, time.Since(start).Milliseconds())
}

// Observe is called by the serial reader on a real upstream event, before
// downstream buffering or conversion. Ignore comments and transport heartbeats.
// Keep sub-millisecond observations distinguishable from absent measurements.
func (t *Timing) Observe(start time.Time, output bool) {
	if t.FirstEventMs != 0 && (!output || t.FirstTokenMs != 0) {
		return
	}
	ms := max(1, time.Since(start).Milliseconds())
	if t.FirstEventMs == 0 {
		t.FirstEventMs = ms
	}
	if output && t.FirstTokenMs == 0 {
		t.FirstTokenMs = ms
	}
}
