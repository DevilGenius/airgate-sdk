package devserver

import (
	"log"

	"net/http"
	"strings"

	"github.com/gorilla/websocket"

	sdk "github.com/DevilGenius/airgate-sdk/sdkgo"
)

// ProxyHandler 将请求代理给插件
type ProxyHandler struct {
	plugin    sdk.GatewayPlugin
	store     *AccountStore
	scheduler *Scheduler
}

func (p *ProxyHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if isWebSocketUpgrade(r) {
		p.handleWebSocket(w, r)
		return
	}
	p.handleHTTP(w, r)
}

func isWebSocketUpgrade(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
}

func (p *ProxyHandler) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	account := p.selectAccount()
	if account == nil {
		http.Error(w, `{"error":"no accounts configured"}`, http.StatusServiceUnavailable)
		return
	}

	upgrader := websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool { return true },
	}
	wsConn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("WebSocket 升级失败: %v", err)
		return
	}
	defer func() {
		if err := wsConn.Close(); err != nil {
			log.Printf("关闭 WebSocket 连接失败: %v", err)
		}
	}()

	conn := &devWebSocketConn{
		conn: wsConn,
		info: &sdk.WebSocketConnectInfo{
			Path:       r.URL.Path,
			Query:      r.URL.RawQuery,
			Headers:    r.Header,
			RemoteAddr: r.RemoteAddr,
			Account: &sdk.Account{
				ID:          account.ID,
				Credentials: account.Credentials,
				ProxyURL:    account.ProxyURL,
			},
		},
	}

	log.Printf("WebSocket 连接建立: %s, account=%d", r.URL.Path, account.ID)

	if _, err := p.plugin.HandleWebSocket(r.Context(), conn); err != nil {
		log.Printf("WebSocket 处理结束: %v", err)
	}
}

func (p *ProxyHandler) selectAccount() *DevAccount {
	if p.scheduler != nil {
		return p.scheduler.Select()
	}
	return p.store.First()
}

// devWebSocketConn 包装 gorilla/websocket.Conn 为 sdk.WebSocketConn
type devWebSocketConn struct {
	conn *websocket.Conn
	info *sdk.WebSocketConnectInfo
}

func (c *devWebSocketConn) ReadMessage() (int, []byte, error) {
	msgType, data, err := c.conn.ReadMessage()
	if err != nil {
		return 0, nil, err
	}
	sdkType := sdk.WSMessageText
	if msgType == websocket.BinaryMessage {
		sdkType = sdk.WSMessageBinary
	}
	return sdkType, data, nil
}

func (c *devWebSocketConn) WriteMessage(messageType int, data []byte) error {
	wsType := websocket.TextMessage
	if messageType == sdk.WSMessageBinary {
		wsType = websocket.BinaryMessage
	}
	return c.conn.WriteMessage(wsType, data)
}

func (c *devWebSocketConn) ConnectInfo() *sdk.WebSocketConnectInfo {
	return c.info
}

func (c *devWebSocketConn) Close(code int, reason string) error {
	msg := websocket.FormatCloseMessage(code, reason)
	_ = c.conn.WriteMessage(websocket.CloseMessage, msg)
	return c.conn.Close()
}
