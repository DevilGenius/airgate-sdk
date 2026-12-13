package grpc

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"sync"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/DevilGenius/airgate-sdk/execution"
	"github.com/DevilGenius/airgate-sdk/protocol"
	pb "github.com/DevilGenius/airgate-sdk/protocol/proto"
)

const executionJSONLimit = 16 << 20
const executionChunkLimit = 1 << 20

func decodeExecution(data []byte, value any) error {
	if len(data) == 0 || len(data) > executionJSONLimit {
		return errors.New("invalid execution payload size")
	}
	return json.Unmarshal(data, value, json.RejectUnknownMembers(true))
}

func encodeExecution(value any) ([]byte, error) {
	b, err := json.Marshal(value)
	if err == nil && len(b) > executionJSONLimit {
		err = errors.New("execution payload too large")
	}
	return b, err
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

func (s *ExecutionServer) Execute(wire *pb.ExecutionRequest, stream grpc.ServerStreamingServer[pb.ExecutionFrame]) error {
	if s.Executor == nil {
		return status.Error(codes.Unimplemented, execution.ErrNotImplemented.Error())
	}
	var req execution.Request
	if err := decodeExecution(wire.Json, &req); err != nil {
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
	if err := req.Interface.Validate(); err != nil {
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
	mode, _ := req.Input.Mode()
	sink := &executionStreamSink{ctx: ctx, stream: stream, mode: mode}
	defer sink.close()
	result, executeErr := s.Executor.Execute(ctx, req, sink)
	sink.close()
	if sink.err != nil {
		return sink.err
	}
	body := result.UpstreamErrorBody()
	if executeErr != nil {
		// Preserve reported usage even if execution returned an error. An error
		// never proves NotSent and must not enable automatic replay/refund.
		// Only a previously valid, explicitly classified failure may contribute
		// health facts. An execution error always removes permission to replay.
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
	b, err := encodeExecution(result)
	if err != nil {
		return err
	}
	frame := &pb.ExecutionFrame{Value: &pb.ExecutionFrame_ResultJson{ResultJson: b}}
	if result.Status == execution.Failed {
		frame.UpstreamErrorBody = body
	}
	return stream.Send(frame)
}

type executionStreamSink struct {
	mu     sync.Mutex
	ctx    context.Context
	stream grpc.ServerStreamingServer[pb.ExecutionFrame]
	mode   protocol.Mode
	closed bool
	err    error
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
			s.err = s.stream.Send(&pb.ExecutionFrame{Value: &pb.ExecutionFrame_NativeChunk{NativeChunk: data[:n]}})
			if s.err != nil {
				return s.err
			}
			data = data[n:]
		}
		return nil
	}
	b, err := encodeExecution(out.Semantic)
	if err == nil {
		err = s.stream.Send(&pb.ExecutionFrame{Value: &pb.ExecutionFrame_SemanticJson{SemanticJson: b}})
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
	wire, err := c.client.Describe(ctx, &pb.ExecutionDescribeRequest{})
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
	if err := req.Input.Validate(); err != nil {
		return result, err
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
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stream, err := c.client.Execute(ctx, wire)
	if err != nil {
		return result, err
	}
	finished, emitted := false, false
	for {
		frame, err := stream.Recv()
		if err == io.EOF && finished {
			if emitted && (result.Evidence == execution.NotSent || result.Evidence == execution.Rejected) {
				// A contradictory terminal frame cannot authorize replay, even
				// when the consumer buffered output without committing it.
				result.Evidence = execution.PossiblyExecuted
				return result, errors.New("execution reported no send after emitting output")
			}
			return result, result.Validate()
		}
		if err != nil {
			return result, err
		}
		if finished {
			return result, errors.New("execution output after terminal result")
		}
		var out protocol.Output
		switch v := frame.Value.(type) {
		case *pb.ExecutionFrame_ResultJson:
			if err := decodeExecution(v.ResultJson, &result); err != nil {
				return result, err
			}
			if result.Status == execution.Failed && result.Failure != nil && len(frame.UpstreamErrorBody) > 0 {
				result = result.WithUpstreamError(frame.UpstreamErrorBody)
			}
			finished = true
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
		emitted = true
		if err := sink.Emit(ctx, out); err != nil {
			return result, err
		}
	}
}
