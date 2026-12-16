package execution

import (
	"errors"
	"net"
	"net/url"
	"testing"
)

func TestHTTPTransportFailureEvidence(t *testing.T) {
	for _, op := range []string{"dial", "read", "write"} {
		cause := &url.Error{Op: "Post", Err: &net.OpError{Op: op, Err: errors.New("transport failure")}}
		r, err := HTTPTransportFailure(cause, "diagnostic")
		if r.Validate() != nil || r.Failure == nil || r.Failure.Class != Transient {
			t.Fatalf("%s: invalid result %+v", op, r)
		}
		if op == "dial" {
			if err != nil || r.Failure.Phase != PhaseConnect || r.Evidence != NotSent {
				t.Fatalf("dial: %+v %v", r, err)
			}
		} else if err != cause || r.Failure.Phase != PhaseSend || r.Evidence != PossiblyExecuted {
			t.Fatalf("%s: %+v %v", op, r, err)
		}
	}
}
