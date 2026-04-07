#!/usr/bin/env bash
set -euo pipefail

OFFLOAD_BIN_DIR="${OFFLOAD_BIN_DIR:-$HOME/.local/bin}"
OFFLOAD_BIN="$OFFLOAD_BIN_DIR/offload"
KEY_PATH="${OFFLOAD_SSH_KEY:-$HOME/.ssh/id_ed25519_offload_nopass}"

log() {
  printf '[offload-admin-bootstrap] %s\n' "$*"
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

ensure_prereqs() {
  for cmd in ssh kubectl; do
    if have "$cmd"; then
      log "found $cmd"
    else
      log "missing required command: $cmd"
      exit 1
    fi
  done
  if have tailscale; then
    log "tailscale found"
  else
    log "tailscale not found (recommended for onboarding)"
  fi
}

ensure_deploy_key() {
  mkdir -p "$HOME/.ssh"
  if [[ -f "$KEY_PATH" ]]; then
    log "deploy key already exists: $KEY_PATH"
    return
  fi
  log "generating no-pass deploy key at $KEY_PATH"
  ssh-keygen -t ed25519 -f "$KEY_PATH" -N "" -C "offload-admin"
}

print_next() {
  cat <<EOF

Bootstrap complete.
- offload binary: $OFFLOAD_BIN
- deploy key: $KEY_PATH

Next command:
offload admin init --name demo --server ubuntu@100.x.x.10 --ssh-key $KEY_PATH --worker ubuntu@100.x.x.11 --worker ubuntu@100.x.x.12
EOF
}

main() {
  install_offload
  ensure_prereqs
  ensure_deploy_key
  if [[ ":$PATH:" != *":$OFFLOAD_BIN_DIR:"* ]]; then
    log "add to PATH: export PATH=\"$OFFLOAD_BIN_DIR:\$PATH\""
  fi
  print_next
}

main "$@"
