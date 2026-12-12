package execution

import (
	"reflect"
	"testing"

	"github.com/DevilGenius/airgate-sdk/metering"
)

func TestResultRejectsContradictoryEvidence(t *testing.T) {
	endpoint := &Failure{Class: Unsupported, Scope: ScopeEndpointParameter}
	for _, result := range []Result{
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
