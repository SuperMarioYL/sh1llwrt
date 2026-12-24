#!/usr/bin/env sh
# sh1llwrt installer: drops the latest release binary into ~/.local/bin (or $GOPATH/bin via go install fallback).
# OSS-only, free, no account, no telemetry. This script is the curl|sh entry point.
set -eu

OWNER="SuperMarioYL"
REPO="sh1llwrt"
INSTALL_DIR="${HOME}/.local/bin"
GOPATH_BIN="${GOPATH:-${HOME}/go}/bin"

err() { printf "sh1llwrt: %s\n" "$*" >&2; }
note() { printf "sh1llwrt: %s\n" "$*"; }

# --- detect OS / arch (releases ship darwin/amd64 + darwin/arm64 + linux/amd64) ---
OS="$(uname -s)"
ARCH="$(uname -m)"
case "$OS" in
  Darwin) os="darwin" ;;
  Linux)  os="linux"  ;;
  *) err "unsupported OS: $OS (releases ship darwin/amd64 + darwin/arm64 + linux/amd64)"; exit 1 ;;
esac
case "$ARCH" in
  arm64|aarch64) arch="arm64" ;;
  x86_64|amd64) arch="amd64" ;;
  *) err "unsupported arch: $ARCH"; exit 1 ;;
esac

mkdir -p "$INSTALL_DIR"

# --- pick one downloader for both requests --------------------------------
# The API probe and the tarball fetch must use the same tool: probing with wget
# and then downloading with curl left wget-only hosts failing at "curl: command
# not found" after the URL had already been resolved.
if command -v curl >/dev/null 2>&1; then
  DOWNLOADER=curl
elif command -v wget >/dev/null 2>&1; then
  DOWNLOADER=wget
else
  DOWNLOADER=""
fi

# fetch <url> <outfile|-> — writes the body to outfile, or to stdout for "-".
fetch() {
  case "$DOWNLOADER" in
    curl)
      if [ "$2" = "-" ]; then curl -fsSL "$1"; else curl -fsSL "$1" -o "$2"; fi ;;
    wget)
      if [ "$2" = "-" ]; then wget -qO- "$1"; else wget -q -O "$2" "$1"; fi ;;
  esac
}

# --- try the latest GitHub release binary --------------------------------
# Release asset naming from .goreleaser.yaml: sh1llwrt_<version>_<os>_<arch>.tar.gz
api_url="https://api.github.com/repos/${OWNER}/${REPO}/releases/latest"
dl_url=""
tmpdir=""
cleanup() { if [ -n "$tmpdir" ]; then rm -rf "$tmpdir"; fi; }
trap cleanup EXIT
if [ -n "$DOWNLOADER" ]; then
  tmpdir="$(mktemp -d)"
  probe_body="${tmpdir}/release.json"
  probe_err="${tmpdir}/release.err"
  # A downloader failure (rate limit, DNS, proxy) is an upstream error, not a
  # missing release asset: keep the status separate from the asset match so a
  # failed probe never reports "no release binary" or runs go install.
  if fetch "$api_url" - >"$probe_body" 2>"$probe_err"; then
    probe_json="$(cat "$probe_body")"
    dl_url="$(printf '%s\n' "$probe_json" | grep -oE "browser_download_url.*${os}_${arch}\.tar\.gz" | head -1 | sed 's/.*browser_download_url": *"//; s/"$//')" || dl_url=""
  else
    err "failed to query the latest release at ${api_url}"
    if [ -s "$probe_err" ]; then
      probe_msg="$(cat "$probe_err")"
      err "downloader error: ${probe_msg}"
    else
      err "downloader error: ${DOWNLOADER} exited non-zero with no output"
    fi
    err "upstream/network failure — no install was attempted"
    exit 1
  fi
fi

if [ -n "$dl_url" ] && [ "$dl_url" != "null" ]; then
  note "downloading $dl_url"
  ( cd "$tmpdir" \
    && fetch "$dl_url" sh1llwrt.tar.gz \
    && tar -xzf sh1llwrt.tar.gz \
    && mv sh1llwrt "${INSTALL_DIR}/sh1llwrt" )
  chmod +x "${INSTALL_DIR}/sh1llwrt"
  note "installed ${INSTALL_DIR}/sh1llwrt"
else
  # No release binary yet (pre-release). Fall back to go install from source.
  if ! command -v go >/dev/null 2>&1; then
    err "no release binary for ${os}/${arch} and no Go toolchain to build from source."
    err "install Go 1.24+ (https://go.dev/dl/) or open an issue: https://github.com/${OWNER}/${REPO}/issues"
    exit 1
  fi
  note "no release binary yet; building from source via go install"
  GOBIN="$INSTALL_DIR" go install "github.com/${OWNER}/${REPO}/cmd/sh1llwrt@latest"
fi

# --- next steps -----------------------------------------------------------
case ":$PATH:" in
  *":${INSTALL_DIR}:"*) ;;
  *) note "add ${INSTALL_DIR} to your PATH, then: sh1llwrt init && exec \$SHELL" ;;
esac
note "done. next: sh1llwrt init && exec \$SHELL"
note "first 'sh1llwrt ask' will download the 941MB model once (offline forever after)"
