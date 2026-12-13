package grpc

import (
	"context"

	"net/http"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/DevilGenius/airgate-sdk/protocol/proto"
	sdk "github.com/DevilGenius/airgate-sdk/sdkgo"
)

// GatewayGRPCServer 将 GatewayPlugin 包装为 gRPC 服务端。
type GatewayGRPCServer struct {
	pb.UnimplementedGatewayServiceServer
	Impl sdk.GatewayPlugin
}

func (s *GatewayGRPCServer) GetPlatform(_ context.Context, _ *pb.Empty) (*pb.StringResponse, error) {
	return &pb.StringResponse{Value: s.Impl.Platform()}, nil
}

func (s *GatewayGRPCServer) GetRoutes(_ context.Context, _ *pb.Empty) (*pb.RoutesResponse, error) {
	routes := s.Impl.Routes()
	resp := &pb.RoutesResponse{}
	if len(routes) > 0 {
		resp.Routes = make([]*pb.RouteDefinitionProto, 0, len(routes))
	}
	for _, r := range routes {
		resp.Routes = append(resp.Routes, &pb.RouteDefinitionProto{
			Method:      r.Method,
			Path:        r.Path,
			Description: r.Description,
			Metadata:    r.Metadata,
		})
	}
	return resp, nil
}

// outcomeToProto 把 SDK 判决转为 proto 消息。
func outcomeToProto(o sdk.ForwardOutcome) *pb.ForwardOutcome {
	out := &pb.ForwardOutcome{
		Kind:               outcomeKindToProto(o.Kind),
		FailoverScope:      string(o.FailoverScope),
		Upstream:           upstreamToProto(o.Upstream),
		DurationMs:         o.Duration.Milliseconds(),
		RetryAfterMs:       o.RetryAfter.Milliseconds(),
		Reason:             o.Reason,
		UpdatedCredentials: o.UpdatedCredentials,
		SafetyRejected:     o.SafetyRejected,
	}
	if o.Usage != nil {
		out.Usage = usageToProto(*o.Usage)
	}
	if o.FinalErrorDiagnostic != nil {
		out.FinalErrorDiagnostic = finalErrorDiagnosticToProto(o.FinalErrorDiagnostic)
	}
	return out
}

// outcomeFromProto 把 proto 消息转为 SDK 判决。
func outcomeFromProto(p *pb.ForwardOutcome) sdk.ForwardOutcome {
	if p == nil {
		return sdk.ForwardOutcome{}
	}
	out := sdk.ForwardOutcome{
		Kind:               outcomeKindFromProto(p.Kind),
		FailoverScope:      sdk.FailoverScope(p.FailoverScope),
		Upstream:           upstreamFromProto(p.Upstream),
		Duration:           time.Duration(p.DurationMs) * time.Millisecond,
		RetryAfter:         time.Duration(p.RetryAfterMs) * time.Millisecond,
		Reason:             p.Reason,
		UpdatedCredentials: p.UpdatedCredentials,
		SafetyRejected:     p.SafetyRejected,
	}
	if p.Usage != nil {
		u := usageFromProto(p.Usage)
		out.Usage = &u
	}
	if p.FinalErrorDiagnostic != nil {
		out.FinalErrorDiagnostic = finalErrorDiagnosticFromProto(p.FinalErrorDiagnostic)
	}
	return out
}

func finalErrorDiagnosticToProto(d *sdk.FinalErrorDiagnostic) *pb.FinalErrorDiagnostic {
	if d == nil {
		return nil
	}
	out := &pb.FinalErrorDiagnostic{UpstreamErrorBody: d.UpstreamErrorBody}
	if len(d.OutboundRequests) > 0 {
		out.OutboundRequests = make([]*pb.OutboundRequestDiagnostic, 0, len(d.OutboundRequests))
		for _, request := range d.OutboundRequests {
			out.OutboundRequests = append(out.OutboundRequests, &pb.OutboundRequestDiagnostic{
				Transport:        request.Transport,
				Method:           request.Method,
				Url:              request.URL,
				Headers:          httpHeadersToProto(request.Headers),
				Body:             request.Body,
				StatusCode:       int32(request.StatusCode),
				BodyOriginalSize: request.BodyOriginalSize,
			})
		}
	}
	return out
}

