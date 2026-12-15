package grpc

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/DevilGenius/airgate-sdk/execution"
	"github.com/DevilGenius/airgate-sdk/protocol"
	pb "github.com/DevilGenius/airgate-sdk/protocol/proto"
)

const executionChunkLimit = 1 << 20
const executionDrainTimeout = 2 * time.Second

func checkExecutionPayload(size int) error {
	if size > protocol.MaxPayloadBytes {
		return status.Errorf(codes.ResourceExhausted, "execution payload exceeds %d bytes", protocol.MaxPayloadBytes)
	}
	return nil
}

func checkExecutionRequest(wire *pb.ExecutionRequest) error {
	if err := checkExecutionPayload(len(wire.NativeBody)); err != nil {
		return err
	}
	// A native body and the JSON metadata (including continuation state)
	// travel in one message. Neither field alone bounds the complete request.
	return checkMessageSize(wire)
}

func decodeExecution(data []byte, value any) error {
	if len(data) == 0 {
		return errors.New("empty execution payload")
	}
	if err := checkExecutionPayload(len(data)); err != nil {
		return err
	}
	return json.Unmarshal(data, value, json.RejectUnknownMembers(true))
}

func encodeExecution(value any) ([]byte, error) {
	b, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	if err := checkExecutionPayload(len(b)); err != nil {
		return nil, err
	}
	return b, nil
}

type ExecutionServer struct {
	pb.UnimplementedExecutionServiceServer
	Executor execution.Executor
}

func (s *ExecutionServer) Describe(ctx context.Context, _ *pb.ExecutionDescribeRequest) (*pb.ExecutionDescription, error) {
	if s.Executor == nil {
		return nil, status.Error(codes.Unimplemented, execution.ErrNotImplemented.Error())
	}
	d, err := s.Executor.Describe(ctx)
	if errors.Is(err, execution.ErrNotImplemented) {
		return nil, status.Error(codes.Unimplemented, execution.ErrNotImplemented.Error())
	}
	if err == nil {
		err = d.Validate()
	}
	if err != nil {
		return nil, err
	}
	b, err := encodeExecution(d)
	return &pb.ExecutionDescription{Json: b}, err
}

