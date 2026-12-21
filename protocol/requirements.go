package protocol

import (
	"sort"
	"strings"
)

// RequirementsOf extracts common semantic needs once after decoding. Token
// counting remains the ingress tokenizer's responsibility; it must not guess
// input length from byte counts. Concrete option values still require codecs.
func RequirementsOf(request Request) (Requirements, error) {
	if err := (Input{Semantic: &request}).Validate(); err != nil {
		return Requirements{}, err
	}
	features := map[string]bool{}
	add := func(name string, present bool) {
		if present {
			features[name] = true
		}
	}
	add("tools", len(request.Tools) > 0)
	add("tool_choice", request.ToolChoice != nil)
	add("parallel_tools", request.ParallelToolCalls != nil)
	add("disable_parallel_tools", request.ParallelToolCalls != nil && !*request.ParallelToolCalls)
	add("structured_output", len(request.OutputSchema) > 0)
	add("reasoning", request.Reasoning != nil)
	add("sampling", request.Sampling != nil)
	add("search", request.Search != nil)
	add("cache_control", request.Cache != nil)
	add("service_tier", request.ServiceTier != nil)
	add("extensions", len(request.Extensions) > 0)
	var content func([]Content)
	content = func(items []Content) {
		for _, c := range items {
			add("reasoning", c.Reasoning != nil)
			add("signed_state", c.Signature != nil)
			add("sealed_state", c.Reasoning != nil && c.Reasoning.Sealed != nil)
			add("search", c.SearchCall != nil || c.SearchResult != nil)
			add("citations", len(c.Citations) > 0)
			add("cache_control", c.Cache != nil)
			add("extensions", c.Extension != nil)
			add("tools", c.ToolCall != nil || c.ToolResult != nil)
			if c.Media != nil {
				kind := strings.ToLower(strings.SplitN(c.Media.MIMEType, "/", 2)[0])
				switch kind {
				case "image", "audio", "video":
					add(kind, true)
				default:
					add("media", true)
				}
			}
			if c.ToolResult != nil {
				content(c.ToolResult.Content)
			}
		}
	}
	for _, m := range request.Messages {
		content(m.Content)
	}
	for _, t := range request.Tools {
		add("cache_control", t.Cache != nil)
		add("strict_tools", t.Strict != nil)
	}
	result := Requirements{}
	if request.MaxOutputTokens != nil {
		value := *request.MaxOutputTokens
		result.MaxOutputTokens = &value
	}
	for feature := range features {
		result.Features = append(result.Features, feature)
	}
	sort.Strings(result.Features)
	return result, nil
}
