# Maintaining usagedash

usagedash is upstream CLIProxyAPI plus the panel in `usagedash-ui/` and the changes listed in the [main README](../README.md). It ships no releases. Hosts build `main`.

## Staying current

`.github/workflows/usagedash-sync.yml` runs every 12 hours, or from the Actions tab. It merges the newest upstream release into `main`, refreshes the panel's data layer from the upstream Management Center, and builds and tests both. If all of that passes, it pushes `main`. Upstream edits to its READMEs resolve to ours. Any other conflict or failure stops the run before anything is pushed, and the run summary lists what broke.

The workflow needs the repository secret `SYNC_TOKEN`: a fine-grained token for this repository with Contents and Workflows set to read and write.

## Updating a host

`update.sh` fetches `main` into `~/cliproxyapi/src`. When there is a new commit, it builds the server and the panel, installs them as `~/cliproxyapi/cli-proxy-api` and `~/cliproxyapi/static/management.html`, and restarts `cliproxyapi.service`. If the service does not answer, it restores the previous build. The binary reports a version such as `8.1.20-usagedash+<commit>`. `REPO`, `BRANCH`, `DIR`, `PORT` and `SERVICE` override the defaults. The timer runs it every hour:

```bash
cp usagedash/update.sh ~/cliproxyapi/update.sh
cp usagedash/usagedash-update.{service,timer} ~/.config/systemd/user/
systemctl --user daemon-reload
systemctl --user enable --now usagedash-update.timer
```

The host needs git, Go and Bun on the service's `PATH`, and `management.disable-auto-update-panel: true` in its config so the server keeps the built panel.
