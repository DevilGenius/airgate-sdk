// Package generation provides native endpoint declarations, token metering
// and wire primitives shared by gateway executors. It never translates APIs.
package generation

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"

	"github.com/DevilGenius/airgate-sdk/protocol"
)

// HTTPPaths returns a fresh slice; path order is part of the plugin contract.
func HTTPPaths(id protocol.ID) []string {
	switch id {
	case "chat":
		return []string{"/v1/chat/completions"}
	case "responses":
		return []string{"/v1/responses", "/responses"}
	case "messages":
		return []string{"/v1/messages"}
	case "gemini":
		return []string{"/v1beta/models/:generateContent", "/v1beta/models/:streamGenerateContent"}
	default:
		return nil
	}
}

// OutputLimit distinguishes an omitted or null control from a positive
// integer, and rejects ambiguous aliases before provider-specific rewrites.
func OutputLimit(fields map[string]jsontext.Value) (string, *int64, error) {
	var name string
	var value *int64
	for _, key := range []string{"max_tokens", "max_completion_tokens", "max_output_tokens"} {
		v, ok := fields[key]
		if !ok || bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			continue
		}
		if name != "" {
			return "", nil, errors.New("conflicting token limits")
		}
		var n int64
		if json.Unmarshal(v, &n) != nil || n <= 0 {
			return "", nil, errors.New("output token limit must be a positive integer")
		}
		name, value = key, &n
	}
	return name, value, nil
}
