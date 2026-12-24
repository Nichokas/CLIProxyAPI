package api

import (
	"bufio"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	proxyconfig "github.com/router-for-me/CLIProxyAPI/v8/internal/config"
)

func newTrustedNetworksServer(t *testing.T, management proxyconfig.RemoteManagement) *Server {
	t.Helper()
	return newTestServerWithConfig(t, &proxyconfig.Config{
		TrustedProxies:   []string{"127.0.0.1"},
		RemoteManagement: management,
	})
}

func TestTrustedNetworksKeylessHTTP(t *testing.T) {
	const (
		v8Path    = "/v8/management/server/server-id"
		tailnet   = "100.86.16.9:40000"
		tailnetV6 = "[fd7a:115c:a1e0::b39:100c]:40000"
		internet  = "203.0.113.7:40000"
	)
	trusted := proxyconfig.RemoteManagement{
		AllowRemote:     true,
		SecretKey:       "configured-secret",
		TrustedNetworks: []string{"100.64.0.0/10", "fd7a:115c:a1e0::/48"},
	}
	remoteOff, noSecretKey := trusted, trusted
	remoteOff.AllowRemote = false
	noSecretKey.SecretKey = ""

	for _, tc := range []struct {
		name        string
		management  proxyconfig.RemoteManagement
		envPassword string
		path        string
		address     string
		forwarded   string
		fetchSite   string
		key         string
		want        int
	}{
		{name: "panel", management: trusted, path: v8Path, address: tailnet, fetchSite: "same-origin", want: 200},
		{name: "panel over IPv6", management: trusted, path: v8Path, address: tailnetV6, fetchSite: "same-origin", want: 200},
		{name: "panel behind a trusted proxy", management: trusted, path: v8Path, address: "127.0.0.1:40000", forwarded: "100.86.16.9", fetchSite: "same-origin", want: 200},
		{name: "forged forwarded address", management: trusted, path: v8Path, address: internet, forwarded: "100.86.16.9", fetchSite: "same-origin", want: 401},
		{name: "panel outside the trusted networks", management: trusted, path: v8Path, address: internet, fetchSite: "same-origin", want: 401},

		{name: "another website", management: trusted, path: v8Path, address: tailnet, fetchSite: "cross-site", want: 401},
		{name: "sibling subdomain", management: trusted, path: v8Path, address: tailnet, fetchSite: "same-site", want: 401},
		{name: "unknown page origin", management: trusted, path: v8Path, address: tailnet, want: 401},
		{name: "wrong key", management: trusted, path: v8Path, address: tailnet, fetchSite: "same-origin", key: "wrong", want: 401},

		{name: "deprecated v0 route", management: trusted, path: "/v0/management/config", address: tailnet, fetchSite: "same-origin", want: 401},

		{name: "allow-remote off", management: remoteOff, path: v8Path, address: tailnet, fetchSite: "same-origin", want: 403},
		{name: "allow-remote off with env password", management: remoteOff, envPassword: "env-secret", path: v8Path, address: tailnet, fetchSite: "same-origin", want: 401},
		{name: "no secret-key with env password", management: noSecretKey, envPassword: "env-secret", path: v8Path, address: tailnet, fetchSite: "same-origin", want: 401},
		{name: "env password still works as a key", management: remoteOff, envPassword: "env-secret", path: v8Path, address: tailnet, fetchSite: "cross-site", key: "env-secret", want: 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("MANAGEMENT_PASSWORD", tc.envPassword)
			s := newTrustedNetworksServer(t, tc.management)

			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.RemoteAddr = tc.address
			if tc.forwarded != "" {
				req.Header.Set("X-Forwarded-For", tc.forwarded)
			}
			if tc.fetchSite != "" {
				req.Header.Set("Sec-Fetch-Site", tc.fetchSite)
			}
			if tc.key != "" {
				req.Header.Set("Authorization", "Bearer "+tc.key)
			}
			resp := httptest.NewRecorder()
			s.engine.ServeHTTP(resp, req)
			if resp.Code != tc.want {
				t.Fatalf("status = %d, want %d; body = %s", resp.Code, tc.want, resp.Body)
			}
		})
	}
}

func TestTrustedNetworksDoNotRelaxRedisPassword(t *testing.T) {
	t.Setenv("MANAGEMENT_PASSWORD", "test-management-password")
	s := newTrustedNetworksServer(t, proxyconfig.RemoteManagement{
		SecretKey:       "configured-secret",
		TrustedNetworks: []string{"127.0.0.0/8"},
	})
	addr, stop := startRedisMuxListener(t, s)
	t.Cleanup(stop)

	conn, errDial := net.DialTimeout("tcp", addr, time.Second)
	if errDial != nil {
		t.Fatal(errDial)
	}
	t.Cleanup(func() { _ = conn.Close() })
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	if errWrite := writeTestRESPCommand(conn, "AUTH", "wrong-password"); errWrite != nil {
		t.Fatal(errWrite)
	}
	if msg, errRead := readTestRESPError(bufio.NewReader(conn)); errRead != nil || msg != "ERR invalid management key" {
		t.Fatalf("AUTH with a wrong password from a trusted network: reply = %q, err = %v", msg, errRead)
	}
}
