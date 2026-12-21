#!/usr/bin/env bash
# Installs the apds CLI into the directory given as $1.
#
# WANTED selects the version: a release tag (v1.2.3) downloads that release's
# binary; anything else, including a branch name or nothing, downloads the
# latest release. When no release binary is available, for example before
# the first release, it falls back to `go install` if Go is present.
set -euo pipefail

dest=${1:?usage: install-cli.sh DIR}
wanted=${WANTED:-}
repo=tbxark/apds
mkdir -p "$dest"

case "$(uname -s)" in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  MINGW* | MSYS* | CYGWIN*) os=windows ;;
  *) echo "unsupported OS: $(uname -s)" >&2; exit 1 ;;
esac
case "$(uname -m)" in
  x86_64 | amd64) arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *) echo "unsupported architecture: $(uname -m)" >&2; exit 1 ;;
esac

if [[ $wanted =~ ^v[0-9]+\.[0-9]+\.[0-9]+ ]]; then
  base="https://github.com/$repo/releases/download/$wanted"
else
  base="https://github.com/$repo/releases/latest/download"
  wanted=latest
fi
ext=tar.gz
[ "$os" = windows ] && ext=zip
archive="apds_${os}_${arch}.$ext"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

if curl -fsSL -o "$tmp/$archive" "$base/$archive" && curl -fsSL -o "$tmp/checksums.txt" "$base/checksums.txt"; then
  (cd "$tmp" && grep " $archive\$" checksums.txt | { sha256sum -c - 2>/dev/null || shasum -a 256 -c -; })
  if [ "$ext" = zip ]; then
    unzip -q -o "$tmp/$archive" -d "$tmp/x"
  else
    mkdir -p "$tmp/x" && tar -xzf "$tmp/$archive" -C "$tmp/x"
  fi
  install -m 0755 "$tmp/x/apds"* "$dest/"
elif command -v go >/dev/null 2>&1; then
  echo "no release binary for $wanted; building the CLI with go install" >&2
  GOBIN="$dest" go install "github.com/$repo/cmd/apds@$wanted"
else
  echo "no release binary for $wanted and Go is not installed" >&2
  exit 1
fi
"$dest/apds" --version
