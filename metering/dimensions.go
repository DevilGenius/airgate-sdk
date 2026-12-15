package metering

// These are consumption identifiers, not protocols or an exhaustive enum.
// A versioned scheme selects the dimensions it supports and their relationships.
const (
	InputImages          = "input_images"
	OutputImages         = "output_images"
	InputImageTokens     = "input_image_tokens"
	OutputImageTokens    = "output_image_tokens"
	InputVideos          = "input_videos"
	OutputVideos         = "output_videos"
	InputVideoTokens     = "input_video_tokens"
	OutputVideoTokens    = "output_video_tokens"
	InputAudioSeconds    = "input_audio_seconds"
	OutputAudioSeconds   = "output_audio_seconds"
	InputAudioTokens     = "input_audio_tokens"
	OutputAudioTokens    = "output_audio_tokens"
	InputVideoSeconds    = "input_video_seconds"
	OutputVideoSeconds   = "output_video_seconds"
	InputVideoFrames     = "input_video_frames"
	OutputVideoFrames    = "output_video_frames"
	GenerationRequests   = "generation_requests"
	SearchRequests       = "search_requests"
	FileSearchRequests   = "file_search_requests"
	WebFetchRequests     = "web_fetch_requests"
	CodeInterpreterCalls = "code_interpreter_calls"
	MCPCalls             = "mcp_calls"
)

type Unit string

const (
	Tokens   Unit = "tokens"
	Images   Unit = "images"
	Videos   Unit = "videos"
	Seconds  Unit = "seconds"
	Frames   Unit = "frames"
	Requests Unit = "requests"
)

// StandardUnit establishes units without guessing which meters are billable.
// Audio seconds/tokens and video seconds/frames can be alternative meters;
// inclusion and exclusion are defined by the selected scheme, not summed by
// default. Search requests count upstream-metered operations, not result rows.
func StandardUnit(dimension string) (Unit, bool) {
	switch dimension {
	case "input", "output", "cache_read", "cache_write", InputAudioTokens, OutputAudioTokens, InputImageTokens, OutputImageTokens, InputVideoTokens, OutputVideoTokens:
		return Tokens, true
	case InputImages, OutputImages:
		return Images, true
	case InputVideos, OutputVideos:
		return Videos, true
	case InputAudioSeconds, OutputAudioSeconds, InputVideoSeconds, OutputVideoSeconds:
		return Seconds, true
	case InputVideoFrames, OutputVideoFrames:
		return Frames, true
	case GenerationRequests, SearchRequests, FileSearchRequests, WebFetchRequests, CodeInterpreterCalls, MCPCalls:
		return Requests, true
	default:
		return "", false
	}
}
