package execution

import (
	"errors"
	"fmt"
)

// Validate checks provider facts, not Core's replay policy, output commitment,
// continuation budget or the priceability of a measurement.
func (r Result) Validate() error {
	switch r.Evidence {
	case NotSent, Rejected:
		if r.Usage != nil {
			return errors.New("unexecuted attempt reported usage")
		}
	case PossiblyExecuted, Executed:
	default:
		return errors.New("provider omitted execution evidence")
	}
	if f := r.Failure; f != nil {
		if f.HTTPStatus != 0 && (f.HTTPStatus < 100 || f.HTTPStatus > 599) {
			return errors.New("invalid upstream HTTP status")
		}
		if f.RetryAfter < 0 {
			return errors.New("negative retry delay")
		}
		switch f.Class {
		case InvalidRequest, Authentication, RateLimited, QuotaExhausted, Transient, Unsupported, ContextExceeded:
		default:
			return errors.New("unknown failure class")
		}
		switch f.Scope {
		case "", ScopeAccount:
		case ScopeModelFamily:
			if f.Class != Transient && f.Class != RateLimited {
				return errors.New("invalid model family failure")
			}
		case ScopeEndpointParameter:
			if f.Class != Unsupported || r.Status != Failed || (r.Evidence != NotSent && r.Evidence != Rejected) {
				return errors.New("invalid endpoint parameter rejection")
			}
		default:
			return errors.New("unknown failure scope")
		}
	}
	switch r.Status {
	case Completed:
		if r.Evidence != Executed || r.Failure != nil || r.Continuation != nil {
			return errors.New("invalid completed result")
		}
	case Failed:
		if r.Failure == nil || r.Continuation != nil {
			return errors.New("invalid failed result")
		}
	case RepairRequired:
		if r.Evidence != Executed || r.Continuation == nil {
			return errors.New("repair requires confirmed execution and continuation")
		}
	default:
		return fmt.Errorf("unknown attempt status %q", r.Status)
	}
	return nil
}
