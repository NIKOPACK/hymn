#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"

COMPOSE_PROJECT_NAME="${COMPOSE_PROJECT_NAME:-hymn-smoke}"
HYMN_DOMAIN="${HYMN_DOMAIN:-localhost}"
HYMN_HTTP_PORT="${HYMN_HTTP_PORT:-18080}"
POSTGRES_PORT="${POSTGRES_PORT:-15432}"
HYMN_DOCKER_NETWORK="${HYMN_DOCKER_NETWORK:-hymn_smoke_net}"
POSTGRES_USER="${POSTGRES_USER:-hymn}"
POSTGRES_PASSWORD="${POSTGRES_PASSWORD:-hymn_dev_password}"
POSTGRES_DB="${POSTGRES_DB:-hymn}"
HYMN_MASTER_KEY="${HYMN_MASTER_KEY:-MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=}"
RUN_PG_INTEGRATION="${RUN_PG_INTEGRATION:-1}"
KEEP_STACK="${KEEP_STACK:-0}"

BASE_COMPOSE="${REPO_ROOT}/deploy/docker-compose.yml"
TLS_COMPOSE="${REPO_ROOT}/deploy/docker-compose.tls.yml"
DEV_DB_COMPOSE="${REPO_ROOT}/deploy/docker-compose.dev-db.yml"
PREVIEW_CONTAINER="${COMPOSE_PROJECT_NAME}-preview-web"

if docker compose version >/dev/null 2>&1; then
  COMPOSE=(docker compose)
elif command -v docker-compose >/dev/null 2>&1; then
  COMPOSE=(docker-compose)
else
  echo "error: docker compose not found" >&2
  exit 1
fi

if ! command -v python3 >/dev/null 2>&1; then
  echo "error: python3 is required for smoke assertions" >&2
  exit 1
fi

TMP_DIR="$(mktemp -d)"
COOKIE_JAR="${TMP_DIR}/cookies.txt"

cleanup() {
  local exit_code=$?
  set +e
  docker rm -f "${PREVIEW_CONTAINER}" >/dev/null 2>&1 || true
  if [[ "${KEEP_STACK}" != "1" ]]; then
    HYMN_DOMAIN="${HYMN_DOMAIN}" \
    HYMN_HTTP_PORT="${HYMN_HTTP_PORT}" \
    POSTGRES_PORT="${POSTGRES_PORT}" \
    HYMN_DOCKER_NETWORK="${HYMN_DOCKER_NETWORK}" \
    POSTGRES_USER="${POSTGRES_USER}" \
    POSTGRES_PASSWORD="${POSTGRES_PASSWORD}" \
    POSTGRES_DB="${POSTGRES_DB}" \
      "${COMPOSE[@]}" -p "${COMPOSE_PROJECT_NAME}" -f "${BASE_COMPOSE}" -f "${DEV_DB_COMPOSE}" down -v --remove-orphans >/dev/null 2>&1 || true
  fi
  rm -rf "${TMP_DIR}"
  exit "${exit_code}"
}
trap cleanup EXIT

run_compose() {
  HYMN_DOMAIN="${HYMN_DOMAIN}" \
  HYMN_HTTP_PORT="${HYMN_HTTP_PORT}" \
  POSTGRES_PORT="${POSTGRES_PORT}" \
  HYMN_DOCKER_NETWORK="${HYMN_DOCKER_NETWORK}" \
  POSTGRES_USER="${POSTGRES_USER}" \
  POSTGRES_PASSWORD="${POSTGRES_PASSWORD}" \
  POSTGRES_DB="${POSTGRES_DB}" \
  HYMN_MASTER_KEY="${HYMN_MASTER_KEY}" \
  HYMN_REGISTRATION_MODE="invite_only" \
    "${COMPOSE[@]}" -p "${COMPOSE_PROJECT_NAME}" "$@"
}

assert_status() {
  local actual="$1"
  local expected="$2"
  local label="$3"
  local body_file="${4:-}"
  if [[ "${actual}" != "${expected}" ]]; then
    echo "FAIL [${label}]: expected HTTP ${expected}, got ${actual}" >&2
    if [[ -n "${body_file}" && -f "${body_file}" ]]; then
      cat "${body_file}" >&2
      echo >&2
    fi
    exit 1
  fi
}

echo "==> [1/6] Validating Docker Compose configs (base + TLS override)"
run_compose -f "${BASE_COMPOSE}" config --quiet
run_compose -f "${BASE_COMPOSE}" -f "${TLS_COMPOSE}" config --quiet

echo "==> [2/6] Building and booting Compose stack (postgres:17-alpine, traefik:v3, hymn)"
run_compose -f "${BASE_COMPOSE}" -f "${DEV_DB_COMPOSE}" up -d --build

echo "==> [3/6] Waiting for Traefik -> Hymn /api/v1/healthz (db == ok)"
HEALTH_BODY="${TMP_DIR}/healthz.json"
for _ in $(seq 1 60); do
  code="$(curl -sS -o "${HEALTH_BODY}" -w "%{http_code}" -H "Host: ${HYMN_DOMAIN}:${HYMN_HTTP_PORT}" "http://127.0.0.1:${HYMN_HTTP_PORT}/api/v1/healthz" || echo "000")"
  if [[ "${code}" == "200" ]] && python3 -c "import json,sys; d=json.load(open('${HEALTH_BODY}')); sys.exit(0 if d.get('status')=='ok' and d.get('db')=='ok' else 1)"; then
    break
  fi
  sleep 2
done
assert_status "$(curl -sS -o "${HEALTH_BODY}" -w "%{http_code}" -H "Host: ${HYMN_DOMAIN}:${HYMN_HTTP_PORT}" "http://127.0.0.1:${HYMN_HTTP_PORT}/api/v1/healthz")" "200" "healthz" "${HEALTH_BODY}"
python3 - "${HEALTH_BODY}" <<'PY'
import json, sys
data = json.load(open(sys.argv[1]))
assert data["status"] == "ok" and data["db"] == "ok", f"unexpected healthz: {data}"
assert str(data.get("version", "")).startswith("0.3."), f"expected v0.3.x version: {data}"
print("    healthz OK:", data)
PY

CAPS_BODY="${TMP_DIR}/capabilities.json"
CODE="$(curl -sS -o "${CAPS_BODY}" -w "%{http_code}" -H "Host: ${HYMN_DOMAIN}:${HYMN_HTTP_PORT}" "http://127.0.0.1:${HYMN_HTTP_PORT}/api/v1/capabilities")"
assert_status "${CODE}" "200" "capabilities-catalog" "${CAPS_BODY}"
python3 - "${CAPS_BODY}" <<'PY'
import json, sys
data = json.load(open(sys.argv[1]))
items = data["items"]
assert len(items) == 35, f"expected 35 capabilities, got {len(items)}"
unshipped = [c["key"] for c in items if not c.get("shipped")]
assert not unshipped, f"expected all 35 capabilities shipped, unshipped={unshipped}"
print("    Capabilities catalog OK: 35/35 shipped")
PY

SPA_BODY="${TMP_DIR}/spa.html"
SPA_CODE="$(curl -sS -o "${SPA_BODY}" -w "%{http_code}" -H "Host: ${HYMN_DOMAIN}:${HYMN_HTTP_PORT}" "http://127.0.0.1:${HYMN_HTTP_PORT}/")"
assert_status "${SPA_CODE}" "200" "embedded-spa" "${SPA_BODY}"
grep -q '<div id="root">' "${SPA_BODY}" || { echo "FAIL: embedded SPA missing root div" >&2; exit 1; }
echo "    Embedded SPA OK"

