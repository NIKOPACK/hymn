# Hymn `hymn-my-desk` Coder Template

This directory contains the Docker-backed Coder workspace template (`hymn-my-desk`) wired to Hymn's `CoderAdapter` (`apps/server/internal/workspace/coder.go`) and `T3CodeAdapter` (`apps/server/internal/harness/t3code.go`).

## Zero-Secret Physical Baseline

- Workspace containers NEVER mount `/var/run/docker.sock`, host `~/.ssh`, database passwords, `HYMN_MASTER_KEY`, or `LITELLM_MASTER_KEY`.
- Each workspace uses its own Docker bridge. A non-root relay connects that bridge to the Compose services network. It accepts workspace connections to Hymn, Coder, Forgejo and LiteLLM on their service ports, and forwards IDE and preview traffic from the services network to that workspace. External Git and LAN hosts remain reachable through the usual Docker outbound route.
- **BYOS (`per_member_volume` / `team_shared_locked_volume`)**: Mounts named Docker volume `credential_volume` at `/var/lib/hymn/byos-credentials` and symlinks `~/.claude` / `~/.codex` into it (never copying credentials). In `team_shared_locked_volume` mode, `/var/run/hymn` links onto the shared volume and `hymn-oauth-lock` serializes OAuth refreshes with `flock`.
- **LiteLLM Gateway (`gateway_virtual_key_only`)**: Forces `T3_ALLOW_DIRECT_LOGIN=false`, removes BYOS credential symlinks, and injects only short-lived `LITELLM_VIRTUAL_KEY` plus `ANTHROPIC_BASE_URL` / `OPENAI_BASE_URL`.
- **Blueprint Shared Cache (`/var/cache/hymn-shared`)**: Mounts a team-scoped named Docker volume (pre-owned by non-root `coder:coder`) and safely symlinks allowed blueprint `sharedCachePaths` (relative paths under `/home/coder/`, `/home/coder/...`, or `/cache/...` mapped under `/home/coder/.hymn-cache/...`) while rejecting credential paths.
- **Snapshot Capture & Restore (`hymn-snapshot-capture`)**: Captures sanitized workspace state (`commitSha`, `dirtyDiffSummary`, `untrackedFiles`, `untrackedFileContents`, `t3State`) while strictly skipping symlinks, secret filenames, PEM private keys, and sensitive state keys; cloned workspaces restore the bundle idempotently on first boot.
- **Preview Bug Ball Injector (`:3774`)**: Traefik routes `*.preview.<HYMN_DOMAIN>` traffic to an internal reverse proxy on port `3774` (`preview-proxy.mjs` -> `127.0.0.1:${HYMN_PREVIEW_PORT}`) that strips conflicting `Transfer-Encoding`/`Content-Encoding` framing headers, relaxes CSP for the Hymn control plane origin, and injects `/api/v1/bug-ball/sdk.js` into HTML responses.
- **Workspace-Scoped IDE Tunnel (`:2222` internal only)**: Runs an unprivileged `sshd` as `coder` on internal port `2222` (never published to host ports, zero server SSH keys mounted). `hymn-authorized-keys` fetches only active, non-expired, non-revoked SSH public keys for `HYMN_WORKSPACE_ID` from Hymn's control plane, and Hymn's tunnel connects only to network alias `hymn-ws-<workspaceId>:2222` without ever issuing Coder API tokens.

## Quickstart

```bash
# 1. Start Compose with the optional `workspaces` profile
docker compose -f deploy/docker-compose.yml --profile workspaces --env-file .env up -d

# 2. Configure CODER_ACCESS_URL & CODER_SESSION_TOKEN in .env, then push the template:
make coder-template-push
```

Optional build args for full production AI CLIs / headless browser inside the workspace image:

```bash
docker build \
  --build-arg INSTALL_AI_CLIS=true \
  --build-arg INSTALL_CHROMIUM=true \
  -t hymn-my-desk:v0.2 \
  deploy/coder/hymn-my-desk
```
