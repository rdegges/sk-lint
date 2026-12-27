#!/usr/bin/env bash
# Tests install.sh and run.sh without a network or a published release.
#
# Usage: action/test.sh <dist>
#   <dist> holds GoReleaser archives and checksums.txt, for example from
#   `goreleaser release --snapshot --clean`.

# Some tests pass shell syntax as literal text.
# shellcheck disable=SC2016
set -euo pipefail

dist="$(cd "$1" && pwd)"
here="$(cd "$(dirname "$0")" && pwd)"

# The runner sets these. The fallbacks are for running the tests by hand.
if [ -z "${RUNNER_OS:-}" ]; then
  case "$(uname -s)" in
    Linux) export RUNNER_OS=Linux ;;
    Darwin) export RUNNER_OS=macOS ;;
    *) export RUNNER_OS=Windows ;;
  esac
  case "$(uname -m)" in
    arm64 | aarch64) export RUNNER_ARCH=ARM64 ;;
    *) export RUNNER_ARCH=X64 ;;
  esac
fi

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
cd "$work"

failures=0
status=0
out=""

# Runs a command and keeps its exit code and combined output.
capture() {
  status=0
  out="$("$@" 2>&1)" || status=$?
}

check() { # <name> <expected exit code> <expected text in the output>
  if [ "$status" -eq "$2" ] && [[ "$out" == *"$3"* ]]; then
    echo "ok   $1"
  else
    echo "FAIL $1: want exit $2 and \"$3\", got exit $status and:"
    printf '%s\n' "$out" | sed 's/^/     /'
    failures=$((failures + 1))
  fi
}

# --- install.sh ---

version="$(sed -n 's/^.*sk-lint_\(.*\)_linux_amd64\.tar\.gz$/\1/p' "$dist/checksums.txt")"
tag="v$version"
release="$dist"
export BASH_ENV="$here/fake-curl.sh"

install() { # <version input>
  : >"$work/output"
  mkdir -p "$work/runner temp"
  capture env INPUT_VERSION="$1" FAKE_RELEASE_DIR="$release" FAKE_RELEASE_TAG="$tag" \
    RUNNER_TEMP="$work/runner temp" GITHUB_OUTPUT="$work/output" bash "$here/install.sh"
}

install "$tag"
check "install an explicit tag" 0 "sk-lint $version"
capture "$(sed -n 's/^binary=//p' "$work/output")" --version
check "the binary output points at the binary" 0 "sk-lint $version"

install latest
check "install latest" 0 "sk-lint $version"

install v99.0.0
check "missing release" 1 "Check that the release exists"

for bad in "" main 1.2.3 "v1.2.3/../../x" 'v1.2.3$(id)'; do
  install "$bad"
  check "reject version \"$bad\"" 1 "version must be latest, local, or a tag"
done

release="$work/tampered"
mkdir "$release"
cp "$dist"/sk-lint_*.tar.gz "$dist"/sk-lint_*.zip "$release"
sed 's/^[0-9a-f]\{64\}/0000000000000000000000000000000000000000000000000000000000000000/' \
  "$dist/checksums.txt" >"$release/checksums.txt"
install "$tag"
check "checksum mismatch" 1 "does not match its checksum"
if [ -s "$work/output" ]; then
  echo "FAIL a rejected archive still set an output"
  failures=$((failures + 1))
fi

echo "" >"$release/checksums.txt"
install "$tag"
check "archive not in checksums.txt" 1 "has no SHA-256 for"

tag=""
install latest
check "no published release" 1 "no published release yet"

unset BASH_ENV

# --- run.sh ---

# Prints its arguments and exits with STUB_EXIT.
cat >"$work/stub" <<'STUB'
#!/usr/bin/env bash
printf '[%s]' "$@"
echo "on stderr" >&2
exit "${STUB_EXIT:-0}"
STUB
chmod +x "$work/stub"

run() { # [NAME=value ...]
  capture env SK_LINT_BIN="$work/stub" INPUT_MODE=lint INPUT_PATH=. INPUT_FORMAT= \
    INPUT_OUTPUT_FILE= INPUT_HARNESS= INPUT_REQUIRE= INPUT_LIVE=false "$@" \
    bash "$here/run.sh"
}

run
check "lint defaults" 0 "[lint][--format=github][.]"
run INPUT_FORMAT=sarif INPUT_PATH='my skills/$(id);`id`'
check "a path is one literal argument" 0 '[lint][--format=sarif][my skills/$(id);`id`]'
run INPUT_PATH=--help
check "a path cannot be a flag" 0 "[./--help]"
run STUB_EXIT=1
check "exit code without an output file" 1 "[lint]"

run STUB_EXIT=1 INPUT_FORMAT=json INPUT_OUTPUT_FILE="reports/new/out.json"
check "exit code with an output file" 1 "[lint][--format=json]"
capture cat reports/new/out.json
check "the output file holds the report" 0 "[lint][--format=json][.]"
if [[ "$out" == *"on stderr"* ]]; then
  echo "FAIL stderr is mixed into the JSON report"
  failures=$((failures + 1))
fi
run INPUT_FORMAT=text INPUT_OUTPUT_FILE=out.txt
capture cat out.txt
check "a text report includes stderr" 0 "on stderr"

run INPUT_MODE=verify INPUT_HARNESS=claude,codex
check "verify" 0 "[verify][--harness=claude,codex][.]"
run INPUT_MODE=verify INPUT_HARNESS=all INPUT_REQUIRE=claude INPUT_LIVE=true
check "verify with require and live" 0 "[verify][--harness=all][--require=claude][--live][.]"

run INPUT_MODE=fix
check "reject an unknown mode" 2 "mode must be lint or verify"
run INPUT_LIVE=yes
check "reject an unknown live value" 2 "live must be true or false"
run INPUT_REQUIRE=claude
check "reject verify inputs in lint mode" 2 "need mode: verify"
run INPUT_MODE=verify
check "reject verify without a harness" 2 "needs a harness"
run INPUT_MODE=verify INPUT_HARNESS=all INPUT_FORMAT=sarif
check "reject a verify format" 2 "only supports format: text"

if [ "$failures" -gt 0 ]; then
  echo "$failures failed"
  exit 1
fi
echo "All action tests passed"
