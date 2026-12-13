package devserver

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DevilGenius/airgate-sdk/execution"
	"github.com/DevilGenius/airgate-sdk/metering"
	"github.com/DevilGenius/airgate-sdk/protocol"
	"github.com/DevilGenius/airgate-sdk/protocol/generation"
)

type testExecutor struct {
	execute func(context.Context, execution.Request, execution.Sink) (execution.Result, error)
}

func (testExecutor) Describe(context.Context) (execution.Description, error) {
	return execution.Description{ContractVersion: execution.ContractVersion, MeterSchemes: []metering.Scheme{generation.TokenMeter("responses")}, Templates: []execution.Template{{ID: "api", AccountType: "apikey", Interfaces: []execution.Endpoint{{Interface: protocol.Interface{Protocol: "responses", Operation: "generate", Transport: "http"}, HTTPPaths: generation.HTTPPaths("responses"), MeterScheme: generation.ChatTokens, MeterVersion: 1}}}}}, nil
}
func (e testExecutor) Execute(ctx context.Context, req execution.Request, sink execution.Sink) (execution.Result, error) {
	return e.execute(ctx, req, sink)
}

func TestDevExecution(t *testing.T) {
	for _, mode := range []string{"buffered", "stream", "rejected", "uncertain", "transport", "late", "usage", "unknown-path"} {
		t.Run(mode, func(t *testing.T) {
			store := storeWithAccounts(t, DevAccount{Name: "a", AccountType: "apikey"}, DevAccount{Name: "b", AccountType: "apikey"})
			g := &runGatewayPlugin{}
			p := &ProxyHandler{plugin: g, store: store, scheduler: NewScheduler(store, ScheduleWeightedRR)}
			calls := 0
			g.execute = func(ctx context.Context, req execution.Request, sink execution.Sink) (execution.Result, error) {
				calls++
				if req.Model != "selected" || req.Protocol != "responses" || req.Account.Type != "apikey" || req.Deadline.IsZero() || req.Input.Native.Headers["authorization"] != "" || req.Input.Native.Headers["openai-beta"] != "beta" {
					t.Fatal("invalid request")
				}
				failure := execution.Result{Status: execution.Failed, Evidence: execution.Rejected, Failure: &execution.Failure{Class: execution.RateLimited, HTTPStatus: 429}}
				switch mode {
				case "rejected":
					if calls == 1 {
						return failure, nil
					}
				case "uncertain", "usage":
					failure.Evidence = execution.PossiblyExecuted
					if mode == "usage" {
						failure.Usage = &metering.Measurement{}
					}
					return failure, nil
				case "transport":
					return failure, errors.New("lost connection")
				}
				if err := sink.Emit(ctx, protocol.Output{Native: &protocol.RawChunk{Data: []byte("hello")}}); err != nil {
					t.Fatal(err)
				}
				if mode == "late" {
					return failure, nil
				}
				return execution.Result{Status: execution.Completed, Evidence: execution.Executed}, nil
			}
			path := "/v1/responses"
			if mode == "unknown-path" {
				path = "/unknown"
			}
			body := `{"model":"selected"}`
			if mode == "stream" || mode == "late" {
				body = `{"model":"selected", "stream" : true}`
			}
			r := httptest.NewRequest("POST", path, strings.NewReader(body))
			r.Header.Set("Authorization", "private")
			r.Header.Set("OpenAI-Beta", "beta")
			w := httptest.NewRecorder()
			p.ServeHTTP(w, r)
			wantCalls, code := 1, 200
			switch mode {
			case "unknown-path":
				wantCalls, code = 0, 404
			case "rejected":
				wantCalls = 2
			case "uncertain", "usage":
				code = 429
			case "transport":
				code = 502
			}
			if calls != wantCalls || w.Code != code || code == 200 && w.Body.String() != "hello" {
				t.Fatalf("calls=%d status=%d body=%s", calls, w.Code, w.Body)
			}
		})
	}
}