func (s *ExecutionServer) Execute(stream grpc.BidiStreamingServer[pb.ExecutionRequest, pb.ExecutionFrame]) error {
	if s.Executor == nil {
		return status.Error(codes.Unimplemented, execution.ErrNotImplemented.Error())
	}
	wire, err := stream.Recv()
	if err != nil {
		return err
	}
	if err := checkExecutionRequest(wire); err != nil {
		return err
	}
	var req execution.Request
	if err := decodeExecution(wire.Json, &req); err != nil {
		if status.Code(err) == codes.ResourceExhausted {
			return err
		}
		return status.Error(codes.InvalidArgument, err.Error())
	}
	if wire.NativeBody != nil {
		if req.Input.Native == nil || req.Input.Native.Body != nil || req.Input.Semantic != nil {
			return status.Error(codes.InvalidArgument, "duplicate input representation")
		}
		req.Input.Native.Body = wire.NativeBody
	} else if req.Input.Native != nil {
		return status.Error(codes.InvalidArgument, "missing native body")
	}
	if err := req.Validate(); err != nil {
		return status.Error(codes.InvalidArgument, err.Error())
	}
	if err := req.Input.Validate(); err != nil {
		return status.Error(codes.InvalidArgument, err.Error())
	}
	if req.RefreshCredentials && (req.Account.Type != "oauth" || req.Continuation != nil) {
		return status.Error(codes.InvalidArgument, "credential refresh requires a fresh OAuth attempt")
	}
	if req.Deadline.IsZero() {
		return status.Error(codes.InvalidArgument, "execution deadline required")
	}
	ctx, cancel := context.WithDeadline(stream.Context(), req.Deadline)
	defer cancel()
	// A half-close cancels only the provider. The sole receiver also stops
	// the provider on any unexpected second request; never dispatch it.
	go func() {
		_, _ = stream.Recv()
		cancel()
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	mode, _ := req.Input.Mode()
	sink := &executionStreamSink{ctx: ctx, stream: stream, mode: mode}
	defer sink.close()
	result, executeErr := s.Executor.Execute(ctx, req, sink)
	sink.close()
	body := result.UpstreamErrorBody()
	// A delivery error is returned separately. Do not rewrite a confirmed
	// upstream result merely because the executor propagated Emit's error.
	if sink.err != nil && result.Evidence == execution.Executed && result.Validate() == nil && errors.Is(executeErr, sink.err) {
		executeErr = nil
	}
	if executeErr != nil {
		// Keep usage, but only a previously valid failure can supply health facts.
		classified := result.Status == execution.Failed && result.Validate() == nil
		result.Status = execution.Failed
		result.Evidence = execution.PossiblyExecuted
		result.Continuation = nil
		message := executeErr.Error()
		if len(body) != 0 {
			// The provider error may repeat the raw diagnostic. The summary is
			// journaled, whereas the terminal frame's body stays in memory.
			message = "upstream generation failed"
		}
		if !classified || result.Validate() != nil {
			result.Failure = &execution.Failure{Class: execution.Transient, Message: message}
		} else if len(body) != 0 {
			failure := *result.Failure
			failure.Message = message
			result.Failure = &failure
		}
	}
	if sink.sendErr != nil {
		return sink.sendErr
	}
	b, terminalErr := encodeExecution(result)
	if terminalErr != nil {
		// Oversized continuation state must not erase an otherwise small
		// measurement or authorize another attempt. Keep the RPC error.
		if status.Code(terminalErr) != codes.ResourceExhausted || result.Usage == nil {
			return terminalErr
		}
		b, err = encodeExecution(result.Snapshot(false).Interrupted())
		if err != nil {
			return terminalErr
		}
	}
	frame := &pb.ExecutionFrame{Value: &pb.ExecutionFrame_ResultJson{ResultJson: b}}
	if terminalErr == nil && result.Status == execution.Failed {
		frame.UpstreamErrorBody = body
	}
	if err := stream.Send(frame); err != nil {
		return err
	}
	if terminalErr != nil {
		return terminalErr
	}
	return sink.err
}

type executionStreamSink struct {
	mu        sync.Mutex
	ctx       context.Context
	stream    grpc.ServerStreamingServer[pb.ExecutionFrame]
	mode      protocol.Mode
	closed    bool
	err       error
	sendErr   error
	completed bool
}

func (s *executionStreamSink) send(frame *pb.ExecutionFrame) error {
	s.sendErr = s.stream.Send(frame)
	return s.sendErr
}

func (s *executionStreamSink) Checkpoint(_ context.Context, snapshot execution.Snapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("execution output closed")
	}
	if s.err != nil {
		return s.err
	}
	if s.completed || (!snapshot.Completed && snapshot.Usage == nil) {
		s.err = errors.New("invalid execution checkpoint")
		return s.err
	}
	// Checkpoints carry known facts, not new work: they may outlive the
	// provider context while the client drains the response stream.
	b, err := encodeExecution(snapshot)
	if err == nil {
		err = s.send(&pb.ExecutionFrame{Value: &pb.ExecutionFrame_CheckpointJson{CheckpointJson: b}})
	}
	s.completed, s.err = snapshot.Completed, err
	return err
}

func (s *executionStreamSink) close() { s.mu.Lock(); s.closed = true; s.mu.Unlock() }

