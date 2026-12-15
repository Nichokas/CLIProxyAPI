package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	kiroauth "github.com/router-for-me/CLIProxyAPI/v8/internal/auth/kiro"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

type kiroRewriteTransport struct{ target *url.URL }

func (rt kiroRewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.URL.Scheme = rt.target.Scheme
	clone.URL.Host = rt.target.Host
	return http.DefaultTransport.RoundTrip(clone)
}

func TestKiroLoginImportsLocalTokenAndRefreshesExpired(t *testing.T) {
	var refreshCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/refreshToken":
			refreshCalls++
			_, _ = w.Write([]byte(`{"accessToken":"fresh","expiresIn":3600}`))
		case strings.HasPrefix(r.URL.Path, "/List-Available-Models"):
			if r.Header.Get("Authorization") != "Bearer fresh" {
				t.Errorf("list models used %q", r.Header.Get("Authorization"))
			}
			_, _ = w.Write([]byte(`{"models":[{"modelId":"claude-sonnet-5","modelName":"Claude Sonnet 5"}]}`))
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
	}))
	defer server.Close()
	target, _ := url.Parse(server.URL)

	tokenFile := filepath.Join(t.TempDir(), "kiro-auth-token.json")
	expired := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	if err := os.WriteFile(tokenFile, []byte(`{"accessToken":"stale","refreshToken":"r","expiresAt":"`+expired+`","authMethod":"social","provider":"Github","profileArn":"arn:aws:codewhisperer:us-east-1:1:profile/A"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	authenticator := &KiroAuthenticator{HTTPClient: &http.Client{Transport: kiroRewriteTransport{target: target}}}
	record, err := authenticator.Login(context.Background(), &config.Config{}, &LoginOptions{Metadata: map[string]string{KiroTokenFileMetadataKey: tokenFile}})
	if err != nil {
		t.Fatal(err)
	}
	if refreshCalls != 1 {
		t.Fatalf("refresh calls = %d, want 1", refreshCalls)
	}
	if record.Provider != "kiro" || !strings.HasPrefix(record.FileName, "kiro-github-") {
		t.Fatalf("record = %+v", record)
	}
	tok, err := kiroauth.TokenFromMetadata(record.Metadata)
	if err != nil {
		t.Fatal(err)
	}
	if tok.AccessToken != "fresh" || tok.RefreshToken != "r" || time.Until(tok.ExpiresAt) < 50*time.Minute {
		t.Fatalf("token = %+v", tok)
	}
	models, _ := record.Metadata[kiroauth.MetaModels].([]any)
	if len(models) != 1 {
		t.Fatalf("models metadata = %v", record.Metadata[kiroauth.MetaModels])
	}
	if exp, ok := record.ExpirationTime(); !ok || !exp.Equal(tok.ExpiresAt) {
		t.Fatalf("conductor expiration = %v %v, want %v", exp, ok, tok.ExpiresAt)
	}
}

func kiroModelsClient(t *testing.T, status int, body string) *http.Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/List-Available-Models") {
			t.Errorf("unexpected request %s", r.URL)
		}
		if r.Header.Get("Authorization") != "Bearer ksk_test" || r.Header.Get("TokenType") != "API_KEY" {
			t.Errorf("headers = %v", r.Header)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	target, _ := url.Parse(server.URL)
	return &http.Client{Transport: kiroRewriteTransport{target: target}}
}

func TestNewKiroAPIKeyAuthWritesNonRefreshingRecord(t *testing.T) {
	client := kiroModelsClient(t, http.StatusOK, `{"models":[{"modelId":"claude-sonnet-4.5","modelName":"Claude Sonnet 4.5"},{"modelId":"claude-haiku-5"},{"modelId":"auto.v2"}]}`)
	arn := "arn:aws:codewhisperer:eu-central-1:1:profile/A"
	record, err := NewKiroAPIKeyAuth(context.Background(), client, " ksk_test ", "Ops+Kiro@Example.com", arn)
	if err != nil {
		t.Fatal(err)
	}
	if record.FileName != "kiro-api_key-ops_kiro@example.com.json" || record.ID != record.FileName {
		t.Fatalf("file name = %q, id = %q", record.FileName, record.ID)
	}
	if record.Provider != "kiro" || record.Label != "Ops+Kiro@Example.com" || record.Status != coreauth.StatusActive {
		t.Fatalf("record = %+v", record)
	}
	keys := make([]string, 0, len(record.Metadata))
	for k := range record.Metadata {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	want := []string{"access_token", "auth_method", "email", "identity_provider", "last_refresh", "model_aliases", "models", "profile_arn", "type"}
	if strings.Join(keys, ",") != strings.Join(want, ",") {
		t.Fatalf("metadata keys = %v, want %v", keys, want)
	}
	meta := record.Metadata
	if meta["type"] != "kiro" || meta["access_token"] != "ksk_test" || meta["auth_method"] != "api_key" || meta["identity_provider"] != "api_key" || meta["profile_arn"] != arn {
		t.Fatalf("metadata = %v", meta)
	}
	if _, errParse := time.Parse(time.RFC3339, meta["last_refresh"].(string)); errParse != nil {
		t.Fatal(errParse)
	}
	if models := meta["models"].([]any); len(models) != 3 || models[0].(map[string]any)["name"] != "Claude Sonnet 4.5" {
		t.Fatalf("models = %v", models)
	}
	aliases := meta["model_aliases"].([]any)
	if len(aliases) != 1 {
		t.Fatalf("aliases = %v", aliases)
	}
	if alias := aliases[0].(map[string]any); alias["name"] != "claude-sonnet-4.5" || alias["alias"] != "claude-sonnet-4-5" || alias["fork"] != true {
		t.Fatalf("alias = %v", alias)
	}
	if _, ok := record.ExpirationTime(); ok {
		t.Fatal("API key record must not expose an expiration")
	}
}

func TestNewKiroAPIKeyAuthWithoutEmailUsesKeyDigest(t *testing.T) {
	client := kiroModelsClient(t, http.StatusOK, `{"models":[{"modelId":"claude-haiku-5"}]}`)
	record, err := NewKiroAPIKeyAuth(context.Background(), client, "ksk_test", "", "")
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte("ksk_test"))
	if want := "kiro-api_key-" + hex.EncodeToString(digest[:6]) + ".json"; record.FileName != want {
		t.Fatalf("file name = %q, want %q", record.FileName, want)
	}
	if record.Label != "Kiro API key" {
		t.Fatalf("label = %q", record.Label)
	}
	for _, key := range []string{"email", "profile_arn", "model_aliases", "expired", "refresh_token"} {
		if _, ok := record.Metadata[key]; ok {
			t.Fatalf("unexpected metadata key %q", key)
		}
	}
}

func TestNewKiroAPIKeyAuthRejectsKeyWhenListModelsFails(t *testing.T) {
	client := kiroModelsClient(t, http.StatusForbidden, `{"message":"invalid key"}`)
	if record, err := NewKiroAPIKeyAuth(context.Background(), client, "ksk_test", "a@b.c", ""); err == nil {
		t.Fatalf("record = %+v, want error", record)
	}
}
