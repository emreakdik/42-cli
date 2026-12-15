#!/bin/sh
set -eu

REPO="emreakdik/42-cli"
BINARY="intra"
INSTALL_DIR="${INSTALL_DIR:-$HOME/.local/bin}"
VERSION="${VERSION:-latest}"

log() {
  printf '%s\n' "$*"
}

err() {
  printf 'error: %s\n' "$*" >&2
  exit 1
}

need_cmd() {
  command -v "$1" >/dev/null 2>&1 || err "required command not found: $1"
}

detect_os() {
  os="$(uname -s | tr '[:upper:]' '[:lower:]')"
  case "$os" in
    linux) printf 'linux' ;;
    darwin) printf 'darwin' ;;
    *) err "unsupported OS: $os (supported: linux, darwin)" ;;
  esac
}

detect_arch() {
  arch="$(uname -m)"
  case "$arch" in
    x86_64|amd64) printf 'amd64' ;;
    aarch64|arm64) printf 'arm64' ;;
    *) err "unsupported architecture: $arch (supported: amd64, arm64)" ;;
  esac
}

verify_sha256() {
  file="$1"
  checksum_file="$2"
  expected="$(awk -v target="$(basename "$file")" '$2 == target || $2 == ("*" target) { print $1; exit }' "$checksum_file")"
  [ -n "$expected" ] || err "checksum entry not found for $(basename "$file")"

  if command -v sha256sum >/dev/null 2>&1; then
    actual="$(sha256sum "$file" | awk '{print $1}')"
  elif command -v shasum >/dev/null 2>&1; then
    actual="$(shasum -a 256 "$file" | awk '{print $1}')"
  else
    err "neither sha256sum nor shasum found to verify download"
  fi

  [ "$actual" = "$expected" ] || err "checksum mismatch: expected $expected, got $actual"
}

main() {
  need_cmd uname
  need_cmd tar
  need_cmd mktemp
  need_cmd awk

  if command -v curl >/dev/null 2>&1; then
    dl() { curl -fsSL "$1" -o "$2"; }
  elif command -v wget >/dev/null 2>&1; then
    dl() { wget -qO "$2" "$1"; }
  else
    err "curl or wget is required"
  fi

  os="$(detect_os)"
  arch="$(detect_arch)"

  if [ "$VERSION" = "latest" ]; then
    base_url="https://github.com/${REPO}/releases/latest/download"
  else
    case "$VERSION" in
      v*) tag="$VERSION" ;;
      *) tag="v$VERSION" ;;
    esac
    base_url="https://github.com/${REPO}/releases/download/${tag}"
  fi

  archive="42-cli_${os}_${arch}.tar.gz"
  tmpdir="$(mktemp -d)"
  trap 'rm -rf "$tmpdir"' EXIT INT TERM

  log "Downloading ${archive} (${os}/${arch})..."
  if ! dl "${base_url}/${archive}" "${tmpdir}/${archive}"; then
    err "failed to download ${base_url}/${archive} (version: ${VERSION})"
  fi
  if ! dl "${base_url}/checksums.txt" "${tmpdir}/checksums.txt"; then
    err "failed to download ${base_url}/checksums.txt (version: ${VERSION})"
  fi

  log "Verifying SHA256 checksum..."
  verify_sha256 "${tmpdir}/${archive}" "${tmpdir}/checksums.txt"

  tar -xzf "${tmpdir}/${archive}" -C "$tmpdir"
  [ -f "${tmpdir}/${BINARY}" ] || err "binary '${BINARY}' not found inside archive"

  mkdir -p "$INSTALL_DIR"
  if command -v install >/dev/null 2>&1; then
    install -m 755 "${tmpdir}/${BINARY}" "${INSTALL_DIR}/${BINARY}"
  else
    cp "${tmpdir}/${BINARY}" "${INSTALL_DIR}/${BINARY}"
    chmod 755 "${tmpdir}/${BINARY}"
  fi

  log "Installed ${BINARY} to ${INSTALL_DIR}/${BINARY}"

  case ":${PATH:-}:" in
    *":${INSTALL_DIR}:"*)
      log "Run '${BINARY} --help' to get started."
      ;;
    *)
      log ""
      log "Note: ${INSTALL_DIR} is not in your PATH."
      log "Add this line to your ~/.zshrc or ~/.bashrc:"
      log "  export PATH=\"${INSTALL_DIR}:\$PATH\""
      ;;
  esac
}

main "$@"
