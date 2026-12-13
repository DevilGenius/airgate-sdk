package grpc

import (
	"context"
	"errors"
	"net/http"

	"testing"

	"google.golang.org/grpc"

	pb "github.com/DevilGenius/airgate-sdk/protocol/proto"
	sdk "github.com/DevilGenius/airgate-sdk/sdkgo"
)

type metadataGatewayPlugin struct {
	wireExecutor
	validateErr error
}

func (p *metadataGatewayPlugin) Info() sdk.PluginInfo {
	return sdk.PluginInfo{Type: sdk.PluginTypeGateway}
}
func (p *metadataGatewayPlugin) Init(sdk.PluginContext) error { return nil }
func (p *metadataGatewayPlugin) Start(context.Context) error  { return nil }
func (p *metadataGatewayPlugin) Stop(context.Context) error   { return nil }
func (p *metadataGatewayPlugin) Platform() string             { return "openai" }
func (p *metadataGatewayPlugin) Routes() []sdk.RouteDefinition {
	return []sdk.RouteDefinition{{Method: "POST", Path: "/v1/chat/completions", Description: "chat", Metadata: map[string]string{"kind": "chat"}}}
}
func (p *metadataGatewayPlugin) ValidateAccount(context.Context, map[string]string) error {
	return p.validateErr
}
func (p *metadataGatewayPlugin) HandleWebSocket(context.Context, sdk.WebSocketConn) (sdk.ForwardOutcome, error) {
	return sdk.ForwardOutcome{}, sdk.ErrNotSupported
}

func TestGatewayGRPCServerMetadataAndValidate(t *testing.T) {
	plugin := &metadataGatewayPlugin{}
	server := &GatewayGRPCServer{Impl: plugin}

	platform, err := server.GetPlatform(context.Background(), &pb.Empty{})
	if err != nil || platform.Value != "openai" {
		t.Fatalf("GetPlatform() = %+v, %v", platform, err)
	}
	routes, err := server.GetRoutes(context.Background(), &pb.Empty{})
	if err != nil || len(routes.Routes) != 1 || routes.Routes[0].Path != "/v1/chat/completions" {
		t.Fatalf("GetRoutes() = %+v, %v", routes, err)
	}
	if _, err := server.ValidateAccount(context.Background(), &pb.CredentialsRequest{Credentials: map[string]string{"api_key": "sk"}}); err != nil {
		t.Fatalf("ValidateAccount() error = %v", err)
	}

	validateErr := errors.New("bad credentials")
	plugin.validateErr = validateErr
	if _, err := server.ValidateAccount(context.Background(), &pb.CredentialsRequest{}); !errors.Is(err, validateErr) {
		t.Fatalf("ValidateAccount error = %v, want %v", err, validateErr)
	}
}

func TestBufferWriterBranches(t *testing.T) {
	writer := &bufferWriter{}
	writer.Header().Set("X-Test", "1")
	writer.WriteHeader(http.StatusCreated)
	n, err := writer.Write([]byte("abc"))
	if err != nil || n != 3 || writer.code != http.StatusCreated || string(writer.body) != "abc" {
		t.Fatalf("bufferWriter write n=%d err=%v state=%+v", n, err, writer)
	}

	writer = &bufferWriter{body: make([]byte, PluginGRPCMaxMessageBytes)}
	if n, err := writer.Write([]byte("x")); err == nil || n != 0 {
		t.Fatalf("expected overflow error, n=%d err=%v", n, err)
	}
	if n, err := writer.Write([]byte("again")); err == nil || n != 0 {
		t.Fatalf("expected sticky overflow error, n=%d err=%v", n, err)
	}
}

type testGatewayServiceClient struct {
	platformResp *pb.StringResponse
	routesResp   *pb.RoutesResponse
	err          error

	platformCalls int
	routesCalls   int
	validateReq   *pb.CredentialsRequest
}

func (c *testGatewayServiceClient) GetPlatform(context.Context, *pb.Empty, ...grpc.CallOption) (*pb.StringResponse, error) {
	c.platformCalls++
	if c.err != nil {
		return nil, c.err
	}
	return c.platformResp, nil
}
func (c *testGatewayServiceClient) GetRoutes(context.Context, *pb.Empty, ...grpc.CallOption) (*pb.RoutesResponse, error) {
	c.routesCalls++
	if c.err != nil {
		return nil, c.err
	}
	return c.routesResp, nil
}

func (c *testGatewayServiceClient) ValidateAccount(_ context.Context, req *pb.CredentialsRequest, _ ...grpc.CallOption) (*pb.Empty, error) {
	c.validateReq = req
	if c.err != nil {
		return nil, c.err
	}
	return &pb.Empty{}, nil
}
func (c *testGatewayServiceClient) HandleWebSocket(context.Context, ...grpc.CallOption) (grpc.BidiStreamingClient[pb.WebSocketFrame, pb.WebSocketFrame], error) {
	return nil, nil
}

func TestGatewayGRPCClientMetadataCacheAndInvalidate(t *testing.T) {
	fake := &testGatewayServiceClient{
		platformResp: &pb.StringResponse{Value: "openai"},
		routesResp:   &pb.RoutesResponse{Routes: []*pb.RouteDefinitionProto{{Method: "POST", Path: "/chat"}}},
	}
	client := &GatewayGRPCClient{gateway: fake}

	if got := client.Platform(); got != "openai" {
		t.Fatalf("Platform() = %q", got)
	}
	if got := client.Platform(); got != "openai" || fake.platformCalls != 1 {
		t.Fatalf("Platform cache got=%q calls=%d", got, fake.platformCalls)
	}
	if routes := client.Routes(); len(routes) != 1 || routes[0].Path != "/chat" || fake.routesCalls != 1 {
		t.Fatalf("Routes() = %+v calls=%d", routes, fake.routesCalls)
	}

	client.InvalidateCache()
	_ = client.Platform()
	_ = client.Routes()
	if fake.platformCalls != 2 || fake.routesCalls != 2 {
		t.Fatalf("cache was not invalidated: platform=%d routes=%d", fake.platformCalls, fake.routesCalls)
	}
}

func TestGatewayGRPCClientMetadataErrorsReturnZeroValues(t *testing.T) {
	fake := &testGatewayServiceClient{err: errors.New("transport")}
	client := &GatewayGRPCClient{gateway: fake}
	if got := client.Platform(); got != "" {
		t.Fatalf("Platform on error = %q", got)
	}
	if got := client.Routes(); got != nil {
		t.Fatalf("Routes on error = %+v", got)
	}
}
