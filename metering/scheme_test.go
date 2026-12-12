package metering

import "testing"

func TestSchemeRejectsInvalidDomains(t *testing.T) {
	badDefault := "other"
	for _, s := range []Scheme{
		{ID: "s", Version: 1, Dimensions: []string{"input"}, Attributes: map[string]Attribute{"tier": {Values: []string{"a"}, Default: &badDefault}}},
		{ID: "s", Version: 1, Dimensions: []string{"input"}, CacheTTL: &CacheTTL{Values: []int64{300}, Default: 3600}},
		{ID: "s", Version: 1, Dimensions: []string{"input"}, Attributes: map[string]Attribute{"tier": {Values: []string{"a"}}}},
		{ID: "s", Version: 1, Dimensions: []string{"input"}, Attributes: map[string]Attribute{"tier": {Values: []string{"a", "a"}, Default: new("a")}}},
		{ID: "s", Version: 1, Dimensions: []string{"input"}, Attributes: map[string]Attribute{"tier": {Values: []string{"a"}, Default: new("a")}}, Observations: []string{"tier"}},
	} {
		if err := s.Validate(); err == nil {
			t.Fatalf("invalid scheme accepted: %+v", s)
		}
	}
}

func TestCanonicalSchemeIsIndependent(t *testing.T) {
	s := Scheme{ID: "s", Version: 1, Dimensions: []string{"output", "input"}, Observations: []string{"z", "a"},
		Attributes: map[string]Attribute{"tier": {Values: []string{"z", "a"}, Default: new("z")}},
		CacheTTL:   &CacheTTL{Values: []int64{3600, 300}, Default: 3600}}
	frozen := s.Canonical()
	if frozen.Dimensions[0] != "input" || frozen.Observations[0] != "a" || frozen.Attributes["tier"].Values[0] != "a" || frozen.CacheTTL.Values[0] != 300 {
		t.Fatal("not canonical", frozen)
	}
	*frozen.Attributes["tier"].Default = "a"
	delete(frozen.Attributes, "tier")
	frozen.CacheTTL.Default = 300
	if s.Dimensions[0] != "output" || s.Observations[0] != "z" || len(s.Attributes) != 1 || s.Attributes["tier"].Values[0] != "z" || *s.Attributes["tier"].Default != "z" || s.CacheTTL.Values[0] != 3600 || s.CacheTTL.Default != 3600 {
		t.Fatal("canonicalization mutated the provider definition", s)
	}
}
