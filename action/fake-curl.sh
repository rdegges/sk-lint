# shellcheck shell=bash
# Test double for the downloads in install.sh. Load it through BASH_ENV. It
# serves the release in FAKE_RELEASE_DIR as FAKE_RELEASE_TAG, so CI can test
# the real download path before a release exists.
curl() {
  local out="" url="" base="https://github.com/rdegges/sk-lint/releases"
  while [ "$#" -gt 0 ]; do
    case "$1" in
      --output) out="$2"; shift ;;
      --proto | --retry | --connect-timeout | --write-out) shift ;;
      --*) ;;
      *) url="$1" ;;
    esac
    shift
  done
  case "$url" in
    "$base/latest")
      if [ -n "$FAKE_RELEASE_TAG" ]; then
        printf '%s' "$base/tag/$FAKE_RELEASE_TAG"
      else
        printf '%s' "$base"
      fi
      ;;
    "$base/download/$FAKE_RELEASE_TAG/"*) cp "$FAKE_RELEASE_DIR/${url##*/}" "$out" ;;
    *)
      echo "fake curl: no such URL: $url" >&2
      return 22
      ;;
  esac
}
