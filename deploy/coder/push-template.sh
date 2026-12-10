#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
TEMPLATE_DIR="${SCRIPT_DIR}/hymn-my-desk"
TEMPLATE_NAME="${CODER_TEMPLATE_NAME:-hymn-my-desk}"
WORKSPACE_IMAGE="${HYMN_WORKSPACE_IMAGE:-hymn-my-desk:v0.2}"

echo "==> Building My Desk workspace image (${WORKSPACE_IMAGE})..."
docker build -t "${WORKSPACE_IMAGE}" "${TEMPLATE_DIR}"

if command -v coder >/dev/null 2>&1 && [[ -n "${CODER_ACCESS_URL:-}" && -n "${CODER_SESSION_TOKEN:-}" ]]; then
  echo "==> Pushing Coder template '${TEMPLATE_NAME}' via coder CLI to ${CODER_ACCESS_URL}..."
  CODER_URL="${CODER_ACCESS_URL}" CODER_SESSION_TOKEN="${CODER_SESSION_TOKEN}" \
    coder templates push "${TEMPLATE_NAME}" \
      --directory "${TEMPLATE_DIR}" \
      --variable "workspace_image=${WORKSPACE_IMAGE}" \
      --variable "hymn_domain=${HYMN_DOMAIN:-localhost}" \
      --variable "preview_network=${HYMN_DOCKER_NETWORK:-hymn_net}" \
      --variable "enable_tls_preview=${HYMN_ENABLE_TLS_PREVIEW:-false}" \
      --yes
else
  echo "==> Pushing Coder template '${TEMPLATE_NAME}' via compose coder container..."
  docker compose -f "${REPO_ROOT}/deploy/docker-compose.yml" --profile workspaces exec -T coder \
    coder templates push "${TEMPLATE_NAME}" \
      --directory /opt/hymn/templates/hymn-my-desk \
      --variable "workspace_image=${WORKSPACE_IMAGE}" \
      --variable "hymn_domain=${HYMN_DOMAIN:-localhost}" \
      --variable "preview_network=${HYMN_DOCKER_NETWORK:-hymn_net}" \
      --variable "enable_tls_preview=${HYMN_ENABLE_TLS_PREVIEW:-false}" \
      --yes
fi

echo "==> Template '${TEMPLATE_NAME}' pushed. Hymn resolves its UUID automatically via CODER_TEMPLATE_NAME=${TEMPLATE_NAME}."
