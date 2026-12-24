package config

import (
	"reflect"
	"testing"
)

func TestParseConfigBytesTrustedProxies(t *testing.T) {
	cfg, errParse := ParseConfigBytes([]byte(`trusted-proxies:
  - 192.0.2.0/24
  - 2001:db8::1
`))
	if errParse != nil {
		t.Fatalf("ParseConfigBytes() error = %v", errParse)
	}

	want := []string{"192.0.2.0/24", "2001:db8::1"}
	if !reflect.DeepEqual(cfg.TrustedProxies, want) {
		t.Fatalf("TrustedProxies = %v, want %v", cfg.TrustedProxies, want)
	}
}

func TestParseConfigBytesRejectsInvalidTrustedProxy(t *testing.T) {
	if _, errParse := ParseConfigBytes([]byte("trusted-proxies: [not-an-ip]")); errParse == nil {
		t.Fatal("ParseConfigBytes() error = nil, want invalid trusted proxy error")
	}
}

func TestParseConfigBytesManagementTrustedNetworks(t *testing.T) {
	cfg, errParse := ParseConfigBytes([]byte(`management:
  secret-key: "k"
  trusted-networks:
    - 100.64.0.0/10
    - fd7a:115c:a1e0::1
`))
	if errParse != nil {
		t.Fatalf("ParseConfigBytes() error = %v", errParse)
	}

	want := []string{"100.64.0.0/10", "fd7a:115c:a1e0::1"}
	if !reflect.DeepEqual(cfg.RemoteManagement.TrustedNetworks, want) {
		t.Fatalf("TrustedNetworks = %v, want %v", cfg.RemoteManagement.TrustedNetworks, want)
	}
}

func TestParseConfigBytesRejectsInvalidManagementTrustedNetwork(t *testing.T) {
	if _, errParse := ParseConfigBytes([]byte("management:\n  trusted-networks: [tailnet]\n")); errParse == nil {
		t.Fatal("ParseConfigBytes() error = nil, want invalid trusted network error")
	}
}
