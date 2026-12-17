#!/usr/bin/env bash
# Build APDS and deploy it to a remote Linux host over SSH as a systemd --user
# service. Re-runnable for updates: binaries are uploaded as timestamped
# releases, the server/apds symlinks switch atomically, and the local deploy config
# is copied to the host as config.json whenever it differs. A failed health
# check rolls the symlinks and config.json back to the previous release.
#
# The deploy config is a file you write and keep out of git (config.deploy.json
# by default; it holds the server's real paths, URLs and secrets). It is copied
# as is, never generated or edited. See config.example.json for every setting.
#
# Settings come from DEPLOY_ENV_FILE (default .env in the repository root; see
# .env.example). Variables already set in the environment take precedence.
#
#   make deploy                                   # or scripts/deploy.sh
#   make deploy DEPLOY_ENV_FILE=.env.staging
#
# Required:
#   DEPLOY_HOST          SSH destination (host alias or user@host)
# Optional:
#   DEPLOY_CONFIG=config.deploy.json     (local file copied to the host)
#   SERVICE_NAME=apds
#   DEPLOY_DIR=$HOME/$SERVICE_NAME       (remote, absolute)
#   HEALTH_URL=http://127.0.0.1:<port>/healthz   (default: from api.http.address)
#   GOOS=linux  GOARCH=<detected from the remote host>
#   SKIP_WEB=0  KEEP_RELEASES=5
#
# The service runs under the SSH user's systemd instance. To keep it running
# after logout and across reboots, run once on the host: loginctl enable-linger
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

die() {
  echo "error: $*" >&2
  exit 1
}

# Source KEY=VALUE lines from a file without overriding variables that are
# already set in the environment.
load_env_file() {
  local file="$1" key kv
  local -a keep=()
  while IFS= read -r key; do
    if [[ -n "${!key+x}" ]]; then
      keep+=("$key=${!key}")
    fi
  done < <(sed -nE 's/^[[:space:]]*(export[[:space:]]+)?([A-Za-z_][A-Za-z0-9_]*)=.*/\2/p' "$file")
  set -a
  # shellcheck disable=SC1090
  source "$file"
  set +a
  for kv in ${keep[@]+"${keep[@]}"}; do
    export "${kv?}"
  done
}

DEPLOY_ENV_FILE="${DEPLOY_ENV_FILE:-.env}"
if [[ -f "$DEPLOY_ENV_FILE" ]]; then
  load_env_file "$DEPLOY_ENV_FILE"
elif [[ "$DEPLOY_ENV_FILE" != ".env" ]]; then
  die "env file $DEPLOY_ENV_FILE not found"
fi

[[ -n "${DEPLOY_HOST:-}" ]] || die "DEPLOY_HOST is required (set it in $DEPLOY_ENV_FILE; see .env.example)"

DEPLOY_CONFIG="${DEPLOY_CONFIG:-config.deploy.json}"
[[ -f "$DEPLOY_CONFIG" ]] || die "deploy config $DEPLOY_CONFIG not found; write one (see config.example.json for the settings) or set DEPLOY_CONFIG"

# Read the two values the script needs from the config. The file is not changed.
CONFIG_INFO="$(python3 - "$DEPLOY_CONFIG" <<'PY'
import json, sys

config = json.load(open(sys.argv[1], encoding="utf-8"))
print(config.get("distribution", {}).get("public_base_url", ""))
print(config.get("api", {}).get("http", {}).get("address") or "0.0.0.0:8899")
PY
)" || die "$DEPLOY_CONFIG is not valid JSON"
{ read -r PUBLIC_BASE_URL; read -r HTTP_ADDRESS; } <<<"$CONFIG_INFO"

SERVICE_NAME="${SERVICE_NAME:-apds}"
SKIP_WEB="${SKIP_WEB:-0}"
KEEP_RELEASES="${KEEP_RELEASES:-5}"
SSH_OPTS=(-o BatchMode=yes -o ConnectTimeout=10)

[[ "$SERVICE_NAME" =~ ^[A-Za-z0-9_.@-]+$ ]] || die "SERVICE_NAME may only contain letters, digits, '_', '.', '@' and '-'"
[[ "$KEEP_RELEASES" =~ ^[0-9]+$ && "$KEEP_RELEASES" -ge 1 ]] || die "KEEP_RELEASES must be a positive integer"

if [[ -z "${HEALTH_URL:-}" ]]; then
  health_host="${HTTP_ADDRESS%:*}"
  health_port="${HTTP_ADDRESS##*:}"
  if [[ -z "$health_host" || "$health_host" == "0.0.0.0" || "$health_host" == "[::]" || "$health_host" == "::" ]]; then
    health_host="127.0.0.1"
  fi
  HEALTH_URL="http://${health_host}:${health_port}/healthz"
fi

ssh_run() {
  ssh "${SSH_OPTS[@]}" "$DEPLOY_HOST" "$@"
}

