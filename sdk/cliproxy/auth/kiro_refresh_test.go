package auth

import (
	"testing"
	"time"
)

func TestKiroAPIKeyDoesNotScheduleAutoRefresh(t *testing.T) {
	lead := 10 * time.Minute
	RegisterRefreshLeadProvider("kiro", func() *time.Duration { return &lead })

	m := NewManager(nil, nil, nil)
	now := time.Now().UTC()

	apiKeyAuth := &Auth{
		ID:       "kiro-api_key-test.json",
		Provider: "kiro",
		Status:   StatusActive,
		Metadata: map[string]any{
			"type":         "kiro",
			"auth_method":  "api_key",
			"access_token": "ksk_test",
			"last_refresh": now.Add(-2 * time.Hour).Format(time.RFC3339),
		},
	}
	if m.shouldRefresh(apiKeyAuth, now) {
		t.Fatal("shouldRefresh(kiro API key) = true, want false")
	}
	if next, ok := m.nextRefreshCheckAt(now, apiKeyAuth, refreshCheckInterval); ok || !next.IsZero() {
		t.Fatalf("nextRefreshCheckAt(kiro API key) = (%v, %v), want (zero, false)", next, ok)
	}

	oauthAuth := &Auth{
		ID:       "kiro-social-test.json",
		Provider: "kiro",
		Status:   StatusActive,
		Metadata: map[string]any{
			"type":          "kiro",
			"auth_method":   "social",
			"access_token":  "tok",
			"refresh_token": "ref",
			"expired":       now.Add(5 * time.Minute).Format(time.RFC3339),
		},
	}
	if !m.shouldRefresh(oauthAuth, now) {
		t.Fatal("shouldRefresh(expiring kiro OAuth) = false, want true")
	}
	if _, ok := m.nextRefreshCheckAt(now, oauthAuth, refreshCheckInterval); !ok {
		t.Fatal("nextRefreshCheckAt(expiring kiro OAuth) = false, want true")
	}
}
