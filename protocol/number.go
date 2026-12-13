package protocol

import (
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
)

// JSONNumber implements the v2 streaming interfaces and is recognized by JSON Schema
// validators. Keep the original spelling, including exponents and large IDs.
type JSONNumber = json.Number

var preserveNumbers = jsonv2.WithUnmarshalers(jsonv2.UnmarshalFromFunc(func(dec *jsontext.Decoder, dst *any) error {
	if dec.PeekKind() != jsontext.KindNumber {
		return errors.ErrUnsupported
	}
	raw, err := dec.ReadValue()
	if err == nil {
		*dst = JSONNumber(raw)
	}
	return err
}))

// PreserveNumbers decodes numbers in any values as JSONNumber rather than float64.
func PreserveNumbers() jsonv2.Options { return preserveNumbers }
