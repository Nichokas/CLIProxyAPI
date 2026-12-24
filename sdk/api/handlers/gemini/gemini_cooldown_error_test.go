package gemini

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/api/handlers"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	coreexecutor "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
	sdkconfig "github.com/router-for-me/CLIProxyAPI/v8/sdk/config"
)

const cooldownGeminiModel = "cooldown-gemini-model"

type cooldownGeminiExecutor struct{}

func (*cooldownGeminiExecutor) Identifier() string { return "cooldown-gemini-executor" }

func (*cooldownGeminiExecutor) cooldown() error {
	return coreauth.NewModelCooldownError(cooldownGeminiModel, "antigravity", 5897*time.Second)
}

func (e *cooldownGeminiExecutor) Execute(context.Context, *coreauth.Auth, coreexecutor.Request, coreexecutor.Options) (coreexecutor.Response, error) {
	return coreexecutor.Response{}, e.cooldown()
}

func (e *cooldownGeminiExecutor) ExecuteStream(context.Context, *coreauth.Auth, coreexecutor.Request, coreexecutor.Options) (*coreexecutor.StreamResult, error) {
	return nil, e.cooldown()
}

func (*cooldownGeminiExecutor) Refresh(_ context.Context, auth *coreauth.Auth) (*coreauth.Auth, error) {
	return auth, nil
}

func (e *cooldownGeminiExecutor) CountTokens(context.Context, *coreauth.Auth, coreexecutor.Request, coreexecutor.Options) (coreexecutor.Response, error) {
	return coreexecutor.Response{}, e.cooldown()
}

func (*cooldownGeminiExecutor) HttpRequest(context.Context, *coreauth.Auth, *http.Request) (*http.Response, error) {
	return nil, errors.New("not implemented")
}

// Gemini clients (google.golang.org/genai, used by agy) only read the status
// and retry delay from a Google RPC error body. A cooldown 429 must arrive in
// that shape with a RetryInfo detail, or agy reports no reset time.
func TestGeminiCooldownErrorIsGoogleRPCWithRetryInfo(t *testing.T) {
	gin.SetMode(gin.TestMode)

	executor := &cooldownGeminiExecutor{}
	manager := coreauth.NewManager(nil, nil, nil)
	manager.RegisterExecutor(executor)
	auth := &coreauth.Auth{ID: "cooldown-gemini-auth", Provider: executor.Identifier(), Status: coreauth.StatusActive}
	if _, errRegister := manager.Register(context.Background(), auth); errRegister != nil {
		t.Fatalf("register auth: %v", errRegister)
	}
	registry.GetGlobalRegistry().RegisterClient(auth.ID, auth.Provider, []*registry.ModelInfo{{ID: cooldownGeminiModel}})
	defer registry.GetGlobalRegistry().UnregisterClient(auth.ID)

	h := NewGeminiAPIHandler(handlers.NewBaseAPIHandlers(&sdkconfig.SDKConfig{}, manager))
	router := gin.New()
	router.POST("/v1beta/models/*action", h.GeminiHandler)

	for _, action := range []string{"generateContent", "streamGenerateContent?alt=sse", "countTokens"} {
		t.Run(action, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/v1beta/models/"+cooldownGeminiModel+":"+action, strings.NewReader(`{"contents":[{"parts":[{"text":"hi"}]}]}`))
			request.Header.Set("Content-Type", "application/json")
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, request)

			if recorder.Code != http.StatusTooManyRequests {
				t.Fatalf("status = %d, want 429; body=%s", recorder.Code, recorder.Body.String())
			}
			var body geminiErrorResponse
			if errUnmarshal := json.Unmarshal(recorder.Body.Bytes(), &body); errUnmarshal != nil || body.Error == nil {
				t.Fatalf("body is not a Google RPC error: %v; body=%s", errUnmarshal, recorder.Body.String())
			}
			if body.Error.Code != http.StatusTooManyRequests || body.Error.Status != "RESOURCE_EXHAUSTED" {
				t.Fatalf("code/status = %d/%q, want 429/RESOURCE_EXHAUSTED; body=%s", body.Error.Code, body.Error.Status, recorder.Body.String())
			}
			if !strings.Contains(body.Error.Message, "cooling down") {
				t.Fatalf("message = %q, want the cooldown message", body.Error.Message)
			}
			retryAfter := recorder.Header().Get("Retry-After")
			if seconds, _ := strconv.Atoi(retryAfter); seconds <= 0 {
				t.Fatalf("Retry-After = %q, want a positive number of seconds", retryAfter)
			}
			var retryDelays []string
			for _, detail := range body.Error.Details {
				if detail["@type"] == geminiRetryInfoType {
					delay, _ := detail["retryDelay"].(string)
					retryDelays = append(retryDelays, delay)
				}
			}
			if len(retryDelays) != 1 || retryDelays[0] != retryAfter+"s" {
				t.Fatalf("RetryInfo delays = %v, want [%ss]; body=%s", retryDelays, retryAfter, recorder.Body.String())
			}
		})
	}
}

func TestWithGeminiRetryInfoKeepsUpstreamRetryInfo(t *testing.T) {
	body := []byte(`{"error":{"code":429,"message":"quota","status":"RESOURCE_EXHAUSTED","details":[{"@type":"type.googleapis.com/google.rpc.RetryInfo","retryDelay":"30s"}]}}`)
	err := coreauth.NewModelCooldownError("m", "gemini", time.Hour)
	if got := withGeminiRetryInfo(body, http.StatusTooManyRequests, err); string(got) != string(body) {
		t.Fatalf("body changed: %s", got)
	}
}
