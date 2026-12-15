package grpc

import (
	"net/http"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	pb "github.com/DevilGenius/airgate-sdk/protocol/proto"
	sdk "github.com/DevilGenius/airgate-sdk/sdkgo"
)

func TestBufferedResponseStopsAtBusinessPayloadLimit(t *testing.T) {
	canceled := false
	w := &bufferWriter{onLimit: func() { canceled = true }}
	block := make([]byte, 1<<20)
	for range sdk.MaxBufferedResponseBytes / len(block) {
		if _, err := w.Write(block); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.Write([]byte{1}); status.Code(err) != codes.ResourceExhausted || !canceled || len(w.body) != sdk.MaxBufferedResponseBytes {
		t.Fatal("writer exceeded payload budget")
	}
	message := &pb.ForwardOutcome{Upstream: &pb.UpstreamResponse{Body: make([]byte, sdk.MaxResponseMessageBytes+1)}}
	if status.Code(checkMessageSize(message)) != codes.ResourceExhausted {
		t.Fatal("oversized final message accepted")
	}
	message.Upstream.Body = message.Upstream.Body[:sdk.MaxBufferedResponseBytes+1]
	if err := checkOutcomeMessage(message, &pb.WebSocketFrame{Outcome: message}); status.Code(err) != codes.ResourceExhausted {
		t.Fatal("returned body bypassed writer budget")
	}
}

func TestFullSizeBodyFitsResponseEnvelope(t *testing.T) {
	body := make([]byte, sdk.MaxBufferedResponseBytes)
	outcome := sdk.ForwardOutcome{
		Kind:     sdk.OutcomeSuccess,
		Upstream: sdk.UpstreamResponse{StatusCode: 200, Headers: http.Header{"Content-Type": {"application/json"}}, Body: body},
		Usage:    &sdk.Usage{Model: "test", InputTokens: 1, OutputTokens: 2},
	}
	message := outcomeToProto(outcome)
	if proto.Size(message) <= len(body) {
		t.Fatal("missing response metadata")
	}
	chunk := &pb.WebSocketFrame{Type: pb.WebSocketFrame_RESULT, Outcome: message}
	if err := checkOutcomeMessage(message, chunk); err != nil {
		t.Fatal(err)
	}
	// Optional diagnostics must not displace the client's successful response.
	message.FinalErrorDiagnostic = &pb.FinalErrorDiagnostic{UpstreamErrorBody: make([]byte, sdk.MaxResponseMessageBytes-sdk.MaxBufferedResponseBytes+1)}
	if err := checkOutcomeMessage(message, chunk); err != nil || message.FinalErrorDiagnostic != nil || len(message.Upstream.Body) != len(body) {
		t.Fatal("diagnostics displaced the response body")
	}
}

func TestFinalStreamEnvelopeIsIncludedInBudget(t *testing.T) {
	outcome := &pb.ForwardOutcome{Reason: strings.Repeat("x", sdk.MaxResponseMessageBytes-5)}
	if proto.Size(outcome) != sdk.MaxResponseMessageBytes {
		t.Fatal("fixture must fill the inner message exactly")
	}
	chunk := &pb.WebSocketFrame{Type: pb.WebSocketFrame_RESULT, Outcome: outcome}
	if err := checkOutcomeMessage(outcome, chunk); status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("final chunk wrapper escaped budget: %v", err)
	}
}
