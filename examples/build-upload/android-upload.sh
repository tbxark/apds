#!/usr/bin/env bash
# Build an Android APK and upload it to APDS.
#
# Usage: android-upload.sh [variant] [extra gradle args...]
#   The optional first argument is the build variant (default: release or
#   ANDROID_VARIANT). Remaining arguments are passed to Gradle.
#
# Settings come from the environment or <project>/.env.apds:
#   ANDROID_VARIANT      build variant when no argument is given (default: release)
#   ANDROID_APDS_TARGET  upload target (default: android) -> APDS_TOKEN_ANDROID
#   APDS_SKIP_BUILD=1    reuse an existing APK instead of building
#   APK_PATH             existing APK to upload (instead of the built artifact)
#   See android-build.sh and apds-upload.sh for the other variables.
set -euo pipefail

source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib.sh"

# A leading non-flag argument is the variant; flags go to Gradle.
if [ "$#" -gt 0 ] && [ "${1#-}" = "$1" ]; then
  ANDROID_VARIANT="$1"
  shift
fi
export ANDROID_VARIANT="${ANDROID_VARIANT:-release}"

if [ "${APDS_SKIP_BUILD:-0}" != "1" ]; then
  bash "$SCRIPT_DIR/android-build.sh" "$@"
fi

ARTIFACT="$(abs_path "${ANDROID_ARTIFACT:-$ARTIFACT_DIR/android-$ANDROID_VARIANT.apk}")"
FILE="$(abs_path "${APK_PATH:-$ARTIFACT}")"
if [ ! -f "$FILE" ]; then
  echo "Android APK not found: $FILE" >&2
  echo "Run without APDS_SKIP_BUILD=1 to build, or set APK_PATH=/path/to/app.apk." >&2
  exit 1
fi

bash "$SCRIPT_DIR/apds-upload.sh" "${ANDROID_APDS_TARGET:-android}" "$FILE"
