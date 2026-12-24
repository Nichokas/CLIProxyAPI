package management

import "testing"

func TestAuthenticateManagementKey_MissingKeyDoesNotBan(t *testing.T) {
	h := &Handler{
		failedAttempts:      make(map[string]*attemptInfo),
		allowRemoteOverride: true,
		envSecret:           "test-secret",
	}

	for i := 0; i < 10; i++ {
		if allowed, _, _ := h.AuthenticateManagementKey("203.0.113.7", false, ""); allowed {
			t.Fatalf("attempt %d without key was allowed", i+1)
		}
	}
	if allowed, status, msg := h.AuthenticateManagementKey("203.0.113.7", false, "test-secret"); !allowed {
		t.Fatalf("correct key after missing-key requests: status=%d msg=%q, want allowed", status, msg)
	}
}
