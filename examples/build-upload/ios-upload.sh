#!/usr/bin/env bash
# Build an iOS IPA and upload it to APDS.
#
# Usage: ios-upload.sh [extra xcodebuild archive args...]
#
# Settings come from the environment or <project>/.env.apds:
#   IOS_APDS_TARGET   upload target (default: ios) -> APDS_TOKEN_IOS
#   APDS_SKIP_BUILD=1 reuse an existing IPA instead of building
#   IPA_PATH          existing IPA to upload (instead of the built artifact)
#   See ios-build.sh and apds-upload.sh for the other variables.
set -euo pipefail

source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib.sh"

if [ "${APDS_SKIP_BUILD:-0}" != "1" ]; then
  bash "$SCRIPT_DIR/ios-build.sh" "$@"
  resolve_ios_config
elif [ -n "${IPA_PATH:-}" ]; then
  IOS_IPA_PATH="$(abs_path "$IPA_PATH")"
else
  resolve_ios_config
fi

if [ ! -f "$IOS_IPA_PATH" ]; then
  echo "iOS IPA not found: $IOS_IPA_PATH" >&2
  echo "Run without APDS_SKIP_BUILD=1 to build, or set IPA_PATH=/path/to/app.ipa." >&2
  exit 1
fi

bash "$SCRIPT_DIR/apds-upload.sh" "${IOS_APDS_TARGET:-ios}" "$IOS_IPA_PATH"
