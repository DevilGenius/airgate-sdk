package execution

import (
	"reflect"
	"testing"
)

// Keep the execution result deliberately closed: accounting additions need an
// explicit contract review, not a generic metadata/expense escape hatch.
func TestResultContainsOnlyExecutionAndUsageFacts(t *testing.T) {
	want := map[string]bool{"Status": true, "Evidence": true, "Failure": true, "Usage": true, "Continuation": true}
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
