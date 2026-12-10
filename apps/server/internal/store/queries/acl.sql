-- name: ListPermissionNodes :many
SELECT id, team_id, parent_id, path, name, node_kind, is_system, created_at
FROM hymn.permission_nodes
WHERE team_id = $1
ORDER BY path ASC;

-- name: GetPermissionNode :one
SELECT id, team_id, parent_id, path, name, node_kind, is_system, created_at
FROM hymn.permission_nodes
WHERE team_id = $1 AND id = $2;

-- name: GetPermissionNodeByPath :one
SELECT id, team_id, parent_id, path, name, node_kind, is_system, created_at
FROM hymn.permission_nodes
WHERE team_id = $1 AND path = $2;

-- name: InsertPermissionNodeIfAbsent :exec
INSERT INTO hymn.permission_nodes (team_id, parent_id, path, name, node_kind, is_system)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (team_id, path) DO NOTHING;

-- name: CreatePermissionNode :one
INSERT INTO hymn.permission_nodes (team_id, parent_id, path, name, node_kind, is_system)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, team_id, parent_id, path, name, node_kind, is_system, created_at;

-- name: DeletePermissionNode :execrows
DELETE FROM hymn.permission_nodes
WHERE team_id = $1 AND id = $2 AND NOT is_system;

-- name: CountManagedResourcesUnderNodePath :one
SELECT COUNT(*)::bigint
FROM hymn.managed_resources mr
INNER JOIN hymn.permission_nodes pn ON pn.id = mr.permission_node_id
WHERE mr.team_id = $1
  AND (pn.path = $2::text OR pn.path LIKE $2::text || '/%');

-- name: CountTeamRoles :one
SELECT COUNT(*)::bigint
FROM hymn.team_roles
WHERE team_id = $1;

-- name: ListTeamRoles :many
SELECT tr.id,
       tr.team_id,
       tr.name,
       tr.slug,
       tr.is_preset,
       tr.default_landing_view,
       tr.created_at,
       tr.updated_at,
       COUNT(tmr.member_id)::int AS member_count
FROM hymn.team_roles tr
LEFT JOIN hymn.team_member_roles tmr ON tmr.role_id = tr.id
WHERE tr.team_id = $1
GROUP BY tr.id
ORDER BY tr.is_preset DESC, tr.created_at ASC, tr.name ASC;

-- name: GetTeamRole :one
SELECT id, team_id, name, slug, is_preset, default_landing_view, created_at, updated_at
FROM hymn.team_roles
WHERE team_id = $1 AND id = $2;

-- name: GetTeamRoleForUpdate :one
SELECT id, team_id, name, slug, is_preset, default_landing_view, created_at, updated_at
FROM hymn.team_roles
WHERE team_id = $1 AND id = $2
FOR UPDATE;

-- name: CreateTeamRole :one
INSERT INTO hymn.team_roles (team_id, name, slug, is_preset, default_landing_view)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, team_id, name, slug, is_preset, default_landing_view, created_at, updated_at;

-- name: UpdateTeamRole :one
UPDATE hymn.team_roles
SET name = $3,
    slug = $4,
    default_landing_view = $5,
    updated_at = now()
WHERE team_id = $1 AND id = $2
RETURNING id, team_id, name, slug, is_preset, default_landing_view, created_at, updated_at;

-- name: DeleteTeamRole :execrows
DELETE FROM hymn.team_roles
WHERE team_id = $1 AND id = $2;

-- name: ListTeamMemberRoles :many
SELECT team_id, member_id, role_id, created_at
FROM hymn.team_member_roles
WHERE team_id = $1
ORDER BY created_at ASC;

-- name: CountRoleMembers :one
SELECT COUNT(*)::bigint
FROM hymn.team_member_roles
WHERE team_id = $1 AND role_id = $2;

-- name: MigrateRoleMembers :exec
INSERT INTO hymn.team_member_roles (team_id, member_id, role_id)
SELECT src.team_id, src.member_id, $3
FROM hymn.team_member_roles src
WHERE src.team_id = $1 AND src.role_id = $2
ON CONFLICT (member_id, role_id) DO NOTHING;

-- name: DeleteRoleMembersByRole :exec
DELETE FROM hymn.team_member_roles
WHERE team_id = $1 AND role_id = $2;

-- name: DeleteMemberRolesByMember :exec
DELETE FROM hymn.team_member_roles
WHERE team_id = $1 AND member_id = $2;

-- name: InsertMemberRole :exec
INSERT INTO hymn.team_member_roles (team_id, member_id, role_id)
VALUES ($1, $2, $3)
ON CONFLICT (member_id, role_id) DO NOTHING;

-- name: ListACLEntries :many
SELECT id, team_id, node_id, subject_type, role_id, member_id, permission, created_at, updated_at
FROM hymn.acl_entries
WHERE team_id = $1
ORDER BY created_at ASC;

-- name: UpsertRoleACLEntry :one
INSERT INTO hymn.acl_entries (team_id, node_id, subject_type, role_id, member_id, permission)
VALUES ($1, $2, 'role', $3, NULL, $4)
ON CONFLICT (node_id, role_id) WHERE role_id IS NOT NULL DO UPDATE
SET permission = EXCLUDED.permission,
    updated_at = now()
RETURNING id, team_id, node_id, subject_type, role_id, member_id, permission, created_at, updated_at;

-- name: UpsertMemberACLEntry :one
INSERT INTO hymn.acl_entries (team_id, node_id, subject_type, role_id, member_id, permission)
VALUES ($1, $2, 'member', NULL, $3, $4)
ON CONFLICT (node_id, member_id) WHERE member_id IS NOT NULL DO UPDATE
SET permission = EXCLUDED.permission,
    updated_at = now()
RETURNING id, team_id, node_id, subject_type, role_id, member_id, permission, created_at, updated_at;

-- name: CloneRoleACLEntries :exec
INSERT INTO hymn.acl_entries (team_id, node_id, subject_type, role_id, member_id, permission)
SELECT src.team_id, src.node_id, 'role', $3, NULL, src.permission
FROM hymn.acl_entries src
WHERE src.team_id = $1 AND src.subject_type = 'role' AND src.role_id = $2
ON CONFLICT (node_id, role_id) WHERE role_id IS NOT NULL DO UPDATE
SET permission = EXCLUDED.permission,
    updated_at = now();

-- name: DeleteRoleACLEntry :execrows
DELETE FROM hymn.acl_entries
WHERE team_id = $1 AND node_id = $2 AND subject_type = 'role' AND role_id = $3;

-- name: DeleteMemberACLEntry :execrows
DELETE FROM hymn.acl_entries
WHERE team_id = $1 AND node_id = $2 AND subject_type = 'member' AND member_id = $3;
