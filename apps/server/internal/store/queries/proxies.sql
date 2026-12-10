-- name: ListManagedResources :many
SELECT mr.id,
       mr.team_id,
       mr.permission_node_id,
       COALESCE(pn.path, '')::text AS permission_node_path,
       mr.name,
       mr.kind,
       mr.target_host,
       mr.target_port,
       mr.target_user,
       mr.target_database,
       mr.base_url,
       mr.encrypted_secret,
       mr.host_key_fingerprint,
       mr.policy_json,
       mr.created_by_member_id,
       mr.created_at,
       mr.updated_at
FROM hymn.managed_resources mr
LEFT JOIN hymn.permission_nodes pn ON pn.id = mr.permission_node_id
WHERE mr.team_id = $1
ORDER BY mr.created_at ASC, mr.name ASC;

-- name: GetManagedResource :one
SELECT mr.id,
       mr.team_id,
       mr.permission_node_id,
       COALESCE(pn.path, '')::text AS permission_node_path,
       mr.name,
       mr.kind,
       mr.target_host,
       mr.target_port,
       mr.target_user,
       mr.target_database,
       mr.base_url,
       mr.encrypted_secret,
       mr.host_key_fingerprint,
       mr.policy_json,
       mr.created_by_member_id,
       mr.created_at,
       mr.updated_at
FROM hymn.managed_resources mr
LEFT JOIN hymn.permission_nodes pn ON pn.id = mr.permission_node_id
WHERE mr.team_id = $1 AND mr.id = $2;

-- name: GetManagedResourceForUpdate :one
SELECT id,
       team_id,
       permission_node_id,
       name,
       kind,
       target_host,
       target_port,
       target_user,
       target_database,
       base_url,
       encrypted_secret,
       host_key_fingerprint,
       policy_json,
       created_by_member_id,
       created_at,
       updated_at
FROM hymn.managed_resources
WHERE team_id = $1 AND id = $2
FOR UPDATE;

-- name: CreateManagedResource :one
INSERT INTO hymn.managed_resources (
    team_id,
    permission_node_id,
    name,
    kind,
    target_host,
    target_port,
    target_user,
    target_database,
    base_url,
    encrypted_secret,
    host_key_fingerprint,
    policy_json,
    created_by_member_id
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
RETURNING id,
          team_id,
          permission_node_id,
          name,
          kind,
          target_host,
          target_port,
          target_user,
          target_database,
          base_url,
          encrypted_secret,
          host_key_fingerprint,
          policy_json,
          created_by_member_id,
          created_at,
          updated_at;

-- name: UpdateManagedResource :one
UPDATE hymn.managed_resources
SET name = $3,
    target_host = $4,
    target_port = $5,
    target_user = $6,
    target_database = $7,
    base_url = $8,
    encrypted_secret = $9,
    host_key_fingerprint = $10,
    policy_json = $11,
    updated_at = now()
WHERE team_id = $1 AND id = $2
RETURNING id,
          team_id,
          permission_node_id,
          name,
          kind,
          target_host,
          target_port,
          target_user,
          target_database,
          base_url,
          encrypted_secret,
          host_key_fingerprint,
          policy_json,
          created_by_member_id,
          created_at,
          updated_at;

-- name: DeleteManagedResource :execrows
DELETE FROM hymn.managed_resources
WHERE team_id = $1 AND id = $2;

-- name: InsertProxyAuditLog :one
INSERT INTO hymn.proxy_audit_logs (
    team_id,
    resource_id,
    member_id,
    kind,
    action,
    request_summary,
    decision,
    rewritten_summary,
    error_message,
    duration_ms,
    permission_node_path
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING id,
          team_id,
          resource_id,
          member_id,
          kind,
          action,
          request_summary,
          decision,
          rewritten_summary,
          error_message,
          duration_ms,
          created_at,
          permission_node_path;

-- name: ListProxyAuditLogs :many
SELECT id,
       team_id,
       resource_id,
       member_id,
       kind,
       action,
       request_summary,
       decision,
       rewritten_summary,
       error_message,
       duration_ms,
       created_at,
       permission_node_path
FROM hymn.proxy_audit_logs
WHERE team_id = $1
  AND (sqlc.narg('kind')::text IS NULL OR kind = sqlc.narg('kind')::text)
  AND (sqlc.narg('resource_id')::uuid IS NULL OR resource_id = sqlc.narg('resource_id')::uuid)
ORDER BY created_at DESC
LIMIT $2;

-- name: LockTeamSpaceForUpdate :one
SELECT id
FROM hymn.team_spaces
WHERE id = $1
FOR UPDATE;

-- name: InsertModelUsageLedger :one
INSERT INTO hymn.model_usage_ledger (
    team_id,
    member_id,
    model_name,
    provider_kind,
    input_tokens,
    output_tokens,
    cost_cents
)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id,
          team_id,
          member_id,
          model_name,
          provider_kind,
          input_tokens,
          output_tokens,
          cost_cents,
          created_at;

-- name: SumTeamMonthlyModelCost :one
SELECT COALESCE(SUM(cost_cents), 0)::bigint
FROM hymn.model_usage_ledger
WHERE team_id = $1 AND created_at >= $2;

-- name: CountTeamRecentModelRequests :one
SELECT COUNT(*)::bigint
FROM hymn.model_usage_ledger
WHERE team_id = $1 AND created_at >= $2;