echo "==> [4/6] Verifying Traefik *.preview.${HYMN_DOMAIN} wildcard routing & fail-closed fallback"
PREVIEW_SLUG="arena-smoke01"
PREVIEW_HOST="${PREVIEW_SLUG}.preview.${HYMN_DOMAIN}"
HDR_FILE="${TMP_DIR}/preview.headers"
BODY_FILE="${TMP_DIR}/preview.body"

# Fallback before preview container exists -> 503 + X-Hymn-Preview-Fallback: true
CODE="$(curl -sS -D "${HDR_FILE}" -o "${BODY_FILE}" -w "%{http_code}" -H "Host: ${PREVIEW_HOST}" "http://127.0.0.1:${HYMN_HTTP_PORT}/")"
assert_status "${CODE}" "503" "preview-fallback-before-start" "${BODY_FILE}"
grep -iq "^X-Hymn-Preview-Fallback: true" "${HDR_FILE}" || { echo "FAIL: missing X-Hymn-Preview-Fallback header" >&2; cat "${HDR_FILE}" >&2; exit 1; }
echo "    Inactive preview fallback -> HTTP 503 OK"

# Start ephemeral labeled preview container on shared HYMN_DOCKER_NETWORK
docker run -d --rm \
  --name "${PREVIEW_CONTAINER}" \
  --network "${HYMN_DOCKER_NETWORK}" \
  -l "traefik.enable=true" \
  -l "traefik.docker.network=${HYMN_DOCKER_NETWORK}" \
  -l "traefik.http.routers.hymn-preview-${PREVIEW_SLUG}.rule=Host(\`${PREVIEW_HOST}\`)" \
  -l "traefik.http.routers.hymn-preview-${PREVIEW_SLUG}.entrypoints=web" \
  -l "traefik.http.routers.hymn-preview-${PREVIEW_SLUG}.priority=100" \
  -l "traefik.http.routers.hymn-preview-${PREVIEW_SLUG}.middlewares=hymn-preview-headers@file" \
  -l "traefik.http.services.hymn-preview-${PREVIEW_SLUG}.loadbalancer.server.port=80" \
  nginx:alpine >/dev/null

# Wait for Traefik Docker provider to attach live preview router
LIVE_OK=0
for _ in $(seq 1 30); do
  CODE="$(curl -sS -D "${HDR_FILE}" -o "${BODY_FILE}" -w "%{http_code}" -H "Host: ${PREVIEW_HOST}" "http://127.0.0.1:${HYMN_HTTP_PORT}/" || echo "000")"
  if [[ "${CODE}" == "200" ]] && grep -iq "^X-Hymn-Preview: true" "${HDR_FILE}"; then
    LIVE_OK=1
    break
  fi
  sleep 1
done
if [[ "${LIVE_OK}" != "1" ]]; then
  echo "FAIL: Traefik did not route live preview host ${PREVIEW_HOST}" >&2
  cat "${HDR_FILE}" >&2 || true
  exit 1
fi
echo "    Live preview container route -> HTTP 200 (X-Hymn-Preview: true) OK"

# Stop ephemeral container -> verify fail-closed returns to 503
docker rm -f "${PREVIEW_CONTAINER}" >/dev/null
DOWN_OK=0
for _ in $(seq 1 20); do
  CODE="$(curl -sS -D "${HDR_FILE}" -o "${BODY_FILE}" -w "%{http_code}" -H "Host: ${PREVIEW_HOST}" "http://127.0.0.1:${HYMN_HTTP_PORT}/" || echo "000")"
  if [[ "${CODE}" == "503" ]] && grep -iq "^X-Hymn-Preview-Fallback: true" "${HDR_FILE}"; then
    DOWN_OK=1
    break
  fi
  sleep 1
done
if [[ "${DOWN_OK}" != "1" ]]; then
  echo "FAIL: Traefik did not revert to 503 fallback after container removal" >&2
  cat "${HDR_FILE}" >&2 || true
  exit 1
fi
echo "    Removed preview container revert -> HTTP 503 OK"

echo "==> [5/6] Running live v0.1 + v0.2 control-plane API E2E smoke (Auth, CSRF, Teams, Tasks, Arena, ACL, Proxies, Blueprints, Snapshots, Bugs, Pipelines/DCO)"
BASE_URL="http://127.0.0.1:${HYMN_HTTP_PORT}"
HOST_HDR="${HYMN_DOMAIN}:${HYMN_HTTP_PORT}"
ORIGIN_HDR="http://${HOST_HDR}"

AUTH_CFG="${TMP_DIR}/auth-cfg.json"
CODE="$(curl -sS -o "${AUTH_CFG}" -w "%{http_code}" -H "Host: ${HOST_HDR}" "${BASE_URL}/api/v1/auth/config")"
assert_status "${CODE}" "200" "auth-config" "${AUTH_CFG}"
python3 - "${AUTH_CFG}" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d["bootstrapRequired"] is True and d["dbAvailable"] is True, d
PY

REG_RESP="${TMP_DIR}/register.json"
CODE="$(curl -sS -c "${COOKIE_JAR}" -o "${REG_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d '{"email":"owner@hymn.dev","displayName":"Smoke Owner","password":"smoke-password-123"}' \
  "${BASE_URL}/api/v1/auth/register")"
assert_status "${CODE}" "201" "auth-register-bootstrap" "${REG_RESP}"

CSRF_RESP="${TMP_DIR}/csrf.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${CSRF_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: http://evil.example" \
  -H "Content-Type: application/json" \
  -d '{"name":"Blocked","gitProvider":"github","modelAuthMode":"byos"}' \
  "${BASE_URL}/api/v1/teams")"
assert_status "${CODE}" "403" "csrf-cross-origin-reject" "${CSRF_RESP}"

TEAM_RESP="${TMP_DIR}/team.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${TEAM_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d '{"name":"Smoke Team","gitProvider":"github","modelAuthMode":"byos"}' \
  "${BASE_URL}/api/v1/teams")"
assert_status "${CODE}" "201" "create-team" "${TEAM_RESP}"
TEAM_ID="$(python3 -c "import json; print(json.load(open('${TEAM_RESP}'))['id'])")"

MA_RESP="${TMP_DIR}/model-auth.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${MA_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/model-auth")"
assert_status "${CODE}" "200" "get-model-auth" "${MA_RESP}"
python3 - "${MA_RESP}" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d["workspacePolicy"]["credentialMountPolicy"] == "per_member_volume", d
assert d["workspacePolicy"]["upstreamSecretsInWorkspace"] is False, d
PY

TASK_RESP="${TMP_DIR}/task.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${TASK_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d '{"title":"Smoke Checkout Arena","kind":"task","priority":"high"}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/tasks")"
assert_status "${CODE}" "201" "create-task" "${TASK_RESP}"
TASK_ID="$(python3 -c "import json; print(json.load(open('${TASK_RESP}'))['id'])")"

TOPIC_RESP="${TMP_DIR}/topic.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${TOPIC_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d "{\"title\":\"Hero layout\",\"baseBranch\":\"main\",\"taskId\":\"${TASK_ID}\"}" \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/arena/topics")"
assert_status "${CODE}" "201" "create-arena-topic" "${TOPIC_RESP}"
TOPIC_ID="$(python3 -c "import json; print(json.load(open('${TOPIC_RESP}'))['id'])")"

CAND_A_RESP="${TMP_DIR}/candA.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${CAND_A_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d '{"label":"Variant A","branchName":"arena/smoke-a","launchDesk":false}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/arena/topics/${TOPIC_ID}/candidates")"
assert_status "${CODE}" "201" "join-candidate-a" "${CAND_A_RESP}"
CAND_A_ID="$(python3 -c "import json; print(json.load(open('${CAND_A_RESP}'))['id'])")"
CAND_A_SLUG="$(python3 -c "import json; print(json.load(open('${CAND_A_RESP}'))['previewRouteSlug'])")"

