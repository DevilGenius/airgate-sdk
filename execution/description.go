package execution

import (
	"fmt"
	"path"
	"strings"

	"github.com/DevilGenius/airgate-sdk/protocol"
)

// Validate runs once on capability discovery, not on every upstream attempt.
func (d Description) Validate() error {
	if d.ContractVersion != ContractVersion {
		return fmt.Errorf("plugin execution contract v%d does not match required v%d", d.ContractVersion, ContractVersion)
	}
	type schemeKey struct {
		id      string
		version int
	}
	schemes := map[schemeKey]bool{}
	for _, s := range d.MeterSchemes {
		if err := s.Validate(); err != nil {
			return err
		}
		key := schemeKey{s.ID, s.Version}
		if schemes[key] {
			return fmt.Errorf("duplicate meter scheme %s/%d", s.ID, s.Version)
		}
		schemes[key] = true
	}
	ids := map[string]bool{}
	for _, t := range d.Templates {
		if t.ID == "" || t.AccountType == "" || ids[t.ID] || len(t.Interfaces) == 0 {
			return fmt.Errorf("invalid or duplicate template %q", t.ID)
		}
		ids[t.ID] = true
		seen := map[protocol.Interface]bool{}
		for _, e := range t.Interfaces {
			paths := map[string]bool{}
			for _, p := range e.HTTPPaths {
				if e.Transport != "http" || !strings.HasPrefix(p, "/") || path.Clean(p) != p || strings.ContainsAny(p, "?#\\\r\n") || p == "/" || paths[p] {
					return fmt.Errorf("template %s: invalid native HTTP path", t.ID)
				}
				paths[p] = true
			}
			if err := e.BaseURLRule.validate(); err != nil {
				return fmt.Errorf("template %s: %w", t.ID, err)
			}
			if err := e.Capabilities.Validate(); err != nil {
				return fmt.Errorf("template %s: %w", t.ID, err)
			}
			if !schemes[schemeKey{e.MeterScheme, e.MeterVersion}] {
				return fmt.Errorf("template %s: unresolved endpoint meter scheme", t.ID)
			}
			if err := e.Interface.Validate(); err != nil {
				return fmt.Errorf("template %s: %w", t.ID, err)
			}
			if seen[e.Interface] {
				return fmt.Errorf("template %s: duplicate interface", t.ID)
			}
			seen[e.Interface] = true
		}
	}
	return nil
}
