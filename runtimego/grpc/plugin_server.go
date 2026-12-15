package grpc

import (
	"context"
	"encoding/json/v2"
	"log/slog"
	"strings"

	goplugin "github.com/hashicorp/go-plugin"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/DevilGenius/airgate-sdk/protocol/proto"
	sdk "github.com/DevilGenius/airgate-sdk/sdkgo"
)

// PluginGRPCServer 将 sdk.Plugin 实现包装为 gRPC 服务端
//
// Broker 字段由 GatewayGRPCPlugin / ExtensionGRPCPlugin 在 GRPCServer 钩子里注入。
// 它代表插件进程侧的 hashicorp/go-plugin GRPCBroker，用于通过 broker.Dial() 拿到
// Core 暴露的反向调用连接。
type PluginGRPCServer struct {
	pb.UnimplementedPluginServiceServer
	Impl   sdk.Plugin
	Broker *goplugin.GRPCBroker
}

func (s *PluginGRPCServer) GetInfo(_ context.Context, _ *pb.Empty) (*pb.PluginInfoResponse, error) {
	info := s.Impl.Info()
	resp := &pb.PluginInfoResponse{
		Id:           info.ID,
		Name:         info.Name,
		Version:      info.Version,
		Description:  info.Description,
		Author:       info.Author,
		Type:         string(info.Type),
		SdkVersion:   info.SDKVersion,
		Dependencies: info.Dependencies,
		DispatchDsl:  dispatchDSLToProto(info.DispatchDSL),
		Metadata:     info.Metadata,
		AccountPlans: accountPlansToProto(info.AccountPlans),
	}

	if len(info.ConfigSchema) > 0 {
		resp.ConfigSchema = make([]*pb.ConfigFieldProto, 0, len(info.ConfigSchema))
	}
	for _, cf := range info.ConfigSchema {
		resp.ConfigSchema = append(resp.ConfigSchema, &pb.ConfigFieldProto{
			Key:          cf.Key,
			Label:        cf.Label,
			Type:         cf.Type,
			Required:     cf.Required,
			DefaultValue: cf.Default,
			Description:  cf.Description,
			Placeholder:  cf.Placeholder,
		})
		for _, option := range cf.Options {
			resp.ConfigSchema[len(resp.ConfigSchema)-1].Options = append(resp.ConfigSchema[len(resp.ConfigSchema)-1].Options, &pb.ConfigFieldOptionProto{
				Value: option.Value,
				Label: option.Label,
			})
		}
	}

	if len(info.AccountTypes) > 0 {
		resp.AccountTypes = make([]*pb.AccountTypeProto, 0, len(info.AccountTypes))
	}
	for _, at := range info.AccountTypes {
		atProto := &pb.AccountTypeProto{
			Key:         at.Key,
			Label:       at.Label,
			Description: at.Description,
		}
		if len(at.Fields) > 0 {
			atProto.Fields = make([]*pb.CredentialFieldProto, 0, len(at.Fields))
		}
		for _, f := range at.Fields {
			atProto.Fields = append(atProto.Fields, &pb.CredentialFieldProto{
				Key:          f.Key,
				Label:        f.Label,
				Type:         f.Type,
				Required:     f.Required,
				Placeholder:  f.Placeholder,
				EditDisabled: f.EditDisabled,
			})
		}
		resp.AccountTypes = append(resp.AccountTypes, atProto)
	}
	if len(info.FrontendPages) > 0 {
		resp.FrontendPages = make([]*pb.FrontendPageProto, 0, len(info.FrontendPages))
	}
	for _, p := range info.FrontendPages {
		resp.FrontendPages = append(resp.FrontendPages, &pb.FrontendPageProto{
			Path:        p.Path,
			Title:       p.Title,
			Icon:        p.Icon,
			Description: p.Description,
			Audience:    p.Audience,
		})
	}
	if len(info.FrontendWidgets) > 0 {
		resp.FrontendWidgets = make([]*pb.FrontendWidgetProto, 0, len(info.FrontendWidgets))
	}
	for _, w := range info.FrontendWidgets {
		resp.FrontendWidgets = append(resp.FrontendWidgets, &pb.FrontendWidgetProto{
			Slot:      w.Slot,
			EntryFile: w.EntryFile,
			Title:     w.Title,
		})
	}

	resp.InstructionPresets = info.InstructionPresets
	if len(info.Capabilities) > 0 {
		resp.Capabilities = make([]string, len(info.Capabilities))
		for i, c := range info.Capabilities {
			resp.Capabilities[i] = string(c)
		}
	}
	resp.Priority = info.Priority

	return resp, nil
}

