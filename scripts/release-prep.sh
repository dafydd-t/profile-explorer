#!/usr/bin/env bash
# Rewrite gcx-extension.yaml for a release, so the manifest at the tag points
# at that tag's assets. gcx reads the manifest at the tag, so run this, commit,
# then tag.
set -euo pipefail

version="${1:?usage: scripts/release-prep.sh VERSION (such as 0.2.0)}"
version="${version#v}"
if ! [[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "error: $version is not a semantic version" >&2
  exit 2
fi

repo="https://github.com/dafydd-t/profile-explorer"
base="$repo/releases/download/v$version"
manifest="$(dirname "$0")/../gcx-extension.yaml"

{
  cat <<YAML
name: profile-explorer
version: $version
description: Interactive terminal flamegraph explorer for Pyroscope profiles
minGCXVersion: 1.11.0
platforms:
YAML
  for target in darwin/arm64 darwin/amd64 linux/arm64 linux/amd64 windows/arm64 windows/amd64; do
    os="${target%/*}" arch="${target#*/}" ext=tar.gz bin=profile-explorer
    if [[ "$os" == windows ]]; then ext=zip bin=profile-explorer.exe; fi
    cat <<YAML
  - os: $os
    arch: $arch
    url: $base/profile-explorer_${os}_${arch}.$ext
    bin: $bin
YAML
  done
  cat <<YAML
  # Local development: go build -o bin/profile-explorer . && gcx ext install .
  - os: "*"
    arch: "*"
    path: bin/profile-explorer
YAML
} >"$manifest"

echo "gcx-extension.yaml now points at v$version"
