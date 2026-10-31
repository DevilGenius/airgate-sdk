package metering

import (
	"errors"
	"fmt"
)

const TTLAttribute = "cache_ttl_seconds"

// Attribute defines a finite pricing domain. Nil Default makes it required;
// an explicit default must be in Values. No inferred standard/ordinary tier.
type Attribute struct {
	Values  []string `json:"values"`
	Default *string  `json:"default,omitempty"`
}

type CacheTTL struct {
	Values  []int64 `json:"values"`
	Default int64   `json:"default"`
}

// Scheme is supplied by the metering implementation, not by editable prices.
// All combinations of declared attributes are valid; Compile must price them
// all. Quantities remain continuous and are not enumerated.
type Scheme struct {
	ID           string               `json:"id"`
	Version      int                  `json:"version"`
	Dimensions   []string             `json:"dimensions"`
	Attributes   map[string]Attribute `json:"attributes,omitempty"`
	Observations []string             `json:"observations,omitempty"`
	CacheTTL     *CacheTTL            `json:"cache_ttl,omitempty"`
}

func (s Scheme) Validate() error {
	if s.ID == "" || s.Version < 1 || len(s.Dimensions) == 0 || len(s.Dimensions) > 128 {
		return errors.New("invalid metering scheme identity or dimensions")
	}
	dimensions := map[string]bool{}
	for _, d := range s.Dimensions {
		if d == "" || dimensions[d] {
			return fmt.Errorf("invalid or duplicate dimension %q", d)
		}
		dimensions[d] = true
	}
	if len(s.Attributes) > 8 {
		return errors.New("too many pricing attributes")
	}
	combinations := 1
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
		if a.Default != nil && !seen[*a.Default] {
			return fmt.Errorf("default outside domain for %s", name)
		}
		combinations *= len(a.Values)
		if combinations > 4096 {
			return errors.New("pricing domain exceeds 4096 combinations")
		}
	}
	seenObservations := map[string]bool{}
	for _, name := range s.Observations {
		_, priced := s.Attributes[name]
		if name == "" || name == TTLAttribute || priced || seenObservations[name] {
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
		combinations *= len(ttl.Values)
	}
	if combinations > 4096 || combinations*len(s.Dimensions) > 65536 {
		return errors.New("compiled price table exceeds limit")
	}
	return nil
}
