#!/usr/bin/env bash
# Build APDS and deploy it to a remote Linux host over SSH as a systemd --user
# service. Re-runnable for updates: the remote config.json is kept, binaries are
# uploaded as timestamped releases, and the app/apds symlinks switch atomically.
# A failed health check rolls the symlinks back to the previous release.
#
# Settings come from DEPLOY_ENV_FILE (default .env in the repository root; see
# .env.example). Variables already set in the environment take precedence.
#
#   make deploy                                   # or scripts/deploy.sh
#   make deploy DEPLOY_ENV_FILE=.env.staging
#
# Required:
#   DEPLOY_HOST          SSH destination (host alias or user@host)
#   PUBLIC_BASE_URL      browser-facing HTTPS origin, e.g. https://apps.example.com
# Required only to write the initial remote config.json:
#   APDS_ADMIN_PASSWORD  administrator password, 8-128 characters
# Optional:
#   SERVICE_NAME=apds
#   DEPLOY_DIR=$HOME/$SERVICE_NAME       (remote, absolute)
#   DATA_DIR=$DEPLOY_DIR/data            (remote, absolute)
#   PUT_BASE_URL=$PUBLIC_BASE_URL/uploads
#   GET_BASE_URL=$PUBLIC_BASE_URL/files
#   APDS_ADMIN_USERNAME=admin
#   APDS_HTTP_ADDRESS=127.0.0.1:8899
#   HEALTH_URL=http://127.0.0.1:<port>/healthz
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
[[ -n "${PUBLIC_BASE_URL:-}" ]] || die "PUBLIC_BASE_URL is required (set it in $DEPLOY_ENV_FILE; see .env.example)"

SERVICE_NAME="${SERVICE_NAME:-apds}"
PUBLIC_BASE_URL="${PUBLIC_BASE_URL%/}"
PUT_BASE_URL="${PUT_BASE_URL:-${PUBLIC_BASE_URL}/uploads}"
GET_BASE_URL="${GET_BASE_URL:-${PUBLIC_BASE_URL}/files}"
APDS_ADMIN_USERNAME="${APDS_ADMIN_USERNAME:-admin}"
APDS_HTTP_ADDRESS="${APDS_HTTP_ADDRESS:-127.0.0.1:8899}"
SKIP_WEB="${SKIP_WEB:-0}"
KEEP_RELEASES="${KEEP_RELEASES:-5}"
SSH_OPTS=(-o BatchMode=yes -o ConnectTimeout=10)

[[ "$SERVICE_NAME" =~ ^[A-Za-z0-9_.@-]+$ ]] || die "SERVICE_NAME may only contain letters, digits, '_', '.', '@' and '-'"
[[ "$KEEP_RELEASES" =~ ^[0-9]+$ && "$KEEP_RELEASES" -ge 1 ]] || die "KEEP_RELEASES must be a positive integer"

