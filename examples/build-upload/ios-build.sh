#!/usr/bin/env bash
# Archive and export a signed iOS IPA with xcodebuild.
#
# Usage: ios-build.sh [extra xcodebuild archive args...]
#
# Settings come from the environment or <project>/.env.apds:
#   IOS_DIR                  Xcode project dir (default: <root>/ios, else <root>)
#   IOS_WORKSPACE / IOS_PROJECT  explicit Xcode workspace or project
#                            (auto-detected; a workspace is preferred)
#   IOS_SCHEME               scheme (default: workspace/project basename)
#   IOS_CONFIGURATION        build configuration (default: Release)
#   IOS_TEAM_ID              Apple team ID for ExportOptions
#   IOS_EXPORT_METHOD        export method (default: release-testing, i.e. Ad Hoc;
#                            use app-store-connect for App Store)
#   IOS_SIGNING_STYLE        automatic (default) or manual
#   IOS_EXPORT_OPTIONS_PLIST use this plist instead of generating ExportOptions
#   ARCHIVE_PATH             .xcarchive path (default: <artifacts>/<scheme>.xcarchive)
#   IPA_PATH                 .ipa path (default: <artifacts>/<scheme>-<method>.ipa)
#   ARTIFACT_DIR             output directory (default: <root>/build/artifacts)
set -euo pipefail

source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib.sh"
resolve_ios_config

if ! command -v xcodebuild >/dev/null 2>&1; then
  echo "xcodebuild not found; install Xcode on macOS." >&2
  exit 1
fi

SIGNING_STYLE="${IOS_SIGNING_STYLE:-automatic}"
TEAM_ID="${IOS_TEAM_ID:-}"
EXPORT_METHOD="$IOS_EXPORT_METHOD"

tmp_base="${TMPDIR:-/tmp}"
tmp_base="${tmp_base%/}"
tmp_dir="$(mktemp -d "$tmp_base/apds-ios-build-XXXXXX")"
trap 'rm -rf "$tmp_dir"' EXIT

if [ -n "${IOS_EXPORT_OPTIONS_PLIST:-}" ]; then
  export_plist="$(abs_path "$IOS_EXPORT_OPTIONS_PLIST")"
  if [ ! -f "$export_plist" ]; then
    echo "IOS_EXPORT_OPTIONS_PLIST not found: $export_plist" >&2
    exit 1
  fi
else
  if [ "$SIGNING_STYLE" = "manual" ] && [ -z "$TEAM_ID" ]; then
    echo "IOS_SIGNING_STYLE=manual needs IOS_TEAM_ID or IOS_EXPORT_OPTIONS_PLIST." >&2
    exit 1
  fi
  export_plist="$tmp_dir/ExportOptions.plist"
  {
    cat <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
PLIST
    printf '  <key>method</key>\n  <string>%s</string>\n' "$EXPORT_METHOD"
    printf '  <key>signingStyle</key>\n  <string>%s</string>\n' "$SIGNING_STYLE"
    if [ -n "$TEAM_ID" ]; then
      printf '  <key>teamID</key>\n  <string>%s</string>\n' "$TEAM_ID"
    fi
    cat <<'PLIST'
</dict>
</plist>
PLIST
  } > "$export_plist"
fi

cd "$ROOT_DIR"
rm -rf "$IOS_ARCHIVE_PATH"
mkdir -p "$(dirname "$IOS_ARCHIVE_PATH")"

echo "Archiving $IOS_SCHEME ($IOS_BUILD_KIND: $IOS_BUILD_PATH)" >&2
xcodebuild archive \
  "-$IOS_BUILD_KIND" "$IOS_BUILD_PATH" \
  -scheme "$IOS_SCHEME" \
  -configuration "${IOS_CONFIGURATION:-Release}" \
  -destination "generic/platform=iOS" \
  -archivePath "$IOS_ARCHIVE_PATH" \
  -allowProvisioningUpdates \
  "$@"

export_dir="$tmp_dir/export"
mkdir -p "$export_dir"
echo "Exporting IPA (method: $EXPORT_METHOD, signing: $SIGNING_STYLE)" >&2
xcodebuild -exportArchive \
  -archivePath "$IOS_ARCHIVE_PATH" \
  -exportPath "$export_dir" \
  -exportOptionsPlist "$export_plist" \
  -allowProvisioningUpdates

ipa_built=""
for candidate in "$export_dir"/*.ipa; do
  if [ -f "$candidate" ]; then
    ipa_built="$candidate"
    break
  fi
done
if [ -z "$ipa_built" ]; then
  echo "xcodebuild did not produce an .ipa in $export_dir" >&2
  exit 1
fi

mkdir -p "$(dirname "$IOS_IPA_PATH")"
cp -f "$ipa_built" "$IOS_IPA_PATH"
echo "$IOS_IPA_PATH"
