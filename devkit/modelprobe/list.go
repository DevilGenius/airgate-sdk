// Package modelprobe supports account diagnostics on gateways that expose
// GET /v1/models. It never supplies a business catalog or static model IDs.
package modelprobe

import (
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/DevilGenius/airgate-sdk/execution"
)

// Handle serves the gateway's internal accounts/models action. Authentication
// and the default endpoint belong to the gateway, not the routing catalog.
func Handle(ctx context.Context, method string, body []byte, defaultURL string, authorize func(http.Header, string)) (int, http.Header, []byte, error) {
	if method != http.MethodPost {
		return http.StatusMethodNotAllowed, nil, nil, nil
	}
	var input struct {
		Key      string `json:"api_key"`
		BaseURL  string `json:"base_url"`
		ProxyURL string `json:"proxy_url"`
	}
	if json.Unmarshal(body, &input) != nil || strings.TrimSpace(input.Key) == "" {
		return http.StatusBadRequest, nil, nil, nil
	}
	base := strings.TrimRight(strings.TrimSpace(input.BaseURL), "/")
	if base == "" {
		base = defaultURL
	}
	endpoint, err := url.Parse(base)
	if err != nil || endpoint.Hostname() == "" || endpoint.User != nil || (endpoint.Scheme != "http" && endpoint.Scheme != "https") || endpoint.RawQuery != "" || endpoint.Fragment != "" {
		return http.StatusBadRequest, nil, nil, nil
	}
	endpoint.Path = strings.TrimSuffix(endpoint.Path, "/v1") + "/v1/models"
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if input.ProxyURL != "" {
		proxy, err := url.Parse(input.ProxyURL)
		if err != nil || proxy.Hostname() == "" || proxy.Scheme == "" {
			return http.StatusBadRequest, nil, nil, nil
		}
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.Proxy = http.ProxyURL(proxy)
		client.Transport = transport
		defer transport.CloseIdleConnections()
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	models := make([]model, 0)
	seen := map[string]bool{}
	cursors := map[string]bool{}
	remaining := int64(4 << 20)
	for page := 0; page < 100; page++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
		if err != nil {
			return http.StatusBadRequest, nil, nil, nil
		}
		authorize(req.Header, strings.TrimSpace(input.Key))
		resp, err := client.Do(req)
		if err != nil {
			return execution.MaintenanceFromError(err).Response(http.StatusBadGateway)
		}
		if resp.StatusCode != http.StatusOK {
			failure := execution.MaintenanceFromResult(execution.ReadHTTPFailure(resp))
			_ = resp.Body.Close()
			return failure.Response(resp.StatusCode)
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, remaining+1))
		_ = resp.Body.Close()
		remaining -= int64(len(data))
		var result struct {
			Data []struct {
				ID          string `json:"id"`
				Name        string `json:"name"`
				DisplayName string `json:"display_name"`
			} `json:"data"`
			HasMore bool   `json:"has_more"`
			LastID  string `json:"last_id"`
		}
		if err != nil || remaining < 0 || json.Unmarshal(data, &result) != nil || result.Data == nil {
			return execution.MaintenanceLocal(execution.MaintenanceInvalidResponse).Response(http.StatusBadGateway)
		}
		for _, row := range result.Data {
			id := strings.TrimSpace(row.ID)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			name := strings.TrimSpace(row.DisplayName)
			if name == "" {
				name = strings.TrimSpace(row.Name)
			}
			if name == "" {
				name = id
			}
			models = append(models, model{ID: id, Name: name})
		}
		if !result.HasMore {
			payload, err := json.Marshal(models)
			return http.StatusOK, nil, payload, err
		}
		if result.LastID == "" || cursors[result.LastID] {
			return execution.MaintenanceLocal(execution.MaintenanceInvalidResponse).Response(http.StatusBadGateway)
		}
		cursors[result.LastID] = true
		endpoint.RawQuery = url.Values{"after_id": {result.LastID}}.Encode()
	}
	return execution.MaintenanceLocal(execution.MaintenanceInvalidResponse).Response(http.StatusBadGateway)
}

type model struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