func finalErrorDiagnosticFromProto(d *pb.FinalErrorDiagnostic) *sdk.FinalErrorDiagnostic {
	if d == nil {
		return nil
	}
	out := &sdk.FinalErrorDiagnostic{UpstreamErrorBody: d.UpstreamErrorBody}
	if len(d.OutboundRequests) > 0 {
		out.OutboundRequests = make([]sdk.OutboundRequestDiagnostic, 0, len(d.OutboundRequests))
		for _, request := range d.OutboundRequests {
			if request == nil {
				continue
			}
			out.OutboundRequests = append(out.OutboundRequests, sdk.OutboundRequestDiagnostic{
				Transport:        request.Transport,
				Method:           request.Method,
				URL:              request.Url,
				Headers:          protoHeadersToHTTP(request.Headers),
				Body:             request.Body,
				StatusCode:       int(request.StatusCode),
				BodyOriginalSize: request.BodyOriginalSize,
			})
		}
	}
	return out
}

func outcomeKindToProto(k sdk.OutcomeKind) pb.OutcomeKind {
	switch k {
	case sdk.OutcomeSuccess:
		return pb.OutcomeKind_OUTCOME_SUCCESS
	case sdk.OutcomeClientError:
		return pb.OutcomeKind_OUTCOME_CLIENT_ERROR
	case sdk.OutcomeAccountRateLimited:
		return pb.OutcomeKind_OUTCOME_ACCOUNT_RATE_LIMITED
	case sdk.OutcomeAccountDead:
		return pb.OutcomeKind_OUTCOME_ACCOUNT_DEAD
	case sdk.OutcomeUpstreamTransient:
		return pb.OutcomeKind_OUTCOME_UPSTREAM_TRANSIENT
	case sdk.OutcomeStreamAborted:
		return pb.OutcomeKind_OUTCOME_STREAM_ABORTED
	case sdk.OutcomeFamilyTransient:
		return pb.OutcomeKind_OUTCOME_FAMILY_TRANSIENT
	case sdk.OutcomeAccountUnavailable:
		return pb.OutcomeKind_OUTCOME_ACCOUNT_UNAVAILABLE
	case sdk.OutcomeAccountQuotaExhausted:
		return pb.OutcomeKind_OUTCOME_ACCOUNT_QUOTA_EXHAUSTED
	default:
		return pb.OutcomeKind_OUTCOME_UNKNOWN
	}
}

func outcomeKindFromProto(k pb.OutcomeKind) sdk.OutcomeKind {
	switch k {
	case pb.OutcomeKind_OUTCOME_SUCCESS:
		return sdk.OutcomeSuccess
	case pb.OutcomeKind_OUTCOME_CLIENT_ERROR:
		return sdk.OutcomeClientError
	case pb.OutcomeKind_OUTCOME_ACCOUNT_RATE_LIMITED:
		return sdk.OutcomeAccountRateLimited
	case pb.OutcomeKind_OUTCOME_ACCOUNT_DEAD:
		return sdk.OutcomeAccountDead
	case pb.OutcomeKind_OUTCOME_UPSTREAM_TRANSIENT:
		return sdk.OutcomeUpstreamTransient
	case pb.OutcomeKind_OUTCOME_STREAM_ABORTED:
		return sdk.OutcomeStreamAborted
	case pb.OutcomeKind_OUTCOME_FAMILY_TRANSIENT:
		return sdk.OutcomeFamilyTransient
	case pb.OutcomeKind_OUTCOME_ACCOUNT_UNAVAILABLE:
		return sdk.OutcomeAccountUnavailable
	case pb.OutcomeKind_OUTCOME_ACCOUNT_QUOTA_EXHAUSTED:
		return sdk.OutcomeAccountQuotaExhausted
	default:
		return sdk.OutcomeUnknown
	}
}

func upstreamToProto(u sdk.UpstreamResponse) *pb.UpstreamResponse {
	return &pb.UpstreamResponse{
		StatusCode: int32(u.StatusCode),
		Headers:    httpHeadersToProto(u.Headers),
		Body:       u.Body,
	}
}

func upstreamFromProto(p *pb.UpstreamResponse) sdk.UpstreamResponse {
	if p == nil {
		return sdk.UpstreamResponse{}
	}
	return sdk.UpstreamResponse{
		StatusCode: int(p.StatusCode),
		Headers:    protoHeadersToHTTP(p.Headers),
		Body:       p.Body,
	}
}

