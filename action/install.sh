#!/usr/bin/env bash
# Puts an sk-lint binary in a temporary folder and writes its path to the
# "binary" step output. Called by action.yml.
set -euo pipefail

repo_url="https://github.com/rdegges/sk-lint"

die() {
  echo "::error title=sk-lint::$1"
  exit 1
}

download() { # <url> <file>
  curl --fail --silent --show-error --location --proto '=https' \
    --retry 3 --connect-timeout 20 --output "$2" "$1"
}

latest_tag() {
  # /releases/latest redirects to /releases/tag/<tag>. Unlike the API, it has
  # no small rate limit and needs no token.
  local url
  url="$(curl --fail --silent --show-error --location --head --proto '=https' \
    --retry 3 --connect-timeout 20 --output /dev/null \
    --write-out '%{url_effective}' "$repo_url/releases/latest")" ||
    die "Cannot look up the latest sk-lint release."
  case "$url" in
    */releases/tag/*) printf '%s\n' "${url##*/}" ;;
    *) die "sk-lint has no published release yet. Set version: local to build from source." ;;
  esac
}

sha256() { # <file>
  # Reading stdin keeps the file name out of the output.
  if command -v sha256sum >/dev/null; then
    sha256sum <"$1" | cut -d ' ' -f 1
  else
    shasum -a 256 <"$1" | cut -d ' ' -f 1
  fi
}

install_local() {
  command -v go >/dev/null || die "version: local needs Go on PATH."
  # -buildvcs=false: the checkout may belong to another user in a container
  # job, and then Go cannot read its Git metadata.
  (cd "$GITHUB_ACTION_PATH" && CGO_ENABLED=0 go build -trimpath -buildvcs=false -o "$dir/$binary" .) ||
    die "Cannot build sk-lint from source."
}

install_release() { # <tag>
  local tag="$1" platform archive expected actual
  case "$RUNNER_OS/$RUNNER_ARCH" in
    Linux/X64) platform=linux_amd64 ;;
    Linux/ARM64) platform=linux_arm64 ;;
    macOS/X64) platform=darwin_amd64 ;;
    macOS/ARM64) platform=darwin_arm64 ;;
    Windows/X64) platform=windows_amd64 ;;
    *) die "sk-lint has no release for $RUNNER_OS/$RUNNER_ARCH. Set version: local to build from source." ;;
  esac
  archive="sk-lint_${tag#v}_${platform}.tar.gz"
  if [ "$RUNNER_OS" = Windows ]; then
    archive="${archive%.tar.gz}.zip"
  fi

  download "$repo_url/releases/download/$tag/checksums.txt" checksums.txt ||
    die "Cannot download checksums.txt for sk-lint $tag. Check that the release exists."
  download "$repo_url/releases/download/$tag/$archive" "$archive" ||
    die "Cannot download $archive for sk-lint $tag."

  expected="$(awk -v name="$archive" '$2 == name { print $1 }' checksums.txt)"
  [[ "$expected" =~ ^[0-9a-f]{64}$ ]] || die "checksums.txt has no SHA-256 for $archive."
  actual="$(sha256 "$archive")"
  [ "$actual" = "$expected" ] ||
    die "$archive does not match its checksum. Expected $expected, got $actual."

  # Archives are always named relative to the current folder, because GNU tar
  # reads the C: in C:\path\file as a remote host. GNU tar is also the tar in
  # Git Bash. It cannot read zip files, but the tar.exe in Windows can.
  if [ "$RUNNER_OS" = Windows ]; then
    "$SYSTEMROOT/System32/tar.exe" -xf "$archive" "$binary" || die "Cannot extract $archive."
  else
    tar -xzf "$archive" "$binary" || die "Cannot extract $archive."
  fi
  rm -f "$archive" checksums.txt
}

binary=sk-lint
if [ "$RUNNER_OS" = Windows ]; then
  binary=sk-lint.exe
fi

# Validate before using the value in a URL.
tag_pattern='^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$'
if [ "$INPUT_VERSION" != latest ] && [ "$INPUT_VERSION" != local ] &&
  ! [[ "$INPUT_VERSION" =~ $tag_pattern ]]; then
  die "version must be latest, local, or a tag such as v0.1.0."
fi

cd "$RUNNER_TEMP"
cd "$(mktemp -d sk-lint.XXXXXX)"
dir="$PWD"

case "$INPUT_VERSION" in
  local) install_local ;;
  latest)
    tag="$(latest_tag)" || {
      # die ran in a subshell, so its message is in $tag.
      echo "$tag"
      exit 1
    }
    [[ "$tag" =~ $tag_pattern ]] || die "The latest sk-lint release has an unexpected tag."
    install_release "$tag"
    ;;
  *) install_release "$INPUT_VERSION" ;;
esac

"$dir/$binary" --version
echo "binary=$dir/$binary" >>"$GITHUB_OUTPUT"
