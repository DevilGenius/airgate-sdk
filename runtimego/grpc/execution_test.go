package grpc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/DevilGenius/airgate-sdk/execution"
	"github.com/DevilGenius/airgate-sdk/metering"
	"github.com/DevilGenius/airgate-sdk/protocol"
	pb "github.com/DevilGenius/airgate-sdk/protocol/proto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

type wireExecutor struct {
	run func(context.Context, execution.Request, execution.Sink) (execution.Result, error)
}

func (wireExecutor) Describe(context.Context) (execution.Description, error) {
	return execution.Description{ContractVersion: 1, MeterSchemes: []metering.Scheme{{ID: "test", Version: 1, Dimensions: []string{"input"}}}}, nil
}
func (e wireExecutor) Execute(ctx context.Context, req execution.Request, sink execution.Sink) (execution.Result, error) {
	return e.run(ctx, req, sink)
}

type wireSink func(context.Context, protocol.Output) error

func (f wireSink) Emit(ctx context.Context, out protocol.Output) error { return f(ctx, out) }

func executionTestClient(t *testing.T, executor execution.Executor) *ExecutionClient {
	t.Helper()
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer(grpc.MaxRecvMsgSize(PluginGRPCMaxMessageBytes))
	if executor != nil {
		pb.RegisterExecutionServiceServer(server, &ExecutionServer{Executor: executor})
	}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { server.Stop(); _ = listener.Close() })
	conn, err := grpc.NewClient("passthrough:///execution", grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) {
		return listener.Dial()
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return NewExecutionClient(conn)
}

type describeErrorExecutor struct {
	wireExecutor
	err error
}

func (e describeErrorExecutor) Describe(context.Context) (execution.Description, error) {
	return execution.Description{}, e.err
}

func TestExecutionDescribeErrorBoundary(t *testing.T) {
	for _, tc := range []struct {
		name        string
		executor    execution.Executor
		unsupported bool
		code        codes.Code
	}{
		{"missing service", nil, true, codes.Unknown},
		{"contract error", describeErrorExecutor{err: fmt.Errorf("provider: %w", execution.ErrNotImplemented)}, true, codes.Unknown},
		{"connection failure", describeErrorExecutor{err: status.Error(codes.Unavailable, "offline")}, false, codes.Unavailable},
		{"deadline", describeErrorExecutor{err: status.Error(codes.DeadlineExceeded, "timeout")}, false, codes.DeadlineExceeded},
		{"invalid description", describeErrorExecutor{}, false, codes.Unknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := executionTestClient(t, tc.executor)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, err := client.Describe(ctx)
			if err == nil || errors.Is(err, execution.ErrNotImplemented) != tc.unsupported {
				t.Fatalf("unexpected error classification: %v", err)
			}
			if status.Code(err) != tc.code {
				t.Fatalf("error code = %v, want %v", status.Code(err), tc.code)
			}
		})
	}
}

func TestExecutionDescribeWithoutClient(t *testing.T) {
	for _, client := range []*ExecutionClient{nil, {}} {
		if _, err := client.Describe(context.Background()); !errors.Is(err, execution.ErrNotImplemented) {
			t.Fatalf("expected contract error, got %v", err)
		}
	}
}

func wireRequest() execution.Request {
	return execution.Request{Interface: protocol.Interface{Protocol: "test", Operation: "generate", Transport: "http"}, Deadline: time.Now().Add(time.Minute), Input: protocol.Input{Native: &protocol.RawRequest{Body: []byte(`{"model":"test"}`)}}}
}

