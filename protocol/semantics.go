package protocol

// Optional semantic settings retain omission vs explicit false/zero. They
// describe client intent; adapters must not invent equivalent vendor defaults.
type ToolChoiceMode string

const (
	ToolAuto     ToolChoiceMode = "auto"
	ToolNone     ToolChoiceMode = "none"
	ToolRequired ToolChoiceMode = "required"
	ToolNamed    ToolChoiceMode = "named"
)

type ToolChoice struct {
	Mode ToolChoiceMode `json:"mode"`
	Name string         `json:"name,omitempty"`
}

type ReasoningMode string

const (
	ReasoningEnabled  ReasoningMode = "enabled"
	ReasoningDisabled ReasoningMode = "disabled"
	ReasoningAdaptive ReasoningMode = "adaptive"
)

type ReasoningOptions struct {
	Mode ReasoningMode `json:"mode,omitempty"`
	// Effort is open vocabulary; a target must explicitly support its meaning.
	Effort       *string `json:"effort,omitempty"`
	BudgetTokens *int64  `json:"budget_tokens,omitempty"`
}

type Sampling struct {
	Temperature *float64 `json:"temperature,omitempty"`
	TopP        *float64 `json:"top_p,omitempty"`
	Stop        []string `json:"stop,omitempty"`
}

// Origin is supplied by trusted execution context when reading upstream state.
// Protocol alone never authorizes moving a signature to another provider,
// account or model. Missing identity constraints are NOT wildcard permission.
type Origin struct {
	Protocol ID     `json:"protocol"`
	Provider string `json:"provider,omitempty"`
	Account  string `json:"account,omitempty"`
	Model    string `json:"model,omitempty"`
}
type OpaqueState struct {
	Origin Origin `json:"origin"`
	Data   []byte `json:"data"`
}
type Reasoning struct {
	Text    *string `json:"text,omitempty"`
	Summary *string `json:"summary,omitempty"`
	// Encrypted/redacted state is never rendered as visible reasoning text.
	Sealed *OpaqueState `json:"sealed,omitempty"`
}

type SearchOptions struct {
	Enabled        bool     `json:"enabled"`
	AllowedDomains []string `json:"allowed_domains,omitempty"`
	BlockedDomains []string `json:"blocked_domains,omitempty"`
	MaxCalls       *int64   `json:"max_calls,omitempty"`
}
type SearchCall struct {
	ID    string `json:"id"`
	Query string `json:"query"`
}
type SearchHit struct {
	ID      string `json:"id"`
	URL     string `json:"url"`
	Title   string `json:"title,omitempty"`
	Snippet string `json:"snippet,omitempty"`
}
type SearchResult struct {
	CallID string      `json:"call_id"`
	Hits   []SearchHit `json:"hits"`
	Failed bool        `json:"failed,omitempty"`
}

// Citation links a block to a source; vendor-specific offset schemes remain
// extensions until their index units can be translated without ambiguity.
type Citation struct {
	SourceID string `json:"source_id,omitempty"`
	URL      string `json:"url,omitempty"`
	Title    string `json:"title,omitempty"`
	Quote    string `json:"quote,omitempty"`
}

type CacheMode string

const (
	CacheEnabled  CacheMode = "enabled"
	CacheDisabled CacheMode = "disabled"
)

// CacheControl is requested cache behavior, NEVER observed billing TTL. On a
// Content or Tool it marks that boundary; on Request it is a request policy.
// Multiple requested breakpoints do not add multi-TTL metering support.
type CacheControl struct {
	Mode       CacheMode `json:"mode"`
	TTLSeconds *int64    `json:"ttl_seconds,omitempty"`
	Key        *string   `json:"key,omitempty"`
}

type DeltaKind string

const (
	TextDelta             DeltaKind = "text"
	ReasoningTextDelta    DeltaKind = "reasoning_text"
	ReasoningSummaryDelta DeltaKind = "reasoning_summary"
	ToolArgumentsDelta    DeltaKind = "tool_arguments"
	SignatureDelta        DeltaKind = "signature"
)

// Signature bytes are opaque and source-bound; tool arguments may be partial
// JSON. Decoders emit sealed states/search results as complete content blocks.
type Delta struct {
	Kind   DeltaKind
	Data   []byte
	Origin *Origin
}
