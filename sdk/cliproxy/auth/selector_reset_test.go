package auth

import (
	"context"
	"net/http"
	"strconv"
	"testing"
	"time"

	internallogging "github.com/router-for-me/CLIProxyAPI/v8/internal/logging"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	cliproxyexecutor "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
)

func TestSoonestResetFirstKeepsSessionAffinity(t *testing.T) {
	selector := NewSessionAffinitySelector(NewSoonestResetFirstSelector())
	t.Cleanup(selector.Stop)
	model := t.Name()
	manager := newResetRoutingManager(t, selector, model,
		&Auth{ID: model + "-a"},
		&Auth{ID: model + "-b"},
	)
	a, b := model+"-a", model+"-b"
	now := time.Now()
	recordCodexReset(t.Context(), manager, model, a, now.Add(3*time.Hour))
	recordCodexReset(t.Context(), manager, model, b, now.Add(2*time.Hour))

	check := func(sessionID, want string) {
		t.Helper()
		opts := cliproxyexecutor.Options{Headers: http.Header{"Session_id": {sessionID}}}
		picked, _, errPick := manager.pickNext(t.Context(), "codex", model, opts, nil)
		if errPick != nil || picked == nil {
			t.Fatalf("pick account for session %q: %v", sessionID, errPick)
		}
		if picked.ID != want {
			t.Fatalf("session %q picked %q, want %q", sessionID, picked.ID, want)
		}
	}
	check("original-session", b)
	recordCodexReset(t.Context(), manager, model, a, now.Add(time.Hour))
	check("original-session", b)
	check("new-session", a)

	retryAfter := time.Hour
	manager.MarkResult(t.Context(), Result{
		AuthID:     b,
		Provider:   "codex",
		Model:      model,
		RetryAfter: &retryAfter,
		Error:      &Error{HTTPStatus: http.StatusTooManyRequests, Message: "quota exhausted"},
	})
	check("original-session", a)
}

func TestSoonestResetFirstMixedWebsocketSelection(t *testing.T) {
	model := t.Name()
	manager := newResetRoutingManager(t, NewSoonestResetFirstSelector(), model,
		&Auth{ID: model + "-a", Attributes: map[string]string{"websockets": "true"}},
		&Auth{ID: model + "-b", Attributes: map[string]string{"websockets": "true"}},
		&Auth{ID: model + "-c"},
		&Auth{ID: model + "-disabled", Disabled: true, Attributes: map[string]string{"websockets": "true"}},
	)
	now := time.Now()
	recordCodexReset(t.Context(), manager, model, model+"-a", now.Add(4*time.Hour))
	recordCodexQuota(t.Context(), manager, model, model+"-b", http.Header{"X-Codex-Primary-Reset-After-Seconds": {"10800"}})
	recordCodexReset(t.Context(), manager, model, model+"-c", now.Add(2*time.Hour))
	recordCodexReset(t.Context(), manager, model, model+"-disabled", now.Add(time.Hour))

	check := func(t *testing.T, ctx context.Context, want string) {
		t.Helper()
		opts := cliproxyexecutor.Options{Headers: http.Header{"Session_id": {t.Name()}}}
		picked, _, _, errPick := manager.pickNextMixed(ctx, []string{"codex"}, model, opts, nil)
		if errPick != nil || picked == nil {
			t.Fatalf("pick account: %v", errPick)
		}
		if picked.ID != want {
			t.Fatalf("picked %q, want %q", picked.ID, want)
		}
	}
	t.Run("HTTP", func(t *testing.T) {
		check(t, t.Context(), model+"-c")
	})
	t.Run("WebSocket", func(t *testing.T) {
		check(t, cliproxyexecutor.WithDownstreamWebsocket(t.Context()), model+"-b")
	})
	_, updated, errUpdate := manager.Modify(t.Context(), model+"-c", 0, func(auth *Auth) error {
		auth.Attributes = map[string]string{"priority": "10"}
		return nil
	})
	if errUpdate != nil || !updated {
		t.Fatalf("raise HTTP credential priority: updated=%v, error=%v", updated, errUpdate)
	}
	t.Run("WebSocket across priorities", func(t *testing.T) {
		check(t, cliproxyexecutor.WithDownstreamWebsocket(t.Context()), model+"-b")
	})
	t.Run("WebSocket across priorities with affinity", func(t *testing.T) {
		selector := NewSessionAffinitySelector(NewSoonestResetFirstSelector())
		t.Cleanup(selector.Stop)
		manager.SetSelector(selector)
		check(t, cliproxyexecutor.WithDownstreamWebsocket(t.Context()), model+"-b")
	})
}

func newResetRoutingManager(t *testing.T, selector Selector, model string, credentials ...*Auth) *Manager {
	t.Helper()
	manager := NewManager(nil, selector, nil)
	manager.RegisterExecutor(schedulerTestExecutor{provider: "codex"})
	models := registry.GetGlobalRegistry()
	for _, credential := range credentials {
		credential.Provider = "codex"
		credential.Status = StatusActive
		if _, errRegister := manager.Register(WithSkipPersist(t.Context()), credential); errRegister != nil {
			t.Fatalf("register %s: %v", credential.ID, errRegister)
		}
		models.RegisterClient(credential.ID, "codex", []*registry.ModelInfo{{ID: model}})
		t.Cleanup(func() { models.UnregisterClient(credential.ID) })
	}
	return manager
}

func recordCodexReset(ctx context.Context, manager *Manager, model, authID string, reset time.Time) {
	recordCodexQuota(ctx, manager, model, authID, http.Header{"X-Codex-Primary-Reset-At": {strconv.FormatInt(reset.Unix(), 10)}})
}

func recordCodexQuota(ctx context.Context, manager *Manager, model, authID string, headers http.Header) {
	ctx = internallogging.WithResponseHeadersHolder(ctx)
	internallogging.SetResponseHeaders(ctx, headers)
	manager.MarkResult(ctx, Result{AuthID: authID, Provider: "codex", Model: model, Success: true})
}
