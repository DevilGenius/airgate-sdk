// Package protocol describes semantic messages and adapter boundaries, not
// vendor protocols, endpoints or wire event names.
package protocol

import (
	"encoding/json"
	"errors"
)

type ID string
type Operation string
type Transport string

// Interface is one supported combination, never three independent allow lists.
type Interface struct {
	Protocol  ID        `json:"protocol"`
	Operation Operation `json:"operation"`
	Transport Transport `json:"transport"`
}

func (i Interface) Validate() error {
	if i.Protocol == "" || i.Protocol == "auto" || i.Operation == "" || i.Transport == "" {
		return errors.New("resolved protocol, operation and transport required")
	}
	return nil
}

type Mode string

const (
	Native   Mode = "native"
	Semantic Mode = "semantic"
)

// Extension retains opaque state and its origin. Adapters must reject an
// unsupported extension rather than discard signatures or encrypted context.
type Extension struct {
	Origin ID              `json:"origin"`
	Name   string          `json:"name"`
	Data   json.RawMessage `json:"data"`
}

type Media struct {
	MIMEType string `json:"mime_type"`
	URI      string `json:"uri,omitempty"`
	Data     []byte `json:"data,omitempty"`
}

type ToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

type ToolResult struct {
	CallID  string    `json:"call_id"`
	Content []Content `json:"content"`
	Failed  bool      `json:"failed,omitempty"`
}

// Content is a tagged union; exactly one field must be present. Text pointers
// preserve explicit empty text. Array order preserves tool/media interleaving.
type Content struct {
	Text         *string       `json:"text,omitempty"`
	Media        *Media        `json:"media,omitempty"`
	ToolCall     *ToolCall     `json:"tool_call,omitempty"`
	ToolResult   *ToolResult   `json:"tool_result,omitempty"`
	Extension    *Extension    `json:"extension,omitempty"`
	Reasoning    *Reasoning    `json:"reasoning,omitempty"`
	SearchCall   *SearchCall   `json:"search_call,omitempty"`
	SearchResult *SearchResult `json:"search_result,omitempty"`
	// Decorations are not union members. They stay attached to their original
	// block, including signed tool calls and text, not only reasoning blocks.
	Signature *OpaqueState  `json:"signature,omitempty"`
	Cache     *CacheControl `json:"cache,omitempty"`
	Citations []Citation    `json:"citations,omitempty"`
}

type Message struct {
	Role    string    `json:"role"`
	Content []Content `json:"content"`
}

type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema"`
	Strict      *bool           `json:"strict,omitempty"`
	Cache       *CacheControl   `json:"cache,omitempty"`
}

// Request contains semantics only. Model identity lives in execution.Request.
// Unsupported options use origin-tagged extensions, never silently disappear.
type Request struct {
	Messages          []Message         `json:"messages"`
	Tools             []Tool            `json:"tools,omitempty"`
	MaxOutputTokens   *int64            `json:"max_output_tokens,omitempty"`
	OutputSchema      json.RawMessage   `json:"output_schema,omitempty"`
	Extensions        []Extension       `json:"extensions,omitempty"`
	ToolChoice        *ToolChoice       `json:"tool_choice,omitempty"`
	ParallelToolCalls *bool             `json:"parallel_tool_calls,omitempty"`
	Reasoning         *ReasoningOptions `json:"reasoning,omitempty"`
	Sampling          *Sampling         `json:"sampling,omitempty"`
	Search            *SearchOptions    `json:"search,omitempty"`
	Cache             *CacheControl     `json:"cache,omitempty"`
	// Requested processing tier, not the tier observed in metering.
	ServiceTier *string `json:"service_tier,omitempty"`
}

type RawRequest struct {
	Body []byte `json:"body"`
	// Only protocol metadata approved by ingress; never client authentication.
	Headers map[string]string `json:"headers,omitempty"`
}

// Input is mutually exclusive. Native uses the selected interface's wire form;
// semantic is encoded once by the selected adapter. Never send both copies.
type Input struct {
	Native   *RawRequest `json:"native,omitempty"`
	Semantic *Request    `json:"semantic,omitempty"`
}

func (i Input) Mode() (Mode, error) {
	if (i.Native == nil) == (i.Semantic == nil) {
		return "", errors.New("exactly one input representation required")
	}
	if i.Native != nil {
		return Native, nil
	}
	return Semantic, nil
}

// Events use SDK semantics, never provider-specific SSE names. Partial tool
// arguments are bytes until complete; they need not be valid JSON per delta.
type EventKind string

const (
	ResponseStart EventKind = "response_start"
	ContentStart  EventKind = "content_start"
	ContentDelta  EventKind = "content_delta"
	ContentEnd    EventKind = "content_end"
	ResponseEnd   EventKind = "response_end"
)

type Event struct {
	Kind         EventKind
	ItemID       string
	ContentIndex int
	Content      *Content
	Delta        *Delta
	StopReason   string
}

type RawChunk struct{ Data []byte }
type EventBatch struct{ Events []Event }
type Output struct {
	Native   *RawChunk
	Semantic *EventBatch
}

func (o Output) Mode() (Mode, error) {
	if (o.Native == nil) == (o.Semantic == nil) {
		return "", errors.New("exactly one output representation required")
	}
	if o.Native != nil {
		return Native, nil
	}
	return Semantic, nil
}
