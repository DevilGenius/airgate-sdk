package execution

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
)

// WithFailurePhase annotates a failure without changing its evidence or
// mutating another copy of the result.
func (r Result) WithFailurePhase(phase FailurePhase) Result {
	if r.Failure != nil {
		f := *r.Failure
		f.Phase = phase
		r.Failure = &f
	}
	return r
}

// Clone lets a journal retain a snapshot after the provider resumes and
// possibly reuses the counters for another event.
func (s Snapshot) Clone() Snapshot {
	if s.Usage != nil {
		u := *s.Usage
		if u.CacheTTLSeconds != nil {
			u.CacheTTLSeconds = new(*u.CacheTTLSeconds)
		}
		u.Items = slices.Clone(u.Items)
		for i := range u.Items {
			u.Items[i].Dimensions = maps.Clone(u.Items[i].Dimensions)
			u.Items[i].Attributes = maps.Clone(u.Items[i].Attributes)
		}
		s.Usage = &u
	}
	return s
}

// A progress checkpoint must contain usage. Completion freezes the facts.
func (s Snapshot) ValidateNext(next Snapshot) error {
	if s.Completed || next.Usage == nil && (!next.Completed || s.Usage != nil) {
		return errors.New("invalid execution checkpoint")
	}
	return nil
}

func (s Snapshot) ValidateResult(r Result) error {
	if s.Usage != nil && r.Usage == nil || s.Completed && (r.Status != Completed || r.Evidence != Executed || !reflect.DeepEqual(s.Usage, r.Usage) || s.Timing != r.Timing) {
		return errors.New("execution contradicted confirmed checkpoint")
	}
	return nil
}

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
		switch f.Phase {
		case "", PhaseSession, PhaseConnect, PhaseHandshake, PhaseSend, PhaseResponse, PhaseStream:
		default:
			return errors.New("unknown failure phase")
		}
		if f.HTTPStatus != 0 && (f.HTTPStatus < 100 || f.HTTPStatus > 599) {
			return errors.New("invalid upstream HTTP status")
		}
		if f.RetryAfter < 0 {
			return errors.New("negative retry delay")
		}
		if b := f.Backoff; b != nil {
			if f.Scope != ScopeModelFamily || (f.Class != ModelAccessDenied && f.Class != RateLimited) || f.RetryAfter != 0 || len(b.StepsMS) == 0 || len(b.StepsMS) > 16 {
				return errors.New("invalid family backoff")
			}
			var last int64
			for _, ms := range b.StepsMS {
				if ms <= last || ms > 7*24*60*60*1000 {
					return errors.New("invalid backoff steps")
				}
				last = ms
			}
		}
		switch f.Class {
		case InvalidRequest, Authentication, RateLimited, QuotaExhausted, Transient, Unsupported, ContextExceeded:
		case AccountDisabled:
			if f.Scope != ScopeAccount || r.Status != Failed {
				return errors.New("invalid account disablement")
			}
		case RefreshRequired:
			// An OAuth HTTP request can be rejected directly, or during a
			// WebSocket upgrade before the generation frame was sent.
			if r.Status != Failed || f.Scope != ScopeAccount || (r.Evidence != Rejected && r.Evidence != NotSent) || (f.HTTPStatus != 401 && f.HTTPStatus != 403) {
				return errors.New("invalid OAuth refresh request")
			}
		case ModelAccessDenied:
			if f.Scope != ScopeModelFamily || r.Status != Failed {
				return errors.New("invalid model access rejection")
			}
		default:
			return errors.New("unknown failure class")
		}
		switch f.Scope {
		case "", ScopeAccount:
		case ScopeModelFamily:
			if f.Class != Transient && f.Class != RateLimited && f.Class != ModelAccessDenied {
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
