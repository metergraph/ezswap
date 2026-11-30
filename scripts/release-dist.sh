#!/usr/bin/env bash
# Rebuilds the directory scripts/npm-packages.mjs reads from the archives of a
# release already on GitHub, so the npm packages can be published after the
# release without building the binaries a second time.
#
#   scripts/release-dist.sh <tag> <out-dir>
#
# Needs the gh CLI, signed in or with GH_TOKEN set. Every archive is checked
# against the release's checksums.txt before it is unpacked.
set -euo pipefail

tag="${1:?usage: release-dist.sh <tag> <out-dir>}"
out="${2:?usage: release-dist.sh <tag> <out-dir>}"
repo="${GH_REPO:-metergraph/ezswap}"

if ! [[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]]; then
  echo "not a release tag: $tag" >&2
  exit 2
fi
version="${tag#v}"

archives="$(mktemp -d)"
trap 'rm -rf "$archives"' EXIT
gh release download "$tag" --repo "$repo" --dir "$archives"

(
  cd "$archives"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum --check --strict checksums.txt
  else
    shasum -a 256 --check --strict checksums.txt
  fi
)

for target in darwin_amd64 darwin_arm64 linux_amd64 linux_arm64 windows_amd64 windows_arm64; do
  name="ezswap_${version}_${target}"
  # Each archive must be one checksums.txt vouches for.
  case "$target" in
    windows_*) archive="$name.zip" ;;
    *) archive="$name.tar.gz" ;;
  esac
  if ! grep -q "  $archive\$" "$archives/checksums.txt"; then
    echo "checksums.txt does not list $archive" >&2
    exit 1
  fi
  dir="$out/ezswap_$target"
  mkdir -p "$dir"
  case "$archive" in
    *.zip) unzip -q -o "$archives/$archive" ezswap.exe -d "$dir" ;;
    *) tar -xzf "$archives/$archive" -C "$dir" ezswap ;;
  esac
done
