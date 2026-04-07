# Offload Quickstart By Role (15 Minutes)

This guide is the fastest path to bootstrap and use Offload with role-based onboarding.

## 1) Admin Laptop (bootstrap cluster + invite)

```bash
scripts/bootstrap/admin/install.sh
offload admin init --name demo --server ubuntu@100.x.x.10 --ssh-key ~/.ssh/id_ed25519_offload_nopass --worker ubuntu@100.x.x.11 --worker ubuntu@100.x.x.12
offload admin invite create --name demo --out ./demo-user.invite.yaml --expires 168h
```

Bootstrap URL pattern (if hosting scripts):
- admin: `<bootstrap-base-url>/admin/install.sh`

## 2) Worker Node Laptop (join as node)

```bash
curl -fsSL <bootstrap-base-url>/node/ubuntu.sh | sudo bash -s -- --admin-pubkey "ssh-ed25519 AAAA... admin-key"
# script prints user@tailscale_ip
```

Admin adds the node:

```bash
offload admin add-node --name demo --worker ubuntu@100.x.x.23 --ssh-key ~/.ssh/id_ed25519_offload_nopass
```

## 3) User Laptop (connect + submit)

```bash
curl -fsSL <bootstrap-base-url>/user/install.sh | bash
offload user connect --bundle ./demo-user.invite.yaml
offload submit ./my-job --watch --fetch ./out/my-job
```

After `offload user connect`, the cluster becomes the current cluster, so most commands no longer need `--name`.

Bootstrap URL pattern (if hosting scripts):
- user: `<bootstrap-base-url>/user/install.sh`

## 4) Doctor commands

```bash
offload doctor admin --name demo
offload doctor user --name demo
offload doctor node --target ubuntu@100.x.x.23 --ssh-key ~/.ssh/id_ed25519_offload_nopass
```

All checks must pass before large workloads are submitted.