func usageToProto(u sdk.Usage) *pb.Usage {
	out := &pb.Usage{
		Model:                 u.Model,
		AccountCost:           u.AccountCost,
		UserCost:              u.UserCost,
		BillingMultiplier:     u.BillingMultiplier,
		Currency:              u.Currency,
		Summary:               u.Summary,
		FirstEventMs:          u.FirstEventMs,
		FirstTokenMs:          u.FirstTokenMs,
		WsDialMs:              u.WSDialMs,
		Metadata:              u.Metadata,
		InputTokens:           int64(u.InputTokens),
		OutputTokens:          int64(u.OutputTokens),
		CachedInputTokens:     int64(u.CachedInputTokens),
		CacheCreationTokens:   int64(u.CacheCreationTokens),
		ReasoningOutputTokens: int64(u.ReasoningOutputTokens),
		ReasoningEffort:       u.ReasoningEffort,
		InputPrice:            u.InputPrice,
		OutputPrice:           u.OutputPrice,
		CachedInputPrice:      u.CachedInputPrice,
		CacheCreationPrice:    u.CacheCreationPrice,
		InputCost:             u.InputCost,
		OutputCost:            u.OutputCost,
		CachedInputCost:       u.CachedInputCost,
		CacheCreationCost:     u.CacheCreationCost,
	}
	return out
}

func usageFromProto(p *pb.Usage) sdk.Usage {
	out := sdk.Usage{
		Model:                 p.Model,
		AccountCost:           p.AccountCost,
		UserCost:              p.UserCost,
		BillingMultiplier:     p.BillingMultiplier,
		Currency:              p.Currency,
		Summary:               p.Summary,
		FirstEventMs:          p.FirstEventMs,
		FirstTokenMs:          p.FirstTokenMs,
		WSDialMs:              p.WsDialMs,
		Metadata:              p.Metadata,
		InputTokens:           int(p.InputTokens),
		OutputTokens:          int(p.OutputTokens),
		CachedInputTokens:     int(p.CachedInputTokens),
		CacheCreationTokens:   int(p.CacheCreationTokens),
		ReasoningOutputTokens: int(p.ReasoningOutputTokens),
		ReasoningEffort:       p.ReasoningEffort,
		InputPrice:            p.InputPrice,
		OutputPrice:           p.OutputPrice,
		CachedInputPrice:      p.CachedInputPrice,
		CacheCreationPrice:    p.CacheCreationPrice,
		InputCost:             p.InputCost,
		OutputCost:            p.OutputCost,
		CachedInputCost:       p.CachedInputCost,
		CacheCreationCost:     p.CacheCreationCost,
	}
	return out
}

func protoHeadersToHTTP(ph map[string]*pb.HeaderValues) http.Header {
	h := make(http.Header, len(ph))
	for k, v := range ph {
		if v != nil {
			h[k] = v.Values
		}
	}
	return h
}

func httpHeadersToProto(h http.Header) map[string]*pb.HeaderValues {
	ph := make(map[string]*pb.HeaderValues, len(h))
	for k, v := range h {
		ph[k] = &pb.HeaderValues{Values: v}
	}
	return ph
}

func (s *GatewayGRPCServer) ValidateAccount(ctx context.Context, req *pb.CredentialsRequest) (*pb.Empty, error) {
	if err := s.Impl.ValidateAccount(ctx, req.Credentials); err != nil {
		return nil, err
	}
	return &pb.Empty{}, nil
}

// streamChunkSize 单条扩展 HTTP 响应分片携带的最大字节数。
// 给 proto 编码 / metadata 留足余量，同时把上游的大事件切片避免击穿对端接收限制。
const streamChunkSize = 256 * 1024

// bufferWriter 兜底捕获插件意外写入 Writer 的非流式响应。
type bufferWriter struct {
	headers http.Header
	code    int
	body    []byte
	err     error
	onLimit func()
}

func (w *bufferWriter) Header() http.Header {
	if w.headers == nil {
		w.headers = make(http.Header)
	}
	return w.headers
}

func (w *bufferWriter) Write(data []byte) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	if len(data) > sdk.MaxBufferedResponseBytes-len(w.body) {
		w.err = status.Error(codes.ResourceExhausted, "buffered plugin response exceeds payload budget")
		if w.onLimit != nil {
			w.onLimit()
		}
		return 0, w.err
	}
	if w.code == 0 {
		w.code = http.StatusOK
	}
	if len(w.body) == 0 && len(data) > 0 && w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", http.DetectContentType(data))
	}
	w.body = append(w.body, data...)
	return len(data), nil
}

func (w *bufferWriter) WriteHeader(statusCode int) { w.code = statusCode }
