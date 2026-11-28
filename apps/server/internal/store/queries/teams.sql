-- name: CreateTeamSpace :one
INSERT INTO hymn.team_spaces (name, git_provider, model_auth_mode, byos_account_sharing, acl_mode)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, name, git_provider, model_auth_mode, byos_account_sharing, acl_mode, created_at;

-- name: GetTeamSpace :one
SELECT id, name, git_provider, model_auth_mode, byos_account_sharing, acl_mode, created_at
FROM hymn.team_spaces
WHERE id = $1;

-- name: AddTeamMember :one
INSERT INTO hymn.team_members (team_id, member_type, user_id, is_owner)
VALUES ($1, $2, $3, $4)
RETURNING id, team_id, member_type, user_id, is_owner, created_at;

-- name: GetTeamMember :one
SELECT id, team_id, member_type, user_id, is_owner, created_at
FROM hymn.team_members
WHERE team_id = $1 AND id = $2;

-- name: ListEnabledCapabilities :many
SELECT team_id, capability_key, enabled_at
FROM hymn.team_capabilities
WHERE team_id = $1
ORDER BY capability_key;

-- name: EnableCapability :exec
INSERT INTO hymn.team_capabilities (team_id, capability_key)
VALUES ($1, $2)
ON CONFLICT (team_id, capability_key) DO NOTHING;

-- name: DisableCapability :exec
DELETE FROM hymn.team_capabilities
WHERE team_id = $1 AND capability_key = $2;
