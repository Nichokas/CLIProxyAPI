package auth

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"strings"
	"time"

	kiroauth "github.com/router-for-me/CLIProxyAPI/v8/internal/auth/kiro"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/util"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	log "github.com/sirupsen/logrus"
)

// KiroTokenFileMetadataKey overrides the Kiro token cache path in LoginOptions.Metadata.
const KiroTokenFileMetadataKey = "token_file"

// Kiro access tokens live about an hour; refresh well before expiry.
var kiroRefreshLead = 10 * time.Minute

// KiroAuthenticator imports the token the Kiro IDE/CLI stored after sign-in.
type KiroAuthenticator struct {
	// HTTPClient overrides the client used for refresh and model listing (tests).
	HTTPClient *http.Client
}

// NewKiroAuthenticator constructs a Kiro authenticator.
func NewKiroAuthenticator() *KiroAuthenticator { return &KiroAuthenticator{} }

// Provider returns the provider key for Kiro.
func (a *KiroAuthenticator) Provider() string { return "kiro" }

// RefreshLead returns how long before expiry the conductor refreshes Kiro tokens.
func (a *KiroAuthenticator) RefreshLead() *time.Duration { return &kiroRefreshLead }

// Login reads the local Kiro cache, refreshes an expired token, records the
// model catalog when reachable, and returns a "kiro" auth record.
func (a *KiroAuthenticator) Login(ctx context.Context, cfg *config.Config, opts *LoginOptions) (*coreauth.Auth, error) {
	if cfg == nil {
		return nil, fmt.Errorf("cliproxy auth: configuration is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	paths, err := kiroauth.DefaultLocalPaths()
	if err != nil {
		return nil, err
	}
	if opts != nil {
		if override := strings.TrimSpace(opts.Metadata[KiroTokenFileMetadataKey]); override != "" {
			paths.TokenFile = override
		}
	}
	tok, err := kiroauth.LoadLocal(paths)
	if err != nil {
		return nil, err
	}

	client := a.HTTPClient
	if client == nil {
		client = util.SetProxy(&cfg.SDKConfig, &http.Client{Timeout: 30 * time.Second})
	}
	if tok.AccessToken == "" || time.Until(tok.ExpiresAt) < kiroRefreshLead {
		refreshed, errRefresh := kiroauth.Refresh(ctx, client, tok)
		if errRefresh != nil {
			return nil, fmt.Errorf("kiro: local token is expired and refresh failed (sign in to Kiro again): %w", errRefresh)
		}
		tok = refreshed
	}

	metadata := map[string]any{}
	tok.ApplyTo(metadata)
	metadata[kiroauth.MetaLastRefresh] = time.Now().UTC().Format(time.RFC3339)
	if models, errModels := kiroauth.ListModels(ctx, client, tok); errModels != nil {
		log.Warnf("kiro: could not fetch model catalog, using built-in list: %v", errModels)
	} else if len(models) > 0 {
		metadata[kiroauth.MetaModels] = kiroModelEntries(models)
	}

	seed := tok.ProfileArn
	if seed == "" {
		seed = tok.RefreshToken
	}
	if seed == "" {
		// Access-token-only imports still need a per-account file name.
		seed = tok.AccessToken
	}
	digest := sha256.Sum256([]byte(seed))
	providerLabel := tok.Provider
	if providerLabel == "" {
		providerLabel = string(tok.AuthMethod)
	}
	fileName := fmt.Sprintf("kiro-%s-%x.json", sanitizeKiroFileComponent(providerLabel), digest[:6])
	return &coreauth.Auth{
		ID:       fileName,
		Provider: "kiro",
		FileName: fileName,
		Label:    fmt.Sprintf("Kiro (%s)", providerLabel),
		Status:   coreauth.StatusActive,
		Metadata: metadata,
	}, nil
}

// NewKiroAPIKeyAuth validates a Kiro API key (ksk_...) by listing its models
// and returns a "kiro" auth record for it. API keys cannot refresh, so the
// record carries no expired or refresh_token field and the conductor never
// tries to refresh it.
func NewKiroAPIKeyAuth(ctx context.Context, client *http.Client, apiKey, email, profileArn string) (*coreauth.Auth, error) {
	apiKey = strings.TrimSpace(apiKey)
	email = strings.TrimSpace(email)
	profileArn = strings.TrimSpace(profileArn)
	if apiKey == "" {
		return nil, fmt.Errorf("kiro: api key is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	tok := kiroauth.Token{AccessToken: apiKey, AuthMethod: "api_key", ProfileArn: profileArn}
	models, err := kiroauth.ListModels(ctx, client, tok)
	if err != nil {
		return nil, err
	}

	metadata := map[string]any{
		kiroauth.MetaType:        "kiro",
		kiroauth.MetaProvider:    "api_key",
		kiroauth.MetaAuthMethod:  "api_key",
		kiroauth.MetaAccessToken: apiKey,
		kiroauth.MetaLastRefresh: time.Now().UTC().Format(time.RFC3339),
		kiroauth.MetaModels:      kiroModelEntries(models),
	}
	if email != "" {
		metadata["email"] = email
	}
	if profileArn != "" {
		metadata[kiroauth.MetaProfileArn] = profileArn
	}
	// Kiro names models with dots (claude-sonnet-4.5); expose dashed aliases
	// so clients that use the Anthropic spelling resolve too.
	aliases := make([]any, 0)
	for _, m := range models {
		if strings.HasPrefix(m.ID, "claude-") && strings.Contains(m.ID, ".") {
			aliases = append(aliases, map[string]any{"name": m.ID, "alias": strings.ReplaceAll(m.ID, ".", "-"), "fork": true})
		}
	}
	if len(aliases) > 0 {
		metadata["model_aliases"] = aliases
	}

	label := email
	var fileName string
	if email != "" {
		fileName = "kiro-api_key-" + sanitizeKiroEmail(email) + ".json"
	} else {
		digest := sha256.Sum256([]byte(apiKey))
		fileName = fmt.Sprintf("kiro-api_key-%x.json", digest[:6])
		label = "Kiro API key"
	}
	return &coreauth.Auth{
		ID:       fileName,
		Provider: "kiro",
		FileName: fileName,
		Label:    label,
		Status:   coreauth.StatusActive,
		Metadata: metadata,
	}, nil
}

// kiroModelEntries converts a Kiro model catalog into auth metadata entries.
func kiroModelEntries(models []kiroauth.Model) []any {
	entries := make([]any, 0, len(models))
	for _, m := range models {
		entry := map[string]any{"id": m.ID}
		if m.Name != "" {
			entry["name"] = m.Name
		}
		entries = append(entries, entry)
	}
	return entries
}

// sanitizeKiroEmail lowercases an email and replaces every rune outside
// [a-z0-9@._-] with "_" so it is safe in a file name.
func sanitizeKiroEmail(email string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '@' || r == '.' || r == '_' || r == '-' {
			return r
		}
		return '_'
	}, strings.ToLower(email))
}

func sanitizeKiroFileComponent(s string) string {
	out := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, strings.ToLower(s))
	if out == "" {
		return "user"
	}
	return out
}
