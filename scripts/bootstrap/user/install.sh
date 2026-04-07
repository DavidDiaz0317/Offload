#!/usr/bin/env bash
set -euo pipefail

OFFLOAD_BIN_DIR="${OFFLOAD_BIN_DIR:-$HOME/.local/bin}"
OFFLOAD_BIN="$OFFLOAD_BIN_DIR/offload"
BUNDLE_PATH="${1:-}"

log() {
  printf '[offload-user-bootstrap] %s\n' "$*"
}

have() {
  command -v "$1" >/dev/null 2>&1
}

install_offload() {
  mkdir -p "$OFFLOAD_BIN_DIR"

  if [[ -x "$OFFLOAD_BIN" ]]; then
    log "offload already installed at $OFFLOAD_BIN"
    return
  fi

  if [[ -f "./go.mod" && -f "./cmd/offload/main.go" ]] && have go; then
    log "building offload from local source"
    go build -o "$OFFLOAD_BIN" ./cmd/offload
    chmod +x "$OFFLOAD_BIN"
    return
  fi

  if [[ -n "${OFFLOAD_DOWNLOAD_URL:-}" ]]; then
    log "downloading offload from OFFLOAD_DOWNLOAD_URL"
    curl -fsSL "$OFFLOAD_DOWNLOAD_URL" -o "$OFFLOAD_BIN"
    chmod +x "$OFFLOAD_BIN"
    return
  fi

  cat <<'EOF'
Unable to install offload automatically.
Options:
1) Run this script from the offload repo root with Go installed.
2) Set OFFLOAD_DOWNLOAD_URL to a release binary URL and rerun.
EOF
  exit 1
}

install_offload
if [[ ":$PATH:" != *":$OFFLOAD_BIN_DIR:"* ]]; then
  log "add to PATH: export PATH=\"$OFFLOAD_BIN_DIR:\$PATH\""
fi

if [[ -n "$BUNDLE_PATH" ]]; then
  log "connecting with invite bundle: $BUNDLE_PATH"
  "$OFFLOAD_BIN" user connect --bundle "$BUNDLE_PATH"
else
  log "installation complete"
  log "next: offload user connect --bundle ./demo-user.invite.yaml"
fi
