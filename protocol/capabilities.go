package protocol

import (
	"fmt"
	"strings"
)

// Capabilities describes shared semantics, not protocol names. Features are
// extensible exact identifiers; absence means unsupported, not unknown/all.
// Zero limits mean unspecified. They never override a finite model limit.
type Capabilities struct {
	Features        []string `json:"features,omitempty"`
	ContextWindow   int64    `json:"context_window,omitempty"`
	MaxOutputTokens int64    `json:"max_output_tokens,omitempty"`
}

// Requirements is extracted once by the ingress parser. Input length and
// output limit are independent. Unknown bounds remain nil;
// enforcing unknown lengths requires the provider's tokenizer.
type Requirements struct {
	Features        []string `json:"features,omitempty"`
	InputTokens     *int64   `json:"input_tokens,omitempty"`
	MaxOutputTokens *int64   `json:"max_output_tokens,omitempty"`
}

func validateFeatures(features []string) error {
	if len(features) > 128 {
		return fmt.Errorf("too many semantic features")
	}
	seen := make(map[string]bool, len(features))
	for _, f := range features {
		if f == "" || len(f) > 128 || strings.TrimSpace(f) != f || seen[f] {
			return fmt.Errorf("invalid or duplicate semantic feature %q", f)
		}
		seen[f] = true
	}
	return nil
}

func (c Capabilities) Validate() error {
	if c.ContextWindow < 0 || c.MaxOutputTokens < 0 {
		return fmt.Errorf("negative capability limit")
	}
	return validateFeatures(c.Features)
}

func (r Requirements) Validate() error {
	if (r.InputTokens != nil && *r.InputTokens < 0) || (r.MaxOutputTokens != nil && *r.MaxOutputTokens < 0) {
		return fmt.Errorf("negative request token bound")
	}
	return validateFeatures(r.Features)
}

// Supports checks known bounds independently. Never add two untrusted token
// counts: subtraction after checking the input keeps the comparison in range.
func (c Capabilities) Supports(r Requirements) error {
	if err := r.Validate(); err != nil {
		return err
	}
	for _, wanted := range r.Features {
		found := false
		for _, supported := range c.Features {
			if supported == wanted {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("%w: %s", ErrUnsupportedSemantics, wanted)
		}
	}
	if c.MaxOutputTokens > 0 && r.MaxOutputTokens != nil && *r.MaxOutputTokens > c.MaxOutputTokens {
		return fmt.Errorf("%w: output token bound", ErrUnsupportedSemantics)
	}
	if c.ContextWindow > 0 {
		remaining := c.ContextWindow
		if r.InputTokens != nil {
			remaining -= *r.InputTokens
		}
		if remaining < 0 || r.MaxOutputTokens != nil && *r.MaxOutputTokens > remaining {
			return fmt.Errorf("%w: context token bound", ErrUnsupportedSemantics)
		}
	}
	return nil
}

// Restrict only narrows a template. A non-nil feature list replaces the allowed
// subset, while omitted features inherit. Explicit [] disables all features.
func (c Capabilities) Restrict(limit Capabilities) (Capabilities, error) {
	if err := c.Validate(); err != nil {
		return Capabilities{}, err
	}
	if err := limit.Validate(); err != nil {
		return Capabilities{}, err
	}
	result := c
	result.Features = append([]string(nil), c.Features...)
	if limit.Features != nil {
		if err := c.Supports(Requirements{Features: limit.Features}); err != nil {
			return Capabilities{}, err
		}
		result.Features = append([]string{}, limit.Features...)
	}
	if limit.ContextWindow > 0 && (result.ContextWindow == 0 || limit.ContextWindow < result.ContextWindow) {
		result.ContextWindow = limit.ContextWindow
	}
	if limit.MaxOutputTokens > 0 && (result.MaxOutputTokens == 0 || limit.MaxOutputTokens < result.MaxOutputTokens) {
		result.MaxOutputTokens = limit.MaxOutputTokens
	}
	return result, nil
}