CAND_B_RESP="${TMP_DIR}/candB.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${CAND_B_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d '{"label":"Variant B","branchName":"arena/smoke-b","launchDesk":false}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/arena/topics/${TOPIC_ID}/candidates")"
assert_status "${CODE}" "201" "join-candidate-b" "${CAND_B_RESP}"
CAND_B_ID="$(python3 -c "import json; print(json.load(open('${CAND_B_RESP}'))['id'])")"

ART_RESP="${TMP_DIR}/artifact.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${ART_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d "{\"artifactType\":\"web\",\"status\":\"ready\",\"previewUrl\":\"http://${CAND_A_SLUG}.preview.${HYMN_DOMAIN}\"}" \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/arena/candidates/${CAND_A_ID}/artifacts")"
assert_status "${CODE}" "201" "report-preview-artifact" "${ART_RESP}"

ROUTE_RESP="${TMP_DIR}/route.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${ROUTE_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/arena/preview/${CAND_A_SLUG}")"
assert_status "${CODE}" "200" "resolve-preview-route" "${ROUTE_RESP}"
python3 - "${ROUTE_RESP}" "${CAND_A_SLUG}" "${HYMN_DOMAIN}" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d["canonicalHost"] == f"{sys.argv[2]}.preview.{sys.argv[3]}", d
assert d["status"] == "ready", d
PY

VOTE_RESP="${TMP_DIR}/vote.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${VOTE_RESP}" -w "%{http_code}" \
  -X PUT \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d '{"voted":true}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/arena/candidates/${CAND_A_ID}/vote")"
assert_status "${CODE}" "200" "toggle-arena-vote" "${VOTE_RESP}"
python3 - "${VOTE_RESP}" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d["voteCount"] == 1 and d["callerVoted"] is True, d
PY

PIN_RESP="${TMP_DIR}/pin.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${PIN_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d '{"xPct":42.5,"yPct":31.0,"body":"Good CTA hierarchy"}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/arena/candidates/${CAND_A_ID}/pins")"
assert_status "${CODE}" "201" "create-arena-pin" "${PIN_RESP}"

ADOPT_RESP="${TMP_DIR}/adopt.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${ADOPT_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d "{\"candidateId\":\"${CAND_A_ID}\",\"cleanupWorkspaces\":true}" \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/arena/topics/${TOPIC_ID}/adopt")"
assert_status "${CODE}" "200" "adopt-arena-candidate" "${ADOPT_RESP}"

TASKS_AFTER="${TMP_DIR}/tasks-after.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${TASKS_AFTER}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/tasks")"
assert_status "${CODE}" "200" "list-tasks-after-adopt" "${TASKS_AFTER}"
python3 - "${ADOPT_RESP}" "${TASKS_AFTER}" "${CAND_A_ID}" "${CAND_B_ID}" "${TASK_ID}" <<'PY'
import json, sys
adopt = json.load(open(sys.argv[1]))
tasks = json.load(open(sys.argv[2]))
cand_a, cand_b, task_id = sys.argv[3], sys.argv[4], sys.argv[5]
assert adopt["detail"]["topic"]["status"] == "adopted", adopt["detail"]["topic"]
statuses = {c["id"]: c["status"] for c in adopt["detail"]["candidates"]}
assert statuses[cand_a] == "adopted" and statuses[cand_b] == "eliminated", statuses
task_map = {t["id"]: t["status"] for t in tasks["items"]}
assert task_map[task_id] == "done", task_map
PY
echo "    v0.1 Control-plane API E2E flow OK"

# --- v0.2 Opt-in Capabilities Live E2E Smoke ---
for cap in tree_acl access_resource_map sql_secret_proxy workspace_blueprints workspace_snapshot_handoff local_ide_bridge bug_floating_ball pipeline_track dco_gate; do
  CAP_RESP="${TMP_DIR}/cap-${cap}.json"
  CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${CAP_RESP}" -w "%{http_code}" \
    -X PATCH \
    -H "Host: ${HOST_HDR}" \
    -H "Origin: ${ORIGIN_HDR}" \
    -H "Content-Type: application/json" \
    -d '{"enabled":true}' \
    "${BASE_URL}/api/v1/teams/${TEAM_ID}/capabilities/${cap}")"
  assert_status "${CODE}" "200" "enable-cap-${cap}" "${CAP_RESP}"
done

# 1. Tree ACL overview (seeded 10 canonical nodes + 6 preset roles)
ACL_RESP="${TMP_DIR}/acl-overview.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${ACL_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/acl/overview")"
assert_status "${CODE}" "200" "acl-overview" "${ACL_RESP}"
python3 - "${ACL_RESP}" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d["aclMode"] == "tree_acl", d
assert len(d["nodes"]) >= 10, len(d["nodes"])
assert len(d["roles"]) >= 6, len(d["roles"])
PY

# 2. Managed SQL resource registration, ON DELETE RESTRICT node protection (409), and proxy audit log
RES_RESP="${TMP_DIR}/managed-resource.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${RES_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d '{"name":"smoke-readonly-db","kind":"sql","parentPath":"/team/resources/staging","targetHost":"127.0.0.1","targetPort":5432,"targetUser":"readonly","targetDatabase":"app","secret":"smoke-sealed-pass"}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/resources")"
assert_status "${CODE}" "201" "create-managed-resource" "${RES_RESP}"
RES_NODE_ID="$(python3 -c "import json; print(json.load(open('${RES_RESP}'))['permissionNodeId'])")"

NODE_DEL_RESP="${TMP_DIR}/node-del-409.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${NODE_DEL_RESP}" -w "%{http_code}" \
  -X DELETE \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/acl/nodes/${RES_NODE_ID}")"
assert_status "${CODE}" "409" "delete-in-use-acl-node-409" "${NODE_DEL_RESP}"

AUDIT_RESP="${TMP_DIR}/proxy-audit.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${AUDIT_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/proxy-audit")"
assert_status "${CODE}" "200" "list-proxy-audit" "${AUDIT_RESP}"

# 3. Blueprint CRUD & Zero-Secret Snapshot Freeze (with secret stripping)
BP_RESP="${TMP_DIR}/blueprint.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${BP_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d '{"name":"Go Backend Smoke","rolePreset":"dev","languageStacks":["go","node"],"exposedPorts":[3000],"sharedCachePaths":[".cache/go-build","/cache/go"],"cpuMillicores":2000,"memoryMb":2048,"idleTimeoutMinutes":30}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/blueprints")"
assert_status "${CODE}" "201" "create-blueprint" "${BP_RESP}"
BP_ID="$(python3 -c "import json; print(json.load(open('${BP_RESP}'))['id'])")"

SNAP_RESP="${TMP_DIR}/snapshot.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${SNAP_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d '{"branchName":"arena/smoke-a","handoffNote":"Smoke handoff","untrackedFiles":["notes.txt",".env.local"],"untrackedFileContents":{"notes.txt":"hello",".env.local":"SECRET_KEY=123"},"t3State":{"activeTab":"diff","API_KEY":"leak"}}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/snapshots")"
assert_status "${CODE}" "201" "create-snapshot" "${SNAP_RESP}"
python3 - "${SNAP_RESP}" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d["status"] == "ready", d
assert ".env.local" not in d.get("untrackedFiles", []), d
assert ".env.local" not in (d.get("untrackedFileContents") or {}), d
assert len(d.get("strippedSecretPaths", [])) >= 1, d
assert "API_KEY" not in (d.get("sanitizedT3State") or {}), d
PY

CODE="$(curl -sS -b "${COOKIE_JAR}" -o /dev/null -w "%{http_code}" \
  -X DELETE \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/blueprints/${BP_ID}")"
assert_status "${CODE}" "204" "delete-blueprint"

