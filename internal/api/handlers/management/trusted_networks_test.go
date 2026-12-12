package management

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
)

func newTrustedNetworksHandler(allowRemote bool, networks ...string) *Handler {
	return &Handler{
		cfg: &config.Config{RemoteManagement: config.RemoteManagement{
			AllowRemote:     allowRemote,
			TrustedNetworks: networks,
		}},
		failedAttempts: make(map[string]*attemptInfo),
		envSecret:      "test-secret",
	}
}

func TestAuthenticateManagementKey_TrustedNetworkSkipsKey(t *testing.T) {
	h := newTrustedNetworksHandler(true, "100.64.0.0/10", "fd7a:115c:a1e0::/48")

	for _, ip := range []string{"100.86.16.9", "fd7a:115c:a1e0::b39:100c"} {
		if allowed, status, msg := h.AuthenticateManagementKey(ip, false, ""); !allowed {
			t.Fatalf("%s without key: allowed=false status=%d msg=%q, want allowed", ip, status, msg)
		}
	}

	allowed, status, msg := h.AuthenticateManagementKey("203.0.113.7", false, "")
	if allowed || status != http.StatusUnauthorized || msg != "missing management key" {
		t.Fatalf("untrusted IP without key: allowed=%v status=%d msg=%q, want 401 missing key", allowed, status, msg)
	}
}

func TestAuthenticateManagementKey_TrustedNetworkStillNeedsAllowRemote(t *testing.T) {
	h := newTrustedNetworksHandler(false, "100.64.0.0/10")

	allowed, status, _ := h.AuthenticateManagementKey("100.86.16.9", false, "")
	if allowed || status != http.StatusForbidden {
		t.Fatalf("trusted remote IP with allow-remote=false: allowed=%v status=%d, want 403", allowed, status)
	}
}

func TestAuthenticateManagementKey_MissingKeyDoesNotBan(t *testing.T) {
	h := newTrustedNetworksHandler(true)

	for i := 0; i < 10; i++ {
		if allowed, _, _ := h.AuthenticateManagementKey("203.0.113.7", false, ""); allowed {
			t.Fatalf("attempt %d without key was allowed", i+1)
		}
	}
	if allowed, status, msg := h.AuthenticateManagementKey("203.0.113.7", false, "test-secret"); !allowed {
		t.Fatalf("correct key after missing-key requests: status=%d msg=%q, want allowed", status, msg)
	}
}

func TestMiddleware_TrustedNetworkBehindTrustedProxy(t *testing.T) {
	h := newTrustedNetworksHandler(true, "100.64.0.0/10")
	engine := gin.New()
	if err := engine.SetTrustedProxies([]string{"127.0.0.1"}); err != nil {
		t.Fatal(err)
	}
	engine.GET("/v0/management/config", h.Middleware(), func(c *gin.Context) { c.Status(http.StatusOK) })

	request := func(remoteAddr, forwardedFor string) int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/v0/management/config", nil)
		req.RemoteAddr = remoteAddr
		req.Header.Set("X-Forwarded-For", forwardedFor)
		engine.ServeHTTP(rec, req)
		return rec.Code
	}

	if code := request("127.0.0.1:40000", "100.86.16.9"); code != http.StatusOK {
		t.Fatalf("tailnet client through local proxy: status=%d, want 200", code)
	}
	if code := request("198.51.100.4:40000", "100.86.16.9"); code != http.StatusUnauthorized {
		t.Fatalf("forwarded header from an untrusted peer: status=%d, want 401", code)
	}
}
