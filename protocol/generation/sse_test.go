package generation

import (
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func TestSSEReaderFraming(t *testing.T) {
	const body = "\r\n: keepalive\r\n\r\nid: 42\r\nevent: update\r\ndata: {\r\ndata:  \"value\":1}\r\n\r\ndata: [DONE]\n\n"
	r := NewSSEReader(iotest.OneByteReader(strings.NewReader(body)))
	frame, payload, err := r.Read()
	if err != nil || string(frame) != ": keepalive\n\n" || payload != nil {
		t.Fatal(string(frame), payload, err)
	}
	frame, payload, err = r.Read()
	if err != nil || !strings.HasPrefix(string(frame), "id: 42\nevent: update\n") || string(payload) != "{\n \"value\":1}" {
		t.Fatal(string(frame), string(payload), err)
	}
	if _, p, err := r.Read(); err != nil || string(p) != "[DONE]" || !strings.HasPrefix(string(frame), "id: 42") {
		t.Fatal(string(p), err)
	}
	if _, _, err := r.Read(); err != io.EOF {
		t.Fatal(err)
	}
}

func TestSSEFrameBudget(t *testing.T) {
	if NewSSEReader(strings.NewReader("")).limit != MaxMediaBody {
		t.Fatal("inconsistent event limits")
	}
	const limit = 1024
	body := "data: " + strings.Repeat("A", limit-8) + "\n\n"
	frame, data, err := newSSEReader(strings.NewReader(body), limit).Read()
	if err != nil || len(data) != limit-8 || len(frame) != limit {
		t.Fatal(len(frame), len(data), err)
	}
	if _, _, err := newSSEReader(strings.NewReader(body), limit-1).Read(); err == nil {
		t.Fatal("accepted an oversized event")
	}
}

func TestSSEReaderRejectsInvalidFrames(t *testing.T) {
	for _, body := range []string{"data: [DONE]", "data: [DONE]\n", "<html>\n\n", strings.Repeat("data: hello\n", 100) + "\n"} {
		if frame, _, err := newSSEReader(strings.NewReader(body), 1024).Read(); err == nil || errors.Is(err, io.EOF) || frame != nil {
			t.Fatalf("invalid frame accepted (%d bytes): %v", len(body), err)
		}
	}
}