# 4. Bug Floating Ball SDK + Preview-Origin Scoped CORS (OPTIONS allow, GET deny ACAO, POST allow)
SDK_BODY="${TMP_DIR}/bug-sdk.js"
CODE="$(curl -sS -o "${SDK_BODY}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  "${BASE_URL}/api/v1/bug-ball/sdk.js?teamId=${TEAM_ID}&slug=${CAND_A_SLUG}")"
assert_status "${CODE}" "200" "bug-ball-sdk" "${SDK_BODY}"

CAND_PREVIEW_ORIGIN="http://${CAND_A_SLUG}.preview.${HYMN_DOMAIN}:${HYMN_HTTP_PORT}"
CORS_OPT_HDR="${TMP_DIR}/bugs-cors-options.headers"
CODE="$(curl -sS -D "${CORS_OPT_HDR}" -o /dev/null -w "%{http_code}" \
  -X OPTIONS \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${CAND_PREVIEW_ORIGIN}" \
  -H "Access-Control-Request-Method: POST" \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/bugs")"
assert_status "${CODE}" "204" "preview-bugs-cors-preflight" "${CORS_OPT_HDR}"
grep -iq "^Access-Control-Allow-Origin: ${CAND_PREVIEW_ORIGIN}" "${CORS_OPT_HDR}" || { echo "FAIL: missing ACAO on preview OPTIONS" >&2; cat "${CORS_OPT_HDR}" >&2; exit 1; }
grep -iq "^Access-Control-Allow-Credentials: true" "${CORS_OPT_HDR}" || { echo "FAIL: missing ACAC on preview OPTIONS" >&2; cat "${CORS_OPT_HDR}" >&2; exit 1; }

CORS_GET_HDR="${TMP_DIR}/bugs-cors-get.headers"
CODE="$(curl -sS -b "${COOKIE_JAR}" -D "${CORS_GET_HDR}" -o /dev/null -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${CAND_PREVIEW_ORIGIN}" \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/bugs")"
assert_status "${CODE}" "200" "preview-bugs-get" "${CORS_GET_HDR}"
if grep -iq "^Access-Control-Allow-Origin:" "${CORS_GET_HDR}"; then
  echo "FAIL: cross-origin GET /bugs unexpectedly returned Access-Control-Allow-Origin" >&2
  cat "${CORS_GET_HDR}" >&2
  exit 1
fi

BUG_POST_HDR="${TMP_DIR}/bugs-cors-post.headers"
BUG_POST_BODY="${TMP_DIR}/bugs-cors-post.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -D "${BUG_POST_HDR}" -o "${BUG_POST_BODY}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${CAND_PREVIEW_ORIGIN}" \
  -H "Content-Type: application/json" \
  -d "{\"title\":\"Smoke preview bug\",\"candidateId\":\"${CAND_A_ID}\",\"branchName\":\"arena/smoke-a\",\"previewUrl\":\"${CAND_PREVIEW_ORIGIN}/\"}" \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/bugs")"
assert_status "${CODE}" "201" "preview-bugs-post" "${BUG_POST_BODY}"
grep -iq "^Access-Control-Allow-Origin: ${CAND_PREVIEW_ORIGIN}" "${BUG_POST_HDR}" || { echo "FAIL: missing ACAO on preview POST /bugs" >&2; cat "${BUG_POST_HDR}" >&2; exit 1; }

# 5. Visual Pipeline Track & DCO Sign-off Gate
PIPE_RESP="${TMP_DIR}/pipeline.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${PIPE_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d '{"branchName":"feat/smoke-dco","baseBranch":"main"}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/pipelines")"
assert_status "${CODE}" "201" "create-pipeline-run" "${PIPE_RESP}"
PIPE_ID="$(python3 -c "import json; print(json.load(open('${PIPE_RESP}'))['id'])")"

DCO_RESP="${TMP_DIR}/dco-check.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${DCO_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d "{\"runId\":\"${PIPE_ID}\",\"headBranch\":\"feat/smoke-dco\",\"baseBranch\":\"main\",\"commits\":[{\"sha\":\"abc1234\",\"message\":\"feat: smoke\n\nSigned-off-by: Smoke Owner <owner@hymn.dev>\"}]}" \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/pipelines/dco/check")"
assert_status "${CODE}" "200" "run-dco-check" "${DCO_RESP}"
python3 - "${DCO_RESP}" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d["passed"] is True and d["signedCount"] == 1, d
PY
echo "    v0.2 Control-plane API E2E flow OK"

# --- v0.3 Opt-in Capabilities Live E2E Smoke (Slices 9-14) ---
echo "==> [5b/6] Running live v0.3 control-plane API E2E smoke (Slices 9-14: Approvals, Skillshare, Freshness, Lanes, Synthesis, Share Link, rrweb, Bug-to-AI, Team Bots, Trust Proof, Doc Check, Release/Rollback)"

# Verify Bug Ball SDK has ZERO replay recorder code before rrweb_replay is enabled
if grep -q "REPLAY_WINDOW_MS" "${SDK_BODY}"; then
  echo "FAIL: bug-ball sdk unexpectedly emitted replay recorder while rrweb_replay is disabled" >&2
  exit 1
fi

for cap in ssh_secret_proxy high_risk_approval skillshare_sync context_freshness file_lane_guard hybrid_synthesis shareable_review_link rrweb_replay bug_to_ai_fix team_bots trust_proof_card doc_check release_gate_rollback; do
  CAP_RESP="${TMP_DIR}/cap-${cap}.json"
  CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${CAP_RESP}" -w "%{http_code}" \
    -X PATCH \
    -H "Host: ${HOST_HDR}" \
    -H "Origin: ${ORIGIN_HDR}" \
    -H "Content-Type: application/json" \
    -d '{"enabled":true}' \
    "${BASE_URL}/api/v1/teams/${TEAM_ID}/capabilities/${cap}")"
  assert_status "${CODE}" "200" "enable-cap-${cap}" "${CAP_RESP}"
done

# Invite and join a second human developer (dev@hymn.dev) for ACL / approval / collision smoke
INV_RESP="${TMP_DIR}/invite.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${INV_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d '{"maxUses":5,"expiresInHours":24}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/invites")"
assert_status "${CODE}" "201" "create-invite-v03" "${INV_RESP}"
INV_CODE="$(python3 -c "import json; print(json.load(open('${INV_RESP}'))['code'])")"

DEV_COOKIE_JAR="${TMP_DIR}/dev-cookies.txt"
DEV_REG_RESP="${TMP_DIR}/dev-reg.json"
CODE="$(curl -sS -c "${DEV_COOKIE_JAR}" -o "${DEV_REG_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d "{\"email\":\"dev@hymn.dev\",\"displayName\":\"Smoke Dev\",\"password\":\"dev-password-123\",\"inviteCode\":\"${INV_CODE}\"}" \
  "${BASE_URL}/api/v1/auth/register")"
assert_status "${CODE}" "201" "register-dev-user" "${DEV_REG_RESP}"

MEMBERS_RESP="${TMP_DIR}/team-members-v03.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${MEMBERS_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/members")"
assert_status "${CODE}" "200" "list-team-members-v03" "${MEMBERS_RESP}"
DEV_MEMBER_ID="$(python3 -c "import json; d=json.load(open('${MEMBERS_RESP}')); print([m['id'] for m in d['items'] if m.get('email')=='dev@hymn.dev'][0])")"

# Slice 9: F2.6 High-Risk Approval (approve ACL -> 202 pending -> self-approve 403 -> owner reject -> execute 409)
SSH_RES_RESP="${TMP_DIR}/ssh-resource.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${SSH_RES_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d '{"name":"smoke-stage-ssh","kind":"ssh","parentPath":"/team/resources/staging","targetHost":"127.0.0.1","targetPort":22,"targetUser":"deploy","secret":"smoke-ssh-private-key-placeholder"}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/resources")"
assert_status "${CODE}" "201" "create-ssh-resource" "${SSH_RES_RESP}"
SSH_RES_ID="$(python3 -c "import json; print(json.load(open('${SSH_RES_RESP}'))['id'])")"
SSH_NODE_ID="$(python3 -c "import json; print(json.load(open('${SSH_RES_RESP}'))['permissionNodeId'])")"

