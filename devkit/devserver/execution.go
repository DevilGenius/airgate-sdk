package devserver

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/DevilGenius/airgate-sdk/execution"
	"github.com/DevilGenius/airgate-sdk/protocol"
	sdk "github.com/DevilGenius/airgate-sdk/sdkgo"
)

// Dev ingress uses the same declared native HTTP paths as Core. It never
// rewrites a model or sends inbound authentication headers to a provider.
func (p *ProxyHandler) handleHTTP(w http.ResponseWriter, r *http.Request) {
	account := p.selectAccount()
	if account == nil {
		http.Error(w, "no accounts configured", http.StatusServiceUnavailable)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, protocol.MaxPayloadBytes))
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			http.Error(w, "request too large", http.StatusRequestEntityTooLarge)
		} else {
			http.Error(w, "read body failed", 400)
		}
		return
	}
	var fields struct {
		Model  string `json:"model"`
		Stream bool   `json:"stream"`
	}
	if json.Unmarshal(body, &fields) != nil || fields.Model == "" {
		http.Error(w, "invalid request or missing model", 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	d, err := p.plugin.Describe(ctx)
	if err != nil || d.Validate() != nil {
		http.Error(w, "invalid execution description", http.StatusBadGateway)
		return
	}
	deadline, _ := ctx.Deadline()
	id := sdk.ExtractOrGenerateRequestID(r.Header)
	seen := map[int64]bool{}
	for account != nil && !seen[account.ID] {
		seen[account.ID] = true
		iface, ok := devInterface(d, account.AccountType, r.URL.Path)
		if !ok {
			http.Error(w, "unsupported execution endpoint", 404)
			return
		}
		headers := map[string]string{}
		for _, name := range []string{"openai-beta", "anthropic-beta", "anthropic-version"} {
			if value := r.Header.Get(name); value != "" {
				headers[name] = value
			}
		}
		req := execution.Request{Interface: iface, RequestID: id, AttemptID: id + ":" + strconv.Itoa(len(seen)), AdapterVersion: "1", Deadline: deadline, Model: fields.Model,
			Account: execution.Account{ID: strconv.FormatInt(account.ID, 10), Platform: p.plugin.Platform(), Type: account.AccountType, Credentials: maps.Clone(account.Credentials), ProxyURL: account.ProxyURL},
			Input:   protocol.Input{Native: &protocol.RawRequest{Body: body, Headers: headers}},
		}
		sink := &devSink{w: w, stream: fields.Stream}
		result, err := p.plugin.Execute(ctx, req, sink)
		if err != nil || sink.err != nil || result.Validate() != nil || ctx.Err() != nil {
			if !sink.committed {
				http.Error(w, "execution failed", http.StatusBadGateway)
			}
			return
		}
		if p.scheduler != nil {
			p.scheduler.ReportResult(account.ID, result)
		}
		if result.Status == execution.Completed {
			if !fields.Stream {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write(sink.body.Bytes())
			}
			return
		}
		if sink.committed {
			return
		}
		if p.scheduler != nil && sink.body.Len() == 0 && p.scheduler.IsRetryable(result) {
			account = p.selectAccount()
			continue
		}
		code := http.StatusBadGateway
		if f := result.Failure; f != nil && f.HTTPStatus >= 400 {
			code = f.HTTPStatus
		}
		http.Error(w, http.StatusText(code), code)
		return
	}
	http.Error(w, "all accounts exhausted", http.StatusServiceUnavailable)
}

func devInterface(d execution.Description, kind, path string) (protocol.Interface, bool) {
	var selected protocol.Interface
	for _, t := range d.Templates {
		if t.AccountType != kind {
			continue
		}
		for _, e := range t.Interfaces {
			if !slices.Contains(e.HTTPPaths, path) {
				continue
			}
			if selected.Protocol != "" && selected != e.Interface {
				return protocol.Interface{}, false
			}
			selected = e.Interface
		}
	}
	return selected, selected.Protocol != ""
}

type devSink struct {
	execution.DiscardCheckpoints
	w                 http.ResponseWriter
	stream, committed bool
	body              bytes.Buffer
	err               error
}

func (s *devSink) Emit(ctx context.Context, out protocol.Output) error {
	if s.err != nil {
		return s.err
	}
	if err := ctx.Err(); err != nil {
		s.err = err
		return err
	}
	if out.Native == nil || out.Validate() != nil {
		s.err = errors.New("invalid native output")
		return s.err
	}
	data := out.Native.Data
	if !s.stream {
		if len(data) > sdk.MaxBufferedResponseBytes-s.body.Len() {
			s.err = errors.New("response limit exceeded")
			return s.err
		}
		_, s.err = s.body.Write(data)
		return s.err
	}
	if !s.committed {
		s.w.Header().Set("Content-Type", "text/event-stream")
		s.committed = true
	}
	n, err := s.w.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	if err == nil {
		if f, ok := s.w.(http.Flusher); ok {
			f.Flush()
		}
	}
	s.err = err
	return err
}
