package generation

import (
	"encoding/json"
	"errors"
	"slices"

	"github.com/DevilGenius/airgate-sdk/protocol"
)

// These are the formats implemented by this codec, not a closed list of
// protocol IDs allowed by the execution contract. Path order is stable for
// discovery signatures.
var paths = map[protocol.ID][]string{
	"chat":      {"/v1/chat/completions"},
	"responses": {"/v1/responses", "/responses"},
	"messages":  {"/v1/messages"},
}

func HTTPPaths(id protocol.ID) []string { return slices.Clone(paths[id]) }

func StandardPaths() map[string]protocol.ID {
	result := make(map[string]protocol.ID)
	for id, names := range paths {
		for _, name := range names {
			result[name] = id
		}
	}
	return result
}

func Standard(i protocol.Interface) bool {
	return i.Operation == "generate" && i.Transport == "http" && paths[i.Protocol] != nil
}

// ReadEffort extracts the wire value. Ranking, ceilings and minimums are
// routing policy and are not applied here.
func ReadEffort(id protocol.ID, fields map[string]json.RawMessage) (string, error) {
	var value string
	var err error
	switch id {
	case "responses", "messages":
		key := "reasoning"
		if id == "messages" {
			key = "output_config"
		}
		if raw := fields[key]; raw != nil {
			var opts struct {
				Effort string `json:"effort"`
			}
			err = json.Unmarshal(raw, &opts)
			value = opts.Effort
		}
	case "chat":
		if raw := fields["reasoning_effort"]; raw != nil {
			err = json.Unmarshal(raw, &value)
		}
	}
	if err != nil {
		return "", errors.New("invalid reasoning options")
	}
	return value, nil
}

func SupportsEffort(i protocol.Interface, caps protocol.Capabilities, effort string) bool {
	if effort == "" {
		return true
	}
	if !Standard(i) || effort != "none" && !slices.Contains(caps.Features, "reasoning") {
		return false
	}
	return i.Protocol != "messages" || slices.Contains([]string{"low", "medium", "high", "max"}, effort)
}

// ConversionFor supplies a bounded default only where the wire protocol
// requires an explicit output limit. Never replace a client-specified value.
func ConversionFor(id protocol.ID, caps protocol.Capabilities, req protocol.Requirements) Conversion {
	var opts Conversion
	if id == "messages" && req.MaxOutputTokens == nil {
		opts.MaxOutput = caps.MaxOutputTokens
		if n := caps.ContextWindow; n > 0 && (opts.MaxOutput == 0 || n < opts.MaxOutput) {
			opts.MaxOutput = n
		}
	}
	return opts
}
