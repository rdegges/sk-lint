#!/usr/bin/env bash
# Installs sk-lint for action.yml and writes its path to the "bin" step output.
#
# Reads INPUT_VERSION, plus GITHUB_ACTION_PATH, RUNNER_OS, RUNNER_ARCH, RUNNER_TEMP,
# and GITHUB_OUTPUT, which GitHub Actions sets.
set -euo pipefail

releases="https://github.com/rdegges/sk-lint/releases"

fail() {
  printf '::error title=sk-lint::%s\n' "$1"
  exit 1
}

fetch() {
  curl --proto '=https' --tlsv1.2 -fsSL --retry 3 "$@"
}

sha256() {
  if command -v sha256sum >/dev/null; then
    sha256sum <"$1" | cut -d ' ' -f 1
  else
    shasum -a 256 <"$1" | cut -d ' ' -f 1
  fi
}

version="${INPUT_VERSION:-latest}"
temp="$RUNNER_TEMP"
exe=""
if [ "$RUNNER_OS" = "Windows" ]; then
  exe=".exe"
  # Git Bash tools read a drive letter as a host name or a relative path.
  temp="$(cygpath -u "$temp")"
fi
# A job can use the action more than once.
dir="$(mktemp -d "$temp/sk-lint.XXXXXX")"
bin="$dir/sk-lint$exe"

if [ "$version" = "local" ]; then
  command -v go >/dev/null || fail "version: local needs Go"
  (cd "$GITHUB_ACTION_PATH" && CGO_ENABLED=0 go build -trimpath -buildvcs=false -o "$bin" .)
  printf 'bin=%s\n' "$bin" >>"$GITHUB_OUTPUT"
  exit 0
fi

case "$RUNNER_OS/$RUNNER_ARCH" in
  Linux/X64) platform=linux_amd64 ext=tar.gz ;;
  Linux/ARM64) platform=linux_arm64 ext=tar.gz ;;
  macOS/X64) platform=darwin_amd64 ext=tar.gz ;;
  macOS/ARM64) platform=darwin_arm64 ext=tar.gz ;;
  Windows/X64) platform=windows_amd64 ext=zip ;;
  *) fail "no sk-lint release for $RUNNER_OS/$RUNNER_ARCH. Use version: local to build from source" ;;
esac

if [ "$version" = "latest" ]; then
  # This page redirects to the newest full release. Unlike the API, it needs no
  # token and has no low rate limit.
  url="$(fetch -o /dev/null -w '%{url_effective}' "$releases/latest")" ||
    fail "cannot find the latest sk-lint release"
  case "$url" in
    */releases/tag/*) version="${url##*/}" ;;
    *) fail "sk-lint has no release yet. Use version: local to build from source" ;;
  esac
fi

version="${version#v}"
semver='^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$'
[[ "$version" =~ $semver ]] ||
  fail "version must be a release such as v0.1.0, latest, or local"

archive="sk-lint_${version}_${platform}.${ext}"
fetch -o "$dir/checksums.txt" "$releases/download/v$version/checksums.txt" ||
  fail "cannot download checksums.txt for sk-lint v$version. Does that release exist?"
fetch -o "$dir/$archive" "$releases/download/v$version/$archive" ||
  fail "cannot download $archive"

want="$(awk -v name="$archive" '$2 == name { print $1 }' "$dir/checksums.txt")"
[ -n "$want" ] || fail "checksums.txt does not list $archive"
got="$(sha256 "$dir/$archive")"
[ "$got" = "$want" ] || fail "checksum mismatch for $archive: want $want, got $got"

# Extract by relative name. GNU tar reads the C: in a Windows path as a host.
(
  cd "$dir"
  case "$ext" in
    zip) unzip -q "$archive" "sk-lint$exe" ;;
    *) tar -xzf "$archive" "sk-lint$exe" ;;
  esac
)
printf 'bin=%s\n' "$bin" >>"$GITHUB_OUTPUT"
