package grpc

import (
	"github.com/hashicorp/go-plugin"

	sdk "github.com/DevilGenius/airgate-sdk/sdkgo"
)

// Handshake is shared by Core and all plugin processes.
var Handshake = plugin.HandshakeConfig{
	ProtocolVersion:  sdk.ProtocolVersion,
	MagicCookieKey:   "AIRGATE_PLUGIN",
	MagicCookieValue: "airgate-v1",
}

// PluginMap 插件类型到 go-plugin.Plugin 的映射键名
const (
	PluginKeyGateway    = "gateway"
	PluginKeyExtension  = "extension"
	PluginKeyMiddleware = "middleware"
)
