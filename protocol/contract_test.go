package protocol

import "testing"

func TestInputRepresentations(t *testing.T) {
	for _, input := range []Input{{}, {Native: &RawRequest{}, Semantic: &Request{}}} {
		if err := input.Validate(); err == nil {
			t.Fatal("ambiguous input accepted")
		}
	}
	for _, input := range []Input{{Native: &RawRequest{}}, {Semantic: &Request{}}} {
		if err := input.Validate(); err != nil {
			t.Fatal(err)
		}
	}
	text := "hello"
	input := Input{Semantic: &Request{Messages: []Message{{Role: "user", Content: []Content{{Text: &text, Media: &Media{MIMEType: "image/png", URI: "test"}}}}}}}
	if err := input.Validate(); err == nil {
		t.Fatal("ambiguous content accepted")
	}
}

func TestOpenProtocolIdentifiers(t *testing.T) {
	i := Interface{Protocol: "custom-wire-v7", Operation: "custom-task", Transport: "custom-transport"}
	if err := i.Validate(); err != nil {
		t.Fatal(err)
	}
	i.Protocol = "auto"
	if err := i.Validate(); err == nil {
		t.Fatal("unresolved interface accepted")
	}
}

func TestMediaRequiresExactlyOneNonemptySource(t *testing.T) {
	for _, tc := range []struct {
		name  string
		media Media
		valid bool
	}{
		{"nil data", Media{MIMEType: "image/png"}, false},
		{"empty data", Media{MIMEType: "image/png", Data: []byte{}}, false},
		{"inline data", Media{MIMEType: "image/png", Data: []byte{1}}, true},
		{"URI only", Media{MIMEType: "image/png", URI: "https://example.com/image.png"}, true},
		{"URI with empty data", Media{MIMEType: "image/png", URI: "https://example.com/image.png", Data: []byte{}}, true},
		{"two sources", Media{MIMEType: "image/png", URI: "https://example.com/image.png", Data: []byte{1}}, false},
		{"missing MIME type", Media{Data: []byte{1}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := Input{Semantic: &Request{Messages: []Message{{Role: "user", Content: []Content{{Media: &tc.media}}}}}}
			if err := input.Validate(); (err == nil) != tc.valid {
				t.Fatalf("valid=%v, error=%v", tc.valid, err)
			}
		})
	}
}
