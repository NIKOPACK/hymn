# Hymn `hymn-my-desk` Coder Template

This directory contains the Docker-backed Coder workspace template (`hymn-my-desk`) wired to Hymn's `CoderAdapter` (`apps/server/internal/workspace/coder.go`) and `T3CodeAdapter` (`apps/server/internal/harness/t3code.go`).

## Zero-Secret Physical Baseline

- Workspace containers NEVER mount `/var/run/docker.sock`, host `~/.ssh`, database passwords, `HYMN_MASTER_KEY`, or `LITELLM_MASTER_KEY`.
- Workspace containers attach only to `hymn_net` (physically isolated from the internal `hymn_db_net` database network).
- **BYOS (`per_member_volume` / `team_shared_locked_volume`)**: Mounts named Docker volume `credential_volume` at `/var/lib/hymn/byos-credentials` and symlinks `~/.claude` / `~/.codex` into it (never copying credentials). In `team_shared_locked_volume` mode, `/var/run/hymn` links onto the shared volume and `hymn-oauth-lock` serializes OAuth refreshes with `flock`.
- **LiteLLM Gateway (`gateway_virtual_key_only`)**: Forces `T3_ALLOW_DIRECT_LOGIN=false`, removes BYOS credential symlinks, and injects only short-lived `LITELLM_VIRTUAL_KEY` plus `ANTHROPIC_BASE_URL` / `OPENAI_BASE_URL`.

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
  -t hymn-my-desk:v0.1 \
  deploy/coder/hymn-my-desk
```
