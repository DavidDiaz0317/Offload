#!/usr/bin/env bash
set -euo pipefail

ADMIN_PUBKEY=""
NODE_USER="${SUDO_USER:-$(id -un)}"
DISABLE_SLEEP="false"

log() {
  printf '[offload-node-bootstrap] %s\n' "$*"
}

usage() {
  cat <<'EOF'
Usage:
  sudo bash ubuntu.sh --admin-pubkey "<ssh-ed25519 ...>" [--user ubuntu] [--disable-sleep]
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --admin-pubkey)
      ADMIN_PUBKEY="${2:-}"
      shift 2
      ;;
    --user)
      NODE_USER="${2:-}"
      shift 2
      ;;
    --disable-sleep)
      DISABLE_SLEEP="true"
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "unknown argument: $1" >&2
      usage
      exit 1
      ;;
  esac
done

if [[ $EUID -ne 0 ]]; then
  echo "must run as root (use sudo)" >&2
  exit 1
fi

if [[ -z "$ADMIN_PUBKEY" ]]; then
  echo "--admin-pubkey is required" >&2
  exit 1
fi

apt-get update -y
DEBIAN_FRONTEND=noninteractive apt-get install -y openssh-server curl ca-certificates
systemctl enable --now ssh

if ! command -v tailscale >/dev/null 2>&1; then
  log "installing tailscale"
  curl -fsSL https://tailscale.com/install.sh | sh
fi
systemctl enable --now tailscaled

home_dir="$(getent passwd "$NODE_USER" | cut -d: -f6)"
if [[ -z "$home_dir" ]]; then
  echo "failed to resolve home for user $NODE_USER" >&2
  exit 1
fi

install -d -m 700 -o "$NODE_USER" -g "$NODE_USER" "$home_dir/.ssh"
auth_file="$home_dir/.ssh/authorized_keys"
touch "$auth_file"
chown "$NODE_USER":"$NODE_USER" "$auth_file"
chmod 600 "$auth_file"
if ! grep -qxF "$ADMIN_PUBKEY" "$auth_file"; then
  echo "$ADMIN_PUBKEY" >> "$auth_file"
fi

if [[ "$DISABLE_SLEEP" == "true" ]]; then
  log "disabling sleep"
  systemctl mask sleep.target suspend.target hibernate.target hybrid-sleep.target || true
fi

if ! tailscale status >/dev/null 2>&1; then
  log "tailscale is installed but not authenticated."
  log "run: sudo tailscale up"
fi

tailscale_ip="$(tailscale ip -4 2>/dev/null | head -n1 || true)"
if [[ -n "$tailscale_ip" ]]; then
  log "node ready: ${NODE_USER}@${tailscale_ip}"
else
  log "node prepared. complete tailscale login, then run: tailscale ip -4"
fi