ACL_OV2="${TMP_DIR}/acl-ov2.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${ACL_OV2}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/acl/overview")"
assert_status "${CODE}" "200" "acl-overview-v03" "${ACL_OV2}"
TEAM_ROOT_NODE_ID="$(python3 -c "import json; d=json.load(open('${ACL_OV2}')); print([n['id'] for n in d['nodes'] if n['path']=='/team'][0])")"
CODE_NODE_ID="$(python3 -c "import json; d=json.load(open('${ACL_OV2}')); print([n['id'] for n in d['nodes'] if n['path']=='/team/code'][0])")"

# Grant dev read on /team, use on /team/code, and approve on the SSH resource node
for entry in \
  "{\"nodeId\":\"${TEAM_ROOT_NODE_ID}\",\"subjectType\":\"member\",\"memberId\":\"${DEV_MEMBER_ID}\",\"permission\":\"read\"}" \
  "{\"nodeId\":\"${CODE_NODE_ID}\",\"subjectType\":\"member\",\"memberId\":\"${DEV_MEMBER_ID}\",\"permission\":\"use\"}" \
  "{\"nodeId\":\"${SSH_NODE_ID}\",\"subjectType\":\"member\",\"memberId\":\"${DEV_MEMBER_ID}\",\"permission\":\"approve\"}"; do
  CODE="$(curl -sS -b "${COOKIE_JAR}" -o /dev/null -w "%{http_code}" \
    -X PUT \
    -H "Host: ${HOST_HDR}" \
    -H "Origin: ${ORIGIN_HDR}" \
    -H "Content-Type: application/json" \
    -d "${entry}" \
    "${BASE_URL}/api/v1/teams/${TEAM_ID}/acl/entries")"
  assert_status "${CODE}" "200" "grant-dev-acl-entry"
done

APPR_PEND="${TMP_DIR}/approval-pending.json"
CODE="$(curl -sS -b "${DEV_COOKIE_JAR}" -o "${APPR_PEND}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d '{"command":"systemctl restart app","requesterHarness":"claude_code","timeoutSeconds":300}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/resources/${SSH_RES_ID}/ssh/exec")"
assert_status "${CODE}" "202" "ssh-approval-queued-202" "${APPR_PEND}"
APPR_ID="$(python3 -c "import json; d=json.load(open('${APPR_PEND}')); assert d['code']=='APPROVAL_REQUIRED'; print(d['approvalRequest']['id'])")"

# Dev cannot self-approve
CODE="$(curl -sS -b "${DEV_COOKIE_JAR}" -o /dev/null -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d '{"decision":"approve"}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/approvals/${APPR_ID}/decide")"
assert_status "${CODE}" "403" "approval-self-approve-denied"

# Triage inbox surfaces pending approval to owner
TRIAGE1="${TMP_DIR}/triage1.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${TRIAGE1}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/triage")"
assert_status "${CODE}" "200" "triage-inbox-approval" "${TRIAGE1}"
python3 - "${TRIAGE1}" "${APPR_ID}" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d["pendingApprovalsCount"] >= 1, d
assert any(i["kind"] == "approval" and i["targetId"] == sys.argv[2] for i in d["items"]), d
PY

# Owner rejects -> subsequent execute returns 409
CODE="$(curl -sS -b "${COOKIE_JAR}" -o /dev/null -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d '{"decision":"reject","note":"Smoke reject"}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/approvals/${APPR_ID}/decide")"
assert_status "${CODE}" "200" "approval-owner-reject"

CODE="$(curl -sS -b "${DEV_COOKIE_JAR}" -o /dev/null -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d '{}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/approvals/${APPR_ID}/execute")"
assert_status "${CODE}" "409" "approval-rejected-execute-409"

# Slice 10: F1.6 Skillshare Sync + F7.5 Context Freshness
CODE="$(curl -sS -b "${COOKIE_JAR}" -o /dev/null -w "%{http_code}" \
  -X PUT \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d '{"sourceDir":".skillshare","targets":["claude_code","codex"],"rulesReadonlyLocked":true,"manifest":{"skills":[{"name":"bad","path":"skills/bad.md","content":"sk-ant-api03-1234567890abcdefghijklmnop"}]}}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/skillshare/config")"
assert_status "${CODE}" "403" "skillshare-secret-blocked"

CODE="$(curl -sS -b "${COOKIE_JAR}" -o /dev/null -w "%{http_code}" \
  -X PUT \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d '{"sourceDir":".skillshare","targets":["claude_code","codex","local_ide"],"rulesReadonlyLocked":true,"manifest":{"skills":[{"name":"lint","path":"skills/lint.md","content":"Run make verify before PR."}]}}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/skillshare/config")"
assert_status "${CODE}" "200" "skillshare-upsert-clean"

CODE="$(curl -sS -b "${COOKIE_JAR}" -o /dev/null -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d '{"commitSha":"abc1234"}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/skillshare/sync")"
assert_status "${CODE}" "200" "skillshare-sync"

FRESH_SCAN="${TMP_DIR}/freshness-scan.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${FRESH_SCAN}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d '{"latestCommitSha":"def5678","existingFiles":["apps/server/internal/api/server.go"],"changedFilesSinceVerified":["apps/server/internal/api/server.go"],"docs":[{"docPath":"CLAUDE.md","content":"See `apps/server/internal/api/server.go`","verifiedAtCommitSha":"abc1234"}]}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/context-freshness/scan")"
assert_status "${CODE}" "200" "freshness-scan" "${FRESH_SCAN}"
FRESH_DOC_ID="$(python3 -c "import json; d=json.load(open('${FRESH_SCAN}')); assert d['docs'][0]['status']=='stale', d; print(d['docs'][0]['id'])")"

CODE="$(curl -sS -b "${COOKIE_JAR}" -o /dev/null -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d '{"markVerified":true,"latestCommitSha":"def5678"}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/context-freshness/docs/${FRESH_DOC_ID}/sync")"
assert_status "${CODE}" "200" "freshness-sync-doc"

CODE="$(curl -sS -b "${COOKIE_JAR}" -o /dev/null -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d "{\"docId\":\"${FRESH_DOC_ID}\",\"ruleText\":\"Never import net/http in internal/acl\",\"targetLinter\":\"golangci_lint\",\"violationCount\":3}" \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/context-freshness/distill-lint")"
assert_status "${CODE}" "201" "freshness-distill-lint"

# Slice 11: F3.6 File-Lane Guardrails + F4.6 Hybrid Synthesis + F4.7 Shareable Review Link
CODE="$(curl -sS -b "${COOKIE_JAR}" -o /dev/null -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d '{"branchName":"feat/owner-pay","paths":["apps/server/internal/api/pay.go"]}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/file-lanes/heartbeat")"
assert_status "${CODE}" "200" "file-lane-owner-hb"

LANE_COLL="${TMP_DIR}/lane-coll.json"
CODE="$(curl -sS -b "${DEV_COOKIE_JAR}" -o "${LANE_COLL}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d '{"branchName":"feat/dev-pay","paths":["apps/server/internal/api/pay.go"]}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/file-lanes/heartbeat")"
assert_status "${CODE}" "200" "file-lane-dev-collision" "${LANE_COLL}"
python3 - "${LANE_COLL}" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert len(d["collisions"]) >= 1 and len(d["avoidancePrompts"]) >= 1, d
PY

TOPIC2_RESP="${TMP_DIR}/topic2.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${TOPIC2_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d '{"title":"v0.3 Synthesis & Share","baseBranch":"main"}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/arena/topics")"
assert_status "${CODE}" "201" "create-topic-v03" "${TOPIC2_RESP}"
TOPIC2_ID="$(python3 -c "import json; print(json.load(open('${TOPIC2_RESP}'))['id'])")"

