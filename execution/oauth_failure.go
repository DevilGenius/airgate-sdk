package execution

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
)

// Token endpoint responses are not generation responses. Never attach the
// response body, headers or credentials. Retain only the OAuth error fields.
type oauthProblem struct {
	Status  int    `json:"status"`
	Type    string `json:"type,omitempty"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

type oauthRefreshError struct {
	cause   error
	problem oauthProblem
}

func (e *oauthRefreshError) Error() string { return e.cause.Error() }
func (e *oauthRefreshError) Unwrap() error { return e.cause }

// OAuthRefreshError preserves existing refresh and cooldown classification
// while allowing Execute to extract a structured diagnostic via errors.As.
func OAuthRefreshError(status int, body []byte, cause error) error {
	if cause == nil || status < 400 || status > 599 || len(body) > MaxUpstreamErrorBytes {
		return cause
	}
	var response struct {
		Error       jsontext.Value `json:"error"`
		Description string         `json:"error_description"`
		Message     string         `json:"message"`
		Code        string         `json:"code"`
	}
	if json.Unmarshal(body, &response) != nil {
		return cause
	}
	p := oauthProblem{Status: status, Code: response.Code, Message: response.Message}
	switch response.Error.Kind() {
	case '"':
		_ = json.Unmarshal(response.Error, &p.Code)
	case '{':
		var nested oauthProblem
		if json.Unmarshal(response.Error, &nested) == nil {
			p.Type, p.Code, p.Message = nested.Type, nested.Code, nested.Message
		}
	}
	if response.Description != "" {
		p.Message = response.Description
	}
	return &oauthRefreshError{cause: cause, problem: p}
}

// OAuthFailure is a pre-send authentication failure. Keep the token server's
// status inside the diagnostic, not the generation's HTTP status or verdict.
func OAuthFailure(summary string, err error) Result {
	r := Result{Status: Failed, Evidence: NotSent, Failure: &Failure{Class: Authentication, Phase: PhaseSession, Message: summary}}
	var refresh *oauthRefreshError
	if errors.As(err, &refresh) {
		if body, marshalErr := json.Marshal(refresh.problem); marshalErr == nil {
			return r.WithUpstreamError(body)
		}
	}
	return r
}
