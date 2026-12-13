package protocol

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"math"
	"reflect"
	"testing"
)

func ptr[T any](v T) *T { return &v }
func validSemanticRequest() Request {
	origin := Origin{Protocol: "custom", Provider: "provider", Account: "account", Model: "model"}
	return Request{
		Messages: []Message{{Role: "assistant", Content: []Content{
			{Reasoning: &Reasoning{Text: ptr("thinking"), Summary: ptr("summary"), Sealed: &OpaqueState{Origin: origin, Data: []byte{0, 1, 255}}}, Signature: &OpaqueState{Origin: origin, Data: []byte("signature")}},
			{SearchCall: &SearchCall{ID: "search1", Query: "query"}},
			{SearchResult: &SearchResult{CallID: "search1", Hits: []SearchHit{{ID: "hit1", URL: "https://example.com", Title: "Example"}}}},
			{Text: ptr("answer"), Citations: []Citation{{SourceID: "hit1", Quote: "quote"}}, Cache: &CacheControl{Mode: CacheEnabled, TTLSeconds: ptr(int64(300))}},
		}}},
		Tools:      []Tool{{Name: "lookup", InputSchema: jsontext.Value(`{"type":"object"}`), Strict: ptr(false)}},
		ToolChoice: &ToolChoice{Mode: ToolNamed, Name: "lookup"}, ParallelToolCalls: ptr(false),
		Reasoning: &ReasoningOptions{Mode: ReasoningEnabled, Effort: ptr("high"), BudgetTokens: ptr(int64(1000))},
		Sampling:  &Sampling{Temperature: ptr(0.0), TopP: ptr(0.0), Stop: []string{"END"}},
		Search:    &SearchOptions{Enabled: true, AllowedDomains: []string{"example.com"}, MaxCalls: ptr(int64(2))},
		Cache:     &CacheControl{Mode: CacheEnabled, Key: ptr("session")}, ServiceTier: ptr("priority"),
	}
}

func TestOptionalSharedSemanticsRoundTrip(t *testing.T) {
	for _, request := range []Request{{}, validSemanticRequest()} {
		if err := (Input{Semantic: &request}).Validate(); err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(request)
		if err != nil {
			t.Fatal(err)
		}
		var restored Request
		if err := json.Unmarshal(data, &restored); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(request, restored) {
			t.Fatalf("semantic fields changed in transport: %s", data)
		}
	}
}

func TestOmittedAndExplicitControlsRemainDistinct(t *testing.T) {
	var omitted, explicit Request
	if err := json.Unmarshal([]byte(`{}`), &omitted); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"parallel_tool_calls":false,"sampling":{"temperature":0},"search":{"enabled":false},"cache":{"mode":"disabled"}}`), &explicit); err != nil {
		t.Fatal(err)
	}
	if omitted.ParallelToolCalls != nil || omitted.Cache != nil || omitted.Search != nil {
		t.Fatal("omitted settings synthesized")
	}
	if explicit.ParallelToolCalls == nil || *explicit.ParallelToolCalls || explicit.Sampling.Temperature == nil || *explicit.Sampling.Temperature != 0 {
		t.Fatal("explicit false/zero lost")
	}
	if err := (Input{Semantic: &explicit}).Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestSharedSemanticValidation(t *testing.T) {
	for _, mutate := range []func(*Request){
		func(r *Request) { r.ToolChoice.Name = "missing" },
		func(r *Request) { r.ToolChoice.Mode = ToolAuto },
		func(r *Request) { r.Reasoning.Mode = ReasoningDisabled },
		func(r *Request) { r.Reasoning.BudgetTokens = ptr(int64(0)) },
		func(r *Request) { r.Sampling.Temperature = ptr(math.Inf(1)) },
		func(r *Request) { r.Sampling.TopP = ptr(1.1) },
		func(r *Request) { r.Search.Enabled = false },
		func(r *Request) { r.Search.BlockedDomains = []string{"example.com"} },
		func(r *Request) { r.Cache.Mode = CacheDisabled },
		func(r *Request) { r.Tools[0].Cache = &CacheControl{Mode: CacheEnabled, TTLSeconds: ptr(int64(-1))} },
		func(r *Request) { r.Messages[0].Content[0].Text = ptr("cannot be both") },
		func(r *Request) { r.Messages[0].Content[0].Signature.Origin.Protocol = "" },
		func(r *Request) { r.Messages[0].Content[0].Reasoning.Sealed.Data = nil },
		func(r *Request) { r.Messages[0].Content[2].SearchResult.CallID = "" },
		func(r *Request) { r.Messages[0].Content[3].Citations = []Citation{{Title: "no source"}} },
	} {
		r := validSemanticRequest()
		mutate(&r)
		if err := (Input{Semantic: &r}).Validate(); err == nil {
			t.Fatal("invalid semantic request accepted")
		}
	}
}

func TestTypedStreamEvents(t *testing.T) {
	for _, event := range []Event{
		{Kind: ResponseStart},
		{Kind: ContentStart, ItemID: "m", Content: &Content{Reasoning: &Reasoning{Text: ptr("")}}},
		{Kind: ContentDelta, ItemID: "m", Delta: &Delta{Kind: ReasoningTextDelta, Data: []byte("think")}},
		{Kind: ContentDelta, ItemID: "m", Delta: &Delta{Kind: SignatureDelta, Data: []byte("sig"), Origin: &Origin{Protocol: "custom"}}},
		{Kind: ContentEnd, ItemID: "m"},
		{Kind: ContentStart, ItemID: "tool", Content: &Content{ToolCall: &ToolCall{ID: "call", Name: "lookup"}}},
		{Kind: ContentDelta, ItemID: "tool", Delta: &Delta{Kind: ToolArgumentsDelta, Data: []byte(`{"partial":`)}},
		{Kind: ResponseEnd, StopReason: "tool_calls"},
	} {
		if err := event.Validate(); err != nil {
			t.Fatalf("valid stream fragment rejected: %v", err)
		}
	}
	for _, event := range []Event{
		{Kind: ContentDelta, ItemID: "m", Delta: &Delta{Kind: SignatureDelta}},
		{Kind: ContentDelta, ItemID: "m", Delta: &Delta{Kind: "vendor.raw_event"}},
		{Kind: ContentDelta, Delta: &Delta{Kind: TextDelta}},
		{Kind: ContentEnd, ItemID: "m", Content: &Content{Text: ptr("bad")}},
		{Kind: ResponseStart, StopReason: "stop"},
	} {
		if err := event.Validate(); err == nil {
			t.Fatal("invalid stream fragment accepted")
		}
	}
}
