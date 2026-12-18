#!/usr/bin/env bash
# Build an Android APK with Gradle.
#
# Usage: android-build.sh [extra gradle args...]
#
# Settings come from the environment or <project>/.env.apds:
#   ANDROID_DIR          Gradle project dir (default: <root>/android, else <root>)
#   ANDROID_VARIANT      Build variant (default: release)
#   ANDROID_GRADLE_TASK  Gradle task (default: assemble<Variant>)
#   ANDROID_ARCHS        ABIs for React Native (default: arm64-v8a;
#                        set empty to omit -PreactNativeArchitectures)
#   ANDROID_APK_PATH     Copy this APK instead of searching build outputs
#   ANDROID_JAVA_HOME    JDK to run Gradle with (default: a local JDK 17-23)
#   ANDROID_ARTIFACT     Output APK path (default: <artifacts>/android-<variant>.apk)
#   ARTIFACT_DIR         Output directory (default: <root>/build/artifacts)
set -euo pipefail

source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib.sh"

ANDROID_VARIANT="${ANDROID_VARIANT:-release}"
VARIANT_CAP="$(printf '%s' "${ANDROID_VARIANT:0:1}" | tr '[:lower:]' '[:upper:]')${ANDROID_VARIANT:1}"
GRADLE_TASK="${ANDROID_GRADLE_TASK:-assemble$VARIANT_CAP}"
# ${VAR-default} (no colon) keeps an explicitly empty ANDROID_ARCHS empty.
ANDROID_ARCHS="${ANDROID_ARCHS-arm64-v8a}"
ARTIFACT="$(abs_path "${ANDROID_ARTIFACT:-$ARTIFACT_DIR/android-$ANDROID_VARIANT.apk}")"

if [ -n "${ANDROID_DIR:-}" ]; then
  ANDROID_DIR="$(abs_path "$ANDROID_DIR")"
elif [ -d "$ROOT_DIR/android" ]; then
  ANDROID_DIR="$ROOT_DIR/android"
else
  ANDROID_DIR="$ROOT_DIR"
fi
if [ ! -d "$ANDROID_DIR" ]; then
  echo "Android project directory not found: $ANDROID_DIR" >&2
  echo "Set ANDROID_DIR to your Gradle project." >&2
  exit 1
fi

gradle_cmd=()
if [ -f "$ANDROID_DIR/gradlew" ]; then
  gradle_cmd=(bash "$ANDROID_DIR/gradlew")
elif command -v gradle >/dev/null 2>&1; then
  gradle_cmd=(gradle)
else
  echo "No Gradle wrapper in $ANDROID_DIR and gradle is not on PATH." >&2
  exit 1
fi

# Gradle 9 / Kotlin 2.x cannot run on JDK 27; prefer a local JDK 17-23 when
# the default Java is newer. Override explicitly with ANDROID_JAVA_HOME.
java_major() {
  local java_bin="$1"
  [ -x "$java_bin" ] || return 1
  "$java_bin" -version 2>&1 | awk -F'"' '/version/ {split($2, v, "."); print v[1]; exit}'
}

if [ -n "${ANDROID_JAVA_HOME:-}" ]; then
  export JAVA_HOME="$ANDROID_JAVA_HOME"
else
  current_java="${JAVA_HOME:-}"
  if [ -n "$current_java" ] && [ -x "$current_java/bin/java" ]; then
    current_major="$(java_major "$current_java/bin/java" || true)"
  elif command -v java >/dev/null 2>&1; then
    current_major="$(java_major "$(command -v java)" || true)"
  else
    current_major=""
  fi

  case "$current_major" in
    17|18|19|20|21|22|23) ;;
    *)
      if [ -x /usr/libexec/java_home ]; then
        for candidate in 23 21 17; do
          if candidate_home="$(/usr/libexec/java_home -v "$candidate" 2>/dev/null)" && [ -x "$candidate_home/bin/java" ]; then
            echo "Java ${current_major:-unknown} is not supported by Gradle; using JDK $candidate: $candidate_home" >&2
            export JAVA_HOME="$candidate_home"
            break
          fi
        done
      fi
      ;;
  esac
fi

