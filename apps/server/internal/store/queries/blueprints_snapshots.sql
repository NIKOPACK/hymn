-- name: ListWorkspaceBlueprints :many
SELECT id,
       team_id,
       name,
       role_preset,
       language_stacks,
       exposed_ports,
       ai_tools_json,
       shared_cache_paths,
       cpu_millicores,
       memory_mb,
       idle_timeout_minutes,
       source_snapshot_id,
       created_by_member_id,
       created_at,
       updated_at
FROM hymn.workspace_blueprints
WHERE team_id = $1
ORDER BY created_at ASC, name ASC;

-- name: GetWorkspaceBlueprint :one
SELECT id,
       team_id,
       name,
       role_preset,
       language_stacks,
       exposed_ports,
       ai_tools_json,
       shared_cache_paths,
       cpu_millicores,
       memory_mb,
       idle_timeout_minutes,
       source_snapshot_id,
       created_by_member_id,
       created_at,
       updated_at
FROM hymn.workspace_blueprints
WHERE team_id = $1 AND id = $2;

-- name: CreateWorkspaceBlueprint :one
INSERT INTO hymn.workspace_blueprints (
    team_id,
    name,
    role_preset,
    language_stacks,
    exposed_ports,
    ai_tools_json,
    shared_cache_paths,
    cpu_millicores,
    memory_mb,
    idle_timeout_minutes,
    source_snapshot_id,
    created_by_member_id
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
RETURNING id,
          team_id,
          name,
          role_preset,
          language_stacks,
          exposed_ports,
          ai_tools_json,
          shared_cache_paths,
          cpu_millicores,
          memory_mb,
          idle_timeout_minutes,
          source_snapshot_id,
          created_by_member_id,
          created_at,
          updated_at;

-- name: UpdateWorkspaceBlueprint :one
UPDATE hymn.workspace_blueprints
SET name = $3,
    role_preset = $4,
    language_stacks = $5,
    exposed_ports = $6,
    ai_tools_json = $7,
    shared_cache_paths = $8,
    cpu_millicores = $9,
    memory_mb = $10,
    idle_timeout_minutes = $11,
    updated_at = now()
WHERE team_id = $1 AND id = $2
RETURNING id,
          team_id,
          name,
          role_preset,
          language_stacks,
          exposed_ports,
          ai_tools_json,
          shared_cache_paths,
          cpu_millicores,
          memory_mb,
          idle_timeout_minutes,
          source_snapshot_id,
          created_by_member_id,
          created_at,
          updated_at;

-- name: DeleteWorkspaceBlueprint :execrows
DELETE FROM hymn.workspace_blueprints
WHERE team_id = $1 AND id = $2;

-- name: ListWorkspaceSnapshots :many
SELECT id,
       team_id,
       source_workspace_id,
       creator_member_id,
       recipient_member_id,
       branch_name,
       commit_sha,
       handoff_note,
       dirty_diff_summary,
       untracked_files,
       cache_paths,
       sanitized_t3_state_json,
       stripped_secret_paths,
       size_bytes,
       status,
       created_at,
       untracked_file_contents_json
FROM hymn.workspace_snapshots
WHERE team_id = $1
ORDER BY created_at DESC, id ASC;

-- name: GetWorkspaceSnapshot :one
SELECT id,
       team_id,
       source_workspace_id,
       creator_member_id,
       recipient_member_id,
       branch_name,
       commit_sha,
       handoff_note,
       dirty_diff_summary,
       untracked_files,
       cache_paths,
       sanitized_t3_state_json,
       stripped_secret_paths,
       size_bytes,
       status,
       created_at,
       untracked_file_contents_json
FROM hymn.workspace_snapshots
WHERE team_id = $1 AND id = $2;

-- name: CreateWorkspaceSnapshot :one
INSERT INTO hymn.workspace_snapshots (
    team_id,
    source_workspace_id,
    creator_member_id,
    recipient_member_id,
    branch_name,
    commit_sha,
    handoff_note,
    dirty_diff_summary,
    untracked_files,
    untracked_file_contents_json,
    cache_paths,
    sanitized_t3_state_json,
    stripped_secret_paths,
    size_bytes,
    status
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
RETURNING id,
          team_id,
          source_workspace_id,
          creator_member_id,
          recipient_member_id,
          branch_name,
          commit_sha,
          handoff_note,
          dirty_diff_summary,
          untracked_files,
          cache_paths,
          sanitized_t3_state_json,
          stripped_secret_paths,
          size_bytes,
          status,
          created_at,
          untracked_file_contents_json;

-- name: UpdateWorkspaceSnapshotStatus :one
UPDATE hymn.workspace_snapshots
SET status = $3
WHERE team_id = $1 AND id = $2
RETURNING id,
          team_id,
          source_workspace_id,
          creator_member_id,
          recipient_member_id,
          branch_name,
          commit_sha,
          handoff_note,
          dirty_diff_summary,
          untracked_files,
          cache_paths,
          sanitized_t3_state_json,
          stripped_secret_paths,
          size_bytes,
          status,
          created_at,
          untracked_file_contents_json;

-- name: ListWorkspaceIDESessions :many
SELECT id,
       team_id,
       workspace_id,
       member_id,
       client_kind,
       token_hash,
       expires_at,
       revoked_at,
       created_at,
       external_token_id,
       ssh_public_key
FROM hymn.workspace_ide_sessions
WHERE team_id = $1 AND workspace_id = $2
ORDER BY created_at DESC;

-- name: GetWorkspaceIDESession :one
SELECT id,
       team_id,
       workspace_id,
       member_id,
       client_kind,
       token_hash,
       expires_at,
       revoked_at,
       created_at,
       external_token_id,
       ssh_public_key
FROM hymn.workspace_ide_sessions
WHERE team_id = $1 AND workspace_id = $2 AND id = $3;

-- name: GetWorkspaceIDESessionByTokenHash :one
SELECT id,
       team_id,
       workspace_id,
       member_id,
       client_kind,
       token_hash,
       expires_at,
       revoked_at,
       created_at,
       external_token_id,
       ssh_public_key
FROM hymn.workspace_ide_sessions
WHERE token_hash = $1;

-- name: ListActiveWorkspaceIDEPublicKeys :many
SELECT member_id, ssh_public_key
FROM hymn.workspace_ide_sessions
WHERE workspace_id = $1
  AND revoked_at IS NULL
  AND expires_at > now()
  AND ssh_public_key <> ''
ORDER BY created_at DESC;

-- name: CreateWorkspaceIDESession :one
INSERT INTO hymn.workspace_ide_sessions (
    team_id,
    workspace_id,
    member_id,
    client_kind,
    token_hash,
    external_token_id,
    ssh_public_key,
    expires_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id,
          team_id,
          workspace_id,
          member_id,
          client_kind,
          token_hash,
          expires_at,
          revoked_at,
          created_at,
          external_token_id,
          ssh_public_key;

-- name: RevokeWorkspaceIDESession :one
UPDATE hymn.workspace_ide_sessions
SET revoked_at = COALESCE(revoked_at, now())
WHERE team_id = $1 AND workspace_id = $2 AND id = $3
RETURNING id,
          team_id,
          workspace_id,
          member_id,
          client_kind,
          token_hash,
          expires_at,
          revoked_at,
          created_at,
          external_token_id,
          ssh_public_key;
