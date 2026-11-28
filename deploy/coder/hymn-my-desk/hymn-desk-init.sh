#!/usr/bin/env bash
set -euo pipefail

POLICY="${CREDENTIAL_MOUNT_POLICY:-per_member_volume}"
BYOS_DIR="/var/lib/hymn/byos-credentials"
T3_PORT="${T3_PORT:-3773}"
LOG_DIR="/home/coder/.hymn"
mkdir -p "${LOG_DIR}" /home/coder/workspace

setup_byos_links() {
  if [[ ! -d "${BYOS_DIR}" ]] || [[ ! -w "${BYOS_DIR}" ]]; then
    echo "error: BYOS policy ${POLICY} requires writable credential volume at ${BYOS_DIR}" >&2
    exit 1
  fi
  mkdir -p "${BYOS_DIR}/claude" "${BYOS_DIR}/codex" "${BYOS_DIR}/run"
  rm -rf /home/coder/.claude /home/coder/.codex
  ln -s "${BYOS_DIR}/claude" /home/coder/.claude
  ln -s "${BYOS_DIR}/codex" /home/coder/.codex

  if [[ "${POLICY}" == "team_shared_locked_volume" ]]; then
    LOCK_PATH="${HYMN_CREDENTIAL_LOCK_FILE:-/var/run/hymn/byos-oauth.lock}"
    mkdir -p "$(dirname "${LOCK_PATH}")"
  fi
}

setup_gateway_isolation() {
  export T3_ALLOW_DIRECT_LOGIN="false"
  rm -rf /home/coder/.claude /home/coder/.codex
  if [[ -z "${ANTHROPIC_BASE_URL:-}" && -z "${OPENAI_BASE_URL:-}" ]]; then
    echo "error: gateway_virtual_key_only requires ANTHROPIC_BASE_URL or OPENAI_BASE_URL" >&2
    exit 1
  fi
  if [[ -z "${LITELLM_VIRTUAL_KEY:-}" ]]; then
    echo "error: gateway_virtual_key_only requires LITELLM_VIRTUAL_KEY" >&2
    exit 1
  fi
}

case "${POLICY}" in
  per_member_volume|team_shared_locked_volume)
    setup_byos_links
    ;;
  gateway_virtual_key_only)
    setup_gateway_isolation
    ;;
  *)
    echo "error: unsupported CREDENTIAL_MOUNT_POLICY=${POLICY}" >&2
    exit 1
    ;;
esac

if [[ -n "${REPO_URL:-}" ]] && [[ -z "$(ls -A /home/coder/workspace 2>/dev/null)" ]]; then
  BRANCH_NAME="${BRANCH:-${HYMN_BRANCH:-main}}"
  git clone --branch "${BRANCH_NAME}" "${REPO_URL}" /home/coder/workspace || git clone "${REPO_URL}" /home/coder/workspace
fi

if [[ -f "${LOG_DIR}/t3.pid" ]] && kill -0 "$(cat "${LOG_DIR}/t3.pid")" >/dev/null 2>&1; then
  exit 0
fi

if command -v "${T3_CODE_CMD:-t3}" >/dev/null 2>&1; then
  nohup "${T3_CODE_CMD:-t3}" server --host 127.0.0.1 --port "${T3_PORT}" --cwd /home/coder/workspace >"${LOG_DIR}/t3.log" 2>&1 &
  echo $! >"${LOG_DIR}/t3.pid"
  exit 0
fi

# Fallback status harness endpoint on 127.0.0.1:3773 when the `t3` binary is not preinstalled.
# Strictly redacts all secrets/tokens and reports active zero-secret workspace metadata.
cat >"${LOG_DIR}/t3-fallback.mjs" <<'EOF'
import http from "node:http";

const port = Number(process.env.T3_PORT || 3773);
const statusPayload = () => ({
  harness: process.env.HYMN_HARNESS || "t3_code",
  mode: "t3_binary_not_installed",
  teamId: process.env.HYMN_TEAM_ID || "",
  memberId: process.env.HYMN_MEMBER_ID || "",
  workspaceId: process.env.HYMN_WORKSPACE_ID || "",
  branch: process.env.HYMN_BRANCH || process.env.BRANCH || "main",
  credentialMountPolicy: process.env.CREDENTIAL_MOUNT_POLICY || "per_member_volume",
  directLoginAllowed: process.env.T3_ALLOW_DIRECT_LOGIN === "true",
  gatewayConfigured: Boolean(process.env.ANTHROPIC_BASE_URL || process.env.OPENAI_BASE_URL),
});

http.createServer((req, res) => {
  if (req.url === "/healthz" || req.url === "/status.json") {
    res.writeHead(200, { "Content-Type": "application/json; charset=utf-8", "Cache-Control": "no-store" });
    res.end(JSON.stringify(statusPayload()));
    return;
  }
  const s = statusPayload();
  res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store" });
  res.end(`<!doctype html><html><body style="font-family:sans-serif;background:#111;color:#eee;padding:24px">
    <h2>Hymn My Desk (T3 Code Harness Ready)</h2>
    <pre>${JSON.stringify(s, null, 2)}</pre>
  </body></html>`);
}).listen(port, "127.0.0.1");
EOF

nohup node "${LOG_DIR}/t3-fallback.mjs" >"${LOG_DIR}/t3.log" 2>&1 &
echo $! >"${LOG_DIR}/t3.pid"