C1_ID="$(curl -sS -b "${COOKIE_JAR}" -H "Host: ${HOST_HDR}" -H "Origin: ${ORIGIN_HDR}" -H "Content-Type: application/json" \
  -d '{"label":"Layout A","branchName":"arena/v03-a","launchDesk":false}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/arena/topics/${TOPIC2_ID}/candidates" | python3 -c "import json,sys; print(json.load(sys.stdin)['id'])")"
C2_ID="$(curl -sS -b "${COOKIE_JAR}" -H "Host: ${HOST_HDR}" -H "Origin: ${ORIGIN_HDR}" -H "Content-Type: application/json" \
  -d '{"label":"Motion B","branchName":"arena/v03-b","launchDesk":false}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/arena/topics/${TOPIC2_ID}/candidates" | python3 -c "import json,sys; print(json.load(sys.stdin)['id'])")"
PIN1_ID="$(curl -sS -b "${COOKIE_JAR}" -H "Host: ${HOST_HDR}" -H "Origin: ${ORIGIN_HDR}" -H "Content-Type: application/json" \
  -d '{"xPct":20,"yPct":25,"body":"Keep header layout"}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/arena/candidates/${C1_ID}/pins" | python3 -c "import json,sys; print(json.load(sys.stdin)['id'])")"
PIN2_ID="$(curl -sS -b "${COOKIE_JAR}" -H "Host: ${HOST_HDR}" -H "Origin: ${ORIGIN_HDR}" -H "Content-Type: application/json" \
  -d '{"xPct":60,"yPct":55,"body":"Keep checkout transition"}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/arena/candidates/${C2_ID}/pins" | python3 -c "import json,sys; print(json.load(sys.stdin)['id'])")"

SYNTH_RESP="${TMP_DIR}/synth.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${SYNTH_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d "{\"label\":\"Hybrid Final\",\"pinIds\":[\"${PIN1_ID}\",\"${PIN2_ID}\"],\"harnessType\":\"claude_code\"}" \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/arena/topics/${TOPIC2_ID}/synthesize")"
assert_status "${CODE}" "201" "hybrid-synthesize" "${SYNTH_RESP}"
HYBRID_CAND_ID="$(python3 -c "import json; d=json.load(open('${SYNTH_RESP}')); assert d['candidate']['branchName'].startswith('hybrid/'), d; print(d['candidate']['id'])")"

SHARE_RESP="${TMP_DIR}/share-link.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${SHARE_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  -H "Origin: ${ORIGIN_HDR}" \
  -H "Content-Type: application/json" \
  -d '{"label":"Client Review","ttlHours":24,"accessCode":"4829","allowPins":true,"allowVotes":true}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/arena/topics/${TOPIC2_ID}/share-links")"
assert_status "${CODE}" "201" "create-share-link" "${SHARE_RESP}"
SHARE_LINK_ID="$(python3 -c "import json; print(json.load(open('${SHARE_RESP}'))['link']['id'])")"
SHARE_TOKEN="$(python3 -c "import json; print(json.load(open('${SHARE_RESP}'))['shareToken'])")"

# Public /review/<token> serves SPA HTML
PUB_SPA="${TMP_DIR}/pub-spa.html"
CODE="$(curl -sS -o "${PUB_SPA}" -w "%{http_code}" -H "Host: ${HOST_HDR}" "${BASE_URL}/review/${SHARE_TOKEN}")"
assert_status "${CODE}" "200" "public-review-spa-route" "${PUB_SPA}"
grep -q '<div id="root">' "${PUB_SPA}" || { echo "FAIL: /review/<token> missing SPA root" >&2; exit 1; }

# Wrong code -> 403, valid code -> guestToken -> read/pin/vote -> revoke -> 404
CODE="$(curl -sS -o /dev/null -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" -H "Content-Type: application/json" \
  -d '{"accessCode":"0000","guestName":"External Reviewer"}' \
  "${BASE_URL}/api/v1/public/review/${SHARE_TOKEN}/verify")"
assert_status "${CODE}" "403" "public-review-wrong-code"

GUEST_VERIFY="${TMP_DIR}/guest-verify.json"
CODE="$(curl -sS -o "${GUEST_VERIFY}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" -H "Content-Type: application/json" \
  -d '{"accessCode":"4829","guestName":"External Reviewer"}' \
  "${BASE_URL}/api/v1/public/review/${SHARE_TOKEN}/verify")"
assert_status "${CODE}" "200" "public-review-verify" "${GUEST_VERIFY}"
GUEST_TOKEN="$(python3 -c "import json; print(json.load(open('${GUEST_VERIFY}'))['guestToken'])")"

PUB_TOPIC="${TMP_DIR}/pub-topic.json"
CODE="$(curl -sS -o "${PUB_TOPIC}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" -H "Authorization: Bearer ${GUEST_TOKEN}" \
  "${BASE_URL}/api/v1/public/review/${SHARE_TOKEN}")"
assert_status "${CODE}" "200" "public-review-get" "${PUB_TOPIC}"
python3 - "${PUB_TOPIC}" "${TEAM_ID}" <<'PY'
import json, sys
raw = open(sys.argv[1]).read()
assert sys.argv[2] not in raw, "teamId leaked into public review response"
d = json.load(open(sys.argv[1]))
assert len(d["candidates"]) >= 3, d
PY

CODE="$(curl -sS -o /dev/null -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" -H "Authorization: Bearer ${GUEST_TOKEN}" -H "Content-Type: application/json" \
  -d "{\"candidateId\":\"${C1_ID}\",\"xPct\":50,\"yPct\":50,\"body\":\"Looks crisp\"}" \
  "${BASE_URL}/api/v1/public/review/${SHARE_TOKEN}/pins")"
assert_status "${CODE}" "201" "public-review-guest-pin"

CODE="$(curl -sS -o /dev/null -w "%{http_code}" \
  -X PUT -H "Host: ${HOST_HDR}" -H "Authorization: Bearer ${GUEST_TOKEN}" -H "Content-Type: application/json" \
  -d "{\"candidateId\":\"${C1_ID}\",\"voted\":true}" \
  "${BASE_URL}/api/v1/public/review/${SHARE_TOKEN}/vote")"
assert_status "${CODE}" "200" "public-review-guest-vote"

CODE="$(curl -sS -b "${COOKIE_JAR}" -o /dev/null -w "%{http_code}" \
  -X DELETE -H "Host: ${HOST_HDR}" -H "Origin: ${ORIGIN_HDR}" \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/arena/topics/${TOPIC2_ID}/share-links/${SHARE_LINK_ID}")"
assert_status "${CODE}" "204" "revoke-share-link"

CODE="$(curl -sS -o /dev/null -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" -H "Authorization: Bearer ${GUEST_TOKEN}" \
  "${BASE_URL}/api/v1/public/review/${SHARE_TOKEN}")"
assert_status "${CODE}" "404" "revoked-share-link-fail-closed"

# Verify shareToken is NEVER logged verbatim in Hymn container access logs
HYMN_CID="$(run_compose -f "${BASE_COMPOSE}" -f "${DEV_DB_COMPOSE}" ps -q hymn)"
if docker logs "${HYMN_CID}" 2>&1 | grep -Fq "${SHARE_TOKEN}"; then
  echo "FAIL: plaintext shareToken leaked into hymn container logs" >&2
  exit 1
fi

# Slice 12: F5.3 rrweb 60s Replay & Redaction + F5.4 Bug-to-AI Fix
SDK_RRWEB="${TMP_DIR}/bug-sdk-rrweb.js"
CODE="$(curl -sS -o "${SDK_RRWEB}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" \
  "${BASE_URL}/api/v1/bug-ball/sdk.js?teamId=${TEAM_ID}&slug=${CAND_A_SLUG}")"
