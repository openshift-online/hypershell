#!/usr/bin/env bash
# Install the hosted-dispatch tools on a GitHub Actions runner, with checksum
# verification (SDLC-HOST). Usage: hosted-install.sh fullsend|openshell|hsctl...
#   fullsend   FULLSEND_VERSION (e.g. v0.55.0) from fullsend-ai/fullsend releases
#   openshell  OPENSHELL_VERSION via scripts/install-openshell.sh
#   hsctl      latest GITHUB_REPOSITORY release asset (needs GH_TOKEN)
set -euo pipefail

bin="${HOME}/.local/bin"
mkdir -p "${bin}"
os="$(uname -s | tr '[:upper:]' '[:lower:]')"
arch="$(uname -m)"
case "${arch}" in x86_64) arch=amd64 ;; aarch64 | arm64) arch=arm64 ;; esac
work="$(mktemp -d)"
trap 'rm -rf "${work}"' EXIT

install_fullsend() {
  : "${FULLSEND_VERSION:?FULLSEND_VERSION must be set}"
  local ver="${FULLSEND_VERSION#v}" asset base
  asset="fullsend_${ver}_${os}_${arch}.tar.gz"
  base="https://github.com/fullsend-ai/fullsend/releases/download/${FULLSEND_VERSION}"
  curl -fsSL "${base}/${asset}" -o "${work}/${asset}"
  curl -fsSL "${base}/checksums.txt" -o "${work}/checksums.txt"
  (cd "${work}" && grep " ${asset}\$" checksums.txt | sha256sum -c -)
  tar -xzf "${work}/${asset}" -C "${work}" fullsend
  install -m 0755 "${work}/fullsend" "${bin}/fullsend"
  "${bin}/fullsend" --version
}

install_openshell() {
  : "${OPENSHELL_VERSION:?OPENSHELL_VERSION must be set}"
  sh scripts/install-openshell.sh
  "${bin}/openshell" --version
}

install_hsctl() {
  : "${GITHUB_REPOSITORY:?GITHUB_REPOSITORY must be set}"
  local asset="hsctl-${os}-${arch}"
  gh release download --repo "${GITHUB_REPOSITORY}" --pattern "${asset}" --pattern SHA256SUMS --dir "${work}"
  (cd "${work}" && grep " ${asset}\$" SHA256SUMS | sha256sum -c -)
  install -m 0755 "${work}/${asset}" "${bin}/hsctl"
  "${bin}/hsctl" version 2>/dev/null || true
}

for tool in "$@"; do
  case "${tool}" in
    fullsend) install_fullsend ;;
    openshell) install_openshell ;;
    hsctl) install_hsctl ;;
    *) echo "unknown tool: ${tool}" >&2; exit 2 ;;
  esac
done
if [ -n "${GITHUB_PATH:-}" ]; then echo "${bin}" >> "${GITHUB_PATH}"; fi