func (s *PluginGRPCServer) Init(_ context.Context, req *pb.InitRequest) (*pb.Empty, error) {
	info := s.Impl.Info()

	// go-plugin redirects stdout after the handshake. Bind the async writer
	// here, not in Serve before stdout has switched to the plugin pipe.
	sdk.InitAsyncLogger("plugin."+info.ID, req.LogLevel, sdk.LogFormat())

	slog.Info("plugin_init_start", sdk.LogFieldPluginID, info.ID)

	pctx := &grpcPluginContext{
		config:             &mapConfig{data: req.Config},
		broker:             s.Broker,
		coreInvokeBrokerID: req.CoreInvokeBrokerId,
	}
	if err := s.Impl.Init(pctx); err != nil {
		slog.Error("plugin_init_failed",
			sdk.LogFieldPluginID, info.ID,
			sdk.LogFieldError, err,
		)
		sdk.FlushLogs()
		return nil, err
	}
	slog.Info("plugin_init_completed", sdk.LogFieldPluginID, info.ID)
	return &pb.Empty{}, nil
}

func (s *PluginGRPCServer) UpdateConfig(_ context.Context, req *pb.InitRequest) (*pb.Empty, error) {
	watcher, ok := s.Impl.(sdk.ConfigWatcher)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "plugin does not support config hot reload")
	}
	if err := watcher.OnConfigUpdate(&mapConfig{data: req.Config}); err != nil {
		return nil, err
	}
	return &pb.Empty{}, nil
}

func (s *PluginGRPCServer) Start(ctx context.Context, _ *pb.Empty) (*pb.Empty, error) {
	info := s.Impl.Info()
	slog.Info("plugin_start", sdk.LogFieldPluginID, info.ID)
	if err := s.Impl.Start(ctx); err != nil {
		slog.Error("plugin_start_failed",
			sdk.LogFieldPluginID, info.ID,
			sdk.LogFieldError, err,
		)
		sdk.FlushLogs()
		return nil, err
	}
	return &pb.Empty{}, nil
}

func (s *PluginGRPCServer) Stop(ctx context.Context, _ *pb.Empty) (*pb.Empty, error) {
	defer sdk.FlushLogs()
	info := s.Impl.Info()
	slog.Info("plugin_stop", sdk.LogFieldPluginID, info.ID)
	if err := s.Impl.Stop(ctx); err != nil {
		slog.Error("plugin_stop_failed",
			sdk.LogFieldPluginID, info.ID,
			sdk.LogFieldError, err,
		)
		return nil, err
	}
	return &pb.Empty{}, nil
}

// HealthCheck 健康检查，如果插件实现了 HealthChecker 接口则调用，否则默认返回成功
func (s *PluginGRPCServer) HealthCheck(ctx context.Context, _ *pb.Empty) (*pb.Empty, error) {
	if checker, ok := s.Impl.(sdk.HealthChecker); ok {
		if err := checker.HealthCheck(ctx); err != nil {
			return nil, err
		}
	}
	return &pb.Empty{}, nil
}

// GetWebAssets 获取插件的前端静态资源
func (s *PluginGRPCServer) GetWebAssets(_ context.Context, _ *pb.Empty) (*pb.WebAssetsResponse, error) {
	provider, ok := s.Impl.(sdk.WebAssetsProvider)
	if !ok {
		return &pb.WebAssetsResponse{HasAssets: false}, nil
	}
	assets := provider.GetWebAssets()
	if len(assets) == 0 {
		return &pb.WebAssetsResponse{HasAssets: false}, nil
	}
	resp := &pb.WebAssetsResponse{HasAssets: true, Files: make([]*pb.WebAssetFile, 0, len(assets))}
	for path, content := range assets {
		resp.Files = append(resp.Files, &pb.WebAssetFile{
			Path:    path,
			Content: content,
		})
	}
	return resp, nil
}

// GetSchema 获取插件结构化能力清单。
func (s *PluginGRPCServer) GetSchema(_ context.Context, _ *pb.Empty) (*pb.PluginSchemaResponse, error) {
	provider, ok := s.Impl.(sdk.SchemaProvider)
	if !ok {
		return &pb.PluginSchemaResponse{}, nil
	}
	return schemaToProto(provider.Schema()), nil
}

// HandleRequest 通用请求代理，插件实现 RequestHandler 接口即可处理自定义请求
func (s *PluginGRPCServer) HandleRequest(ctx context.Context, req *pb.HttpRequest) (*pb.HttpResponse, error) {
	if strings.HasPrefix(req.Path, sdk.RuntimeControlPrefix) {
		return s.handleRuntime(ctx, req)
	}
	handler, ok := s.Impl.(sdk.RequestHandler)
	if !ok {
		body, _ := json.Marshal(map[string]string{"error": "plugin does not implement RequestHandler"})
		return &pb.HttpResponse{StatusCode: 501, Body: body}, nil
	}
	headers := protoHeadersToHTTP(req.Headers)
	status, respHeaders, body, err := handler.HandleRequest(ctx, req.Method, req.Path, req.Query, headers, req.Body)
	if err != nil {
		errBody, _ := json.Marshal(map[string]string{"error": err.Error()})
		return &pb.HttpResponse{StatusCode: 500, Body: errBody}, nil
	}
	return &pb.HttpResponse{
		StatusCode: int32(status),
		Headers:    httpHeadersToProto(respHeaders),
		Body:       body,
	}, nil
}