assert_status "${CODE}" "200" "bug-ball-sdk-rrweb-on" "${SDK_RRWEB}"
grep -q "REPLAY_WINDOW_MS" "${SDK_RRWEB}" || { echo "FAIL: rrweb_replay=on SDK missing recorder" >&2; exit 1; }

BUG_RRWEB="${TMP_DIR}/bug-rrweb.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${BUG_RRWEB}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" -H "Origin: ${ORIGIN_HDR}" -H "Content-Type: application/json" \
  -d '{"title":"Checkout crash with replay","branchName":"arena/v03-a","replayEventsJson":"[{\"timestamp\":1000,\"type\":\"input\",\"data\":{\"inputType\":\"password\",\"value\":\"super-secret-pw\"}},{\"timestamp\":2500,\"type\":\"network\",\"data\":{\"url\":\"https://api.example.com/pay?token=secret123\",\"status\":500}}]"}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/bugs")"
assert_status "${CODE}" "201" "create-bug-with-rrweb" "${BUG_RRWEB}"
BUG_RRWEB_ID="$(python3 -c "import json; print(json.load(open('${BUG_RRWEB}'))['id'])")"
python3 - "${BUG_RRWEB}" <<'PY'
import json, sys
raw = open(sys.argv[1]).read()
assert "super-secret-pw" not in raw and "secret123" not in raw, raw
d = json.load(open(sys.argv[1]))
assert d["replayEventCount"] == 2 and d["replayDurationMs"] == 1500, d
PY

AIFIX_RESP="${TMP_DIR}/bug-aifix.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${AIFIX_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" -H "Origin: ${ORIGIN_HDR}" -H "Content-Type: application/json" \
  -d '{"harnessType":"claude_code","launchDesk":false,"instructions":"Add idempotency check"}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/bugs/${BUG_RRWEB_ID}/ai-fix")"
assert_status "${CODE}" "200" "bug-handoff-ai-fix" "${AIFIX_RESP}"
python3 - "${AIFIX_RESP}" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d["branchName"].startswith("fix/bug-"), d
assert d["bug"]["aiFixStatus"] == "queued", d
PY

CODE="$(curl -sS -b "${COOKIE_JAR}" -o /dev/null -w "%{http_code}" \
  -X PATCH -H "Host: ${HOST_HDR}" -H "Origin: ${ORIGIN_HDR}" -H "Content-Type: application/json" \
  -d '{"status":"ready_for_retest","previewUrl":"https://fix-preview.example.com"}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/bugs/${BUG_RRWEB_ID}/ai-fix")"
assert_status "${CODE}" "200" "bug-aifix-ready-retest"

# Slice 13: F8.1 Team Bots as Members + Rules Lock + Conflict Snapshot + Rule Proposal
BOT_RESP="${TMP_DIR}/bot.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${BOT_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" -H "Origin: ${ORIGIN_HDR}" -H "Content-Type: application/json" \
  -d '{"displayName":"Maintenance Bot","slug":"maint-bot","harnessType":"codex","monthlyBudgetCents":5000,"rulesReadonlyLocked":true}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/bots")"
assert_status "${CODE}" "201" "create-team-bot" "${BOT_RESP}"
BOT_ID="$(python3 -c "import json; print(json.load(open('${BOT_RESP}'))['memberId'])")"

# Bot can NEVER be promoted to Team Owner
CODE="$(curl -sS -b "${COOKIE_JAR}" -o /dev/null -w "%{http_code}" \
  -X PATCH -H "Host: ${HOST_HDR}" -H "Origin: ${ORIGIN_HDR}" -H "Content-Type: application/json" \
  -d '{"isOwner":true}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/members/${BOT_ID}/owner")"
assert_status "${CODE}" "409" "bot-owner-promotion-blocked"

# Rules read-only lock blocks bot job targeting CLAUDE.md
CODE="$(curl -sS -b "${COOKIE_JAR}" -o /dev/null -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" -H "Origin: ${ORIGIN_HDR}" -H "Content-Type: application/json" \
  -d "{\"botMemberId\":\"${BOT_ID}\",\"title\":\"Edit rules\",\"targetPaths\":[\"CLAUDE.md\"]}" \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/bot-jobs")"
assert_status "${CODE}" "403" "bot-rules-lock-blocked"

JOB_RESP="${TMP_DIR}/bot-job.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${JOB_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" -H "Origin: ${ORIGIN_HDR}" -H "Content-Type: application/json" \
  -d "{\"botMemberId\":\"${BOT_ID}\",\"title\":\"Add refund unit test\",\"priority\":\"high\",\"targetPaths\":[\"apps/server/internal/api/refund_test.go\"]}" \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/bot-jobs")"
assert_status "${CODE}" "201" "create-bot-job" "${JOB_RESP}"
JOB_ID="$(python3 -c "import json; print(json.load(open('${JOB_RESP}'))['id'])")"

CODE="$(curl -sS -b "${COOKIE_JAR}" -o /dev/null -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" -H "Origin: ${ORIGIN_HDR}" -H "Content-Type: application/json" \
  -d '{}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/bot-jobs/${JOB_ID}/start")"
assert_status "${CODE}" "200" "start-bot-job"

JOB_DONE="${TMP_DIR}/bot-job-conflict.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${JOB_DONE}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" -H "Origin: ${ORIGIN_HDR}" -H "Content-Type: application/json" \
  -d '{"hasConflict":true,"conflictDetail":"merge conflict on refund_test.go","touchedPaths":["apps/server/internal/api/refund_test.go"],"untrackedFiles":[".env","patch.txt"]}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/bot-jobs/${JOB_ID}/complete")"
assert_status "${CODE}" "200" "complete-bot-job-conflict-handoff" "${JOB_DONE}"
python3 - "${JOB_DONE}" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d["outcome"] == "conflict_handoff" and d["job"]["status"] == "conflict_handoff", d
assert d.get("snapshot") and ".env" not in d["snapshot"].get("untrackedFiles", []), d
PY

PROP_RESP="${TMP_DIR}/rule-prop.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${PROP_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" -H "Origin: ${ORIGIN_HDR}" -H "Content-Type: application/json" \
  -d "{\"botMemberId\":\"${BOT_ID}\",\"jobId\":\"${JOB_ID}\",\"targetFile\":\"CLAUDE.md\",\"summary\":\"Document idempotency guard for refunds\"}" \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/rule-proposals")"
assert_status "${CODE}" "201" "create-rule-proposal" "${PROP_RESP}"
PROP_ID="$(python3 -c "import json; print(json.load(open('${PROP_RESP}'))['id'])")"

CODE="$(curl -sS -b "${COOKIE_JAR}" -o /dev/null -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" -H "Origin: ${ORIGIN_HDR}" -H "Content-Type: application/json" \
  -d '{"decision":"accept","note":"Good guardrail"}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/rule-proposals/${PROP_ID}/decide")"
assert_status "${CODE}" "200" "accept-rule-proposal"

# Slice 14: F3.7 Trust Proof Card + F6.4 Doc Check Gate + F6.5 Release Gate & Rollback
PIPE_V03="${TMP_DIR}/pipeline-v03.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${PIPE_V03}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" -H "Origin: ${ORIGIN_HDR}" -H "Content-Type: application/json" \
  -d '{"branchName":"feat/v03-release","baseBranch":"main"}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/pipelines")"
assert_status "${CODE}" "201" "create-pipeline-v03" "${PIPE_V03}"
PIPE_V03_ID="$(python3 -c "import json; d=json.load(open('${PIPE_V03}')); keys=[s['stageKey'] for s in d['stages']]; assert 'doc_check' in keys and 'trust_proof' in keys and 'release_approval' in keys, keys; print(d['id'])")"

