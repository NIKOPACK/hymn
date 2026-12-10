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

-- name: GetTeamMemberByUser :one
SELECT id, team_id, member_type, user_id, is_owner, created_at
FROM hymn.team_members
WHERE team_id = $1 AND user_id = $2;

-- name: ListTeamsForUser :many
SELECT ts.id,
       ts.name,
       ts.git_provider,
       ts.model_auth_mode,
       ts.byos_account_sharing,
       ts.acl_mode,
       ts.created_at,
       tm.id AS current_member_id,
       tm.is_owner AS current_member_is_owner
FROM hymn.team_spaces ts
JOIN hymn.team_members tm ON tm.team_id = ts.id
WHERE tm.user_id = $1
ORDER BY ts.created_at ASC, ts.id ASC;

-- name: ListTeamMembers :many
SELECT tm.id,
       tm.team_id,
       tm.member_type,
       tm.user_id,
       tm.is_owner,
       tm.created_at,
       COALESCE(u.display_name, bp.display_name, CASE WHEN tm.member_type = 'bot' THEN 'Bot' ELSE '' END)::TEXT AS display_name,
       COALESCE(u.email, '') AS email
FROM hymn.team_members tm
LEFT JOIN hymn.users u ON u.id = tm.user_id
LEFT JOIN hymn.team_bot_profiles bp ON bp.member_id = tm.id
WHERE tm.team_id = $1
ORDER BY tm.is_owner DESC, tm.created_at ASC;

-- name: UpdateTeamModelAuthMode :one
UPDATE hymn.team_spaces
SET model_auth_mode = $2,
    byos_account_sharing = $3
WHERE id = $1
RETURNING id, name, git_provider, model_auth_mode, byos_account_sharing, acl_mode, created_at;

-- name: UpsertTeamModelConfig :one
INSERT INTO hymn.team_model_configs (team_id, gateway_base_url, default_model, rpm_limit, monthly_budget_cents, updated_at)
VALUES ($1, $2, $3, $4, $5, now())
ON CONFLICT (team_id) DO UPDATE
SET gateway_base_url = EXCLUDED.gateway_base_url,
    default_model = EXCLUDED.default_model,
    rpm_limit = EXCLUDED.rpm_limit,
    monthly_budget_cents = EXCLUDED.monthly_budget_cents,
    updated_at = now()
RETURNING team_id, gateway_base_url, default_model, rpm_limit, monthly_budget_cents, updated_at;

-- name: GetTeamModelConfig :one
SELECT team_id, gateway_base_url, default_model, rpm_limit, monthly_budget_cents, updated_at
FROM hymn.team_model_configs
WHERE team_id = $1;

-- name: IsCapabilityEnabled :one
SELECT EXISTS (
    SELECT 1
    FROM hymn.team_capabilities
    WHERE team_id = $1 AND capability_key = $2
);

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

-- name: CreateTeamInvite :one
INSERT INTO hymn.team_invites (team_id, code, created_by_member_id, max_uses, expires_at)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, team_id, code, created_by_member_id, max_uses, use_count, expires_at, revoked_at, created_at;

-- name: ListTeamInvites :many
SELECT id, team_id, code, created_by_member_id, max_uses, use_count, expires_at, revoked_at, created_at
FROM hymn.team_invites
WHERE team_id = $1
ORDER BY created_at DESC;

-- name: GetTeamInviteByCodeForUpdate :one
SELECT id, team_id, code, created_by_member_id, max_uses, use_count, expires_at, revoked_at, created_at
FROM hymn.team_invites
WHERE code = $1
FOR UPDATE;

-- name: IncrementTeamInviteUseCount :one
UPDATE hymn.team_invites
SET use_count = use_count + 1
WHERE id = $1
  AND revoked_at IS NULL
  AND expires_at > now()
  AND use_count < max_uses
RETURNING id, team_id, code, created_by_member_id, max_uses, use_count, expires_at, revoked_at, created_at;

-- name: RevokeTeamInvite :execrows
UPDATE hymn.team_invites
SET revoked_at = now()
WHERE team_id = $1
  AND id = $2
  AND revoked_at IS NULL;

-- name: UpdateTeamACLMode :one
UPDATE hymn.team_spaces
SET acl_mode = $2
WHERE id = $1
RETURNING id, name, git_provider, model_auth_mode, byos_account_sharing, acl_mode, created_at;

-- name: ListTeamMembersForUpdate :many
SELECT id, team_id, member_type, user_id, is_owner, created_at
FROM hymn.team_members
WHERE team_id = $1
FOR UPDATE;

-- name: UpdateTeamMemberOwner :one
UPDATE hymn.team_members
SET is_owner = $3
WHERE team_id = $1 AND id = $2
RETURNING id, team_id, member_type, user_id, is_owner, created_at;

-- name: GetTeamMemberWithUser :one
SELECT tm.id,
       tm.team_id,
       tm.member_type,
       tm.user_id,
       tm.is_owner,
       tm.created_at,
       COALESCE(u.display_name, bp.display_name, CASE WHEN tm.member_type = 'bot' THEN 'Bot' ELSE '' END)::TEXT AS display_name,
       COALESCE(u.email, '') AS email
FROM hymn.team_members tm
LEFT JOIN hymn.users u ON u.id = tm.user_id
LEFT JOIN hymn.team_bot_profiles bp ON bp.member_id = tm.id
WHERE tm.team_id = $1 AND tm.id = $2;
