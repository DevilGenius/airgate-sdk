package execution

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/DevilGenius/airgate-sdk/metering"
)

func TestOAuthFailureSeparatesRefreshFromGeneration(t *testing.T) {
	cause := errors.New("refresh failed")
	for _, body := range []string{
		`{"error":"invalid_grant","error_description":"expired","refresh_token":"secret"}`,
		`{"error":{"code":"invalid_grant","message":"expired"},"access_token":"secret"}`,
	} {
		err := OAuthRefreshError(401, []byte(body), cause)
		result := OAuthFailure("credentials unavailable", fmt.Errorf("cooldown: %w", err))
		if !errors.Is(err, cause) || result.Validate() != nil || result.Failure.HTTPStatus != 0 || result.Evidence != NotSent || result.Failure.Class != Authentication {
			t.Fatal(result.Failure, err)
		}
		if got := string(result.UpstreamErrorBody()); got != `{"status":401,"code":"invalid_grant","message":"expired"}` {
			t.Fatalf("unexpected token diagnostic: %s", got)
		}
	}
}

func TestHTTPFailureFacts(t *testing.T) {
	for code, class := range map[int]FailureClass{400: InvalidRequest, 401: Authentication, 403: Authentication, 429: RateLimited, 500: Transient, 502: Transient, 503: Transient, 504: Transient} {
		result := HTTPFailure(code, http.Header{"Retry-After": {"3"}})
		if result.Validate() != nil || result.Failure.Class != class || result.Failure.HTTPStatus != code || (result.Evidence == PossiblyExecuted) != (code >= 500) || (result.Failure.RetryAfter == 3*time.Second) != (code == 429) {
			t.Fatal(code, result, result.Failure)
		}
	}
	for _, value := range []string{"", "not a date", "-1", "999999999999999999", time.Now().Add(-time.Minute).UTC().Format(http.TimeFormat)} {
		if got := retryAfter(value); got != 0 {
			t.Fatal(value, got)
		}
	}
	if got := retryAfter(time.Now().Add(time.Minute).UTC().Format(http.TimeFormat)); got <= 0 || got > time.Minute {
		t.Fatal(got)
	}
}

func TestUpstreamErrorIsBoundedAndExcludedFromJournalJSON(t *testing.T) {
	body := []byte(`{"error":{"message":"sensitive detail"}}`)
	response := &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"7"}}, Body: io.NopCloser(bytes.NewReader(body))}
	result := ReadHTTPFailure(response)
	if result.Validate() != nil || result.Failure.RetryAfter != 7*time.Second || !bytes.Equal(result.UpstreamErrorBody(), body) {
		t.Fatal(result, result.Failure)
	}
	for _, value := range []any{result, result.Failure} {
		wire, err := json.Marshal(value)
		if err != nil || bytes.Contains(wire, []byte("sensitive")) || bytes.Contains(wire, []byte("upstream_error_body")) {
			t.Fatal(string(wire), err)
		}
	}
	tooLarge := make([]byte, MaxUpstreamErrorBytes+1)
	response.Body = io.NopCloser(bytes.NewReader(tooLarge))
	if got := ReadHTTPFailure(response); got.UpstreamErrorBody() != nil || got.Failure.Class != RateLimited {
		t.Fatal(got)
	}
	stream := Result{Status: Completed, Evidence: Executed, Usage: &metering.Measurement{Scheme: "test"}}
	failed := stream.WithUpstreamError(body)
	body[0] = '!'
	if failed.Validate() != nil || failed.UpstreamErrorBody()[0] != '{' || failed.Evidence != PossiblyExecuted || failed.Usage != stream.Usage || stream.Failure != nil {
		t.Fatal(failed)
	}
}

func TestBackoffValidation(t *testing.T) {
	for _, steps := range [][]int64{nil, {0}, {-1}, {1, 1}, {2, 1}, {604800001}, make([]int64, 17)} {
		r := HTTPFailure(400, nil)
		r.Failure.Class, r.Failure.Scope = ModelAccessDenied, ScopeModelFamily
		r.Failure.Backoff = &Backoff{StepsMS: steps}
		if r.Validate() == nil {
			t.Fatalf("accepted invalid steps: %v", steps)
		}
	}
	r := HTTPFailure(403, nil)
	r.Failure.Class, r.Failure.Scope = RefreshRequired, ScopeAccount
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	r.Evidence = NotSent
	if err := r.Validate(); err != nil {
		t.Fatal("rejected OAuth upgrade", err)
	}
	r.Failure.HTTPStatus = 0
	if r.Validate() == nil {
		t.Fatal("refresh without an observed rejection")
	}
	r.Failure.HTTPStatus = 403
	r.Evidence = PossiblyExecuted
	if r.Validate() == nil {
		t.Fatal("refresh after uncertain execution")
	}
}

func TestResultRejectsContradictoryEvidence(t *testing.T) {
	endpoint := &Failure{Class: Unsupported, Scope: ScopeEndpointParameter}
	for _, result := range []Result{
		HTTPFailure(999, nil),
		{Status: Failed, Evidence: Rejected, Failure: &Failure{Class: Authentication, Scope: ScopeModelFamily}},
		{Status: Failed, Evidence: NotSent, Failure: endpoint, Usage: &metering.Measurement{}},
		{Status: Failed, Evidence: Executed, Failure: endpoint},
		{Status: Failed, Evidence: Rejected, Failure: &Failure{Class: Transient, Scope: ScopeEndpointParameter}},
		{Status: Failed, Evidence: NotSent, Failure: &Failure{Class: Unsupported, Scope: "unknown"}},
		{Status: RepairRequired, Evidence: PossiblyExecuted, Continuation: &Continuation{}},
	} {
		if result.Validate() == nil {
			t.Fatalf("accepted invalid result: %+v", result)
		}
	}
	for _, result := range []Result{
		{Status: Failed, Evidence: Rejected, Failure: endpoint},
		{Status: Failed, Evidence: PossiblyExecuted, Failure: &Failure{Class: Transient}, Usage: &metering.Measurement{}},
		{Status: Completed, Evidence: Executed},
	} {
		if err := result.Validate(); err != nil {
			t.Fatal(err)
		}
	}
}

// Keep the execution result deliberately closed: accounting additions need an
// explicit contract review, not a generic metadata/expense escape hatch.
func TestResultContainsOnlyExecutionAndUsageFacts(t *testing.T) {
	want := map[string]bool{"Status": true, "Evidence": true, "Failure": true, "Usage": true, "Timing": true, "Continuation": true}
	typ := reflect.TypeOf(Result{})
	if typ.NumField() != len(want) {
		t.Fatalf("unexpected execution result shape: %d fields", typ.NumField())
	}
	for i := 0; i < typ.NumField(); i++ {
		if !want[typ.Field(i).Name] {
			t.Fatalf("unexpected execution result field %s", typ.Field(i).Name)
		}
	}
}
