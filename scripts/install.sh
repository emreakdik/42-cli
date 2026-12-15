#!/bin/sh
set -eu

REPO="emreakdik/42-cli"
BINARY="intra"
INSTALL_DIR="${INSTALL_DIR:-$HOME/.local/bin}"
VERSION="${VERSION:-latest}"

setup_colors() {
  if [ -t 1 ] && [ -z "${NO_COLOR:-}" ]; then
    C_RESET="$(printf '\033[0m')"
    C_BOLD="$(printf '\033[1m')"
    C_DIM="$(printf '\033[2m')"
    C_TEAL="$(printf '\033[36m')"
    C_GREEN="$(printf '\033[32m')"
    C_YELLOW="$(printf '\033[33m')"
    C_RED="$(printf '\033[31m')"
  else
    C_RESET=""
    C_BOLD=""
    C_DIM=""
    C_TEAL=""
    C_GREEN=""
    C_YELLOW=""
    C_RED=""
  fi
}

log() {
  printf '%s\n' "$*"
}

step() {
  printf '  %s→%s %s\n' "${C_TEAL}" "${C_RESET}" "$*"
}

ok() {
  printf '  %s✓%s %s\n' "${C_GREEN}${C_BOLD}" "${C_RESET}" "$*"
}

err() {
  printf '  %s✗ error:%s %s\n' "${C_RED}${C_BOLD}" "${C_RESET}" "$*" >&2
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

detect_rc_file() {
  case "${SHELL:-}" in
    *bash*) printf '~/.bashrc' ;;
    *zsh*) printf '~/.zshrc' ;;
    *) printf '~/.zshrc' ;;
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

print_path_callout() {
  rc_file="$(detect_rc_file)"
  if [ "$INSTALL_DIR" = "$HOME/.local/bin" ]; then
    path_expr='$HOME/.local/bin'
  else
    path_expr="$INSTALL_DIR"
  fi
  export_cmd="export PATH=\"${path_expr}:\$PATH\""

  log ""
  printf '  %s╭───────────────────────────────────────────────────────────────%s\n' "${C_YELLOW}" "${C_RESET}"
  printf '  %s│%s %s! ACTION REQUIRED:%s %s is not in your PATH\n' "${C_YELLOW}" "${C_RESET}" "${C_YELLOW}${C_BOLD}" "${C_RESET}" "${INSTALL_DIR}"
  printf '  %s│%s\n' "${C_YELLOW}" "${C_RESET}"
  printf '  %s│%s %sRun these commands to enable '\''intra'\'' in your terminal:%s\n' "${C_YELLOW}" "${C_RESET}" "${C_DIM}" "${C_RESET}"
  printf '  %s│%s   %s%s%s\n' "${C_YELLOW}" "${C_RESET}" "${C_TEAL}${C_BOLD}" "echo '${export_cmd}' >> ${rc_file}" "${C_RESET}"
  printf '  %s│%s   %s%s%s\n' "${C_YELLOW}" "${C_RESET}" "${C_TEAL}${C_BOLD}" "source ${rc_file}" "${C_RESET}"
  printf '  %s│%s\n' "${C_YELLOW}" "${C_RESET}"
  printf '  %s│%s %sThen run:%s %sintra%s\n' "${C_YELLOW}" "${C_RESET}" "${C_DIM}" "${C_RESET}" "${C_GREEN}${C_BOLD}" "${C_RESET}"
  printf '  %s╰───────────────────────────────────────────────────────────────%s\n' "${C_YELLOW}" "${C_RESET}"
  log ""
}

main() {
  setup_colors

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

  log ""
  printf '  %s42-cli (intra) installer%s\n' "${C_TEAL}${C_BOLD}" "${C_RESET}"
  step "Downloading ${archive} (${os}/${arch})..."
  if ! dl "${base_url}/${archive}" "${tmpdir}/${archive}"; then
    err "failed to download ${base_url}/${archive} (version: ${VERSION})"
  fi
  if ! dl "${base_url}/checksums.txt" "${tmpdir}/checksums.txt"; then
    err "failed to download ${base_url}/checksums.txt (version: ${VERSION})"
  fi

  verify_sha256 "${tmpdir}/${archive}" "${tmpdir}/checksums.txt"
  ok "SHA256 checksum verified"

  tar -xzf "${tmpdir}/${archive}" -C "$tmpdir"
  [ -f "${tmpdir}/${BINARY}" ] || err "binary '${BINARY}' not found inside archive"

  mkdir -p "$INSTALL_DIR"
  if command -v install >/dev/null 2>&1; then
    install -m 755 "${tmpdir}/${BINARY}" "${INSTALL_DIR}/${BINARY}"
  else
    cp "${tmpdir}/${BINARY}" "${INSTALL_DIR}/${BINARY}"
    chmod 755 "${INSTALL_DIR}/${BINARY}"
  fi

  ok "Installed ${BINARY} to ${C_BOLD}${INSTALL_DIR}/${BINARY}${C_RESET}"

  case ":${PATH:-}:" in
    *":${INSTALL_DIR}:"*)
      ok "${C_GREEN}Ready! Run '${C_BOLD}${BINARY}${C_RESET}${C_GREEN}' to get started.${C_RESET}"
      log ""
      ;;
    *)
      print_path_callout
      ;;
  esac
}

main "$@"
