package metering

import (
	"encoding/json/v2"
	"strings"
	"testing"
)

func TestCacheTTLSerialization(t *testing.T) {
	data, err := json.Marshal(Measurement{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "cache_ttl_seconds") {
		t.Fatal("default TTL must be omitted")
	}
	ttl := int64(3600)
	data, err = json.Marshal(Measurement{CacheTTLSeconds: &ttl})
	if err != nil {
		t.Fatal(err)
	}
	var decoded Measurement
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.CacheTTLSeconds == nil || *decoded.CacheTTLSeconds != ttl {
		t.Fatal("TTL lost in transport")
	}
}

func TestCacheTTLValidation(t *testing.T) {
	if err := (Measurement{}).ValidateCacheTTL(); err != nil {
		t.Fatal(err)
	}
	for _, ttl := range []int64{-1, 0, 300, 3600} {
		err := (Measurement{CacheTTLSeconds: &ttl}).ValidateCacheTTL()
		if (err != nil) != (ttl <= 0) {
			t.Fatalf("TTL %d: %v", ttl, err)
		}
	}
}
