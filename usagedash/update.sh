#!/usr/bin/env bash
# Builds the newest commit of usagedash's main branch and installs the server
# and panel on a host that runs them as a systemd user service. Keeps the
# previous build and rolls back if the new one does not come up. Safe to run
# repeatedly. Needs git, go and bun on PATH.
#
#   REPO     git repository to build (default https://github.com/Nichokas/CLIProxyAPI.git)
#   BRANCH   branch to follow (default main)
#   DIR      install directory holding cli-proxy-api (default ~/cliproxyapi)
#   PORT     port the service listens on (default 8317)
#   SERVICE  systemd user service to restart (default cliproxyapi.service)
set -euo pipefail

REPO="${REPO:-https://github.com/Nichokas/CLIProxyAPI.git}"
BRANCH="${BRANCH:-main}"
DIR="${DIR:-$HOME/cliproxyapi}"
PORT="${PORT:-8317}"
SERVICE="${SERVICE:-cliproxyapi.service}"
SRC="$DIR/src"
PANEL="$DIR/static/management.html"
# systemd user services start with a minimal PATH; add the default Go and Bun installs.
export PATH="$PATH:/usr/local/go/bin:$HOME/go/bin:$HOME/.bun/bin"

log() { printf '%s %s\n' "$(date -u +%FT%TZ)" "$*"; }

if [ -d "$SRC/.git" ]; then
  git -C "$SRC" fetch --quiet --tags origin "$BRANCH"
else
  git clone --quiet --branch "$BRANCH" "$REPO" "$SRC"
fi
git -C "$SRC" checkout --quiet --detach "origin/$BRANCH"

commit="$(git -C "$SRC" rev-parse --short=12 HEAD)"
installed="$(cat "$DIR/installed-commit.txt" 2>/dev/null || true)"
if [ "$commit" = "$installed" ]; then
  log "already on ${commit}"
  exit 0
fi

# The version is the upstream release main is based on, plus the commit.
base="$(git -C "$SRC" describe --tags --abbrev=0 --match 'v[0-9]*' --exclude '*-*' 2>/dev/null || echo v0.0.0)"
version="${base#v}-usagedash+${commit}"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

log "building ${version}"
(cd "$SRC" && go build -ldflags "-s -w -X main.Version=${version} -X main.Commit=${commit} -X main.BuildDate=$(date -u +%FT%TZ)" -o "$tmp/cli-proxy-api" ./cmd/server)
(cd "$SRC/usagedash-ui" && bun install --frozen-lockfile >/dev/null && bun run build >/dev/null)
cp "$SRC/usagedash-ui/dist/index.html" "$tmp/management.html"
if ! { "$tmp/cli-proxy-api" --help 2>&1 || true; } | head -n 1 | grep -qF "Version: ${version},"; then
  log "${commit}: built binary does not report version ${version}"
  exit 1
fi

mkdir -p "$DIR/backups" "$DIR/static"
label="${installed:-previous}"
[ -f "$DIR/cli-proxy-api" ] && cp -p "$DIR/cli-proxy-api" "$DIR/backups/cli-proxy-api.${label}"
[ -f "$PANEL" ] && cp -p "$PANEL" "$DIR/backups/management.html.${label}"

put() { install -m "$1" "$2" "$3.new" && mv -f "$3.new" "$3"; }
put 755 "$tmp/cli-proxy-api" "$DIR/cli-proxy-api"
put 644 "$tmp/management.html" "$PANEL"

healthy() {
  for _ in $(seq 1 30); do
    sleep 1
    systemctl --user is-active --quiet "$SERVICE" || continue
    code="$(curl -s -m 2 -o /dev/null -w '%{http_code}' "http://127.0.0.1:${PORT}/v1/models" || true)"
    [ "$code" != "000" ] && return 0
  done
  return 1
}

log "installing ${commit} (was ${installed:-unknown})"
systemctl --user restart "$SERVICE"
if ! healthy; then
  log "${commit} did not come up; restoring ${label}"
  [ -f "$DIR/backups/cli-proxy-api.${label}" ] && put 755 "$DIR/backups/cli-proxy-api.${label}" "$DIR/cli-proxy-api"
  [ -f "$DIR/backups/management.html.${label}" ] && put 644 "$DIR/backups/management.html.${label}" "$PANEL"
  systemctl --user restart "$SERVICE"
  exit 1
fi
echo "$commit" > "$DIR/installed-commit.txt"
# Keep the three newest backups of each file.
for name in cli-proxy-api management.html; do
  { ls -1t "$DIR/backups/${name}".* 2>/dev/null || true; } | tail -n +4 | xargs -r rm -f
done
log "installed ${commit}"
