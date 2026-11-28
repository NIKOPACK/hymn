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
print("    healthz OK:", data)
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

echo "==> [5/6] Running live v0.1 control-plane API E2E smoke (Auth, CSRF, Teams, Tasks, Arena)"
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
echo "    Control-plane API E2E flow OK"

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
