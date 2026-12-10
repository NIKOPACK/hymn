-- name: CreateApprovalRequest :one
INSERT INTO hymn.approval_requests (
    team_id,
    resource_id,
    resource_name,
    permission_node_path,
    kind,
    requester_member_id,
    workspace_id,
    requester_harness,
    action_summary,
    request_payload_json,
    status,
    timeout_seconds,
    expires_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, 'pending', $11, $12)
RETURNING id,
          team_id,
          resource_id,
          resource_name,
          permission_node_path,
          kind,
          requester_member_id,
          workspace_id,
          requester_harness,
          action_summary,
          request_payload_json,
          status,
          timeout_seconds,
          expires_at,
          decided_by_member_id,
          decision_note,
          decided_at,
          executed_at,
          execution_status,
          execution_result_json,
          created_at,
          updated_at;

-- name: ListApprovalRequests :many
SELECT ar.id,
       ar.team_id,
       ar.resource_id,
       ar.resource_name,
       ar.permission_node_path,
       ar.kind,
       ar.requester_member_id,
       COALESCE(ru.display_name, CASE WHEN rtm.member_type = 'bot' THEN 'Bot' ELSE '' END)::text AS requester_name,
       ar.workspace_id,
       ar.requester_harness,
       ar.action_summary,
       ar.request_payload_json,
       ar.status,
       ar.timeout_seconds,
       ar.expires_at,
       ar.decided_by_member_id,
       COALESCE(du.display_name, CASE WHEN dtm.member_type = 'bot' THEN 'Bot' ELSE '' END)::text AS decided_by_name,
       ar.decision_note,
       ar.decided_at,
       ar.executed_at,
       ar.execution_status,
       ar.execution_result_json,
       ar.created_at,
       ar.updated_at
FROM hymn.approval_requests ar
LEFT JOIN hymn.team_members rtm ON rtm.id = ar.requester_member_id
LEFT JOIN hymn.users ru ON ru.id = rtm.user_id
LEFT JOIN hymn.team_members dtm ON dtm.id = ar.decided_by_member_id
LEFT JOIN hymn.users du ON du.id = dtm.user_id
WHERE ar.team_id = $1
  AND (sqlc.narg('status')::text IS NULL OR ar.status = sqlc.narg('status')::text)
ORDER BY ar.created_at DESC, ar.id ASC;

-- name: GetApprovalRequest :one
SELECT ar.id,
       ar.team_id,
       ar.resource_id,
       ar.resource_name,
       ar.permission_node_path,
       ar.kind,
       ar.requester_member_id,
       COALESCE(ru.display_name, CASE WHEN rtm.member_type = 'bot' THEN 'Bot' ELSE '' END)::text AS requester_name,
       ar.workspace_id,
       ar.requester_harness,
       ar.action_summary,
       ar.request_payload_json,
       ar.status,
       ar.timeout_seconds,
       ar.expires_at,
       ar.decided_by_member_id,
       COALESCE(du.display_name, CASE WHEN dtm.member_type = 'bot' THEN 'Bot' ELSE '' END)::text AS decided_by_name,
       ar.decision_note,
       ar.decided_at,
       ar.executed_at,
       ar.execution_status,
       ar.execution_result_json,
       ar.created_at,
       ar.updated_at
FROM hymn.approval_requests ar
LEFT JOIN hymn.team_members rtm ON rtm.id = ar.requester_member_id
LEFT JOIN hymn.users ru ON ru.id = rtm.user_id
LEFT JOIN hymn.team_members dtm ON dtm.id = ar.decided_by_member_id
LEFT JOIN hymn.users du ON du.id = dtm.user_id
WHERE ar.team_id = $1 AND ar.id = $2;

-- name: GetApprovalRequestForUpdate :one
SELECT id,
       team_id,
       resource_id,
       resource_name,
       permission_node_path,
       kind,
       requester_member_id,
       workspace_id,
       requester_harness,
       action_summary,
       request_payload_json,
       status,
       timeout_seconds,
       expires_at,
       decided_by_member_id,
       decision_note,
       decided_at,
       executed_at,
       execution_status,
       execution_result_json,
       created_at,
       updated_at
FROM hymn.approval_requests
WHERE team_id = $1 AND id = $2
FOR UPDATE;

-- name: ExpireStaleApprovalRequests :many
UPDATE hymn.approval_requests
SET status = 'expired',
    request_payload_json = '{}',
    updated_at = now()
WHERE team_id = $1
  AND status IN ('pending', 'approved')
  AND expires_at <= $2
RETURNING id,
          team_id,
          resource_id,
          resource_name,
          permission_node_path,
          kind,
          requester_member_id,
          workspace_id,
          requester_harness,
          action_summary,
          request_payload_json,
          status,
          timeout_seconds,
          expires_at,
          decided_by_member_id,
          decision_note,
          decided_at,
          executed_at,
          execution_status,
          execution_result_json,
          created_at,
          updated_at;

-- name: MarkApprovalRequestExpiredByID :one
UPDATE hymn.approval_requests
SET status = 'expired',
    request_payload_json = '{}',
    updated_at = now()
WHERE team_id = $1 AND id = $2
RETURNING id;

-- name: UpdateApprovalRequestDecision :one
UPDATE hymn.approval_requests
SET status = $3,
    request_payload_json = CASE WHEN $3 = 'rejected' THEN '{}' ELSE request_payload_json END,
    decided_by_member_id = $4,
    decision_note = $5,
    decided_at = $6,
    updated_at = now()
WHERE team_id = $1 AND id = $2 AND status = 'pending'
RETURNING id;

-- name: ClaimApprovalRequestForExecution :one
UPDATE hymn.approval_requests
SET status = 'executed',
    request_payload_json = '{}',
    executed_at = $3,
    updated_at = now()
WHERE team_id = $1 AND id = $2 AND status = 'approved'
RETURNING id;

-- name: CompleteApprovalRequestExecution :one
UPDATE hymn.approval_requests
SET execution_status = $3,
    execution_result_json = $4,
    updated_at = now()
WHERE team_id = $1 AND id = $2
RETURNING id;
-- name: ListLegacyApprovalPayloads :many
SELECT id, status, request_payload_json, expires_at <= now() AS expired
FROM hymn.approval_requests
WHERE (status IN ('pending', 'approved') AND request_payload_json NOT LIKE 'v1:%')
   OR (status NOT IN ('pending', 'approved') AND request_payload_json <> '{}')
ORDER BY id
LIMIT 32 FOR UPDATE;

-- name: ProtectLegacyApprovalPayload :exec
UPDATE hymn.approval_requests
SET request_payload_json = $2, status = $3
WHERE id = $1;
