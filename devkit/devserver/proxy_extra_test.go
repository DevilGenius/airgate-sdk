package devserver

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorilla/websocket"

	sdk "github.com/DevilGenius/airgate-sdk/sdkgo"
)

func storeWithAccounts(t *testing.T, accounts ...DevAccount) *AccountStore {
	t.Helper()
	store := NewAccountStore(filepath.Join(t.TempDir(), "accounts.json"))
	for _, account := range accounts {
		store.Create(account)
	}
	return store
}

func TestProxyNoAccountsAndReadBodyError(t *testing.T) {
	handler := &ProxyHandler{plugin: &runGatewayPlugin{}, store: NewAccountStore(filepath.Join(t.TempDir(), "accounts.json"))}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "no accounts") {
		t.Fatalf("no accounts response status=%d body=%s", rec.Code, rec.Body.String())
	}

	handler.store = storeWithAccounts(t, DevAccount{Name: "a1"})
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	req.Body = errReadCloser{}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "read body failed") {
		t.Fatalf("read error response status=%d body=%s", rec.Code, rec.Body.String())
	}
}

type errReadCloser struct{}

func (errReadCloser) Read([]byte) (int, error) { return 0, errors.New("read failed") }
func (errReadCloser) Close() error             { return nil }

type wsDevGateway struct {
	testExecutor
	info *sdk.WebSocketConnectInfo
}

func (g *wsDevGateway) Info() sdk.PluginInfo         { return sdk.PluginInfo{Type: sdk.PluginTypeGateway} }
func (g *wsDevGateway) Init(sdk.PluginContext) error { return nil }
func (g *wsDevGateway) Start(context.Context) error  { return nil }
func (g *wsDevGateway) Stop(context.Context) error   { return nil }
func (g *wsDevGateway) Platform() string             { return "test" }
func (g *wsDevGateway) Models() []sdk.ModelInfo      { return nil }
func (g *wsDevGateway) Routes() []sdk.RouteDefinition {
	return []sdk.RouteDefinition{{Method: http.MethodGet, Path: "/ws"}}
}

func (g *wsDevGateway) ValidateAccount(context.Context, map[string]string) error { return nil }
func (g *wsDevGateway) HandleWebSocket(_ context.Context, conn sdk.WebSocketConn) (sdk.ForwardOutcome, error) {
	g.info = conn.ConnectInfo()
	msgType, data, err := conn.ReadMessage()
	if err != nil {
		return sdk.ForwardOutcome{}, err
	}
	if msgType != sdk.WSMessageBinary {
		return sdk.ForwardOutcome{}, errors.New("expected binary message")
	}
	if err := conn.WriteMessage(sdk.WSMessageText, append([]byte("echo:"), data...)); err != nil {
		return sdk.ForwardOutcome{}, err
	}
	return sdk.ForwardOutcome{Kind: sdk.OutcomeSuccess}, conn.Close(websocket.CloseNormalClosure, "done")
}

func TestProxyServeHTTPWebSocket(t *testing.T) {
	gateway := &wsDevGateway{}
	handler := &ProxyHandler{
		plugin: gateway,
		store: storeWithAccounts(t, DevAccount{
			Name:        "a1",
			Credentials: map[string]string{"api_key": "sk"},
			ProxyURL:    "http://proxy",
		}),
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/ws?x=1"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, http.Header{"X-Test": {"1"}})
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer func() {
		_ = conn.Close()
	}()

	if err := conn.WriteMessage(websocket.BinaryMessage, []byte("hello")); err != nil {
		t.Fatalf("WriteMessage() error = %v", err)
	}
	msgType, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("ReadMessage() error = %v", err)
	}
	if msgType != websocket.TextMessage || string(data) != "echo:hello" {
		t.Fatalf("ws reply type=%d data=%q", msgType, data)
	}
	if gateway.info == nil || gateway.info.Path != "/ws" || gateway.info.Query != "x=1" || gateway.info.Headers.Get("X-Test") != "1" {
		t.Fatalf("connect info = %+v", gateway.info)
	}
	if gateway.info.Account.Credentials["api_key"] != "sk" || gateway.info.Account.ProxyURL != "http://proxy" {
		t.Fatalf("connect account = %+v", gateway.info.Account)
	}
}

type textBinaryWSGateway struct{ testExecutor }

func (g *textBinaryWSGateway) Info() sdk.PluginInfo {
	return sdk.PluginInfo{Type: sdk.PluginTypeGateway}
}
func (g *textBinaryWSGateway) Init(sdk.PluginContext) error { return nil }
func (g *textBinaryWSGateway) Start(context.Context) error  { return nil }
func (g *textBinaryWSGateway) Stop(context.Context) error   { return nil }
func (g *textBinaryWSGateway) Platform() string             { return "test" }
func (g *textBinaryWSGateway) Models() []sdk.ModelInfo      { return nil }
func (g *textBinaryWSGateway) Routes() []sdk.RouteDefinition {
	return []sdk.RouteDefinition{{Method: http.MethodGet, Path: "/ws"}}
}

func (g *textBinaryWSGateway) ValidateAccount(context.Context, map[string]string) error { return nil }
func (g *textBinaryWSGateway) HandleWebSocket(_ context.Context, conn sdk.WebSocketConn) (sdk.ForwardOutcome, error) {
	msgType, data, err := conn.ReadMessage()
	if err != nil {
		return sdk.ForwardOutcome{}, err
	}
	if msgType != sdk.WSMessageText {
		return sdk.ForwardOutcome{}, errors.New("expected text message")
	}
	if err := conn.WriteMessage(sdk.WSMessageBinary, append([]byte("bin:"), data...)); err != nil {
		return sdk.ForwardOutcome{}, err
	}
	return sdk.ForwardOutcome{Kind: sdk.OutcomeSuccess}, conn.Close(websocket.CloseNormalClosure, "done")
}

func TestProxyServeHTTPWebSocketTextAndBinaryBranches(t *testing.T) {
	handler := &ProxyHandler{
		plugin: &textBinaryWSGateway{},
		store:  storeWithAccounts(t, DevAccount{Name: "a1"}),
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/ws"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer func() {
		_ = conn.Close()
	}()

	if err := conn.WriteMessage(websocket.TextMessage, []byte("hello")); err != nil {
		t.Fatalf("WriteMessage() error = %v", err)
	}
	msgType, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("ReadMessage() error = %v", err)
	}
	if msgType != websocket.BinaryMessage || string(data) != "bin:hello" {
		t.Fatalf("ws reply type=%d data=%q", msgType, data)
	}
}

func TestProxyWebSocketNoAccountAndUpgradeFailure(t *testing.T) {
	handler := &ProxyHandler{
		plugin: &textBinaryWSGateway{},
		store:  NewAccountStore(filepath.Join(t.TempDir(), "accounts.json")),
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/ws", nil)
	req.Header.Set("Upgrade", "websocket")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "no accounts") {
		t.Fatalf("no account websocket status=%d body=%s", rec.Code, rec.Body.String())
	}

	handler.store = storeWithAccounts(t, DevAccount{Name: "a1"})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/ws", nil)
	req.Header.Set("Upgrade", "websocket")
	handler.ServeHTTP(rec, req)
	if rec.Code == http.StatusSwitchingProtocols {
		t.Fatalf("malformed websocket request unexpectedly upgraded")
	}
}