func (s *executionStreamSink) Emit(_ context.Context, out protocol.Output) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("execution output closed")
	}
	if s.err != nil {
		return s.err
	}
	mode, err := out.Mode()
	if err == nil && mode != s.mode {
		err = errors.New("execution output mode changed")
	}
	if err == nil {
		err = out.Validate()
	}
	if err == nil {
		err = s.ctx.Err()
	}
	if err != nil {
		s.err = err
		return err
	}
	if out.Native != nil {
		// Synchronous Send provides gRPC flow-control backpressure. No worker
		// queue or unbounded buffering is introduced for a slow client.
		data := out.Native.Data
		for len(data) > 0 {
			n := min(len(data), executionChunkLimit)
			if s.err = s.ctx.Err(); s.err != nil {
				return s.err
			}
			s.err = s.send(&pb.ExecutionFrame{Value: &pb.ExecutionFrame_NativeChunk{NativeChunk: data[:n]}})
			if s.err != nil {
				return s.err
			}
			data = data[n:]
		}
		return nil
	}
	b, err := encodeExecution(out.Semantic)
	if err == nil {
		err = s.send(&pb.ExecutionFrame{Value: &pb.ExecutionFrame_SemanticJson{SemanticJson: b}})
	}
	s.err = err
	return err
}

type ExecutionClient struct{ client pb.ExecutionServiceClient }

func NewExecutionClient(conn grpc.ClientConnInterface) *ExecutionClient {
	return &ExecutionClient{client: pb.NewExecutionServiceClient(conn)}
}

func (c *ExecutionClient) Describe(ctx context.Context) (execution.Description, error) {
	var d execution.Description
	if c == nil || c.client == nil {
		return d, execution.ErrNotImplemented
	}
	wire, err := c.client.Describe(ctx, &pb.ExecutionDescribeRequest{}, pluginMessageLimits()...)
	if status.Code(err) == codes.Unimplemented {
		return d, execution.ErrNotImplemented
	}
	if err == nil {
		err = decodeExecution(wire.Json, &d)
	}
	if err == nil {
		err = d.Validate()
	}
	return d, err
}

func (c *ExecutionClient) Execute(ctx context.Context, req execution.Request, sink execution.Sink) (execution.Result, error) {
	var result execution.Result
	if c == nil || c.client == nil {
		return result, execution.ErrNotImplemented
	}
	if sink == nil {
		return result, errors.New("execution sink missing")
	}
	if err := ctx.Err(); err != nil {
		return result, status.FromContextError(err).Err()
	}
	if req.Deadline.IsZero() {
		return result, status.Error(codes.InvalidArgument, "execution deadline required")
	}
	if err := req.Input.Validate(); err != nil {
		return result, err
	}
	if deadline, ok := ctx.Deadline(); ok && deadline.Before(req.Deadline) {
		req.Deadline = deadline
	}
	mode, _ := req.Input.Mode()
	wire := &pb.ExecutionRequest{}
	if req.Input.Native != nil {
		wire.NativeBody = req.Input.Native.Body
		if wire.NativeBody == nil {
			wire.NativeBody = []byte{}
		}
		req.Input.Native = &protocol.RawRequest{Headers: req.Input.Native.Headers}
	}
	b, err := encodeExecution(req)
	if err != nil {
		return result, err
	}
	wire.Json = b
	if err := checkExecutionRequest(wire); err != nil {
		return result, err
	}
	ctx, abort := context.WithDeadline(ctx, req.Deadline)
	defer abort()
	if err := ctx.Err(); err != nil {
		return result, status.FromContextError(err).Err()
	}
	// Dispatch is cancellable. After the only Send, cancellation closes the
	// request half instead of destroying the response half. Never race Send
	// with CloseSend, or let a non-cooperative provider block cleanup forever.
	rpc, closeRPC := context.WithCancel(context.WithoutCancel(ctx))
	defer closeRPC()
	stopStart := context.AfterFunc(ctx, closeRPC)
	stream, err := c.client.Execute(rpc, pluginMessageLimits()...)
	if err == nil {
		err = stream.Send(wire)
	}
	stopStart()
	if err != nil {
		return result, err
	}
	stopDrain := context.AfterFunc(ctx, func() {
		timer := time.AfterFunc(executionDrainTimeout, closeRPC)
		defer timer.Stop()
		_ = stream.CloseSend()
		<-rpc.Done()
	})
	defer stopDrain()
	return receiveExecution(ctx, abort, stream, mode, sink)
}

