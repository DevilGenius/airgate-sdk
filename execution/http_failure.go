package execution

import (
	"bytes"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// HTTPTransportFailure is for a single HTTP attempt with redirects disabled.
// Only a typed dial failure establishes that no request was sent. Preserve
// the execution error for ambiguous sends, including timeouts and resets.
func HTTPTransportFailure(err error, summary string) (Result, error) {
	f := &Failure{Class: Transient, Phase: PhaseSend, Message: summary}
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" {
		f.Phase = PhaseConnect
		return Result{Status: Failed, Evidence: NotSent, Failure: f}, nil
	}
	return Result{Status: Failed, Evidence: PossiblyExecuted, Failure: f}, err
}

// HTTPFailure describes a non-success response to a generation request. It
// never retains headers or body. Providers refine service-specific signals
// and must override the evidence when only a handshake was attempted.
func HTTPFailure(status int, headers http.Header) Result {
	f := &Failure{HTTPStatus: status, Phase: PhaseResponse, Class: InvalidRequest, Message: "upstream HTTP " + strconv.Itoa(status)}
	evidence := Rejected
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		f.Class = Authentication
	case status == http.StatusTooManyRequests:
		f.Class = RateLimited
		f.RetryAfter = retryAfter(headers.Get("Retry-After"))
	case status >= 500:
		f.Class, evidence = Transient, PossiblyExecuted
	case status < 400:
		// Redirects and unexpected success statuses are not proof of rejection.
		evidence = PossiblyExecuted
	}
	return Result{Status: Failed, Evidence: evidence, Failure: f}
}

// ReadHTTPFailure reads the response once. The caller still owns Close.
// Missing, oversized or broken diagnostics must not change execution evidence.
func ReadHTTPFailure(response *http.Response) Result {
	result := HTTPFailure(response.StatusCode, response.Header)
	if response.Body == nil {
		return result
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, MaxUpstreamErrorBytes+1))
	if err == nil && len(body) > 0 && len(body) <= MaxUpstreamErrorBytes {
		result.Failure.upstream = &upstreamError{body: body}
	}
	return result
}

const MaxUpstreamErrorBytes = 64 << 10

type upstreamError struct{ body []byte }

// WithUpstreamError attaches an HTTP error body or a terminal event without
// authorizing replay. An unclassified stream failure preserves prior usage and
// timing but is never proof that the generation was rejected before execution.
func (r Result) WithUpstreamError(body []byte) Result {
	if r.Failure == nil {
		r.Status, r.Evidence, r.Continuation = Failed, PossiblyExecuted, nil
		r.Failure = &Failure{Class: Transient, Message: "upstream generation failed"}
	} else {
		failure := *r.Failure
		failure.upstream = nil
		r.Failure = &failure
	}
	if len(body) > 0 && len(body) <= MaxUpstreamErrorBytes {
		r.Failure.upstream = &upstreamError{body: bytes.Clone(body)}
	}
	return r
}

// UpstreamErrorBody returns read-only internal data. Do not log, persist or
// forward it to end users. It is not evidence for retry or billing decisions.
func (r Result) UpstreamErrorBody() []byte {
	if r.Failure == nil || r.Failure.upstream == nil {
		return nil
	}
	return r.Failure.upstream.body
}

func retryAfter(value string) time.Duration {
	value = strings.TrimSpace(value)
	if seconds, err := strconv.ParseUint(value, 10, 63); err == nil && seconds <= uint64((1<<63-1)/time.Second) {
		return time.Duration(seconds) * time.Second
	}
	if until, err := http.ParseTime(value); err == nil {
		return max(0, time.Until(until))
	}
	return 0
}
