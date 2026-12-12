package execution

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

// HTTPFailure describes a non-success response to a generation request. It
// never retains headers or body. Providers refine service-specific signals
// and must override the evidence when only a handshake was attempted.
func HTTPFailure(status int, headers http.Header) Result {
	f := &Failure{HTTPStatus: status, Class: InvalidRequest, Message: "upstream HTTP " + strconv.Itoa(status)}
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
