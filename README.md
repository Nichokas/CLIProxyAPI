# usagedash

One proxy for all your AI subscriptions, and a dashboard that shows how much of them you have left.

usagedash is a fork of [CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI). It pools your Claude Code, Codex, Kiro, Gemini and other accounts behind one OpenAI, Claude and Gemini compatible API, and adds a new management panel.

![Quota Management, dark](usagedash/screenshots/quota-dark.png)

<table>
  <tr>
    <td width="72%"><img src="usagedash/screenshots/quota-light.png" alt="Quota Management, light"></td>
    <td><img src="usagedash/screenshots/quota-phone.png" alt="Quota Management on a phone"></td>
  </tr>
</table>

![Per-account view](usagedash/screenshots/quota-accounts.png)

<sub>Screenshots use simulated accounts. Regenerate them with `bun run screenshots` in `usagedash-ui/`.</sub>

## What it adds

- **Quota as one pool per provider.** What's left, what was recorded, a projection with every reset, the burn rate, and when the pool or the first account runs dry. History is shared by every device that opens the panel.
- **Model Limits.** The limits of every account that can serve a model, merged into one pool. For example Claude Opus 5.5 through Kiro, Claude Code and Devin.
- **Kiro provider** (`--kiro-login`), so Claude Code and other clients can use Kiro subscription models.
- **Account priority tiers.** Requests use the highest tier (preference, normal, reserve) with an available account.
- **Correct usage-limit resets.** When every account is out, the 429 reports the reset of the account that recovers first, so clients such as T3 Code resume on time.

## Install

usagedash has no releases. Build the newest commit of `main`, which needs Go 1.26+, Bun and git:

```bash
git clone https://github.com/Nichokas/CLIProxyAPI.git usagedash && cd usagedash
go build -o cli-proxy-api ./cmd/server
(cd usagedash-ui && bun install --frozen-lockfile && bun run build)
mkdir -p static && cp usagedash-ui/dist/index.html static/management.html
cp config.example.yaml config.yaml
```

In `config.yaml`, set `management.secret-key` and `management.disable-auto-update-panel: true`. Without the second, the server replaces the usagedash panel with the upstream one. Then run `./cli-proxy-api --config config.yaml` and open `http://127.0.0.1:8317/management.html`.

To update, `git pull` and run the build steps again. On a systemd host, [`usagedash/update.sh`](usagedash/README.md#updating-a-host) does this every hour and rolls back if the new build does not start.

## More

- [Maintaining the fork](usagedash/README.md): the upstream sync and the host updater.
- [Architecture audit](usagedash/architecture.md): routing, quota, and refresh behavior.
- Everything else, such as providers, configuration and the SDK, works as in [upstream CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI#readme).
