package metering

// Only provider-executed operations with measurable evidence have a billing
// dimension. A client-side function call is not proof that it ran.
var toolDimensions = map[string]string{
	"image_generation": OutputImages,
	"web_search":       SearchRequests,
	"file_search":      FileSearchRequests,
	"web_fetch":        WebFetchRequests,
	"code_interpreter": CodeInterpreterCalls,
	"mcp":              MCPCalls,
}

func ToolDimension(tool string) (string, bool) {
	d, ok := toolDimensions[tool]
	return d, ok
}

func ToolForDimension(dimension string) (string, bool) {
	for tool, d := range toolDimensions {
		if d == dimension {
			return tool, true
		}
	}
	return "", false
}
