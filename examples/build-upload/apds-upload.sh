#!/usr/bin/env bash
# Upload a build (.ipa or .apk) to APDS and print its installation link.
#
# Usage: apds-upload.sh <target> <file>
#
# <target> selects the project token. Variable names use the target uppercased
# with '-' replaced by '_':
#   ios          -> APDS_TOKEN_IOS
#   android      -> APDS_TOKEN_ANDROID
#   android-dev  -> APDS_TOKEN_ANDROID_DEV
#
# Settings come from the environment or <project>/.env.apds (gitignored);
# variables already exported in the shell win:
#   APDS_SERVER             APDS server URL (or use the apds CLI config file)
#   APDS_TOKEN_<TAG>        upload token for the target
#   APDS_TOKEN              fallback token for any target
#   APDS_TOKEN_FILE_<TAG>   file containing the token
#   APDS_CONFIG_<TAG>       apds config file for the target
#   APDS_CONFIG             apds config file for any target
#   APDS_ENV_FILE           local env file (default: <root>/.env.apds)
#   APDS_NOTES              release notes
#   APDS_NOTES_FILE         file containing release notes
set -euo pipefail

source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib.sh"

if [ "$#" -lt 2 ] || [ -z "${1:-}" ] || [ -z "${2:-}" ]; then
  echo "Usage: $0 <target> <file>" >&2
  echo "Example targets: ios, android, android-dev" >&2
  exit 2
fi

TARGET="$1"
FILE="$2"

if ! command -v apds >/dev/null 2>&1; then
  echo "apds CLI not found. Install it with:" >&2
  echo "  go install github.com/tbxark/apds/cmd/apds@latest" >&2
  exit 1
fi

if [ ! -f "$FILE" ]; then
  echo "Upload file not found: $FILE" >&2
  exit 1
fi

TAG="$(printf '%s' "$TARGET" | tr '[:lower:]' '[:upper:]' | sed 's/[^A-Z0-9_]/_/g')"

env_value() {
  local name value
  for name in "$@"; do
    value="$(printenv "$name" 2>/dev/null || true)"
    if [ -n "$value" ]; then
      printf '%s' "$value"
      return 0
    fi
  done
}

TOKEN="$(env_value "APDS_TOKEN_$TAG" APDS_TOKEN)"
TOKEN_FILE="$(env_value "APDS_TOKEN_FILE_$TAG")"
CONFIG="$(env_value "APDS_CONFIG_$TAG")"

CONFIG_PATH="${CONFIG:-${APDS_CONFIG:-${XDG_CONFIG_HOME:-$HOME/.config}/apds/config.json}}"
if [ -z "${APDS_SERVER:-}" ] && [ ! -s "$CONFIG_PATH" ]; then
  echo "APDS server is not configured." >&2
  echo "Set APDS_SERVER in .env.apds or the environment, or configure the apds CLI ($CONFIG_PATH)." >&2
  exit 1
fi
if [ -z "$TOKEN" ] && [ -z "$TOKEN_FILE" ] && [ ! -s "$CONFIG_PATH" ]; then
  echo "No APDS upload token for target '$TARGET'." >&2
  echo "Set APDS_TOKEN_$TAG (or APDS_TOKEN_FILE_$TAG / APDS_TOKEN / APDS_CONFIG_$TAG) in .env.apds or the environment." >&2
  exit 1
fi

apds_args=()
if [ -n "$TOKEN" ]; then
  export APDS_TOKEN="$TOKEN"
fi
if [ -n "$TOKEN_FILE" ]; then
  if [ ! -s "$TOKEN_FILE" ]; then
    echo "APDS token file is missing or empty: $TOKEN_FILE" >&2
    exit 1
  fi
  apds_args+=(--token-file "$TOKEN_FILE")
fi
if [ -n "$CONFIG" ]; then
  apds_args+=(--config "$CONFIG")
fi

if [ -n "${APDS_NOTES:-}" ] && [ -n "${APDS_NOTES_FILE:-}" ]; then
  echo "Set only one of APDS_NOTES and APDS_NOTES_FILE." >&2
  exit 1
fi
if [ -n "${APDS_NOTES_FILE:-}" ]; then
  if [ ! -s "$APDS_NOTES_FILE" ]; then
    echo "Release notes file is missing or empty: $APDS_NOTES_FILE" >&2
    exit 1
  fi
  apds_args+=(upload --notes-file "$APDS_NOTES_FILE" "$FILE")
elif [ -n "${APDS_NOTES:-}" ]; then
  apds_args+=(upload --notes "$APDS_NOTES" "$FILE")
else
  apds_args+=(upload "$FILE")
fi

echo "Uploading to APDS ($TARGET): $FILE" >&2
link="$(apds "${apds_args[@]}")"
echo "Install link: $link"