DOC_RULE="${TMP_DIR}/doc-rule.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${DOC_RULE}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" -H "Origin: ${ORIGIN_HDR}" -H "Content-Type: application/json" \
  -d '{"name":"OpenAPI requires docs","sourceGlob":"contracts/**","requiredDocGlobs":["docs/**"],"enforcement":"block","enabled":true}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/pipelines/doc-check/rules")"
assert_status "${CODE}" "201" "create-doc-check-rule" "${DOC_RULE}"

DOC_DENIED="${TMP_DIR}/doc-evidence-required.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${DOC_DENIED}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" -H "Origin: ${ORIGIN_HDR}" -H "Content-Type: application/json" \
  -d "{\"runId\":\"${PIPE_V03_ID}\",\"branchName\":\"feat/v03-release\",\"commitSha\":\"abcdef1\",\"enforcement\":\"block\",\"changedFiles\":[\"contracts/openapi.yaml\"],\"docs\":[{\"path\":\"docs/api.md\",\"content\":\"# API\\n[Broken]()\"}]}" \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/pipelines/doc-check/run")"
assert_status "${CODE}" "400" "doc-check-requires-repository-evidence" "${DOC_DENIED}"
python3 - "${DOC_DENIED}" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d["code"] == "INVALID_ARGUMENT" and "repository-backed diff" in d["message"], d
PY

PROOF_RESP="${TMP_DIR}/proof-card.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${PROOF_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" -H "Origin: ${ORIGIN_HDR}" -H "Content-Type: application/json" \
  -d "{\"pipelineRunId\":\"${PIPE_V03_ID}\",\"branchName\":\"feat/v03-release\",\"commitSha\":\"abcdef1\",\"builderEngine\":\"claude_code\",\"acceptanceCriteria\":[{\"name\":\"Build reviewed\",\"status\":\"passed\"}]}" \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/proof-cards")"
assert_status "${CODE}" "201" "generate-trust-proof-card" "${PROOF_RESP}"
python3 - "${PROOF_RESP}" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d["verifierEngine"] == "codex" and d["heterogeneousVerified"] is True, d
assert d["qaSignals"]["docCheckStatus"] == "unknown" and d["overallStatus"] == "attention_required", d
PY

PENDING_RELEASE="${TMP_DIR}/release-with-pending-stages.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${PENDING_RELEASE}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" -H "Origin: ${ORIGIN_HDR}" -H "Content-Type: application/json" \
  -d "{\"pipelineRunId\":\"${PIPE_V03_ID}\",\"targetEnvironment\":\"production\",\"versionTag\":\"gate-check\",\"commitSha\":\"abcdef1\",\"branchName\":\"feat/v03-release\",\"imageOrArtifactRef\":\"ghcr.io/hymn/app:gate-check\"}" \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/releases")"
assert_status "${CODE}" "201" "create-release-with-pending-stages" "${PENDING_RELEASE}"
PENDING_RELEASE_ID="$(python3 -c "import json; print(json.load(open('${PENDING_RELEASE}'))['id'])")"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${PENDING_RELEASE}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" -H "Origin: ${ORIGIN_HDR}" -H "Content-Type: application/json" \
  -d '{"decision":"approve"}' "${BASE_URL}/api/v1/teams/${TEAM_ID}/releases/${PENDING_RELEASE_ID}/decide")"
assert_status "${CODE}" "409" "release-blocked-by-prerequisites" "${PENDING_RELEASE}"
python3 - "${PENDING_RELEASE}" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d["code"] == "CONFLICT" and "prerequisite pipeline stage" in d["message"], d
PY

REL1_RESP="${TMP_DIR}/rel1.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${REL1_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" -H "Origin: ${ORIGIN_HDR}" -H "Content-Type: application/json" \
  -d '{"targetEnvironment":"production","versionTag":"v0.3.0-rc1","commitSha":"abcdef1","branchName":"main","imageOrArtifactRef":"ghcr.io/hymn/app:v0.3.0-rc1"}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/releases")"
assert_status "${CODE}" "201" "create-release-v1" "${REL1_RESP}"
REL1_ID="$(python3 -c "import json; d=json.load(open('${REL1_RESP}')); assert d['status']=='waiting_approval', d; print(d['id'])")"

CODE="$(curl -sS -b "${COOKIE_JAR}" -o /dev/null -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" -H "Origin: ${ORIGIN_HDR}" -H "Content-Type: application/json" \
  -d '{"decision":"approve","note":"Ship v0.3.0-rc1"}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/releases/${REL1_ID}/decide")"
assert_status "${CODE}" "200" "approve-release-v1"

REL2_RESP="${TMP_DIR}/rel2.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${REL2_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" -H "Origin: ${ORIGIN_HDR}" -H "Content-Type: application/json" \
  -d '{"targetEnvironment":"production","versionTag":"v0.3.0-rc2","commitSha":"abcdef2","branchName":"main","imageOrArtifactRef":"ghcr.io/hymn/app:v0.3.0-rc2"}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/releases")"
assert_status "${CODE}" "201" "create-release-v2" "${REL2_RESP}"
REL2_ID="$(python3 -c "import json; print(json.load(open('${REL2_RESP}'))['id'])")"

CODE="$(curl -sS -b "${COOKIE_JAR}" -o /dev/null -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" -H "Origin: ${ORIGIN_HDR}" -H "Content-Type: application/json" \
  -d '{"decision":"approve","note":"Ship v0.3.0-rc2"}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/releases/${REL2_ID}/decide")"
assert_status "${CODE}" "200" "approve-release-v2"

ROLLBACK_RESP="${TMP_DIR}/rollback.json"
CODE="$(curl -sS -b "${COOKIE_JAR}" -o "${ROLLBACK_RESP}" -w "%{http_code}" \
  -H "Host: ${HOST_HDR}" -H "Origin: ${ORIGIN_HDR}" -H "Content-Type: application/json" \
  -d '{"reason":"Smoke rollback verification"}' \
  "${BASE_URL}/api/v1/teams/${TEAM_ID}/releases/${REL2_ID}/rollback")"
assert_status "${CODE}" "200" "rollback-release-v2" "${ROLLBACK_RESP}"
python3 - "${ROLLBACK_RESP}" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d["rolledBack"]["status"] == "rolled_back", d
assert d["restored"]["status"] == "released" and d["restored"]["versionTag"] == "v0.3.0-rc1", d
assert d["restored"]["isActive"] and not d["rolledBack"]["isActive"], d
PY
echo "    v0.3 Control-plane API E2E flow OK (Slices 9-14)"

if [[ "${RUN_PG_INTEGRATION}" == "1" ]]; then
  echo "==> [6/6] Running Go PostgreSQL 17 integration & migration suite (./internal/store)"
  PG_CID="$(run_compose -f "${BASE_COMPOSE}" -f "${DEV_DB_COMPOSE}" ps -q postgres)"
  docker exec "${PG_CID}" psql -U "${POSTGRES_USER}" -d postgres -c "DROP DATABASE IF EXISTS hymn_test;" >/dev/null
  docker exec "${PG_CID}" psql -U "${POSTGRES_USER}" -d postgres -c "CREATE DATABASE hymn_test;" >/dev/null
  HYMN_TEST_DATABASE_URL="postgres://${POSTGRES_USER}:${POSTGRES_PASSWORD}@127.0.0.1:${POSTGRES_PORT}/hymn_test?sslmode=disable" \
  HYMN_TEST_CLEAN_DB=1 \
    go test -C "${REPO_ROOT}/apps/server" -count=1 -v ./internal/store
else
  echo "==> [6/6] Skipping Go PG integration suite (RUN_PG_INTEGRATION=${RUN_PG_INTEGRATION})"
fi

echo "==> ALL SMOKE CHECKS PASSED"
