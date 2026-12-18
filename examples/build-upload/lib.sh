#!/usr/bin/env bash
# Shared helpers for the APDS build-and-upload example scripts.
# Source this file from the scripts in this folder; do not run it directly.

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

# Project root: ROOT_DIR when set, otherwise the git top-level containing this
# folder, otherwise the folder above it. Place these scripts under
# <project>/scripts/, or set ROOT_DIR when the app lives in a subfolder.
resolve_root_dir() {
  if [ -n "${ROOT_DIR:-}" ]; then
    (cd "$ROOT_DIR" && pwd)
    return 0
  fi
  local top=""
  if command -v git >/dev/null 2>&1; then
    top="$(git -C "$SCRIPT_DIR" rev-parse --show-toplevel 2>/dev/null || true)"
  fi
  if [ -n "$top" ]; then
    printf '%s' "$top"
    return 0
  fi
  (cd "$SCRIPT_DIR/.." && pwd)
}

ROOT_DIR="$(resolve_root_dir)"
export ROOT_DIR

# Print an absolute path; relative paths resolve against the project root.
abs_path() {
  case "$1" in
    /*) printf '%s' "$1" ;;
    *) printf '%s/%s' "${ROOT_DIR%/}" "$1" ;;
  esac
}

# Load KEY=VALUE lines from a dotenv file. Only assignment lines are read.
# Variables already set in the environment win, so CI or
# `APDS_SERVER=... ./script` can override the file.
load_env_file() {
  local file="$1" line key value
  [ -f "$file" ] || return 0
  while IFS= read -r line || [ -n "$line" ]; do
    case "$line" in
      ''|'#'*) continue ;;
    esac
    if [[ "$line" =~ ^[[:space:]]*([A-Za-z_][A-Za-z0-9_]*)=(.*)$ ]]; then
      key="${BASH_REMATCH[1]}"
      value="${BASH_REMATCH[2]}"
      value="${value%\"}"
      value="${value#\"}"
      value="${value%\'}"
      value="${value#\'}"
      if [ -z "$(printenv "$key" 2>/dev/null || true)" ]; then
        export "$key=$value"
      fi
    fi
  done < "$file"
}

# Local settings; gitignored in the user's project.
load_env_file "${APDS_ENV_FILE:-$ROOT_DIR/.env.apds}"
ARTIFACT_DIR="$(abs_path "${ARTIFACT_DIR:-build/artifacts}")"
export ARTIFACT_DIR

# Find the Xcode workspace/project, scheme and artifact paths. Exports:
#   IOS_BUILD_KIND    workspace or project
#   IOS_BUILD_PATH    path passed to xcodebuild (-workspace / -project)
#   IOS_SCHEME        scheme name
#   IOS_EXPORT_METHOD export method (default: release-testing, i.e. Ad Hoc)
#   IOS_ARCHIVE_PATH  .xcarchive output path
#   IOS_IPA_PATH      .ipa output path (or IPA_PATH override)
resolve_ios_config() {
  local ios_dir candidate default_scheme=""
  if [ -n "${IOS_DIR:-}" ]; then
    ios_dir="$(abs_path "$IOS_DIR")"
  elif [ -d "$ROOT_DIR/ios" ]; then
    ios_dir="$ROOT_DIR/ios"
  else
    ios_dir="$ROOT_DIR"
  fi

  local workspace="${IOS_WORKSPACE:-}" project="${IOS_PROJECT:-}"
  if [ -n "$workspace" ]; then
    workspace="$(abs_path "$workspace")"
  fi
  if [ -n "$project" ]; then
    project="$(abs_path "$project")"
  fi
  if [ -z "$workspace" ] && [ -z "$project" ]; then
    for candidate in "$ios_dir"/*.xcworkspace; do
      if [ -d "$candidate" ]; then
        workspace="$candidate"
        break
      fi
    done
    if [ -z "$workspace" ]; then
      for candidate in "$ios_dir"/*.xcodeproj; do
        if [ -d "$candidate" ]; then
          project="$candidate"
          break
        fi
      done
    fi
  fi

  if [ -n "$workspace" ] && [ -d "$workspace" ]; then
    IOS_BUILD_KIND="workspace"
    IOS_BUILD_PATH="$workspace"
    default_scheme="$(basename "$workspace" .xcworkspace)"
  elif [ -n "$project" ] && [ -d "$project" ]; then
    IOS_BUILD_KIND="project"
    IOS_BUILD_PATH="$project"
    default_scheme="$(basename "$project" .xcodeproj)"
  else
    echo "No Xcode workspace or project found under $ios_dir." >&2
    echo "Set IOS_DIR, IOS_WORKSPACE, or IOS_PROJECT." >&2
    return 1
  fi

  IOS_SCHEME="${IOS_SCHEME:-$default_scheme}"
  IOS_EXPORT_METHOD="${IOS_EXPORT_METHOD:-release-testing}"
  IOS_ARCHIVE_PATH="$(abs_path "${ARCHIVE_PATH:-$ARTIFACT_DIR/$IOS_SCHEME.xcarchive}")"
  IOS_IPA_PATH="$(abs_path "${IPA_PATH:-$ARTIFACT_DIR/$IOS_SCHEME-$IOS_EXPORT_METHOD.ipa}")"
  export IOS_BUILD_KIND IOS_BUILD_PATH IOS_SCHEME IOS_EXPORT_METHOD
  export IOS_ARCHIVE_PATH IOS_IPA_PATH
}
