package grpc

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/DevilGenius/airgate-sdk/execution"
	"github.com/DevilGenius/airgate-sdk/protocol"
	pb "github.com/DevilGenius/airgate-sdk/protocol/proto"
	sdk "github.com/DevilGenius/airgate-sdk/sdkgo"
)

func TestExecutionPayloadAndEnvelopeBoundaries(t *testing.T) {
	if protocol.MaxPayloadBytes != 112<<20 || sdk.MaxBufferedResponseBytes != protocol.MaxPayloadBytes || PluginGRPCMaxMessageBytes != 128<<20 || sdk.MaxResponseMessageBytes != PluginGRPCMaxMessageBytes {
		t.Fatal("inconsistent transport budgets")
	}
	if err := checkExecutionPayload(protocol.MaxPayloadBytes); err != nil {
		t.Fatal(err)
	}
	data := make([]byte, protocol.MaxPayloadBytes+1)
	if err := decodeExecution(data, new(execution.Result)); status.Code(err) != codes.ResourceExhausted {
		t.Fatal("oversized JSON reached decoder", err)
	}
	wire := &pb.ExecutionRequest{NativeBody: data}
	if err := checkExecutionRequest(wire); status.Code(err) != codes.ResourceExhausted {
		t.Fatal("oversized native body accepted", err)
	}
	wire.NativeBody = data[:protocol.MaxPayloadBytes]
	wire.Json = data[:protocol.MaxMessageBytes-protocol.MaxPayloadBytes]
	wire.Json = wire.Json[:len(wire.Json)-(proto.Size(wire)-protocol.MaxMessageBytes)]
	if proto.Size(wire) != protocol.MaxMessageBytes || checkExecutionRequest(wire) != nil {
		t.Fatal("exact envelope limit rejected")
	}
	wire.Json = wire.Json[:len(wire.Json)+1]
	if err := checkExecutionRequest(wire); status.Code(err) != codes.ResourceExhausted {
		t.Fatal("oversized combined request accepted", err)
	}
}

func TestExecutionLargeSemanticMediaAndContinuation(t *testing.T) {
	if testing.Short() {
		t.Skip("large gRPC payloads")
	}
	// Base64 alone fills the old 16 MiB limit, before JSON metadata.
	data := bytes.Repeat([]byte{0xfb}, 12<<20)
	content := protocol.Content{Media: &protocol.Media{MIMEType: "audio/wav", Data: data}}
	req := wireRequest()
	req.Input = protocol.Input{Semantic: &protocol.Request{Messages: []protocol.Message{{Role: "user", Content: []protocol.Content{content}}}}}
	req.Continuation = &execution.Continuation{Payload: data}
	client := executionTestClient(t, wireExecutor{run: func(ctx context.Context, got execution.Request, sink execution.Sink) (execution.Result, error) {
		if !bytes.Equal(got.Input.Semantic.Messages[0].Content[0].Media.Data, data) || !bytes.Equal(got.Continuation.Payload, data) {
			return execution.Result{}, errors.New("request payload changed")
		}
		event := protocol.Event{Kind: protocol.ContentStart, ItemID: "audio", Content: &content}
		if err := sink.Emit(ctx, protocol.Output{Semantic: &protocol.EventBatch{Events: []protocol.Event{event}}}); err != nil {
			return execution.Result{}, err
		}
		return execution.Result{Status: execution.RepairRequired, Evidence: execution.Executed, Continuation: got.Continuation}, nil
	}})
	seen := false
	result, err := client.Execute(t.Context(), req, wireSink(func(_ context.Context, out protocol.Output) error {
		seen = bytes.Equal(out.Semantic.Events[0].Content.Media.Data, data)
		return nil
	}))
	if err != nil || !seen || result.Status != execution.RepairRequired || result.Continuation == nil || !bytes.Equal(result.Continuation.Payload, data) {
		t.Fatalf("large payload lost: event=%t status=%s err=%v", seen, result.Status, err)
	}
}

func TestOversizedContinuationRetainsUsageWithoutRepair(t *testing.T) {
	if testing.Short() {
		t.Skip("large gRPC payloads")
	}
	client := executionTestClient(t, wireExecutor{run: func(context.Context, execution.Request, execution.Sink) (execution.Result, error) {
		r := measuredResult()
		r.Status = execution.RepairRequired
		r.Continuation = &execution.Continuation{Payload: make([]byte, protocol.MaxPayloadBytes/4*3)}
		return r, nil
	}})
	result, err := client.Execute(t.Context(), wireRequest(), wireSink(func(context.Context, protocol.Output) error { return nil }))
	if status.Code(err) != codes.ResourceExhausted || result.Validate() != nil || result.Status != execution.Failed || result.Continuation != nil || result.Usage == nil || !result.Usage.Complete || result.Timing != measuredResult().Timing {
		t.Fatalf("unexpected oversized result: %+v err=%v", result, err)
	}
}
