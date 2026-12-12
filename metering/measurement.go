// Package metering defines consumption facts without execution or pricing policy.
package metering

import "errors"

type Measurement struct {
	Scheme  string `json:"scheme"`
	Version int    `json:"version"`
	// Items partition consumption by pricing attributes. They are not repeated
	// cumulative snapshots; each consumed quantity appears exactly once.
	Items []Item `json:"items"`
	// Incomplete measurements can still carry billable quantities. Never
	// synthesize zero observations for counters the provider did not report.
	Complete bool `json:"complete"`
	// One optional retention duration for this measurement, in seconds.
	// Omission selects the configured default; explicit values must be positive.
	CacheTTLSeconds *int64 `json:"cache_ttl_seconds,omitempty"`
}

// Item groups disjoint quantities with identical pricing attributes. Quantities
// are decimal strings in scheme-defined units, never money. Missing is unknown,
// not zero. Heterogeneous image/video outputs use multiple items, not extra
// media-specific fields. Cache TTL remains measurement-wide.
type Item struct {
	Dimensions map[string]string `json:"dimensions"`
	Attributes map[string]string `json:"attributes,omitempty"`
}

func (m Measurement) ValidateCacheTTL() error {
	if m.CacheTTLSeconds != nil && *m.CacheTTLSeconds <= 0 {
		return errors.New("cache_ttl_seconds must be positive when supplied")
	}
	return nil
}
