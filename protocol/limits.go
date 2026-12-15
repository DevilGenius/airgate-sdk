package protocol

const (
	// MaxPayloadBytes applies to one encoded document, SSE event or execution
	// JSON value. Inline media and continuation bytes count after base64.
	MaxPayloadBytes = 112 << 20
	// MaxMessageBytes includes the complete protobuf envelope and metadata.
	MaxMessageBytes = 128 << 20
)
