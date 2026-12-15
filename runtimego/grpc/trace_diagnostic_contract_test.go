package grpc

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"reflect"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/DevilGenius/airgate-sdk/execution"
	pb "github.com/DevilGenius/airgate-sdk/protocol/proto"
	sdk "github.com/DevilGenius/airgate-sdk/sdkgo"
	"github.com/DevilGenius/airgate-sdk/sdkgo/requesttrace"
)

func TestExecutionWireExcludesOutboundCapture(t *testing.T) {
	const marker = "outbound-only-fixture"
	const diagnostic = `{"error":"upstream failed"}`
	client := executionTestClient(t, wireExecutor{run: func(ctx context.Context, _ execution.Request, _ execution.Sink) (execution.Result, error) {
		ctx, capture := requesttrace.Start(ctx, true)
		requesttrace.Record(ctx, sdk.OutboundRequestDiagnostic{URL: "https://example.invalid/" + marker, Headers: http.Header{"X-Fixture": {marker}}, Body: []byte(marker)})
		outcome := sdk.ForwardOutcome{Kind: sdk.OutcomeUpstreamTransient}
		capture.Finish(&outcome, nil)
		if outcome.FinalErrorDiagnostic == nil || len(outcome.FinalErrorDiagnostic.OutboundRequests) != 1 || capture.Snapshot() != nil {
			return execution.Result{}, errors.New("capture was not transferred and released")
		}
		return execution.HTTPFailure(502, nil).WithUpstreamError([]byte(diagnostic)), nil
	}})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stream, err := client.client.Execute(ctx)
	if err != nil {
		t.Fatal(err)
	}
	req := wireRequest()
	body := req.Input.Native.Body
	req.Input.Native.Body = nil
	data, err := encodeExecution(req)
	if err != nil {
		t.Fatal(err)
	}
	if err := stream.Send(&pb.ExecutionRequest{Json: data, NativeBody: body}); err != nil {
		t.Fatal(err)
	}
	frame, err := stream.Recv()
	if err != nil {
		t.Fatal(err)
	}
	wire, err := proto.Marshal(frame)
	if err != nil || bytes.Contains(wire, []byte(marker)) || bytes.Contains(frame.GetResultJson(), []byte(diagnostic)) || string(frame.UpstreamErrorBody) != diagnostic {
		t.Fatal("outbound capture leaked or explicit error diagnostic misplaced", err)
	}
	if _, err := stream.Recv(); err != io.EOF {
		t.Fatal("unexpected extra diagnostic frame", err)
	}
}

func TestRawTraceDiagnosticProtoRoundTrip(t *testing.T) {
	descriptor := (&pb.OutboundRequestDiagnostic{}).ProtoReflect().Descriptor()
	if descriptor.Fields().Len() != 7 || descriptor.Fields().ByName("body_original_size").Number() != 7 || descriptor.ReservedNames().Len() != 0 || descriptor.ReservedRanges().Len() != 0 {
		t.Fatal("unreleased trace protocol contains obsolete fields")
	}
	body := []byte(`{"access_token":"fixture_secret","partial_image_b64":"fixture_image"}`)
	original := &sdk.FinalErrorDiagnostic{OutboundRequests: []sdk.OutboundRequestDiagnostic{{Transport: "http", Method: "POST", URL: "https://fixture.test/responses?token=fixture", Headers: http.Header{"Authorization": {"Bearer fixture"}, "Session_id": {"raw-session"}}, Body: body, BodyOriginalSize: int64(len(body)), StatusCode: 400}}, UpstreamErrorBody: body}
	wire, err := proto.Marshal(finalErrorDiagnosticToProto(original))
	if err != nil {
		t.Fatal(err)
	}
	var decoded pb.FinalErrorDiagnostic
	if err := proto.Unmarshal(wire, &decoded); err != nil {
		t.Fatal(err)
	}
	got := finalErrorDiagnosticFromProto(&decoded)
	if !reflect.DeepEqual(got, original) || !bytes.Equal(got.UpstreamErrorBody, body) {
		t.Fatal("SDK altered raw diagnostic during transport")
	}
}
