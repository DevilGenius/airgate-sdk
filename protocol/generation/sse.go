package generation

import (
	"bufio"
	"bytes"
	"errors"
	"io"
)

const MaxSSEFrame = 4 << 20

// MaxMediaBody includes the JSON/base64 representation, not decoded pixels.
const MaxMediaBody = 96 << 20

// SSEReader frames upstream HTTP generation streams. Terminal semantics and
// metering are protocol-specific; a transport EOF never implies completion.
type SSEReader struct {
	lines *bufio.Scanner
	limit int
}

func NewSSEReader(r io.Reader) *SSEReader { return newSSEReader(r, MaxSSEFrame) }

// NewMediaSSEReader allows one inline image in a Responses event without
// increasing the default frame budget for text-only streams.
func NewMediaSSEReader(r io.Reader) *SSEReader { return newSSEReader(r, MaxMediaBody) }

func newSSEReader(r io.Reader, limit int) *SSEReader {
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 64<<10), limit)
	return &SSEReader{lines: s, limit: limit}
}

// Read returns one complete LF-normalized frame including metadata, and the
// joined data fields. Both slices remain valid after the next call.
func (r *SSEReader) Read() (frame, data []byte, err error) {
	for r.lines.Scan() {
		line := r.lines.Bytes()
		if len(frame)+len(line)+1 > r.limit {
			return nil, nil, errors.New("SSE event exceeds limit")
		}
		if len(line) == 0 && len(frame) == 0 {
			continue
		}
		if len(line) != 0 && line[0] != ':' && !bytes.HasPrefix(line, []byte("data:")) && !bytes.HasPrefix(line, []byte("event:")) && !bytes.HasPrefix(line, []byte("id:")) && !bytes.HasPrefix(line, []byte("retry:")) {
			return nil, nil, errors.New("unexpected generation SSE field")
		}
		frame = append(frame, line...)
		frame = append(frame, '\n')
		if len(line) == 0 {
			return frame, SSEData(frame), nil
		}
	}
	if err := r.lines.Err(); err != nil {
		return nil, nil, err
	}
	if len(frame) != 0 {
		return nil, nil, io.ErrUnexpectedEOF
	}
	return nil, nil, io.EOF
}

// SSEData joins the data lines of a complete frame, ignoring SSE metadata.
func SSEData(frame []byte) []byte {
	var data []byte
	var joined []byte
	for line := range bytes.SplitSeq(frame, []byte("\n")) {
		value, ok := bytes.CutPrefix(line, []byte("data:"))
		if !ok {
			continue
		}
		value = bytes.TrimPrefix(bytes.TrimSuffix(value, []byte("\r")), []byte(" "))
		if data == nil {
			data = value
			continue
		}
		if joined == nil {
			joined = append(joined, data...)
		}
		joined = append(joined, '\n')
		joined = append(joined, value...)
	}
	if joined != nil {
		return joined
	}
	return data
}
