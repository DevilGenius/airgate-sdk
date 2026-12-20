package modelprobe

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DevilGenius/airgate-sdk/execution"
)

func TestModelList(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Method != "GET" || r.Header.Get("Authorization") != "Bearer test" {
			t.Error("bad request")
		}
		switch r.URL.Query().Get("after_id") {
		case "":
			_, _ = w.Write([]byte(`{"data":[{"id":" gpt-4.1 ","name":" GPT 4.1 "},{"id":"gpt-4.1","name":"duplicate"},{"id":" "},{"id":"gpt-4.1-mini"}],"has_more":true,"last_id":"id & cursor"}`))
		case "id & cursor":
			_, _ = w.Write([]byte(`{"data":[{"id":"gpt-4.1"},{"id":"other","display_name":"Other Model"}]}`))
		default:
			t.Error("invalid cursor")
		}
	}))
	defer server.Close()
	for _, base := range []string{"", server.URL, " " + server.URL + "/v1/ "} {
		body, _ := json.Marshal(map[string]string{"base_url": base, "api_key": " test "})
		status, _, payload, err := Handle(t.Context(), http.MethodPost, body, server.URL, func(h http.Header, key string) { h.Set("Authorization", "Bearer "+key) })
		if err != nil || status != 200 || string(payload) != `[{"id":"gpt-4.1","name":"GPT 4.1"},{"id":"gpt-4.1-mini","name":"gpt-4.1-mini"},{"id":"other","name":"Other Model"}]` {
			t.Fatalf("%d %s %v", status, payload, err)
		}
	}
}

func TestModelListFailuresAndEmpty(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/empty/v1/models":
			_, _ = w.Write([]byte(`{"data":[]}`))
		case "/malformed/v1/models":
			_, _ = w.Write([]byte(`{}`))
		case "/loop/v1/models":
			_, _ = w.Write([]byte(`{"data":[],"has_more":true,"last_id":"same"}`))
		case "/redirect/v1/models":
			http.Redirect(w, r, "/unexpected", http.StatusFound)
		case "/reject/v1/models":
			http.Error(w, "private error", http.StatusTeapot)
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
		}
	}))
	defer server.Close()
	for _, tc := range []struct {
		path, key, proxy string
		status           int
	}{
		{"empty", "test", "", 200}, {"malformed", "test", "", 502}, {"loop", "test", "", 502}, {"redirect", "test", "", 302}, {"reject", "test", "", 418}, {"missing", "", "", 400}, {"proxy", "test", "http://%zz:8080", 400},
	} {
		body, _ := json.Marshal(map[string]string{"base_url": server.URL + "/" + tc.path, "api_key": tc.key, "proxy_url": tc.proxy})
		status, _, payload, err := Handle(t.Context(), http.MethodPost, body, "", func(http.Header, string) {})
		if err != nil || status != tc.status || status == 200 && string(payload) != "[]" {
			t.Fatalf("%s: %d %q %v", tc.path, status, payload, err)
		}
		if status != 200 && status != 400 {
			var result struct {
				Failure *execution.MaintenanceFailure `json:"failure"`
			}
			if json.Unmarshal(payload, &result) != nil || result.Failure == nil || status == 418 && string(result.Failure.Diagnostic) != "private error\n" {
				t.Fatalf("%s: missing internal diagnostic", tc.path)
			}
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if status, _, _, _ := Handle(ctx, http.MethodPost, []byte(`{"api_key":"test"}`), server.URL, func(http.Header, string) {}); status == 200 {
		t.Fatal("ignored cancellation")
	}
}
