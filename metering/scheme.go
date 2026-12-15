package metering

import (
	"errors"
	"fmt"
	"maps"
	"slices"
)

const TTLAttribute = "cache_ttl_seconds"

// Attribute defines a finite pricing domain. Every selector must declare
// its fallback explicitly; domain ordering is never pricing policy.
type Attribute struct {
	Values  []string `json:"values"`
	Default *string  `json:"default"`
}

type CacheTTL struct {
	Values  []int64 `json:"values"`
	Default int64   `json:"default"`
}

// Scheme is supplied by the metering implementation, not by editable prices.
// All combinations of declared attributes are valid. The consumer decides
// how to represent and bound its compiled price table.
type Scheme struct {
	ID         string   `json:"id"`
	Version    int      `json:"version"`
	Dimensions []string `json:"dimensions"`
	// Sparse, additive tool counters. Complete implies that absent counters
	// are zero. Unavailable or ambiguous evidence must make usage incomplete.
	OptionalDimensions []string             `json:"optional_dimensions,omitempty"`
	Attributes         map[string]Attribute `json:"attributes,omitempty"`
	Observations       []string             `json:"observations,omitempty"`
	CacheTTL           *CacheTTL            `json:"cache_ttl,omitzero"`
}

// Canonical returns an independent definition for discovery and pricing.
// Domain order is immaterial; explicit defaults remain part of the identity.
func (s Scheme) Canonical() Scheme {
	s.Dimensions = slices.Clone(s.Dimensions)
	s.OptionalDimensions = slices.Clone(s.OptionalDimensions)
	slices.Sort(s.OptionalDimensions)
	s.Observations = slices.Clone(s.Observations)
	slices.Sort(s.Dimensions)
	slices.Sort(s.Observations)
	s.Attributes = maps.Clone(s.Attributes)
	for key, a := range s.Attributes {
		a.Values = slices.Clone(a.Values)
		slices.Sort(a.Values)
		if a.Default != nil {
			a.Default = new(*a.Default)
		}
		s.Attributes[key] = a
	}
	if ttl := s.CacheTTL; ttl != nil {
		s.CacheTTL = &CacheTTL{Default: ttl.Default, Values: slices.Clone(ttl.Values)}
		slices.Sort(s.CacheTTL.Values)
	}
	return s
}

func (s Scheme) Validate() error {
	if s.ID == "" || s.Version < 1 || len(s.Dimensions) == 0 || len(s.Dimensions)+len(s.OptionalDimensions) > 128 {
		return errors.New("invalid metering scheme identity or dimensions")
	}
	dimensions := map[string]bool{}
	for _, d := range s.Dimensions {
		if d == "" || dimensions[d] {
			return fmt.Errorf("invalid or duplicate dimension %q", d)
		}
		dimensions[d] = true
	}
	for _, d := range s.OptionalDimensions {
		if _, known := ToolForDimension(d); !known || dimensions[d] {
			return fmt.Errorf("invalid or duplicate optional dimension %q", d)
		}
		dimensions[d] = true
	}
	if len(s.Attributes) > 8 {
		return errors.New("too many pricing attributes")
	}
	for name, a := range s.Attributes {
		if name == "" || name == TTLAttribute || len(a.Values) == 0 || len(a.Values) > 128 {
			return fmt.Errorf("invalid attribute domain %q", name)
		}
		seen := map[string]bool{}
		for _, v := range a.Values {
			if seen[v] {
				return fmt.Errorf("duplicate value in %s", name)
			}
			seen[v] = true
		}
		if a.Default == nil || !seen[*a.Default] {
			return fmt.Errorf("explicit default within domain required for %s", name)
		}
	}
	seenObservations := map[string]bool{}
	for _, name := range s.Observations {
		_, priced := s.Attributes[name]
		if name == "" || name == TTLAttribute || priced || seenObservations[name] || slices.Contains(s.OptionalDimensions, name) {
			return fmt.Errorf("invalid observation attribute %q", name)
		}
		seenObservations[name] = true
	}
	if ttl := s.CacheTTL; ttl != nil {
		if len(ttl.Values) == 0 || len(ttl.Values) > 128 {
			return errors.New("invalid TTL domain")
		}
		seen := map[int64]bool{}
		for _, v := range ttl.Values {
			if v <= 0 || seen[v] {
				return errors.New("invalid or duplicate TTL")
			}
			seen[v] = true
		}
		if !seen[ttl.Default] {
			return errors.New("TTL default outside domain")
		}
	}
	return nil
}
