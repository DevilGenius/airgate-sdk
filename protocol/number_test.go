package protocol

import (
	"encoding/json/v2"
	"testing"
)

func TestPreserveNumbers(t *testing.T) {
	const raw = `{"values":[9007199254740993,1.2300,1e+1000,-0,"42",false,null]}`
	var obj map[string]any
	if err := json.Unmarshal([]byte(raw), &obj, PreserveNumbers()); err != nil {
		t.Fatal(err)
	}
	values := obj["values"].([]any)
	if values[0] != JSONNumber("9007199254740993") || values[4] != "42" {
		t.Fatal("number precision or JSON type lost")
	}
	out, err := json.Marshal(obj)
	if err != nil || string(out) != raw {
		t.Fatalf("numeric literals changed: %s (%v)", out, err)
	}
	if err := json.Unmarshal([]byte(`{"x":1,"x":2}`), &obj, PreserveNumbers()); err == nil {
		t.Fatal("duplicate names must still be rejected")
	}
}
