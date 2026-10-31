package metering

// TokensV1 uses exclusive buckets. Reasoning is a subset of output and must not
// be added again. Providers with image/audio sub-meters need a distinct scheme.
const TokensV1 = "tokens"

func TokenDimensions() []string {
	return []string{"input", "output", "cache_read", "cache_write"}
}
