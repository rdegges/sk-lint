#!/usr/bin/env bash
# Turns the action inputs into an sk-lint command line and runs it. Exits with
# sk-lint's own exit code. Called by action.yml.
set -euo pipefail

usage_error() {
  echo "::error title=sk-lint::$1"
  exit 2
}

# A path that starts with a dash would be read as a flag.
plain_path() {
  case "$1" in
    -*) printf './%s' "$1" ;;
    *) printf '%s' "$1" ;;
  esac
}

path="$(plain_path "$INPUT_PATH")"
output_file="$(plain_path "$INPUT_OUTPUT_FILE")"

case "$INPUT_LIVE" in
  true | false) ;;
  *) usage_error "live must be true or false." ;;
esac

case "$INPUT_MODE" in
  lint)
    if [ -n "$INPUT_HARNESS" ] || [ -n "$INPUT_REQUIRE" ] || [ "$INPUT_LIVE" = true ]; then
      usage_error "harness, require, and live need mode: verify."
    fi
    format="${INPUT_FORMAT:-github}"
    args=(lint "--format=$format" "$path")
    ;;
  verify)
    [ -n "$INPUT_HARNESS" ] || usage_error "mode: verify needs a harness."
    format="${INPUT_FORMAT:-text}"
    [ "$format" = text ] || usage_error "mode: verify only supports format: text."
    args=(verify "--harness=$INPUT_HARNESS")
    if [ -n "$INPUT_REQUIRE" ]; then
      args+=("--require=$INPUT_REQUIRE")
    fi
    if [ "$INPUT_LIVE" = true ]; then
      args+=(--live)
    fi
    args+=("$path")
    ;;
  *) usage_error "mode must be lint or verify." ;;
esac

if [ -z "$output_file" ]; then
  exec "$SK_LINT_BIN" "${args[@]}"
fi

mkdir -p "$(dirname "$output_file")"
set +e
if [ "$format" = text ]; then
  # Text findings go to stderr when the run fails.
  "$SK_LINT_BIN" "${args[@]}" 2>&1 | tee "$output_file"
else
  "$SK_LINT_BIN" "${args[@]}" | tee "$output_file"
fi
status=("${PIPESTATUS[@]}")
set -e
if [ "${status[1]}" -ne 0 ]; then
  echo "::error title=sk-lint::Cannot write the output file."
  # Keep sk-lint's own failure code when there is one.
  [ "${status[0]}" -ne 0 ] || exit 1
fi
exit "${status[0]}"
