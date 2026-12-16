// Package execution defines the provider-independent single-attempt contract.
// It deliberately contains no routing DSL, prices, database or protobuf types.
package execution

import (
	"context"
	"errors"
	"time"

	"github.com/DevilGenius/airgate-sdk/metering"
	"github.com/DevilGenius/airgate-sdk/protocol"
)

const ContractVersion = 2

// ErrNotImplemented means Describe cannot provide the execution contract.
// It does not represent a connection failure, invalid description, or an
// unsupported individual request. Callers may detect it with errors.Is.
var ErrNotImplemented = errors.New("execution contract not implemented")

// Template describes implemented interfaces, not a model catalog or pricing.
type Template struct {
	ID          string     `json:"id"`
	AccountType string     `json:"account_type"`
	Interfaces  []Endpoint `json:"interfaces"`
}

type Endpoint struct {
	protocol.Interface
	// Optional native JSON/HTTP ingress: POST object with model/stream fields,
	// JSON or SSE output. Paths identify wire formats, never provider endpoints.
	// Other wire envelopes require a separate ingress implementation.
	// BaseURLRule describes credential aliases for endpoint-wide failures.
	// It never supplies a destination for Core to contact.
	BaseURLRule  BaseURLRule           `json:"base_url_rule,omitzero"`
	HTTPPaths    []string              `json:"http_paths,omitempty"`
	Capabilities protocol.Capabilities `json:"capabilities"`
	MeterScheme  string                `json:"meter_scheme"`
	MeterVersion int                   `json:"meter_version"`
	// Capability only; Core still authorizes each continuation and its budget.
	CommittedContinuation bool `json:"committed_continuation,omitzero"`
}

type Description struct {
	ContractVersion int               `json:"contract_version"`
	Templates       []Template        `json:"templates"`
	MeterSchemes    []metering.Scheme `json:"meter_schemes"`
}

type Account struct {
	ID          string
	Platform    string
	Type        string
	Credentials map[string]string
	// Core-resolved account egress. Providers must not silently bypass it.
	ProxyURL string
}

// Request identifies exactly one permitted upstream attempt.
type Request struct {
	protocol.Interface
	RequestID      string
	AttemptID      string
	AdapterVersion string
	Account        Account
	Model          string
	Deadline       time.Time
	Input          protocol.Input
	Continuation   *Continuation
	// RefreshCredentials is authorized only on a fresh, separately admitted
	// OAuth attempt after the previous bearer was explicitly rejected.
	RefreshCredentials bool `json:",omitzero"`
}

type Evidence string

const (
	NotSent          Evidence = "not_sent"
	Rejected         Evidence = "rejected_before_execution"
	PossiblyExecuted Evidence = "possibly_executed"
	Executed         Evidence = "executed"
)

type Status string

const (
	Completed      Status = "completed"
	Failed         Status = "failed"
	RepairRequired Status = "repair_required"
)

type FailureClass string

const (
	InvalidRequest    FailureClass = "invalid_request"
	Authentication    FailureClass = "authentication"
	AccountDisabled   FailureClass = "account_disabled"    // confirmed, not a generic 403
	RefreshRequired   FailureClass = "refresh_required"    // rejected OAuth bearer, not a dead account
	ModelAccessDenied FailureClass = "model_access_denied" // this credential lacks access to this model
	RateLimited       FailureClass = "rate_limited"
	QuotaExhausted    FailureClass = "quota_exhausted"
	Transient         FailureClass = "transient"
	Unsupported       FailureClass = "unsupported"
	ContextExceeded   FailureClass = "context_exceeded"
)

// FailurePhase describes where an attempt failed. Empty means unknown.
// Evidence independently describes whether the generation may have run.
type FailurePhase string

