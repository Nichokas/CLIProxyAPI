package auth

import (
	"context"
	"math"
	"strconv"
	"strings"
	"time"

	cliproxyexecutor "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
)

// NewSoonestResetFirstSelector uses quota reset times to narrow new selections
// before weighted round-robin. Session affinity and explicit pins take precedence.
func NewSoonestResetFirstSelector() *WeightedRoundRobinSelector {
	return &WeightedRoundRobinSelector{soonestResetFirst: true}
}

// UsesSoonestResetFirst reports whether the selector considers quota reset times.
func (s *WeightedRoundRobinSelector) UsesSoonestResetFirst() bool {
	return s != nil && s.soonestResetFirst
}

func preferResetRoutingWebSockets(ctx context.Context, available []*Auth) []*Auth {
	if len(available) < 2 || !cliproxyexecutor.DownstreamWebsocket(ctx) {
		return available
	}
	wsProviders := make(map[string]bool)
	for _, candidate := range available {
		provider := canonicalSchedulingProvider(executorKeyFromAuth(candidate))
		if providerPrefersWebsocketTransport(provider) && authWebsocketsEnabled(candidate) {
			wsProviders[provider] = true
		}
	}
	if len(wsProviders) == 0 {
		return available
	}
	preferred := make([]*Auth, 0, len(available))
	for _, candidate := range available {
		provider := canonicalSchedulingProvider(executorKeyFromAuth(candidate))
		if !wsProviders[provider] || authWebsocketsEnabled(candidate) {
			preferred = append(preferred, candidate)
		}
	}
	return preferred
}

func preferSoonestQuotaReset(available []*Auth, now time.Time) []*Auth {
	if len(available) < 2 {
		return available
	}

	type resetCandidate struct {
		auth     *Auth
		provider string
		reset    time.Time
	}
	candidates := make([]resetCandidate, 0, len(available))
	earliest := make(map[string]time.Time)
	for _, candidate := range available {
		provider := canonicalSchedulingProvider(executorKeyFromAuth(candidate))
		reset := candidate.Quota.nextObservedReset(provider, now)
		candidates = append(candidates, resetCandidate{candidate, provider, reset})
		if previous := earliest[provider]; !reset.IsZero() && (previous.IsZero() || reset.Before(previous)) {
			earliest[provider] = reset
		}
	}

	preferred := make([]*Auth, 0, len(candidates))
	for _, candidate := range candidates {
		best := earliest[candidate.provider]
		// Keep unobserved subscriptions in rotation so their first successful
		// response can reveal a reset time, including after a proxy restart.
		if best.IsZero() || candidate.reset.Equal(best) || (candidate.reset.IsZero() && !isAPIKeyAuth(candidate.auth)) {
			preferred = append(preferred, candidate.auth)
		}
	}
	return preferred
}

var quotaResetHeaders = map[string][]struct{ absolute, relative string }{
	"claude": {
		{absolute: "Anthropic-Ratelimit-Unified-5h-Reset"},
		{absolute: "Anthropic-Ratelimit-Unified-7d-Reset"},
	},
	"codex": {
		{absolute: "X-Codex-Primary-Reset-At", relative: "X-Codex-Primary-Reset-After-Seconds"},
		{absolute: "X-Codex-Secondary-Reset-At", relative: "X-Codex-Secondary-Reset-After-Seconds"},
	},
	"devin": {
		{absolute: "daily_quota_reset_at"},
		{absolute: "weekly_quota_reset_at"},
	},
}

func (q QuotaState) nextObservedReset(provider string, now time.Time) time.Time {
	var earliest time.Time
	for _, headers := range quotaResetHeaders[provider] {
		var reset time.Time
		if raw := strings.TrimSpace(q.Signals[headers.absolute]); raw != "" {
			if seconds, errParse := strconv.ParseInt(raw, 10, 64); errParse == nil && seconds > 0 {
				reset = time.Unix(seconds, 0)
			} else {
				reset, _ = time.Parse(time.RFC3339Nano, raw)
			}
		}
		if reset.IsZero() && headers.relative != "" && !q.ObservedAt.IsZero() {
			seconds, errParse := strconv.ParseInt(strings.TrimSpace(q.Signals[headers.relative]), 10, 64)
			if errParse == nil && seconds > 0 && seconds <= math.MaxInt64/int64(time.Second) {
				reset = q.ObservedAt.Add(time.Duration(seconds) * time.Second)
			}
		}
		if reset.After(now) && (earliest.IsZero() || reset.Before(earliest)) {
			earliest = reset
		}
	}
	return earliest
}
