package execution

import (
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/DevilGenius/airgate-sdk/metering"
)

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