func TestExecutionTransportNativeAndUsage(t *testing.T) {
	wantTiming := execution.Timing{WSDialMs: 12, FirstEventMs: 34, FirstTokenMs: 56}
	body := bytes.Repeat([]byte("x"), executionChunkLimit+17)
	req := wireRequest()
	req.Input.Native.Headers = map[string]string{"provider-version": "v1"}
	client := executionTestClient(t, wireExecutor{run: func(ctx context.Context, got execution.Request, sink execution.Sink) (execution.Result, error) {
		if got.Input.Native == nil || !bytes.Equal(got.Input.Native.Body, req.Input.Native.Body) || got.Input.Native.Headers["provider-version"] != "v1" {
			return execution.Result{}, errors.New("native request changed")
		}
		if err := sink.Emit(ctx, protocol.Output{Native: &protocol.RawChunk{Data: body}}); err != nil {
			return execution.Result{}, err
		}
		return execution.Result{Status: execution.Completed, Evidence: execution.Executed, Timing: wantTiming, Usage: &metering.Measurement{Scheme: "test", Version: 1, Complete: true, Items: []metering.Item{{Dimensions: map[string]string{"input": "2"}}}}}, nil
	}})
	if _, err := client.Describe(context.Background()); err != nil {
		t.Fatal(err)
	}
	var got bytes.Buffer
	chunks := 0
	result, err := client.Execute(context.Background(), req, wireSink(func(_ context.Context, out protocol.Output) error {
		chunks++
		_, e := got.Write(out.Native.Data)
		return e
	}))
	if err != nil || !bytes.Equal(got.Bytes(), body) || chunks != 2 || result.Timing != wantTiming || result.Usage == nil || !result.Usage.Complete {
		t.Fatalf("transport failed: chunks=%d result=%+v err=%v", chunks, result, err)
	}
}

func TestContextRejectionRequiresNoOutputAcrossGRPC(t *testing.T) {
	for _, late := range []bool{false, true} {
		client := executionTestClient(t, wireExecutor{run: func(ctx context.Context, req execution.Request, sink execution.Sink) (execution.Result, error) {
			if req.Model != "selected" {
				return execution.Result{}, errors.New("model changed")
			}
			if late {
				if err := sink.Emit(ctx, protocol.Output{Native: &protocol.RawChunk{Data: []byte("partial")}}); err != nil {
					return execution.Result{}, err
				}
			}
			return execution.Result{Status: execution.Failed, Evidence: execution.Rejected, Failure: &execution.Failure{Class: execution.ContextExceeded, HTTPStatus: 400}}, nil
		}})
		req := wireRequest()
		req.Model = "selected"
		result, err := client.Execute(t.Context(), req, wireSink(func(context.Context, protocol.Output) error { return nil }))
		if late {
			if err == nil || result.Evidence != execution.PossiblyExecuted {
				t.Fatalf("late rejection accepted: %+v %v", result, err)
			}
		} else if err != nil || result.Evidence != execution.Rejected || result.Failure == nil || result.Failure.Class != execution.ContextExceeded {
			t.Fatalf("lost rejection: %+v %v", result, err)
		}
	}
}

func TestExecutionTransportReportsCredentialFailure(t *testing.T) {
	want := execution.HTTPFailure(429, nil)
	want.Failure.Scope = execution.ScopeModelFamily
	want.Failure.RetryAfter = 17 * time.Second
	client := executionTestClient(t, wireExecutor{run: func(context.Context, execution.Request, execution.Sink) (execution.Result, error) { return want, nil }})
	got, err := client.Execute(t.Context(), wireRequest(), wireSink(func(context.Context, protocol.Output) error { return errors.New("unexpected output") }))
	if err != nil || got.Evidence != execution.Rejected || got.Failure == nil || *got.Failure != *want.Failure {
		t.Fatal(got, err)
	}
}

func TestExecutionFailurePolicySurvivesWireButNeverGrantsReplayOnError(t *testing.T) {
	for _, interrupted := range []bool{true, false} {
		client := executionTestClient(t, wireExecutor{run: func(_ context.Context, req execution.Request, _ execution.Sink) (execution.Result, error) {
			if !req.RefreshCredentials {
				return execution.Result{}, errors.New("missing refresh authorization")
			}
			r := execution.HTTPFailure(400, nil).WithUpstreamError([]byte(`{"error":"provider detail"}`))
			r.Failure.Class, r.Failure.Scope = execution.ModelAccessDenied, execution.ScopeModelFamily
			r.Failure.Backoff = &execution.Backoff{StepsMS: []int64{1000, 2000}}
			if interrupted {
				return r, errors.New("interrupted")
			}
			return r, nil
		}})
		req := wireRequest()
		req.Account.Type = "oauth"
		req.RefreshCredentials = true
		r, err := client.Execute(t.Context(), req, wireSink(func(context.Context, protocol.Output) error { return errors.New("unexpected output") }))
		if err != nil || r.Failure == nil || r.Failure.Class != execution.ModelAccessDenied || r.Failure.Scope != execution.ScopeModelFamily || r.Failure.Backoff.Delay(2) != 2*time.Second || (r.Evidence == execution.PossiblyExecuted) != interrupted {
			t.Fatal(r, err)
		}
	}
}

