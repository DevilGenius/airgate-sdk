package sdk

import (
	"context"
	"net/http"

	"github.com/DevilGenius/airgate-sdk/execution"
)

const (
	WSMessageText   = 1
	WSMessageBinary = 2
)

// WebSocketConn abstracts an inbound duplex session, not an upstream transport.
type WebSocketConn interface {
	ReadMessage() (messageType int, data []byte, err error)
	WriteMessage(messageType int, data []byte) error
	ConnectInfo() *WebSocketConnectInfo
	Close(code int, reason string) error
}

type WebSocketConnectInfo struct {
	Path         string
	Query        string
	Headers      http.Header
	RemoteAddr   string
	ConnectionID string
	Account      *Account
}

// GatewayPlugin 必须声明能力并实现单次执行。流式和非流式都经由 Execute；
// 插件返回执行证据和计量，账号、模型、预算和下一次尝试由 Core 决定。
type GatewayPlugin interface {
	Plugin
	execution.Executor

	Platform() string
	Routes() []RouteDefinition
	ValidateAccount(context.Context, map[string]string) error

	// 独立的入站双向会话；不支持时返回 ErrNotSupported。
	HandleWebSocket(context.Context, WebSocketConn) (ForwardOutcome, error)
}
