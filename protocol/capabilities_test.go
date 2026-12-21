package protocol

import (
	"errors"
	"math"
	"testing"
)

func TestCapabilityRestrictionCannotExpandSupport(t *testing.T) {
	base := Capabilities{Features: []string{"tools", "image"}, ContextWindow: 100, MaxOutputTokens: 20}
	if _, err := base.Restrict(Capabilities{Features: []string{"audio"}}); err == nil {
		t.Fatal("invented audio support")
	}
	c, err := base.Restrict(Capabilities{Features: []string{}, ContextWindow: 200, MaxOutputTokens: 10})
	if err != nil || len(c.Features) != 0 || c.ContextWindow != 100 || c.MaxOutputTokens != 10 {
		t.Fatalf("%+v %v", c, err)
	}
	c, err = base.Restrict(Capabilities{})
	if err != nil || len(c.Features) != 2 {
		t.Fatal("omitted restriction did not inherit")
	}
	c.Features[0] = "mutated"
	if base.Features[0] != "tools" {
		t.Fatal("restriction shared feature storage")
	}
}

func TestCapabilityTokenBoundsAndUnknownUsage(t *testing.T) {
	input, output := int64(80), int64(20)
	c := Capabilities{ContextWindow: 100, MaxOutputTokens: 20}
	r := Requirements{InputTokens: &input, MaxOutputTokens: &output}
	if err := c.Supports(r); err != nil {
		t.Fatal(err)
	}
	input++
	if !errors.Is(c.Supports(r), ErrUnsupportedSemantics) {
		t.Fatal("context overflow accepted")
	}
	input, output = math.MaxInt64, math.MaxInt64
	if c.Supports(r) == nil {
		t.Fatal("integer overflow bypassed bounds")
	}
	if err := c.Supports(Requirements{}); err != nil {
		t.Fatal("unknown bounds should be deferred to provider", err)
	}
	c.MaxOutputTokens = 0
	for _, r := range []Requirements{{InputTokens: &input}, {MaxOutputTokens: &output}} {
		if !errors.Is(c.Supports(r), ErrUnsupportedSemantics) {
			t.Fatal("known bound exceeds context even when the other is unknown")
		}
	}
	if (Capabilities{}).Supports(Requirements{Features: []string{"image"}}) == nil {
		t.Fatal("omitted capabilities means all")
	}
}

func TestRequirementsRetainExplicitFalseAndNestedMedia(t *testing.T) {
	no := false
	r, err := RequirementsOf(Request{ParallelToolCalls: &no, Messages: []Message{{Role: "tool", Content: []Content{{ToolResult: &ToolResult{CallID: "call", Content: []Content{{Media: &Media{MIMEType: "image/png", URI: "https://example.test/image"}}}}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Features) != 4 || r.Features[0] != "disable_parallel_tools" || r.Features[1] != "image" || r.Features[2] != "parallel_tools" || r.Features[3] != "tools" {
		t.Fatalf("%+v", r)
	}
	if r.InputTokens != nil || r.MaxOutputTokens != nil {
		t.Fatal("invented token bounds")
	}
}
