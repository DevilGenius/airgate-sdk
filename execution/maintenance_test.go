package execution

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"
)

func TestPrivateMaintenanceFailure(t *testing.T) {
	limited := MaintenanceHTTP(429, http.Header{"Retry-After": {"15"}}, []byte("limit"))
	_, _, payload, err := limited.Response(500)
	var response struct {
		Failure *MaintenanceFailure `json:"failure"`
	}
	if err != nil || json.Unmarshal(payload, &response) != nil || response.Failure == nil {
		t.Fatal(err)
	}
	f := response.Failure
	if f.Failure.Class != RateLimited || f.Failure.HTTPStatus != 429 || f.Failure.RetryAfter != 15*time.Second || string(f.Diagnostic) != "limit" {
		t.Fatal(f)
	}
	if len(MaintenanceHTTP(500, nil, make([]byte, MaxUpstreamErrorBytes+1)).Diagnostic) != 0 {
		t.Fatal("oversized diagnostic")
	}
	if MaintenanceFromError(fmt.Errorf("wrapped: %w", context.DeadlineExceeded)).Reason != MaintenanceTimeout {
		t.Fatal("lost timeout")
	}
	oauth := OAuthRefreshError(401, []byte(`{"error":"invalid_grant","access_token":"private"}`), errors.New("private"))
	failure := MaintenanceFromError(oauth)
	if failure.Failure.HTTPStatus != 401 || bytes.Contains(failure.Diagnostic, []byte("private")) || !bytes.Contains(failure.Diagnostic, []byte("invalid_grant")) {
		t.Fatal("unsafe OAuth diagnostic")
	}
}
