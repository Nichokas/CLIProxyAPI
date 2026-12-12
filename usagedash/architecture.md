# Fork architecture audit

The proxy must answer two different questions. Can a credential serve this request now? How much of each subscription remains? The router knows the first answer. The dashboard can estimate the second. A weekly balance does not prove that the account's five-hour limit allows a request.

This review compares the fork at `dd931a9` with the upstream parent `8aaf875`. It covers the fork's request, model discovery, and quota paths. It does not certify every upstream provider or the deployment process. The reproductions use local HTTP servers and a built panel with simulated accounts.

## Where the old design failed

| Reproduction | Previous result | Design decision |
| --- | --- | --- |
| Kiro sends a metering frame, then throttles the preferred account or closes without content. | The executor sent `message_start`. `readStreamBootstrap` treated that as a reply and stopped looking for another account. | One reader drives both delivery modes. Accounting alone commits nothing. A clean empty response permits failover. The router still owns retries. |
| Kiro interrupts a tool call or stops a tool with malformed arguments. | The client could see a normal completion or a fabricated `raw` argument. | Stream text immediately, but publish a tool only once it stops with valid arguments. Refusals and token limits discard unfinished calls in both modes. Otherwise a broken call produces a 502 or a terminal stream error. |
| A scheduler returns its own 429 body and a retry interval. | The handler replaced the scheduler's absolute reset time with the current time plus the interval. | Preserve an explicit scheduler deadline. If absent, derive it from the retry interval. HTTP and WebSocket report the same deadline in the body and reset header. |
| Sign back in with the same credential filename but different model access, then add an account elsewhere and refresh limits. | The page reused the first login's model list. The button refreshed only quota readings. | Reload active credentials first. Use that snapshot for both model membership and quota. Drop results from earlier connections. |
| Two plans report 20% and 80%. A third fails to report. | The page described the sum as one account left out of three. | Show 50% average remaining and two reports out of three. Count only displayed primary windows with readings. Reset gains and burn rates use the same denominator. This is not a request budget. |
| View Model Limits at 390 pixels wide. | Fixed columns squeezed account names to zero width and pushed Retry off screen. | Stack the cells when the card is narrow. Keep the table on wider cards. |
| Fill quota history, advance past retention, and submit the first reading for a new key. | The store rejected the new key before it removed expired ones. The reading was missing after reload. | Reclaim expired series before a batch can exceed the key limit. Never evict a live series to make room. |

## What to keep and what to replace

Keep provider-specific decoding separate from selection. A router that buffers the entire reply could retry more errors, but would delay the first token and risk replaying work. Once output starts, report later failures to the client. Kiro can end after text without a terminal marker. A clean frame boundary after text alone cannot distinguish a complete reply from a lost tail.

Keep the panel independent of the routing algorithm. It reads registered model IDs and subscription windows, not per-request eligibility. A page-local batch costs a fresh model lookup per file on remount. It avoids a second invalidation protocol for a cache with one consumer.

The following risks come from code inspection, not observed production failures. Each change needs a separate check before rollout.

1. **Model discovery lifetime.** `sdk/cliproxy/codex_live_models.go` stores entries by auth ID at process scope, but timers call one `Service`. `internal/registry/codex_client_models.go` merges templates by slug. Give each service ownership of its refresh jobs. Track which active accounts still contribute a template. Test two services with the same auth ID, then remove one while a fetch is in flight. The surviving service must keep refreshing.
2. **Model membership.** `internal/modelusage/store.go` and `usagedash-ui/src/app/features/modelUsage/logic.ts` normalize group patterns independently. The panel also infers Antigravity membership from display labels. Prefer a server projection keyed by credential, model ID, and quota window ID. Compare it with both current consumers on aliases, wildcard groups, and renamed labels before removing either matcher.

## Reproduce the checks

Run the provider and scheduler cases from the repository root. The failover test uses two local Kiro accounts. The scheduler test exercises HTTP and WebSocket without an upstream request.

```sh
go test ./internal/runtime/executor/... -run Kiro
go test ./internal/quotahistory
go test ./internal/pluginhost ./sdk/api/handlers/... -run 'SchedulerSyntheticQuotaRejection|UsageLimit|PoolCooldown'
```

Run the panel check with Bun and Playwright Chromium installed. It intercepts all browser requests and does not use real credentials.

```sh
cd usagedash-ui
bun install --frozen-lockfile
bun test
bun run build
bun scripts/check-model-limits.ts
```