const (
	PhaseSession   FailurePhase = "session"
	PhaseConnect   FailurePhase = "connect"
	PhaseHandshake FailurePhase = "handshake"
	PhaseSend      FailurePhase = "send"
	PhaseResponse  FailurePhase = "response"
	PhaseStream    FailurePhase = "stream"
)

type FailureScope string

const (
	ScopeAccount           FailureScope = "account"
	ScopeModelFamily       FailureScope = "model_family"
	ScopeEndpointParameter FailureScope = "endpoint_parameter"
)

// Backoff is a provider's bounded escalation policy, not permission to
// replay. Core owns the per-credential/family counter and resets it on success.
type Backoff struct {
	StepsMS []int64 `json:"steps_ms"`
}

func (b Backoff) Delay(step int64) time.Duration {
	if len(b.StepsMS) == 0 {
		return 0
	}
	return time.Duration(b.StepsMS[min(max(step, 1), int64(len(b.StepsMS)))-1]) * time.Millisecond
}

type Failure struct {
	Class FailureClass
	Phase FailurePhase `json:"phase"`
	Scope FailureScope
	// HTTPStatus is the observed upstream response, including a rejected
	// handshake. Zero means no HTTP status was observed, not a synthetic 5xx.
	HTTPStatus int `json:"http_status,omitzero"`
	RetryAfter time.Duration
	Backoff    *Backoff `json:"backoff,omitzero"`
	// Message is a safe summary, not the raw provider error. It can be
	// persisted in the execution journal and exposed to a client.
	Message string
	// Kept out of JSON, including the journal. Only the terminal gRPC frame
	// carries this bounded, potentially sensitive provider diagnostic.
	upstream *upstreamError
}

// Continuation is opaque to Core but bound to an execution identity. Providers
// must close the previous upstream before returning it. It grants no permit.
type Continuation struct {
	protocol.Interface
	Mode           protocol.Mode
	RequestID      string
	AccountID      string
	Model          string
	AdapterVersion string
	ExpiresAt      time.Time
	Payload        []byte
}

// Result reports execution and consumption facts only. Monetary amounts and
// supplier billing evidence belong outside the execution contract; Core prices
// Usage using the captured bundle, never a provider-supplied cost or adjustment.
// Usage covers this physical attempt only, including repair attempts. Never
// repeat cumulative session usage from a previous attempt in a continuation.
type Result struct {
	Status       Status
	Evidence     Evidence
	Failure      *Failure
	Timing       Timing `json:"timing,omitzero"`
	Usage        *metering.Measurement
	Continuation *Continuation
}

// Snapshot is a replacement, not a delta. Completed describes the upstream,
// never successful delivery. A snapshot grants no retry or continuation.
type Snapshot struct {
	Usage     *metering.Measurement
	Timing    Timing
	Completed bool
}

func (r Result) Snapshot(completed bool) Snapshot {
	return Snapshot{Usage: r.Usage, Timing: r.Timing, Completed: completed}
}

// Interrupted retains confirmed facts when the terminal result is missing or invalid.
func (s Snapshot) Interrupted() Result {
	r := Result{Usage: s.Usage, Timing: s.Timing, Status: Completed, Evidence: Executed}
	if !s.Completed {
		r.Status, r.Evidence = Failed, PossiblyExecuted
		r.Failure = &Failure{Class: Transient, Message: "execution interrupted"}
	}
	return r
}

// Sink belongs to Core. Checkpoint each new measurement before related output,
// and report completion before the first byte of a final document or event.
// Snapshots are borrowed for the duration of the call. Stop on either error.
type Sink interface {
	Checkpoint(context.Context, Snapshot) error
	Emit(context.Context, protocol.Output) error
}

// DiscardCheckpoints is for local consumers without a durable attempt journal.
type DiscardCheckpoints struct{}

func (DiscardCheckpoints) Checkpoint(context.Context, Snapshot) error { return nil }

type Executor interface {
	Describe(context.Context) (Description, error)
	Execute(context.Context, Request, Sink) (Result, error)
}
