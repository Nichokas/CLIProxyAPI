package logging

import (
	"context"
	"net/http"
	"strconv"
	"testing"
	"time"
)

func TestWithFreshResponseHeadersHolderIsolatesAttempts(t *testing.T) {
	requestCtx := WithResponseHeadersHolder(context.Background())
	SetResponseHeaders(requestCtx, http.Header{"X-Upstream-Attempt": []string{"request"}})

	firstAttemptCtx := WithFreshResponseHeadersHolder(requestCtx)
	if headers := GetResponseHeaders(firstAttemptCtx); len(headers) != 0 {
		t.Fatalf("fresh attempt inherited request headers: %#v", headers)
	}
	SetResponseHeaders(firstAttemptCtx, http.Header{"X-Upstream-Attempt": []string{"first"}})

	secondAttemptCtx := WithFreshResponseHeadersHolder(firstAttemptCtx)
	if headers := GetResponseHeaders(secondAttemptCtx); len(headers) != 0 {
		t.Fatalf("second attempt inherited first attempt headers: %#v", headers)
	}
	SetResponseHeaders(secondAttemptCtx, http.Header{"X-Upstream-Attempt": []string{"second"}})

	if got := GetResponseHeaders(requestCtx).Get("X-Upstream-Attempt"); got != "request" {
		t.Fatalf("request holder = %q, want request", got)
	}
	if got := GetResponseHeaders(firstAttemptCtx).Get("X-Upstream-Attempt"); got != "first" {
		t.Fatalf("first attempt holder = %q, want first", got)
	}
	if got := GetResponseHeaders(secondAttemptCtx).Get("X-Upstream-Attempt"); got != "second" {
		t.Fatalf("second attempt holder = %q, want second", got)
	}
}

func TestResponseHeadersAnchorCodexRelativeResets(t *testing.T) {
	ctx := WithResponseHeadersHolder(t.Context())
	initial := http.Header{
		"X-Codex-Primary-Reset-After-Seconds":   {"600"},
		"X-Codex-Secondary-Reset-At":            {"1900000000"},
		"X-Codex-Secondary-Reset-After-Seconds": {"3600"},
	}
	firstObserved := time.Now().Unix()
	SetResponseHeaders(ctx, initial)
	first := GetResponseHeaders(ctx)
	firstReset, errParse := strconv.ParseInt(first.Get("X-Codex-Primary-Reset-At"), 10, 64)
	if errParse != nil || firstReset < firstObserved+600 || firstReset > time.Now().Unix()+600 {
		t.Fatalf("primary response deadline = %q, want capture time + 600 seconds", first.Get("X-Codex-Primary-Reset-At"))
	}
	if got := initial.Get("X-Codex-Primary-Reset-At"); got != "" {
		t.Fatalf("source header was modified: %q", got)
	}
	frameObserved := time.Now().Unix()
	MergeResponseHeaders(ctx, http.Header{"X-Codex-Primary-Reset-After-Seconds": {"30"}})
	merged := GetResponseHeaders(ctx)
	frameReset, errParse := strconv.ParseInt(merged.Get("X-Codex-Primary-Reset-At"), 10, 64)
	if errParse != nil || frameReset < frameObserved+30 || frameReset > time.Now().Unix()+30 {
		t.Fatalf("primary frame deadline = %q, want frame time + 30 seconds", merged.Get("X-Codex-Primary-Reset-At"))
	}
	if got := merged.Get("X-Codex-Secondary-Reset-At"); got != "1900000000" {
		t.Fatalf("secondary absolute reset = %q, want upstream value", got)
	}
}
