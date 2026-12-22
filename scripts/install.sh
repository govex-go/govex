#!/bin/sh
set -eu

REPO="newoxanamerym/GoVex"
RELEASE_BASE_URL="${GOVEX_RELEASE_BASE_URL:-https://github.com/${REPO}/releases}"
VERSION="${GOVEX_VERSION:-}"
INSTALL_DIR="${GOVEX_INSTALL_DIR:-}"

fail() {
  printf 'Error: %s\n' "$1" >&2
  exit 1
}

download() {
  url="$1"
  dest="$2"
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL "$url" -o "$dest"
  elif command -v wget >/dev/null 2>&1; then
    wget -qO "$dest" "$url"
  else
    fail "curl or wget is required to download govex"
  fi
}

sha256_file() {
  file="$1"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$file" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$file" | awk '{print $1}'
  else
    fail "sha256sum or shasum is required to verify checksums"
  fi
}

os="$(uname -s)"
case "$os" in
  Linux)  os="linux" ;;
  Darwin) os="darwin" ;;
  *)      fail "unsupported operating system: $os" ;;
esac

arch="$(uname -m)"
case "$arch" in
  x86_64|amd64)  arch="amd64" ;;
  arm64|aarch64) arch="arm64" ;;
  *)             fail "unsupported architecture: $arch" ;;
esac

if [ -z "$INSTALL_DIR" ]; then
  if [ -d "/usr/local/bin" ] && [ -w "/usr/local/bin" ]; then
    INSTALL_DIR="/usr/local/bin"
  else
    INSTALL_DIR="${HOME}/.local/bin"
  fi
fi

asset="govex-${os}-${arch}"
base_url="${RELEASE_BASE_URL%/}"
if [ -z "$VERSION" ] || [ "$VERSION" = "latest" ]; then
  download_base="${base_url}/latest/download"
else
  case "$VERSION" in
    v*) tag="$VERSION" ;;
    *)  tag="v${VERSION}" ;;
  esac
  download_base="${base_url}/download/${tag}"
fi

tmp_dir="$(mktemp -d)"
cleanup() {
  rm -rf "$tmp_dir"
}
trap cleanup EXIT INT TERM

bin_path="${tmp_dir}/${asset}"
checksums_path="${tmp_dir}/checksums.txt"

printf 'Downloading %s...\n' "$asset"
download "${download_base}/${asset}" "$bin_path" || fail "failed to download ${download_base}/${asset}"
download "${download_base}/checksums.txt" "$checksums_path" || fail "failed to download ${download_base}/checksums.txt"

expected="$(awk -v target="$asset" '
  {
    gsub(/\r$/, "", $2)
    if ($2 == target || $2 == "*" target) {
      print tolower($1)
      exit
    }
  }
' "$checksums_path")"

if [ -z "$expected" ]; then
  fail "checksum entry for ${asset} not found in checksums.txt"
fi

actual="$(sha256_file "$bin_path" | tr '[:upper:]' '[:lower:]')"
if [ "$actual" != "$expected" ]; then
  fail "checksum mismatch for ${asset} (expected ${expected}, got ${actual})"
fi

mkdir -p "$INSTALL_DIR"
install_path="${INSTALL_DIR}/govex"
chmod +x "$bin_path"
mv "$bin_path" "$install_path"

printf 'Installed govex to %s\n' "$install_path"

case ":${PATH:-}:" in
  *":${INSTALL_DIR}:"*) ;;
  *)
    printf '\n%s is not in your PATH. Add it to your shell profile:\n' "$INSTALL_DIR"
    printf '  export PATH="%s:$PATH"\n' "$INSTALL_DIR"
    ;;
esac

"$install_path" -v
