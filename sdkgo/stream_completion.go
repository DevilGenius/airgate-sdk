package sdk

import "net/http"

// BeginStreamCompletion marks the final protocol event before it is written.
// Only local HTTP writers that implement the marker observe it. Execution
// streams use Sink; Core owns the terminal-output barrier and settlement.
func BeginStreamCompletion(w http.ResponseWriter) {
	// Bound traversal instead of comparing interface values: a writer may be a
	// non-comparable value type. This also handles multi-wrapper cycles.
	for depth := 0; w != nil && depth < 32; depth++ {
		switch writer := w.(type) {
		case interface{ BeginStreamCompletion() }:
			writer.BeginStreamCompletion()
			return
		case interface{ Unwrap() http.ResponseWriter }:
			w = writer.Unwrap()
		default:
			return
		}
	}
}
