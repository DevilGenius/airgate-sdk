package protocol

import (
	"encoding/json"
	"errors"
)

func (i Input) Validate() error {
	mode, err := i.Mode()
	if err != nil {
		return err
	}
	if mode == Native {
		return nil
	}
	r := i.Semantic
	if r.MaxOutputTokens != nil && *r.MaxOutputTokens <= 0 {
		return errors.New("max_output_tokens must be positive")
	}
	if len(r.OutputSchema) > 0 && !json.Valid(r.OutputSchema) {
		return errors.New("invalid output schema")
	}
	for _, m := range r.Messages {
		if m.Role == "" {
			return errors.New("message role required")
		}
		for _, c := range m.Content {
			if err := c.validate(0); err != nil {
				return err
			}
		}
	}
	names := map[string]bool{}
	for _, tool := range r.Tools {
		if tool.Name == "" || names[tool.Name] || !json.Valid(tool.InputSchema) {
			return errors.New("invalid or duplicate tool declaration")
		}
		names[tool.Name] = true
		if err := validateCache(tool.Cache); err != nil {
			return err
		}
	}
	if err := r.validateOptions(names); err != nil {
		return err
	}
	for _, extension := range r.Extensions {
		if err := extension.validate(); err != nil {
			return err
		}
	}
	return nil
}

func (e Extension) validate() error {
	if e.Origin == "" || e.Name == "" || !json.Valid(e.Data) {
		return errors.New("extension requires origin, name and valid payload")
	}
	return nil
}

func (c Content) validate(depth int) error {
	if depth > 16 {
		return errors.New("content nesting exceeds limit")
	}
	count := 0
	if c.Text != nil {
		count++
	}
	if c.Media != nil {
		count++
	}
	if c.ToolCall != nil {
		count++
	}
	if c.ToolResult != nil {
		count++
	}
	if c.Extension != nil {
		count++
	}
	if c.Reasoning != nil {
		count++
	}
	if c.SearchCall != nil {
		count++
	}
	if c.SearchResult != nil {
		count++
	}
	if count != 1 {
		return errors.New("content requires exactly one representation")
	}
	if err := validateCache(c.Cache); err != nil {
		return err
	}
	if c.Signature != nil {
		if err := c.Signature.validate(); err != nil {
			return err
		}
	}
	for _, citation := range c.Citations {
		if citation.SourceID == "" && citation.URL == "" {
			return errors.New("citation requires source identity or URL")
		}
	}
	if r := c.Reasoning; r != nil {
		if r.Text == nil && r.Summary == nil && r.Sealed == nil {
			return errors.New("reasoning requires text, summary or sealed state")
		}
		if r.Sealed != nil {
			if err := r.Sealed.validate(); err != nil {
				return err
			}
		}
	}
	if s := c.SearchCall; s != nil {
		if s.ID == "" || s.Query == "" {
			return errors.New("search call requires ID and query")
		}
	}
	if s := c.SearchResult; s != nil {
		if s.CallID == "" {
			return errors.New("search result requires call ID")
		}
		seen := map[string]bool{}
		for _, hit := range s.Hits {
			if hit.ID == "" || hit.URL == "" || seen[hit.ID] {
				return errors.New("invalid or duplicate search hit")
			}
			seen[hit.ID] = true
		}
	}
	if m := c.Media; m != nil {
		if m.MIMEType == "" || (m.URI == "") == (len(m.Data) == 0) {
			return errors.New("media requires MIME type and exactly one source")
		}
	}
	if call := c.ToolCall; call != nil {
		if call.ID == "" || call.Name == "" || !json.Valid(call.Arguments) {
			return errors.New("invalid complete tool call")
		}
	}
	if result := c.ToolResult; result != nil {
		if result.CallID == "" {
			return errors.New("tool result requires call identity")
		}
		for _, nested := range result.Content {
			if err := nested.validate(depth + 1); err != nil {
				return err
			}
		}
	}
	if c.Extension != nil {
		return c.Extension.validate()
	}
	return nil
}
