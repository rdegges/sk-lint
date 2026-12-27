#!/usr/bin/env bash
# Checks the inputs of action.yml, then runs sk-lint and exits with its code.
# With --check it stops after the checks, so bad input fails before a download.
#
# Reads the INPUT_* variables that action.yml sets. SK_LINT_BIN is the binary.
set -euo pipefail

fail() {
  printf '::error title=sk-lint::%s\n' "$1"
  exit 2
}

case "$INPUT_MODE" in
  lint | verify) ;;
  *) fail "mode must be lint or verify" ;;
esac
case "$INPUT_FORMAT" in
  text | json | github | sarif) ;;
  *) fail "format must be text, json, github, or sarif" ;;
esac
case "$INPUT_LIVE" in
  true | false) ;;
  *) fail "live must be true or false" ;;
esac
[ -n "$INPUT_PATH" ] || fail "path is empty"

# sk-lint reads an argument that starts with a hyphen as a flag.
path="$INPUT_PATH"
case "$path" in
  -*) path="./$path" ;;
esac

if [ "$INPUT_MODE" = "lint" ]; then
  if [ -n "$INPUT_HARNESS$INPUT_REQUIRE" ] || [ "$INPUT_LIVE" = "true" ]; then
    fail "harness, require, and live need mode: verify"
  fi
  if [ -n "$INPUT_OUTPUT_FILE" ]; then
    case "$INPUT_FORMAT" in
      json | sarif) ;;
      *) fail "output-file needs format json or sarif" ;;
    esac
  fi
  args=(lint "--format=$INPUT_FORMAT" "$path")
else
  [ -n "$INPUT_HARNESS" ] || fail "mode: verify needs harness"
  [ -z "$INPUT_OUTPUT_FILE" ] || fail "output-file needs mode: lint"
  args=(verify "--harness=$INPUT_HARNESS")
  [ -z "$INPUT_REQUIRE" ] || args+=("--require=$INPUT_REQUIRE")
  [ "$INPUT_LIVE" = "false" ] || args+=(--live)
  args+=("$path")
fi

[ "${1:-}" != "--check" ] || exit 0

version="$("$SK_LINT_BIN" --version | awk 'NR == 1 { print $2 }')"
printf 'version=%s\n' "$version" >>"$GITHUB_OUTPUT"
printf 'sk-lint %s\n' "$version"

code=0
if [ -n "$INPUT_OUTPUT_FILE" ]; then
  "$SK_LINT_BIN" "${args[@]}" >"$INPUT_OUTPUT_FILE" || code=$?
  printf 'sk-lint exited %s. The report is in %s\n' "$code" "$INPUT_OUTPUT_FILE"
else
  "$SK_LINT_BIN" "${args[@]}" || code=$?
fi
printf 'exit-code=%s\n' "$code" >>"$GITHUB_OUTPUT"
exit "$code"
