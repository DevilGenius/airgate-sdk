package execution

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"time"
)

// Failure is persisted in the attempt journal as well as sent over gRPC.
// The wire unit for RetryAfter is nanoseconds; v2 has no default duration unit.
type failureFields Failure

type failureJSON struct {
	failureFields
	RetryAfter int64
}

func (f Failure) MarshalJSONTo(enc *jsontext.Encoder) error {
	return json.MarshalEncode(enc, failureJSON{failureFields(f), int64(f.RetryAfter)})
}

func (f *Failure) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	var wire failureJSON
	if err := json.UnmarshalDecode(dec, &wire); err != nil {
		return err
	}
	*f = Failure(wire.failureFields)
	f.RetryAfter = time.Duration(wire.RetryAfter)
	return nil
}
