package generation

import (
	"github.com/DevilGenius/airgate-sdk/metering"
	"github.com/DevilGenius/airgate-sdk/protocol"
)

// Token contracts for standard client protocols. These describe quantities,
// not rates or model identities. Execution endpoints declare their own meter.
const (
	ChatTokens         = "openai.api.tokens"
	MessagesTokens     = "claude.messages.tokens"
	GeminiTokens       = "google.gemini.tokens"
	DefaultServiceTier = "default"
)

// TokenMeter returns a fresh definition; no gateway needs to be installed for
// a client to use a bridged ingress protocol.
func TokenMeter(id protocol.ID) metering.Scheme {
	switch id {
	case "chat", "responses":
		return metering.Scheme{ID: ChatTokens, Version: 1, Dimensions: metering.TokenDimensions(),
			Attributes:         map[string]metering.Attribute{"service_tier": {Values: []string{DefaultServiceTier, "priority", "flex", "scale"}, Default: new(DefaultServiceTier)}},
			OptionalDimensions: []string{metering.OutputImages, metering.SearchRequests, metering.FileSearchRequests, metering.CodeInterpreterCalls, metering.MCPCalls},
			Observations:       []string{"reasoning_tokens", "total_tokens", metering.InputImageTokens, metering.OutputImageTokens, metering.InputAudioTokens, metering.OutputAudioTokens, "image_size"}}
	case "messages":
		return metering.Scheme{ID: MessagesTokens, Version: 1, Dimensions: metering.TokenDimensions(),
			OptionalDimensions: []string{metering.SearchRequests, metering.WebFetchRequests},
			CacheTTL:           &metering.CacheTTL{Values: []int64{300, 3600}, Default: 300}}
	case "gemini":
		return metering.Scheme{ID: GeminiTokens, Version: 1, Dimensions: metering.TokenDimensions(),
			OptionalDimensions: []string{metering.OutputImages, metering.SearchRequests, metering.CodeInterpreterCalls},
			Observations:       []string{"reasoning_tokens", "total_tokens"}}
	default:
		return metering.Scheme{}
	}
}
