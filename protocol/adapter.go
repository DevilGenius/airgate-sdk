package protocol

import (
	"context"
	"errors"
)

// ErrUnsupportedSemantics means a valid request/event cannot be represented
// without loss. Wrap with the feature/value for diagnostics; never silently
// discard required controls or emulate server search with hidden upstream calls.
var ErrUnsupportedSemantics = errors.New("target cannot preserve requested semantics")

// ResponseDecoder and ResponseEncoder are per-response state machines. One
// instance owns ordering and tool/content indices throughout safe continuation.
// Feed may return no events while buffering a partial wire frame. Finish must
// reject incomplete framing. Implementations enforce bounded buffering.
// They also validate stream ordering and ensure typed deltas match the open
// block (for example, tool arguments never append to reasoning text). Signature
// fragments retain origin and attach only to the corresponding content block.
type ResponseDecoder interface {
	Feed(context.Context, RawChunk) ([]Event, error)
	Finish(context.Context) ([]Event, error)
}

type ResponseEncoder interface {
	Encode(context.Context, EventBatch) ([]RawChunk, error)
	Finish(context.Context) ([]RawChunk, error)
}

// ClientAdapter handles only the client-facing half of a semantic bridge.
// Implementations must be safe for concurrent requests; each response encoder
// is a fresh, request-scoped state machine. Unsupported semantics must fail,
// never silently disappear during conversion.
// Omitted controls remain nil; explicit false/zero/disabled are not omission.
// Encoders report ErrUnsupportedSemantics for content they cannot preserve.
type ClientAdapter interface {
	Version() string
	Interfaces() []Interface
	DecodeClientRequest(context.Context, Interface, RawRequest) (Request, error)
	NewClientResponseEncoder(Interface) (ResponseEncoder, error)
}

// UpstreamAdapter handles only the upstream-facing half. An upstream-only
// implementation need not implement any client methods or expose an API route.
// A concrete type may implement both interfaces without duplicating codecs.
// EncodeUpstreamRequest checks concrete values and opaque-state replay scope
// before any network request. Same protocol alone is not proof of portability.
// Cache controls describe intent, never observed cache TTL or billable usage.
type UpstreamAdapter interface {
	Version() string
	Interfaces() []Interface
	EncodeUpstreamRequest(context.Context, Interface, Request) (RawRequest, error)
	NewUpstreamResponseDecoder(Interface) (ResponseDecoder, error)
}