upload_to() {
  local src="$1" remote_name="$2"
  scp -q "${SSH_OPTS[@]}" "$src" "$DEPLOY_HOST:$DEPLOY_DIR/$remote_name"
}

# ---------- Inspect the remote host ----------
REMOTE_INFO="$(ssh_run 'printf "%s %s\n" "$HOME" "$(uname -m)"')" ||
  die "cannot reach $DEPLOY_HOST over SSH"
read -r REMOTE_HOME REMOTE_ARCH <<<"$REMOTE_INFO"

DEPLOY_DIR="${DEPLOY_DIR:-${REMOTE_HOME}/${SERVICE_NAME}}"
DEPLOY_DIR="${DEPLOY_DIR%/}"
[[ "$DEPLOY_DIR" == /* ]] || die "remote path $DEPLOY_DIR must be absolute"
[[ "$DEPLOY_DIR" != *"'"* ]] || die "remote path $DEPLOY_DIR must not contain single quotes"

GOOS="${GOOS:-linux}"
if [[ -z "${GOARCH:-}" ]]; then
  case "$REMOTE_ARCH" in
    x86_64 | amd64) GOARCH=amd64 ;;
    aarch64 | arm64) GOARCH=arm64 ;;
    *) die "unsupported remote architecture $REMOTE_ARCH; set GOARCH" ;;
  esac
fi

# ---------- Build locally ----------
if [[ "$SKIP_WEB" != "1" ]]; then
  if [[ ! -d web/node_modules ]]; then
    npm --prefix web ci --include=dev
  fi
  npm --prefix web run build
fi

MODULE="$(GOWORK=off go list -m)"
BUILD_TAG="$(git describe --tags --always --dirty 2>/dev/null || echo dev)"
BUILD_TIME="$(date +%Y%m%d-%H%M%S)"
BUILD_VER="${BUILD_TAG}@${BUILD_TIME}"
RELEASE="$(printf '%s' "$BUILD_TAG" | tr '/@ ' '---')-$(date +%Y%m%d%H%M%S)"

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
mkdir -p "$TMP/bin"

echo "building ${BUILD_VER} for ${GOOS}/${GOARCH}"
CGO_ENABLED=0 GOOS="$GOOS" GOARCH="$GOARCH" GOWORK=off go build -trimpath -tags webembed \
  -ldflags "-X ${MODULE}/internal/config.BuildVersion=${BUILD_VER}" \
  -o "$TMP/bin/" ./cmd/server ./cmd/apds

SERVER_NAME="server-${RELEASE}-${GOOS}-${GOARCH}"
CLI_NAME="apds-${RELEASE}-${GOOS}-${GOARCH}"
cp "$TMP/bin/server" "$TMP/$SERVER_NAME"
cp "$TMP/bin/apds" "$TMP/$CLI_NAME"

# ---------- Prepare remote directories ----------
# The server creates the database and storage directories named in the config.
ssh_run "mkdir -p '$DEPLOY_DIR' '$DEPLOY_DIR/var/log' \"\$HOME/.config/systemd/user\""

# ---------- Install/update systemd user unit ----------
UNIT_CONTENT="[Unit]
Description=APDS app distribution server
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=${DEPLOY_DIR}
ExecStart=${DEPLOY_DIR}/server --config ${DEPLOY_DIR}/config.json
Restart=on-failure
RestartSec=3
LimitNOFILE=65536

[Install]
WantedBy=default.target
"
printf '%s\n' "$UNIT_CONTENT" | ssh_run \
  "cat > '$DEPLOY_DIR/.${SERVICE_NAME}.service.tmp' && install -m 0644 '$DEPLOY_DIR/.${SERVICE_NAME}.service.tmp' \"\$HOME/.config/systemd/user/${SERVICE_NAME}.service\" && rm -f '$DEPLOY_DIR/.${SERVICE_NAME}.service.tmp'"

# ---------- Upload binaries and switch symlinks atomically ----------
# Deploys before the rename used "app"; fall back to it so a failed first deploy
# still rolls back to the old binary.
PREV_SERVER="$(ssh_run "readlink '$DEPLOY_DIR/server' 2>/dev/null || readlink '$DEPLOY_DIR/app' 2>/dev/null || true")"
PREV_CLI="$(ssh_run "readlink '$DEPLOY_DIR/apds' 2>/dev/null || true")"

# ---------- Sync config.json ----------
local_sum() { shasum -a 256 "$1" 2>/dev/null | cut -d' ' -f1 || sha256sum "$1" | cut -d' ' -f1; }
LOCAL_CONFIG_SUM="$(local_sum "$DEPLOY_CONFIG")"
REMOTE_CONFIG_SUM="$(ssh_run "sha256sum '$DEPLOY_DIR/config.json' 2>/dev/null | cut -d' ' -f1 || true")"
CONFIG_CHANGED=0
if [[ "$LOCAL_CONFIG_SUM" != "$REMOTE_CONFIG_SUM" ]]; then
  echo "syncing $DEPLOY_CONFIG to $DEPLOY_DIR/config.json"
  upload_to "$DEPLOY_CONFIG" ".config.json.tmp"
  ssh_run "set -e
cd '$DEPLOY_DIR'
chmod 600 .config.json.tmp
if [ -f config.json ]; then cp -p config.json config.json.prev; fi
mv -f .config.json.tmp config.json"
  CONFIG_CHANGED=1
fi

echo "uploading ${SERVER_NAME} and ${CLI_NAME}"
upload_to "$TMP/$SERVER_NAME" ".${SERVER_NAME}.tmp"
upload_to "$TMP/$CLI_NAME" ".${CLI_NAME}.tmp"

ssh_run "set -e
cd '$DEPLOY_DIR'
chmod 755 '.${SERVER_NAME}.tmp' '.${CLI_NAME}.tmp'
mv -f '.${SERVER_NAME}.tmp' '$SERVER_NAME'
mv -f '.${CLI_NAME}.tmp' '$CLI_NAME'
ln -sfn '$SERVER_NAME' .server.next
mv -Tf .server.next server
ln -sfn '$CLI_NAME' .apds.next
mv -Tf .apds.next apds
"

# ---------- Restart service and check health ----------
echo "restarting ${SERVICE_NAME}.service"
ssh_run "export XDG_RUNTIME_DIR=\"\${XDG_RUNTIME_DIR:-/run/user/\$(id -u)}\"
systemctl --user daemon-reload
systemctl --user enable '${SERVICE_NAME}.service' >/dev/null 2>&1 || true
systemctl --user restart '${SERVICE_NAME}.service'"

if ! ssh_run "for i in \$(seq 1 40); do curl -fsS --max-time 2 '$HEALTH_URL' >/dev/null 2>&1 && exit 0; sleep 0.5; done; exit 1"; then
  echo "health check failed ($HEALTH_URL); rolling back" >&2
  ROLLBACK_CONFIG=0
if [[ "$CONFIG_CHANGED" == "1" && -n "$REMOTE_CONFIG_SUM" ]]; then ROLLBACK_CONFIG=1; fi
ssh_run bash -s -- "$DEPLOY_DIR" "$PREV_SERVER" "$PREV_CLI" "$SERVICE_NAME" "$ROLLBACK_CONFIG" <<'REMOTE' || true
set -euo pipefail
dir="$1"; prev_server="$2"; prev_cli="$3"; service="$4"; rollback_config="$5"
cd "$dir"
if [[ "$rollback_config" == "1" ]]; then
  mv -f config.json.prev config.json
fi
if [[ -n "$prev_server" ]]; then
  ln -sfn "$prev_server" .server.next
  mv -Tf .server.next server
fi
if [[ -n "$prev_cli" ]]; then
  ln -sfn "$prev_cli" .apds.next
  mv -Tf .apds.next apds
fi
export XDG_RUNTIME_DIR="${XDG_RUNTIME_DIR:-/run/user/$(id -u)}"
systemctl --user restart "$service.service"
REMOTE
  ssh_run "export XDG_RUNTIME_DIR=\"\${XDG_RUNTIME_DIR:-/run/user/\$(id -u)}\"; systemctl --user status '${SERVICE_NAME}.service' --no-pager -l | tail -20; journalctl --user -u '${SERVICE_NAME}.service' -n 50 --no-pager" || true
  exit 1
fi

# ---------- Prune old releases ----------
ssh_run bash -s -- "$DEPLOY_DIR" "$GOOS" "$GOARCH" "$KEEP_RELEASES" "$RELEASE" <<'REMOTE' || true
set -euo pipefail
dir="$1"; goos="$2"; goarch="$3"; keep="$4"; current="$5"
cd "$dir"
for prefix in server apds; do
  while IFS= read -r f; do
    [[ -z "$f" ]] && continue
    [[ "$f" == "${prefix}-${current}-${goos}-${goarch}" ]] && continue
    rm -f -- "$f"
  done < <(ls -1t "${prefix}"-*-"${goos}-${goarch}" 2>/dev/null | tail -n +"$((keep + 1))" || true)
done
# Remove the pre-rename "app" symlink and app-* releases.
rm -f -- app app-*-"${goos}-${goarch}"
REMOTE

if [[ "$(ssh_run 'loginctl show-user "$(id -un)" -p Linger --value 2>/dev/null || true')" != "yes" ]]; then
  echo "warning: lingering is off for the remote user, so ${SERVICE_NAME}.service stops on logout; run on the host: loginctl enable-linger" >&2
fi

echo "deployed ${SERVICE_NAME} ${RELEASE} to ${DEPLOY_HOST}"
echo "service: ${DEPLOY_DIR}/server -> ${SERVER_NAME}"
echo "public:  ${PUBLIC_BASE_URL}"
