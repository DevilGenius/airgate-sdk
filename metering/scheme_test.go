package metering

import "testing"

func TestSchemeRejectsUndefinedDefaultsAndUnboundedDomains(t *testing.T) {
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
	s := Scheme{ID: "s", Version: 1, Dimensions: []string{"input"}, Attributes: map[string]Attribute{}}
	values := []string{"0", "1", "2", "3", "4", "5", "6", "7", "8", "9"}
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		s.Attributes[name] = Attribute{Values: values, Default: new("0")}
	}
	if err := s.Validate(); err == nil {
		t.Fatal("unbounded table accepted")
	}
}