func TestExecutionTransportPreservesUpstreamErrors(t *testing.T) {
	const body = `{"error":{"type":"server_error","message":"private provider detail"}}`
	client := executionTestClient(t, wireExecutor{run: func(_ context.Context, req execution.Request, _ execution.Sink) (execution.Result, error) {
		switch req.Model {
		case "stream":
			return execution.Result{}.WithUpstreamError([]byte(body)), errors.New(body)
		case "success":
			return execution.Result{Status: execution.Completed, Evidence: execution.Executed}, nil
		}
		return execution.HTTPFailure(500, nil).WithUpstreamError([]byte(body)), nil
	}})
	for _, model := range []string{"http", "stream", "success"} {
		req := wireRequest()
		req.Model = model
		result, err := client.Execute(t.Context(), req, wireSink(func(context.Context, protocol.Output) error { return errors.New("unexpected output") }))
		if model == "success" {
			if err != nil || result.Status != execution.Completed || result.UpstreamErrorBody() != nil {
				t.Fatal(result, err)
			}
			continue
		}
		if err != nil || result.Failure == nil || result.Failure.Message == body || result.Failure.Class != execution.Transient || result.Evidence != execution.PossiblyExecuted || string(result.UpstreamErrorBody()) != body {
			t.Fatalf("%s: result=%+v err=%v body=%q", model, result, err, result.UpstreamErrorBody())
		}
	}
}

func TestExecutionTransportPreservesUsageOnProviderError(t *testing.T) {
	client := executionTestClient(t, wireExecutor{run: func(context.Context, execution.Request, execution.Sink) (execution.Result, error) {
		return execution.Result{Usage: &metering.Measurement{Scheme: "test", Version: 1}}, errors.New("upstream disconnected")
	}})
	result, err := client.Execute(context.Background(), wireRequest(), wireSink(func(context.Context, protocol.Output) error { return nil }))
	if err != nil || result.Evidence != execution.PossiblyExecuted || result.Status != execution.Failed || result.Usage == nil {
		t.Fatalf("lost usage/evidence: %+v %v", result, err)
	}
}

func TestExecutionRejectsContradictoryTerminalWithoutLosingUsage(t *testing.T) {
	client := executionTestClient(t, wireExecutor{run: func(context.Context, execution.Request, execution.Sink) (execution.Result, error) {
		return execution.Result{Status: execution.Failed, Evidence: execution.Rejected, Failure: &execution.Failure{Class: execution.Transient}, Usage: &metering.Measurement{Scheme: "test", Version: 1}}, nil
	}})
	result, err := client.Execute(context.Background(), wireRequest(), wireSink(func(context.Context, protocol.Output) error { return nil }))
	if err == nil || result.Usage == nil || result.Usage.Scheme != "test" {
		t.Fatalf("invalid terminal accepted or usage lost: %+v %v", result, err)
	}
}

func TestExecutionTransportCancelsWhenSinkFails(t *testing.T) {
	canceled := make(chan struct{})
	client := executionTestClient(t, wireExecutor{run: func(ctx context.Context, _ execution.Request, sink execution.Sink) (execution.Result, error) {
		if err := sink.Emit(ctx, protocol.Output{Native: &protocol.RawChunk{Data: []byte("chunk")}}); err != nil {
			return execution.Result{}, err
		}
		<-ctx.Done()
		close(canceled)
		return execution.Result{}, ctx.Err()
	}})
	want := errors.New("downstream gone")
	_, err := client.Execute(context.Background(), wireRequest(), wireSink(func(context.Context, protocol.Output) error { return want }))
	if !errors.Is(err, want) {
		t.Fatal(err)
	}
	select {
	case <-canceled:
	case <-time.After(3 * time.Second):
		t.Fatal("upstream RPC was not canceled")
	}
}

func TestExecutionDecodeRejectsUnknownOrTrailingFields(t *testing.T) {
	for _, data := range []string{`{"obsolete":true}`, `{"Endpoint":"https://example.test"}`, `{} {}`} {
		if err := decodeExecution([]byte(data), &execution.Request{}); err == nil {
			t.Fatal("accepted invalid payload", data)
		}
	}
}
