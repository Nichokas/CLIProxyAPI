package openai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/MoeForge/moego/ojson"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/api/handlers"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	sdkconfig "github.com/router-for-me/CLIProxyAPI/v8/sdk/config"
)

// When every Codex credential is exhausted, Codex clients read
// error.type == "usage_limit_reached" and error.resets_at to schedule a
// resume. The reset must be the pool's earliest recovery.
func TestResponsesExhaustedCodexPoolReportsEarliestReset(t *testing.T) {
	gin.SetMode(gin.TestMode)

	earliest := 20 * time.Minute
	latest := 3 * time.Hour
	usageLimit := &coreauth.Error{Code: "usage_limit_reached", Message: "The usage limit has been reached", HTTPStatus: http.StatusTooManyRequests}
	cases := []struct {
		name  string
		auths func(now time.Time) []*coreauth.Auth
	}{
		{
			name: "all quota",
			auths: func(now time.Time) []*coreauth.Auth {
				return []*coreauth.Auth{
					{Quota: coreauth.QuotaState{Exceeded: true, Reason: "quota", NextRecoverAt: now.Add(latest)}, NextRetryAfter: now.Add(latest), LastError: usageLimit},
					{Quota: coreauth.QuotaState{Exceeded: true, Reason: "quota", NextRecoverAt: now.Add(earliest)}, NextRetryAfter: now.Add(earliest), LastError: usageLimit},
				}
			},
		},
		{
			name: "quota and backoff",
			auths: func(now time.Time) []*coreauth.Auth {
				return []*coreauth.Auth{
					{Quota: coreauth.QuotaState{Exceeded: true, Reason: "quota", NextRecoverAt: now.Add(latest)}, NextRetryAfter: now.Add(latest)},
					{NextRetryAfter: now.Add(earliest)},
				}
			},
		},
	}

	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			model := "exhausted-codex-pool-model-" + strconv.Itoa(i)
			now := time.Now()
			manager := coreauth.NewManager(nil, nil, nil)
			manager.RegisterExecutor(&sseContinuityCodexExecutor{})
			reg := registry.GetGlobalRegistry()
			for j, auth := range tc.auths(now) {
				auth.ID = model + "-" + strconv.Itoa(j)
				auth.Provider = "codex"
				auth.Status = coreauth.StatusActive
				auth.Unavailable = true
				auth.Attributes = map[string]string{"api_key": "key-" + strconv.Itoa(j)}
				if _, errReg := manager.Register(context.Background(), auth); errReg != nil {
					t.Fatalf("register auth: %v", errReg)
				}
				authID := auth.ID
				reg.RegisterClient(authID, "codex", []*registry.ModelInfo{{ID: model}})
				t.Cleanup(func() { reg.UnregisterClient(authID) })
			}

			handler := NewOpenAIResponsesAPIHandler(handlers.NewBaseAPIHandlers(&sdkconfig.SDKConfig{}, manager))
			router := gin.New()
			router.POST("/v1/responses", handler.Responses)

			for _, streaming := range []bool{false, true} {
				body := `{"model":"` + model + `","input":"hi","stream":` + strconv.FormatBool(streaming) + `}`
				req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)

				t.Logf("stream=%v status=%d headers=%v body=%s", streaming, rec.Code, rec.Header(), rec.Body.String())
				if rec.Code != http.StatusTooManyRequests {
					t.Fatalf("stream=%v status = %d, want 429", streaming, rec.Code)
				}
				respBody := rec.Body.Bytes()
				if gotType := ojson.GetBytesNoCopy(respBody, "error.type").String(); gotType != "usage_limit_reached" {
					t.Fatalf("stream=%v error.type = %q, want usage_limit_reached", streaming, gotType)
				}
				resetsAt := ojson.GetBytesNoCopy(respBody, "error.resets_at").Int()
				if resetsAt <= now.Unix() || resetsAt > now.Add(earliest).Unix()+1 {
					t.Fatalf("stream=%v error.resets_at = %d, want earliest recovery %d", streaming, resetsAt, now.Add(earliest).Unix())
				}
				if got := rec.Header().Get("X-Codex-Primary-Reset-At"); got != strconv.FormatInt(resetsAt, 10) {
					t.Fatalf("stream=%v X-Codex-Primary-Reset-At = %q, want %d", streaming, got, resetsAt)
				}
			}
		})
	}
}
