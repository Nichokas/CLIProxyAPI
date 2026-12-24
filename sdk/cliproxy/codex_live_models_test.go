package cliproxy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	internalregistry "github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/config"
)

const codexLiveModelsTestBody = `{"models":[
 {"slug":"gpt-live-test-astra","display_name":"GPT-Live-Test-Astra","description":"d","base_instructions":"b",
  "minimal_client_version":"0.177.0","visibility":"list","supported_in_api":true,"priority":1,
  "context_window":272000,"max_context_window":872000,"default_reasoning_level":"low",
  "supported_reasoning_levels":[{"effort":"low"},{"effort":"max"},{"effort":"ultra"},{"effort":"persistent"}]},
 {"slug":"gpt-live-test-hidden","display_name":"Hidden","description":"d","base_instructions":"b",
  "minimal_client_version":"0.1.0","visibility":"hide","priority":2,
  "context_window":1,"max_context_window":1,"default_reasoning_level":"low",
  "supported_reasoning_levels":[{"effort":"low"}]}
]}`

func TestCodexOAuthRegistersModelsListedUpstream(t *testing.T) {
	var calls atomic.Int32
	var gotAuth, gotAccount, gotVersion string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The first fetch fails; the retry timer must recover on its own.
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		gotAuth = r.Header.Get("Authorization")
		gotAccount = r.Header.Get("Chatgpt-Account-Id")
		gotVersion = r.URL.Query().Get("client_version")
		_, _ = w.Write([]byte(codexLiveModelsTestBody))
	}))
	defer upstream.Close()
	previousURL, previousRetry := codexLiveModelsURL, codexLiveModelsRetryAfter
	codexLiveModelsURL, codexLiveModelsRetryAfter = upstream.URL, 20*time.Millisecond
	t.Cleanup(func() { codexLiveModelsURL, codexLiveModelsRetryAfter = previousURL, previousRetry })

	auth := &coreauth.Auth{
		ID: "codex-live-models-test", Provider: "codex", Status: coreauth.StatusActive,
		Attributes: map[string]string{"plan_type": "plus"},
		Metadata: map[string]any{
			"access_token": "token-1", "account_id": "account-1",
			"expired": time.Now().Add(time.Hour).Format(time.RFC3339),
		},
	}
	manager := coreauth.NewManager(nil, nil, nil)
	if _, errRegister := manager.Register(context.Background(), auth); errRegister != nil {
		t.Fatalf("register auth: %v", errRegister)
	}
	service := &Service{cfg: &config.Config{}, coreManager: manager}
	modelRegistry := internalregistry.GetGlobalRegistry()
	t.Cleanup(func() {
		modelRegistry.UnregisterClient(auth.ID)
		codexLiveModels.Lock()
		if entry := codexLiveModels.byAuth[auth.ID]; entry != nil && entry.timer != nil {
			entry.timer.Stop()
		}
		delete(codexLiveModels.byAuth, auth.ID)
		codexLiveModels.Unlock()
	})

	service.registerModelsForAuth(context.Background(), auth)

	// The first registration starts the fetch; the retry's result re-registers the auth.
	var live *ModelInfo
	deadline := time.Now().Add(5 * time.Second)
	for live == nil && time.Now().Before(deadline) {
		for _, model := range modelRegistry.GetModelsForClient(auth.ID) {
			if model.ID == "gpt-live-test-astra" {
				live = model
			}
			if model.ID == "gpt-live-test-hidden" {
				t.Fatal("hidden upstream model was registered")
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if live == nil {
		t.Fatal("upstream-only model was not registered")
	}
	if gotAuth != "Bearer token-1" || gotAccount != "account-1" || gotVersion != codexLiveModelsClientVersion {
		t.Fatalf("upstream request headers = %q %q %q", gotAuth, gotAccount, gotVersion)
	}
	if live.Thinking == nil || len(live.Thinking.Levels) != 2 || live.Thinking.Levels[0] != "low" || live.Thinking.Levels[1] != "max" {
		t.Fatalf("thinking levels = %+v, want [low max]", live.Thinking)
	}
	foundStatic := false
	for _, model := range modelRegistry.GetModelsForClient(auth.ID) {
		if model.ID == "gpt-6.2-astra" {
			foundStatic = true
		}
	}
	if !foundStatic {
		t.Fatal("static plan models were dropped")
	}

	// The Codex client catalog serves the upstream template for the new slug.
	if levels := internalregistry.CodexClientModelThinkingLevels("gpt-live-test-astra"); len(levels) == 0 {
		t.Fatal("Codex client catalog has no template for the upstream-only model")
	}
}
