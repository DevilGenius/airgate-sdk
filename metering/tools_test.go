package metering

import "testing"

func TestOptionalToolDimensions(t *testing.T) {
	s := Scheme{ID: "test", Version: 1, Dimensions: TokenDimensions(), OptionalDimensions: []string{SearchRequests, OutputImages}}
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	c := s.Canonical()
	if c.OptionalDimensions[0] != OutputImages || s.OptionalDimensions[0] != SearchRequests {
		t.Fatal("not canonical or aliased")
	}
	for _, dims := range [][]string{{"unknown"}, {"input"}, {SearchRequests, SearchRequests}} {
		s.OptionalDimensions = dims
		if s.Validate() == nil {
			t.Fatal("accepted", dims)
		}
	}
	s.Dimensions, s.OptionalDimensions = []string{OutputImages}, []string{OutputImages}
	if s.Validate() == nil {
		t.Fatal("dimension can be billed twice")
	}
}
