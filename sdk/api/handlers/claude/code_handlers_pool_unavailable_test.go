package claude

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
	coreexecutor "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
	sdkconfig "github.com/router-for-me/CLIProxyAPI/v8/sdk/config"
)

// When every credential is blocked for mixed reasons (one quota cooldown, one
// plain backoff), the proxy used to answer 503 auth_unavailable. Claude Code
// then reports a server error and T3 Code does not schedule a resume. The pool
// still knows when its first credential recovers, so the client gets a 429
// with that earliest reset.
func TestClaudeMixedBlockedPoolReportsEarliestReset(t *testing.T) {
	gin.SetMode(gin.TestMode)

	const model = "mixed-blocked-pool-claude-model"
	now := time.Now()
	earliest := 20 * time.Minute
	latest := 3 * time.Hour

	manager := coreauth.NewManager(nil, nil, nil)
	manager.RegisterExecutor(&issue7521ClaudeExecutor{
		executeFn: func(context.Context, *coreauth.Auth, coreexecutor.Request, coreexecutor.Options) (coreexecutor.Response, error) {
			t.Fatal("no credential is available, so no upstream call is expected")
			return coreexecutor.Response{}, nil
		},
	})

	quotaCooldown := &coreauth.Auth{
		ID:             "mixed-blocked-pool-quota",
		Provider:       "claude",
		Status:         coreauth.StatusActive,
		Attributes:     map[string]string{"api_key": "key-quota"},
		Unavailable:    true,
		NextRetryAfter: now.Add(latest),
		Quota:          coreauth.QuotaState{Exceeded: true, Reason: "quota", NextRecoverAt: now.Add(latest)},
	}
	backoff := &coreauth.Auth{
		ID:             "mixed-blocked-pool-backoff",
		Provider:       "claude",
		Status:         coreauth.StatusActive,
		Attributes:     map[string]string{"api_key": "key-backoff"},
		Unavailable:    true,
		NextRetryAfter: now.Add(earliest),
	}
	reg := registry.GetGlobalRegistry()
	for _, auth := range []*coreauth.Auth{quotaCooldown, backoff} {
		if _, errReg := manager.Register(context.Background(), auth); errReg != nil {
			t.Fatalf("register auth: %v", errReg)
		}
		authID := auth.ID
		reg.RegisterClient(authID, "claude", []*registry.ModelInfo{{ID: model}})
		t.Cleanup(func() { reg.UnregisterClient(authID) })
	}

	handler := NewClaudeCodeAPIHandler(handlers.NewBaseAPIHandlers(&sdkconfig.SDKConfig{}, manager))
	router := gin.New()
	router.POST("/v1/messages", handler.ClaudeMessages)

	for _, streaming := range []bool{false, true} {
		body := `{"model":"` + model + `","messages":[{"role":"user","content":"hi"}],"stream":` + strconv.FormatBool(streaming) + `}`
		req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusTooManyRequests {
			t.Fatalf("stream=%v status = %d, want 429; body=%s", streaming, rec.Code, rec.Body.String())
		}
		seconds, errParse := strconv.ParseInt(rec.Header().Get("Retry-After"), 10, 64)
		if errParse != nil || seconds <= 0 || seconds > int64(earliest.Seconds()) {
			t.Fatalf("stream=%v Retry-After = %q, want the earliest recovery (<= %d)", streaming, rec.Header().Get("Retry-After"), int64(earliest.Seconds()))
		}
		if gotType := ojson.GetBytesNoCopy(rec.Body.Bytes(), "error.type").String(); gotType != "rate_limit_error" {
			t.Fatalf("stream=%v error.type = %q, want rate_limit_error", streaming, gotType)
		}
		wantSuffix := " (reset after " + (time.Duration(seconds) * time.Second).String() + ")"
		if gotMsg := ojson.GetBytesNoCopy(rec.Body.Bytes(), "error.message").String(); !strings.HasSuffix(gotMsg, wantSuffix) {
			t.Fatalf("stream=%v error.message = %q, want suffix %q", streaming, gotMsg, wantSuffix)
		}
	}
}
