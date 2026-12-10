-- name: CreatePersonalWorkspace :one
INSERT INTO hymn.personal_workspaces (
    team_id,
    member_id,
    repo_id,
    blueprint_id,
    cloned_from_snapshot_id,
    name,
    branch_name,
    status,
    harness_type,
    harness_url,
    external_workspace_id,
    credential_mount_policy,
    direct_login_allowed,
    upstream_secrets_in_workspace,
    cpu_millicores,
    memory_mb,
    idle_timeout_minutes
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)
RETURNING id, team_id, member_id, repo_id, name, branch_name, status, harness_type, harness_url,
          external_workspace_id, credential_mount_policy, direct_login_allowed, upstream_secrets_in_workspace,
          cpu_millicores, memory_mb, idle_timeout_minutes, last_active_at, last_slept_at, created_at, updated_at,
          blueprint_id, cloned_from_snapshot_id;

-- name: ListTeamWorkspaces :many
SELECT id, team_id, member_id, repo_id, name, branch_name, status, harness_type, harness_url,
       external_workspace_id, credential_mount_policy, direct_login_allowed, upstream_secrets_in_workspace,
       cpu_millicores, memory_mb, idle_timeout_minutes, last_active_at, last_slept_at, created_at, updated_at,
       blueprint_id, cloned_from_snapshot_id
FROM hymn.personal_workspaces
WHERE team_id = $1
ORDER BY updated_at DESC, id ASC;

-- name: GetPersonalWorkspace :one
SELECT id, team_id, member_id, repo_id, name, branch_name, status, harness_type, harness_url,
       external_workspace_id, credential_mount_policy, direct_login_allowed, upstream_secrets_in_workspace,
       cpu_millicores, memory_mb, idle_timeout_minutes, last_active_at, last_slept_at, created_at, updated_at,
       blueprint_id, cloned_from_snapshot_id
FROM hymn.personal_workspaces
WHERE team_id = $1 AND id = $2;

-- name: GetPersonalWorkspaceByID :one
SELECT id, team_id, member_id, repo_id, name, branch_name, status, harness_type, harness_url,
       external_workspace_id, credential_mount_policy, direct_login_allowed, upstream_secrets_in_workspace,
       cpu_millicores, memory_mb, idle_timeout_minutes, last_active_at, last_slept_at, created_at, updated_at,
       blueprint_id, cloned_from_snapshot_id
FROM hymn.personal_workspaces
WHERE id = $1;

-- name: ExistsPreviewSlugInTeam :one
SELECT EXISTS (
    SELECT 1
    FROM hymn.arena_candidates
    WHERE team_id = $1
      AND preview_route_slug = $2
) AS exists_in_team;

-- name: FindMemberWorkspaceByBranch :one
SELECT id, team_id, member_id, repo_id, name, branch_name, status, harness_type, harness_url,
       external_workspace_id, credential_mount_policy, direct_login_allowed, upstream_secrets_in_workspace,
       cpu_millicores, memory_mb, idle_timeout_minutes, last_active_at, last_slept_at, created_at, updated_at,
       blueprint_id, cloned_from_snapshot_id
FROM hymn.personal_workspaces
WHERE team_id = $1 AND member_id = $2 AND branch_name = $3
ORDER BY updated_at DESC
LIMIT 1;

-- name: FindMemberWorkspaceByBranchAndRepo :one
SELECT id, team_id, member_id, repo_id, name, branch_name, status, harness_type, harness_url,
       external_workspace_id, credential_mount_policy, direct_login_allowed, upstream_secrets_in_workspace,
       cpu_millicores, memory_mb, idle_timeout_minutes, last_active_at, last_slept_at, created_at, updated_at,
       blueprint_id, cloned_from_snapshot_id
FROM hymn.personal_workspaces
WHERE team_id = $1
  AND member_id = $2
  AND branch_name = $3
  AND ((sqlc.narg('repo_id')::uuid IS NULL AND repo_id IS NULL) OR repo_id = sqlc.narg('repo_id')::uuid)
ORDER BY updated_at DESC
LIMIT 1;

-- name: UpdateWorkspaceState :one
UPDATE hymn.personal_workspaces
SET status = $3,
    harness_url = $4,
    external_workspace_id = $5,
    credential_mount_policy = $6,
    direct_login_allowed = $7,
    last_active_at = CASE WHEN $3 = 'running' THEN now() ELSE last_active_at END,
    last_slept_at = CASE WHEN $3 = 'sleeping' THEN now() ELSE last_slept_at END,
    updated_at = now()
WHERE team_id = $1 AND id = $2
RETURNING id, team_id, member_id, repo_id, name, branch_name, status, harness_type, harness_url,
          external_workspace_id, credential_mount_policy, direct_login_allowed, upstream_secrets_in_workspace,
          cpu_millicores, memory_mb, idle_timeout_minutes, last_active_at, last_slept_at, created_at, updated_at,
          blueprint_id, cloned_from_snapshot_id;

-- name: UpdateWorkspaceLimits :one
UPDATE hymn.personal_workspaces
SET cpu_millicores = $3,
    memory_mb = $4,
    idle_timeout_minutes = $5,
    updated_at = now()
WHERE team_id = $1 AND id = $2
RETURNING id, team_id, member_id, repo_id, name, branch_name, status, harness_type, harness_url,
          external_workspace_id, credential_mount_policy, direct_login_allowed, upstream_secrets_in_workspace,
          cpu_millicores, memory_mb, idle_timeout_minutes, last_active_at, last_slept_at, created_at, updated_at,
          blueprint_id, cloned_from_snapshot_id;

-- name: TouchWorkspaceHeartbeat :one
UPDATE hymn.personal_workspaces
SET last_active_at = now(),
    updated_at = now()
WHERE team_id = $1 AND id = $2
RETURNING id, team_id, member_id, repo_id, name, branch_name, status, harness_type, harness_url,
          external_workspace_id, credential_mount_policy, direct_login_allowed, upstream_secrets_in_workspace,
          cpu_millicores, memory_mb, idle_timeout_minutes, last_active_at, last_slept_at, created_at, updated_at,
          blueprint_id, cloned_from_snapshot_id;

-- name: SumRunningWorkspaceMemoryMB :one
SELECT COALESCE(SUM(memory_mb), 0)::BIGINT AS total_memory_mb
FROM hymn.personal_workspaces
WHERE status = 'running';

-- name: ListRunningWorkspacesLRU :many
SELECT id, team_id, member_id, repo_id, name, branch_name, status, harness_type, harness_url,
       external_workspace_id, credential_mount_policy, direct_login_allowed, upstream_secrets_in_workspace,
       cpu_millicores, memory_mb, idle_timeout_minutes, last_active_at, last_slept_at, created_at, updated_at,
       blueprint_id, cloned_from_snapshot_id
FROM hymn.personal_workspaces
WHERE status = 'running'
ORDER BY last_active_at ASC, id ASC;

-- name: ListIdleRunningWorkspaces :many
SELECT id, team_id, member_id, repo_id, name, branch_name, status, harness_type, harness_url,
       external_workspace_id, credential_mount_policy, direct_login_allowed, upstream_secrets_in_workspace,
       cpu_millicores, memory_mb, idle_timeout_minutes, last_active_at, last_slept_at, created_at, updated_at,
       blueprint_id, cloned_from_snapshot_id
FROM hymn.personal_workspaces
WHERE status = 'running'
  AND last_active_at + make_interval(mins => idle_timeout_minutes) <= $1
ORDER BY last_active_at ASC;
