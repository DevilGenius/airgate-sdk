package grpc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	"github.com/DevilGenius/airgate-sdk/execution"
	"github.com/DevilGenius/airgate-sdk/metering"
	"github.com/DevilGenius/airgate-sdk/protocol"
	pb "github.com/DevilGenius/airgate-sdk/protocol/proto"
)

type wireExecutor struct {
	run func(context.Context, execution.Request, execution.Sink) (execution.Result, error)
}

func (wireExecutor) Describe(context.Context) (execution.Description, error) {
	return execution.Description{ContractVersion: execution.ContractVersion, MeterSchemes: []metering.Scheme{{ID: "test", Version: 1, Dimensions: []string{"input"}}}}, nil
}
func (e wireExecutor) Execute(ctx context.Context, req execution.Request, sink execution.Sink) (execution.Result, error) {
	return e.run(ctx, req, sink)
}

type wireSink func(context.Context, protocol.Output) error

func (wireSink) Checkpoint(context.Context, execution.Snapshot) error  { return nil }
func (f wireSink) Emit(ctx context.Context, out protocol.Output) error { return f(ctx, out) }

func executionTestClient(t *testing.T, executor execution.Executor) *ExecutionClient {
	client, _ := executionTestTransport(t, executor)
	return client
}

func executionTestTransport(t *testing.T, executor execution.Executor) (*ExecutionClient, func()) {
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
	return NewExecutionClient(conn), server.Stop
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
		r := measuredResult()
		r.Timing = wantTiming
		if err := sink.Checkpoint(ctx, r.Snapshot(true)); err != nil {
			return r, err
		}
		return r, sink.Emit(ctx, protocol.Output{Native: &protocol.RawChunk{Data: body}})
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
			if err == nil || result.Validate() != nil || result.Evidence != execution.PossiblyExecuted {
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

func TestExecutionTransportPreservesFailurePhase(t *testing.T) {
	client := executionTestClient(t, wireExecutor{run: func(_ context.Context, req execution.Request, _ execution.Sink) (execution.Result, error) {
		return execution.Result{Status: execution.Failed, Evidence: execution.NotSent, Failure: &execution.Failure{
			Class: execution.Transient, Phase: execution.FailurePhase(req.Model), Message: "provider diagnostic",
		}}, nil
	}})
	for _, phase := range []execution.FailurePhase{execution.PhaseSession, execution.PhaseConnect, execution.PhaseHandshake} {
		req := wireRequest()
		req.Model = string(phase)
		r, err := client.Execute(t.Context(), req, wireSink(func(context.Context, protocol.Output) error { return errors.New("unexpected output") }))
		if err != nil || r.Evidence != execution.NotSent || r.Failure == nil || r.Failure.Phase != phase || r.Failure.Message != "provider diagnostic" {
			t.Fatalf("phase %s: %+v %v", phase, r.Failure, err)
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
	if err == nil || result.Validate() != nil || result.Evidence != execution.PossiblyExecuted || result.Usage == nil || result.Usage.Scheme != "test" {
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

func TestExecutionRecoversUsageAfterDeliveryFailure(t *testing.T) {
	writeErr := errors.New("downstream write failed")
	body := bytes.Repeat([]byte("x"), 3*executionChunkLimit+17)
	for _, tc := range []struct {
		name   string
		failAt int
		cancel bool
	}{
		{"first chunk write error", 1, false},
		{"last chunk write error", 4, false},
		{"cancel after last chunk", 4, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			client := executionTestClient(t, wireExecutor{run: func(ctx context.Context, _ execution.Request, sink execution.Sink) (execution.Result, error) {
				result := measuredResult()
				err := sink.Emit(ctx, protocol.Output{Native: &protocol.RawChunk{Data: body}})
				if tc.cancel {
					// Force cancellation before Result, not just before EOF.
					<-ctx.Done()
				}
				return result, err
			}})
			chunks := 0
			result, err := client.Execute(ctx, wireRequest(), wireSink(func(_ context.Context, _ protocol.Output) error {
				chunks++
				if chunks == tc.failAt {
					if !tc.cancel {
						return writeErr
					}
					cancel()
				}
				return nil
			}))
			if chunks != tc.failAt || (tc.cancel && status.Code(err) != codes.Canceled) || (!tc.cancel && !errors.Is(err, writeErr)) {
				t.Fatalf("chunks=%d delivery error=%v", chunks, err)
			}
			checkMeasuredResult(t, result)
		})
	}
}

func measuredResult() execution.Result {
	return execution.Result{Status: execution.Completed, Evidence: execution.Executed, Timing: execution.Timing{FirstEventMs: 12},
		Usage: &metering.Measurement{Scheme: "test", Version: 1, Complete: true, Items: []metering.Item{{Dimensions: map[string]string{"input": "2"}}}}}
}

func checkMeasuredResult(t *testing.T, r execution.Result) {
	t.Helper()
	if r.Validate() != nil || r.Status != execution.Completed || r.Timing.FirstEventMs != 12 || r.Usage == nil || !r.Usage.Complete || len(r.Usage.Items) != 1 || r.Usage.Items[0].Dimensions["input"] != "2" {
		t.Fatalf("lost terminal facts: %+v usage=%+v", r, r.Usage)
	}
}

func TestExecutionRecoversUsageOnServerEmitDeadline(t *testing.T) {
	client := executionTestClient(t, wireExecutor{run: func(ctx context.Context, _ execution.Request, sink execution.Sink) (execution.Result, error) {
		result := measuredResult()
		<-ctx.Done()
		return result, sink.Emit(ctx, protocol.Output{Native: &protocol.RawChunk{Data: []byte("late")}})
	}})
	req := wireRequest()
	req.Deadline = time.Now().Add(250 * time.Millisecond)
	result, err := client.Execute(t.Context(), req, wireSink(func(context.Context, protocol.Output) error {
		t.Fatal("late output delivered")
		return nil
	}))
	if status.Code(err) != codes.DeadlineExceeded {
		t.Fatal(err)
	}
	checkMeasuredResult(t, result)
}

type checkpointSink struct {
	wireSink
	report func(execution.Snapshot) error
}

func (s checkpointSink) Checkpoint(_ context.Context, snapshot execution.Snapshot) error {
	return s.report(snapshot)
}

func TestExecutionCheckpointPrecedesFirstChunkAndSurvivesTransportLoss(t *testing.T) {
	client, disconnect := executionTestTransport(t, wireExecutor{run: func(ctx context.Context, _ execution.Request, sink execution.Sink) (execution.Result, error) {
		result := measuredResult()
		if err := sink.Checkpoint(ctx, result.Snapshot(true)); err != nil {
			return result, err
		}
		if err := sink.Emit(ctx, protocol.Output{Native: &protocol.RawChunk{Data: make([]byte, 4*executionChunkLimit)}}); err != nil {
			return result, err
		}
		<-ctx.Done()
		return result, ctx.Err()
	}})
	seen := false
	got, err := client.Execute(t.Context(), wireRequest(), checkpointSink{
		report: func(snapshot execution.Snapshot) error {
			checkMeasuredResult(t, snapshot.Interrupted())
			seen = true
			return nil
		},
		wireSink: func(context.Context, protocol.Output) error {
			if !seen {
				t.Fatal("output arrived before checkpoint")
			}
			disconnect() // no terminal frame and no server left to query
			return nil
		},
	})
	if !seen || err == nil {
		t.Fatal("expected failed delivery", got, err)
	}
	checkMeasuredResult(t, got)
}

func TestExecutionFailedCheckpointStopsOutputAndDrainsTerminal(t *testing.T) {
	client := executionTestClient(t, wireExecutor{run: func(ctx context.Context, _ execution.Request, sink execution.Sink) (execution.Result, error) {
		r := measuredResult()
		if err := sink.Checkpoint(ctx, r.Snapshot(false)); err != nil {
			return r, err
		}
		_ = sink.Emit(ctx, protocol.Output{Native: &protocol.RawChunk{Data: []byte("hidden")}})
		<-ctx.Done()
		r.Usage.Items[0].Dimensions["input"] = "3"
		return r, nil
	}})
	want := errors.New("checkpoint failed")
	r, err := client.Execute(t.Context(), wireRequest(), checkpointSink{
		report:   func(execution.Snapshot) error { return want },
		wireSink: func(context.Context, protocol.Output) error { t.Fatal("unrecorded output released"); return nil },
	})
	if !errors.Is(err, want) || r.Usage == nil || r.Usage.Items[0].Dimensions["input"] != "3" {
		t.Fatal("did not drain newer terminal counters", r, err)
	}
}

func TestExecutionRejectsMissingOrLateCompletionCheckpoint(t *testing.T) {
	for _, late := range []bool{false, true} {
		client := executionTestClient(t, wireExecutor{run: func(ctx context.Context, _ execution.Request, sink execution.Sink) (execution.Result, error) {
			r := measuredResult()
			if err := sink.Emit(ctx, protocol.Output{Native: &protocol.RawChunk{Data: []byte("premature")}}); err != nil {
				return r, err
			}
			if late {
				return r, sink.Checkpoint(ctx, r.Snapshot(true))
			}
			return r, nil
		}})
		got, err := client.Execute(t.Context(), wireRequest(), wireSink(func(context.Context, protocol.Output) error { return nil }))
		if err == nil || got.Usage == nil {
			t.Fatal(got, err)
		}
	}
}

func TestExecutionDrainBoundedWhenProviderIgnoresCancel(t *testing.T) {
	release := make(chan struct{})
	client := executionTestClient(t, wireExecutor{run: func(ctx context.Context, _ execution.Request, sink execution.Sink) (execution.Result, error) {
		r := measuredResult()
		if err := sink.Checkpoint(ctx, r.Snapshot(true)); err != nil {
			return r, err
		}
		if err := sink.Emit(ctx, protocol.Output{Native: &protocol.RawChunk{Data: []byte("final")}}); err != nil {
			return r, err
		}
		<-release
		return r, nil
	}})
	defer close(release)
	want := errors.New("write failure")
	finished := make(chan struct{})
	var got execution.Result
	var err error
	go func() {
		defer close(finished)
		got, err = client.Execute(t.Context(), wireRequest(), wireSink(func(context.Context, protocol.Output) error { return want }))
	}()
	select {
	case <-finished:
		if !errors.Is(err, want) {
			t.Fatal(err)
		}
		checkMeasuredResult(t, got)
	case <-time.After(executionDrainTimeout + 3*time.Second):
		t.Fatal("unbounded result drain")
	}
}

func TestExecutionRejectsLostOrContradictoryCheckpoint(t *testing.T) {
	for _, completed := range []bool{false, true} {
		client := executionTestClient(t, wireExecutor{run: func(ctx context.Context, _ execution.Request, sink execution.Sink) (execution.Result, error) {
			r := measuredResult()
			if err := sink.Checkpoint(ctx, r.Snapshot(completed)); err != nil {
				return r, err
			}
			return execution.HTTPFailure(429, nil), nil
		}})
		got, err := client.Execute(t.Context(), wireRequest(), wireSink(func(context.Context, protocol.Output) error { return nil }))
		if err == nil || got.Usage == nil || got.Evidence == execution.Rejected || got.Evidence == execution.NotSent {
			t.Fatal(got, err)
		}
	}
}

func TestExecutionDecodeRejectsUnknownOrTrailingFields(t *testing.T) {
	for _, data := range []string{`{"obsolete":true}`, `{"Endpoint":"https://example.test"}`, `{} {}`} {
		if err := decodeExecution([]byte(data), &execution.Request{}); err == nil {
			t.Fatal("accepted invalid payload", data)
		}
	}
}