func receiveExecution(ctx context.Context, abort context.CancelFunc, stream grpc.BidiStreamingClient[pb.ExecutionRequest, pb.ExecutionFrame], mode protocol.Mode, sink execution.Sink) (result execution.Result, err error) {
	var deliveryErr error
	defer func() {
		if deliveryErr != nil {
			err = deliveryErr
		} else if ctx.Err() != nil {
			err = status.FromContextError(ctx.Err()).Err()
		}
	}()
	var latest execution.Snapshot
	finished, emitted, finalOutput := false, false, false
	for {
		frame, err := stream.Recv()
		if err == io.EOF && finished {
			return result, nil
		}
		if err != nil {
			return result, err
		}
		if finished {
			return result, errors.New("execution output after terminal result")
		}
		var out protocol.Output
		switch v := frame.Value.(type) {
		case *pb.ExecutionFrame_CheckpointJson:
			var snapshot execution.Snapshot
			if err := decodeExecution(v.CheckpointJson, &snapshot); err != nil {
				return result, err
			}
			if err := latest.ValidateNext(snapshot); err != nil {
				return result, err
			}
			latest = snapshot
			result = snapshot.Interrupted()
			if deliveryErr == nil {
				if err := sink.Checkpoint(ctx, snapshot); err != nil {
					deliveryErr = err
					abort()
				}
			}
			continue
		case *pb.ExecutionFrame_ResultJson:
			terminal, err := decodeTerminal(v.ResultJson, frame.UpstreamErrorBody, emitted)
			if conflict := latest.ValidateResult(terminal); conflict != nil {
				return result, conflict
			}
			if err != nil {
				if latest.Completed || latest.Usage != nil {
					return result, err
				}
				return terminal, err
			}
			if terminal.Status == execution.Completed && terminal.Usage != nil && emitted && !finalOutput {
				return terminal, errors.New("metered output missing prior completion checkpoint")
			}
			result, finished = terminal, true
			continue
		case *pb.ExecutionFrame_NativeChunk:
			if len(v.NativeChunk) > executionChunkLimit {
				return result, errors.New("execution chunk too large")
			}
			out.Native = &protocol.RawChunk{Data: v.NativeChunk}
		case *pb.ExecutionFrame_SemanticJson:
			out.Semantic = &protocol.EventBatch{}
			if err := decodeExecution(v.SemanticJson, out.Semantic); err != nil {
				return result, err
			}
		default:
			return result, errors.New("empty execution frame")
		}
		outputMode, _ := out.Mode()
		if outputMode != mode {
			return result, errors.New("execution output mode changed")
		}
		if err := out.Validate(); err != nil {
			return result, err
		}
		emitted, finalOutput = true, latest.Completed
		if ctx.Err() == nil && deliveryErr == nil {
			if err := sink.Emit(ctx, out); err != nil {
				deliveryErr = err
				abort()
			}
		}
	}
}

func decodeTerminal(data, body []byte, emitted bool) (execution.Result, error) {
	var result execution.Result
	if err := decodeExecution(data, &result); err != nil {
		return execution.Result{}, err
	}
	if result.Status == execution.Failed && result.Failure != nil && len(body) > 0 {
		result = result.WithUpstreamError(body)
	}
	if emitted && (result.Evidence == execution.NotSent || result.Evidence == execution.Rejected) {
		return result.Snapshot(false).Interrupted(), errors.New("execution reported no send after emitting output")
	}
	if err := result.Validate(); err != nil {
		return result.Snapshot(false).Interrupted(), err
	}
	return result, nil
}
