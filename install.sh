#!/bin/sh
# Verified bootstrap installer for jvm (macOS & Linux).
# Downloads the release binary over HTTPS TLS 1.2+, verifies SHA-256 against SHA256SUMS,
# installs to ~/.jvm/bin/jvm, and automatically runs `jvm init --apply`.
set -eu

REPO="${JVM_REPO:-h-t-a/JVM}"
VERSION="${JVM_VERSION:-latest}"
JVM_HOME="${JVM_HOME:-$HOME/.jvm}"
RELEASE_BASE="${JVM_RELEASE_MIRROR:-https://github.com/$REPO/releases}"

die() {
  printf 'error: %s\n' "$*" >&2
  exit 1
}

detect_os() {
  case "$(uname -s)" in
    Darwin) printf 'darwin' ;;
    Linux)  printf 'linux' ;;
    *)      die "unsupported OS: $(uname -s)" ;;
  esac
}

detect_arch() {
  case "$(uname -m)" in
    arm64|aarch64) printf 'arm64' ;;
    x86_64|amd64)  printf 'amd64' ;;
    *)             die "unsupported architecture: $(uname -m)" ;;
  esac
}

sha256_file() {
  if command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  elif command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  else
    die "neither shasum nor sha256sum is available; refusing unverified install"
  fi
}

case "$RELEASE_BASE" in
  https://*) ;;
  *) die "JVM_RELEASE_MIRROR must use https:// (got: $RELEASE_BASE)" ;;
esac

OS="$(detect_os)"
ARCH="$(detect_arch)"

if [ "$VERSION" = "latest" ]; then
  API_URL="https://api.github.com/repos/$REPO/releases/latest"
  VERSION="$(curl --proto '=https' --tlsv1.2 -fsSL "$API_URL" | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"
  [ -n "$VERSION" ] || die "failed to resolve latest jvm release tag from $API_URL"
fi

VER_NUM="${VERSION#v}"
ARCHIVE="jvm_${VER_NUM}_${OS}_${ARCH}.tar.gz"
DOWNLOAD_BASE="${RELEASE_BASE%/}/download/${VERSION}"
ARCHIVE_URL="${DOWNLOAD_BASE}/${ARCHIVE}"
SUMS_URL="${DOWNLOAD_BASE}/SHA256SUMS"

TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/jvm-install.XXXXXX")"
cleanup() {
  if [ -n "${TMP_DIR:-}" ] && [ -d "$TMP_DIR" ]; then
    rm -rf "$TMP_DIR"
  fi
}
trap cleanup EXIT HUP INT TERM

printf 'Downloading %s (%s/%s)...\n' "$VERSION" "$OS" "$ARCH"
curl --proto '=https' --tlsv1.2 -fsSL "$ARCHIVE_URL" -o "$TMP_DIR/$ARCHIVE"
curl --proto '=https' --tlsv1.2 -fsSL "$SUMS_URL" -o "$TMP_DIR/SHA256SUMS"

EXPECTED_SHA="$(awk -v file="$ARCHIVE" '$2 == file || $2 == "*"file {print $1; exit}' "$TMP_DIR/SHA256SUMS")"
[ -n "$EXPECTED_SHA" ] || die "could not find SHA-256 entry for $ARCHIVE in SHA256SUMS"

ACTUAL_SHA="$(sha256_file "$TMP_DIR/$ARCHIVE")"
if [ "$ACTUAL_SHA" != "$EXPECTED_SHA" ]; then
  die "SHA-256 mismatch for $ARCHIVE (expected $EXPECTED_SHA, got $ACTUAL_SHA)"
fi
printf 'SHA-256 verified (%s)\n' "$ACTUAL_SHA"

tar -xzf "$TMP_DIR/$ARCHIVE" -C "$TMP_DIR"
[ -f "$TMP_DIR/jvm" ] || die "archive did not contain jvm binary"

mkdir -p "$JVM_HOME/bin"
install -m 0755 "$TMP_DIR/jvm" "$JVM_HOME/bin/jvm"

printf 'Installed jvm to %s/bin/jvm\n' "$JVM_HOME"
"$JVM_HOME/bin/jvm" init --apply

printf '\nDone! Open a new terminal (or run '\''source ~/.zshrc'\'') and run:\n'
printf '  jvm ls\n'
printf '  jvm ls-remote\n'
printf '  jvm install 21\n'