if [[ -z "${HEALTH_URL:-}" ]]; then
  health_host="${APDS_HTTP_ADDRESS%:*}"
  health_port="${APDS_HTTP_ADDRESS##*:}"
  if [[ -z "$health_host" || "$health_host" == "0.0.0.0" ]]; then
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
DATA_DIR="${DATA_DIR:-${DEPLOY_DIR}/data}"
DATA_DIR="${DATA_DIR%/}"
for path in "$DEPLOY_DIR" "$DATA_DIR"; do
  [[ "$path" == /* ]] || die "remote path $path must be absolute"
  [[ "$path" != *"'"* ]] || die "remote path $path must not contain single quotes"
done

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
  -o "$TMP/bin/" ./cmd/app ./cmd/apds

APP_NAME="app-${RELEASE}-${GOOS}-${GOARCH}"
CLI_NAME="apds-${RELEASE}-${GOOS}-${GOARCH}"
cp "$TMP/bin/app" "$TMP/$APP_NAME"
cp "$TMP/bin/apds" "$TMP/$CLI_NAME"

# ---------- Prepare remote directories and initial config ----------
ssh_run "mkdir -p '$DEPLOY_DIR' '$DEPLOY_DIR/var/log' '$DATA_DIR' '$DATA_DIR/uploads' \"\$HOME/.config/systemd/user\""

if ! ssh_run "test -f '$DEPLOY_DIR/config.json'"; then
  if [[ -z "${APDS_ADMIN_PASSWORD:-}" ]]; then
    die "remote $DEPLOY_DIR/config.json does not exist; set APDS_ADMIN_PASSWORD (8-128 chars) for initial setup"
  fi
  if (( ${#APDS_ADMIN_PASSWORD} < 8 || ${#APDS_ADMIN_PASSWORD} > 128 )); then
    die "APDS_ADMIN_PASSWORD must be 8-128 characters"
  fi
  echo "writing initial remote config.json"
  CONFIG_OUT="$TMP/config.json" DATA_DIR="$DATA_DIR" PUBLIC_BASE_URL="$PUBLIC_BASE_URL" \
    PUT_BASE_URL="$PUT_BASE_URL" GET_BASE_URL="$GET_BASE_URL" \
    APDS_ADMIN_USERNAME="$APDS_ADMIN_USERNAME" APDS_ADMIN_PASSWORD="$APDS_ADMIN_PASSWORD" \
    APDS_HTTP_ADDRESS="$APDS_HTTP_ADDRESS" python3 - <<'PY'
import json, os

config = {
    "log": {
        "file": {
            "file_name": "./var/log/apds.log",
            "max_size": 10,
            "max_backups": 10,
            "max_age": 10,
        },
        "console": {"disable": False},
        "level": "info",
    },
    "api": {
        "http": {
            "address": os.environ["APDS_HTTP_ADDRESS"],
            "cors": None,
            "read_timeout_seconds": 0,
            "idle_timeout_seconds": 0,
            "max_body_bytes": 0,
            "trusted_proxies": None,
            "trust_request_id": False,
        }
    },
    "distribution": {
        "database": {
            "path": os.path.join(os.environ["DATA_DIR"], "apds.db"),
            "auto_migrate": True,
            "worker_id": 1,
        },
        "storage": {"root_dir": os.path.join(os.environ["DATA_DIR"], "uploads")},
        "fileserver": {
            "put_base": os.environ["PUT_BASE_URL"],
            "get_base": os.environ["GET_BASE_URL"],
            "key_ttl_seconds": 300,
        },
        "upload": {"max_bytes": 536870912},
        "public_base_url": os.environ["PUBLIC_BASE_URL"],
        "signing_secret": "",
        "admin": {
            "username": os.environ["APDS_ADMIN_USERNAME"],
            "password": os.environ["APDS_ADMIN_PASSWORD"],
        },
        "install_page": {"title": "App Distribution", "logo_url": ""},
        "sweep": {
            "enabled": True,
            "interval_seconds": 3600,
            "pending_ttl_seconds": 86400,
        },
    },
}
with open(os.environ["CONFIG_OUT"], "w", encoding="utf-8") as f:
    json.dump(config, f, ensure_ascii=False, indent=2)
    f.write("\n")
PY
  chmod 600 "$TMP/config.json"
  upload_to "$TMP/config.json" ".config.json.tmp"
  ssh_run "chmod 600 '$DEPLOY_DIR/.config.json.tmp' && mv -f '$DEPLOY_DIR/.config.json.tmp' '$DEPLOY_DIR/config.json'"
fi

# ---------- Install/update systemd user unit ----------
UNIT_CONTENT="[Unit]
Description=APDS app distribution server
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=${DEPLOY_DIR}
ExecStart=${DEPLOY_DIR}/app --config ${DEPLOY_DIR}/config.json
Restart=on-failure
RestartSec=3
LimitNOFILE=65536

[Install]
WantedBy=default.target
"
printf '%s\n' "$UNIT_CONTENT" | ssh_run \
  "cat > '$DEPLOY_DIR/.${SERVICE_NAME}.service.tmp' && install -m 0644 '$DEPLOY_DIR/.${SERVICE_NAME}.service.tmp' \"\$HOME/.config/systemd/user/${SERVICE_NAME}.service\" && rm -f '$DEPLOY_DIR/.${SERVICE_NAME}.service.tmp'"

# ---------- Upload binaries and switch symlinks atomically ----------
PREV_APP="$(ssh_run "readlink '$DEPLOY_DIR/app' 2>/dev/null || true")"
PREV_CLI="$(ssh_run "readlink '$DEPLOY_DIR/apds' 2>/dev/null || true")"

echo "uploading ${APP_NAME} and ${CLI_NAME}"
upload_to "$TMP/$APP_NAME" ".${APP_NAME}.tmp"
upload_to "$TMP/$CLI_NAME" ".${CLI_NAME}.tmp"

ssh_run "set -e
cd '$DEPLOY_DIR'
chmod 755 '.${APP_NAME}.tmp' '.${CLI_NAME}.tmp'
mv -f '.${APP_NAME}.tmp' '$APP_NAME'
mv -f '.${CLI_NAME}.tmp' '$CLI_NAME'
ln -sfn '$APP_NAME' .app.next
mv -Tf .app.next app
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
  ssh_run bash -s -- "$DEPLOY_DIR" "$PREV_APP" "$PREV_CLI" "$SERVICE_NAME" <<'REMOTE' || true
set -euo pipefail
dir="$1"; prev_app="$2"; prev_cli="$3"; service="$4"
cd "$dir"
if [[ -n "$prev_app" ]]; then
  ln -sfn "$prev_app" .app.next
  mv -Tf .app.next app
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
for prefix in app apds; do
  while IFS= read -r f; do
    [[ -z "$f" ]] && continue
    [[ "$f" == "${prefix}-${current}-${goos}-${goarch}" ]] && continue
    rm -f -- "$f"
  done < <(ls -1t "${prefix}"-*-"${goos}-${goarch}" 2>/dev/null | tail -n +"$((keep + 1))" || true)
done
REMOTE

if [[ "$(ssh_run 'loginctl show-user "$(id -un)" -p Linger --value 2>/dev/null || true')" != "yes" ]]; then
  echo "warning: lingering is off for the remote user, so ${SERVICE_NAME}.service stops on logout; run on the host: loginctl enable-linger" >&2
fi

echo "deployed ${SERVICE_NAME} ${RELEASE} to ${DEPLOY_HOST}"
echo "service: ${DEPLOY_DIR}/app -> ${APP_NAME}"
echo "public:  ${PUBLIC_BASE_URL}"