gradle_args=("$GRADLE_TASK")
# React Native / Expo compiles native code per ABI; building every ABI is slow.
if [ -n "$ANDROID_ARCHS" ]; then
  gradle_args+=("-PreactNativeArchitectures=$ANDROID_ARCHS")
fi
# Skip lint so a local build does not need the full lint toolchain.
gradle_args+=(
  "-x" "lintVital$VARIANT_CAP"
  "-x" "lintVitalAnalyze$VARIANT_CAP"
  "-x" "lintVitalReport$VARIANT_CAP"
)

tmp_base="${TMPDIR:-/tmp}"
tmp_base="${tmp_base%/}"
marker="$(mktemp "$tmp_base/apds-android-build-XXXXXX")"
trap 'rm -f "$marker"' EXIT

cd "$ANDROID_DIR"
echo "Building Android $ANDROID_VARIANT (task=$GRADLE_TASK, abi=${ANDROID_ARCHS:-default})" >&2
"${gradle_cmd[@]}" "${gradle_args[@]}" "$@"

# Newest of the APKs passed on stdin, comparing mtime portably (macOS/Linux).
newest_apk() {
  local best="" best_time=0 path mtime
  while IFS= read -r path; do
    [ -n "$path" ] || continue
    mtime="$(stat -f %m "$path" 2>/dev/null || stat -c %Y "$path" 2>/dev/null || echo 0)"
    if [ -z "$best" ] || [ "$mtime" -gt "$best_time" ]; then
      best="$path"
      best_time="$mtime"
    fi
  done
  printf '%s' "$best"
}

# Find an APK under build/outputs/apk/ whose path contains /<dir>/.
search_apk() {
  local newer="$1" dir="$2"
  local find_args=("$ANDROID_DIR" -type f -name '*.apk' -path '*/build/outputs/apk/*')
  if [ "$newer" = "newer" ]; then
    find_args+=(-newer "$marker")
  fi
  find "${find_args[@]}" 2>/dev/null | grep "/$dir/" | newest_apk || true
}

APK_SOURCE="${ANDROID_APK_PATH:-}"
if [ -n "$APK_SOURCE" ]; then
  APK_SOURCE="$(abs_path "$APK_SOURCE")"
else
  # Product flavors put APKs under apk/<flavor>/<variant>/; look for the full
  # variant directory first, then for its build type (e.g. freeRelease -> release).
  ANDROID_BUILD_TYPE="${ANDROID_BUILD_TYPE:-}"
  if [ -z "$ANDROID_BUILD_TYPE" ]; then
    case "$ANDROID_VARIANT" in
      *Release|*release) ANDROID_BUILD_TYPE="release" ;;
      *Debug|*debug) ANDROID_BUILD_TYPE="debug" ;;
      *) ANDROID_BUILD_TYPE="$ANDROID_VARIANT" ;;
    esac
  fi

  # Prefer an APK rewritten by this build (newer than the marker), then any
  # matching output so up-to-date Gradle tasks are reused.
  APK_SOURCE="$(search_apk newer "$ANDROID_VARIANT")"
  if [ -z "$APK_SOURCE" ] && [ "$ANDROID_BUILD_TYPE" != "$ANDROID_VARIANT" ]; then
    APK_SOURCE="$(search_apk newer "$ANDROID_BUILD_TYPE")"
  fi
  if [ -z "$APK_SOURCE" ]; then
    APK_SOURCE="$(search_apk any "$ANDROID_VARIANT")"
  fi
  if [ -z "$APK_SOURCE" ] && [ "$ANDROID_BUILD_TYPE" != "$ANDROID_VARIANT" ]; then
    APK_SOURCE="$(search_apk any "$ANDROID_BUILD_TYPE")"
  fi
fi

if [ -z "$APK_SOURCE" ] || [ ! -f "$APK_SOURCE" ]; then
  echo "No Android APK found after build (variant: $ANDROID_VARIANT)." >&2
  echo "Set ANDROID_APK_PATH=/path/to/app.apk, or check ANDROID_GRADLE_TASK / ANDROID_DIR." >&2
  exit 1
fi

mkdir -p "$(dirname "$ARTIFACT")"
if [ "$APK_SOURCE" != "$ARTIFACT" ]; then
  cp -f "$APK_SOURCE" "$ARTIFACT"
fi
echo "$ARTIFACT"
