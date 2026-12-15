package execution

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net"
	"net/http"
)

// MaintenanceFailure is the private HandleRequest wire form of a failure.
// Only account maintenance RPCs use it. Never return it through an HTTP proxy,
// log it, or persist it. Generation results keep their separate evidence and
// replay contract. Model identifies the probe, not a model chosen by Core.
type MaintenanceFailure struct {
	Failure    Failure `json:"failure"`
	Model      string  `json:"model,omitempty"`
	Reason     string  `json:"reason,omitempty"`
	Diagnostic []byte  `json:"diagnostic,omitempty"`
}

const (
	MaintenanceTimeout         = "timeout"
	MaintenanceTransport       = "transport"
	MaintenanceInvalidResponse = "invalid_response"
	MaintenanceNoUsage         = "no_usage"
)

// Error is deliberately safe even when a caller wraps or logs this error.
func (m *MaintenanceFailure) Error() string {
	if m.Failure.HTTPStatus >= 400 {
		return fmt.Sprintf("upstream HTTP %d", m.Failure.HTTPStatus)
	}
	return "account maintenance failed"
}

func MaintenanceFromResult(r Result) *MaintenanceFailure {
	if r.Failure == nil {
		return nil
	}
	f := *r.Failure
	f.upstream = nil
	return &MaintenanceFailure{Failure: f, Diagnostic: r.UpstreamErrorBody()}
}

func MaintenanceHTTP(status int, headers http.Header, body []byte) *MaintenanceFailure {
	return MaintenanceFromResult(HTTPFailure(status, headers).WithUpstreamError(body))
}

func MaintenanceLocal(reason string) *MaintenanceFailure {
	return &MaintenanceFailure{Reason: reason, Failure: Failure{Class: Transient}}
}

// Do not forward arbitrary Go error strings: they may contain proxy credentials,
// request URLs or token responses. OAuthRefreshError already selects safe fields.
func MaintenanceFromError(err error) *MaintenanceFailure {
	if err == nil {
		return nil
	}
	var failure *MaintenanceFailure
	if errors.As(err, &failure) {
		return failure
	}
	var oauth *oauthRefreshError
	if errors.As(err, &oauth) {
		return MaintenanceHTTP(oauth.problem.Status, nil, OAuthFailure("", err).UpstreamErrorBody())
	}
	var netErr net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &netErr) && netErr.Timeout() {
		return MaintenanceLocal(MaintenanceTimeout)
	}
	return MaintenanceLocal(MaintenanceTransport)
}

// Response keeps the action's status distinct from the observed upstream status.
func (m *MaintenanceFailure) Response(status int) (int, http.Header, []byte, error) {
	body, err := json.Marshal(struct {
		Failure *MaintenanceFailure `json:"failure"`
	}{m})
	return status, nil, body, err
}
