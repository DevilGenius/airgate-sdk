package protocol

import (
	"errors"
	"math"
)

func (r *Request) validateOptions(tools map[string]bool) error {
	if choice := r.ToolChoice; choice != nil {
		switch choice.Mode {
		case ToolNamed:
			if choice.Name == "" || !tools[choice.Name] {
				return errors.New("named tool choice requires a declared tool")
			}
		case ToolAuto, ToolNone, ToolRequired:
			if choice.Name != "" {
				return errors.New("tool name is only valid for named choice")
			}
			if choice.Mode == ToolRequired && len(tools) == 0 {
				return errors.New("required tool choice has no tools")
			}
		default:
			return errors.New("unknown tool choice mode")
		}
	}
	if reasoning := r.Reasoning; reasoning != nil {
		switch reasoning.Mode {
		case "", ReasoningEnabled, ReasoningDisabled, ReasoningAdaptive:
		default:
			return errors.New("unknown reasoning mode")
		}
		if reasoning.Effort != nil && *reasoning.Effort == "" {
			return errors.New("explicit reasoning effort cannot be empty")
		}
		if reasoning.BudgetTokens != nil && *reasoning.BudgetTokens <= 0 {
			return errors.New("reasoning budget must be positive")
		}
		if reasoning.Mode == ReasoningDisabled && (reasoning.Effort != nil || reasoning.BudgetTokens != nil) {
			return errors.New("disabled reasoning cannot specify effort or budget")
		}
	}
	if sampling := r.Sampling; sampling != nil {
		if v := sampling.Temperature; v != nil && (math.IsNaN(*v) || math.IsInf(*v, 0) || *v < 0) {
			return errors.New("temperature must be finite and nonnegative")
		}
		if v := sampling.TopP; v != nil && (math.IsNaN(*v) || math.IsInf(*v, 0) || *v < 0 || *v > 1) {
			return errors.New("top_p must be between zero and one")
		}
		for _, stop := range sampling.Stop {
			if stop == "" {
				return errors.New("stop sequence cannot be empty")
			}
		}
	}
	if search := r.Search; search != nil {
		if !search.Enabled && (search.MaxCalls != nil || len(search.AllowedDomains) > 0 || len(search.BlockedDomains) > 0) {
			return errors.New("disabled search cannot carry search options")
		}
		if search.MaxCalls != nil && *search.MaxCalls <= 0 {
			return errors.New("search max_calls must be positive")
		}
		seen := map[string]bool{}
		for _, domain := range search.AllowedDomains {
			if domain == "" || seen[domain] {
				return errors.New("invalid allowed search domains")
			}
			seen[domain] = true
		}
		blocked := map[string]bool{}
		for _, domain := range search.BlockedDomains {
			if domain == "" || seen[domain] || blocked[domain] {
				return errors.New("conflicting or invalid blocked search domains")
			}
			blocked[domain] = true
		}
	}
	if r.ServiceTier != nil && *r.ServiceTier == "" {
		return errors.New("explicit service tier cannot be empty")
	}
	return validateCache(r.Cache)
}

func validateCache(cache *CacheControl) error {
	if cache == nil {
		return nil
	}
	if cache.Mode != CacheEnabled && cache.Mode != CacheDisabled {
		return errors.New("unknown cache mode")
	}
	if cache.Mode == CacheDisabled && (cache.TTLSeconds != nil || cache.Key != nil) {
		return errors.New("disabled cache cannot specify TTL or key")
	}
	if cache.TTLSeconds != nil && *cache.TTLSeconds <= 0 {
		return errors.New("requested cache TTL must be positive")
	}
	if cache.Key != nil && *cache.Key == "" {
		return errors.New("explicit cache key cannot be empty")
	}
	return nil
}

func (s OpaqueState) validate() error {
	if s.Origin.Protocol == "" || s.Origin.Protocol == "auto" || len(s.Data) == 0 {
		return errors.New("opaque state requires source protocol and nonempty data")
	}
	return nil
}

// Validate checks batch shape, not stream lifecycle. Per-response codecs own
// ordering, open block kinds and assembling partial tool arguments at block end.
func (o Output) Validate() error {
	mode, err := o.Mode()
	if err != nil {
		return err
	}
	if mode == Native {
		return nil
	}
	for _, event := range o.Semantic.Events {
		if err := event.Validate(); err != nil {
			return err
		}
	}
	return nil
}

func (e Event) Validate() error {
	if e.Kind == ResponseStart || e.Kind == ResponseEnd {
		if e.Content != nil || e.Delta != nil || e.ItemID != "" || e.ContentIndex != 0 {
			return errors.New("response event cannot carry block payload")
		}
		if e.Kind == ResponseStart && e.StopReason != "" {
			return errors.New("response start cannot carry stop reason")
		}
		return nil
	}
	if e.ItemID == "" || e.ContentIndex < 0 || e.StopReason != "" {
		return errors.New("invalid content event identity")
	}
	switch e.Kind {
	case ContentStart:
		if e.Content == nil || e.Delta != nil {
			return errors.New("content start requires content only")
		}
		// A stream may open a tool call before its JSON argument fragments arrive.
		content := *e.Content
		if call := content.ToolCall; call != nil && len(call.Arguments) == 0 {
			copy := *call
			copy.Arguments = []byte(`{}`)
			content.ToolCall = &copy
		}
		return content.validate(0)
	case ContentDelta:
		if e.Delta == nil || e.Content != nil {
			return errors.New("content delta requires typed delta only")
		}
		d := e.Delta
		switch d.Kind {
		case TextDelta, ReasoningTextDelta, ReasoningSummaryDelta, ToolArgumentsDelta:
			if d.Origin != nil {
				return errors.New("only signature delta carries an origin")
			}
		case SignatureDelta:
			if d.Origin == nil || d.Origin.Protocol == "" || d.Origin.Protocol == "auto" {
				return errors.New("signature delta requires source origin")
			}
		default:
			return errors.New("unknown semantic delta kind")
		}
		return nil
	case ContentEnd:
		if e.Content != nil || e.Delta != nil {
			return errors.New("content end cannot carry payload")
		}
		return nil
	default:
		return errors.New("unknown semantic event kind")
	}
}
