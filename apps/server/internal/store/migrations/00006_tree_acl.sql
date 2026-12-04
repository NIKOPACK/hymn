-- +goose Up
CREATE TABLE hymn.permission_nodes (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    parent_id UUID REFERENCES hymn.permission_nodes(id) ON DELETE CASCADE,
    path TEXT NOT NULL,
    name TEXT NOT NULL,
    node_kind TEXT NOT NULL CHECK (node_kind IN ('root', 'folder', 'resource')),
    is_system BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (team_id, path)
);

CREATE TABLE hymn.team_roles (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    slug TEXT NOT NULL,
    is_preset BOOLEAN NOT NULL DEFAULT false,
    default_landing_view TEXT NOT NULL DEFAULT 'desk' CHECK (default_landing_view IN ('desk', 'arena', 'access', 'pipelines')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (team_id, name),
    UNIQUE (team_id, slug)
);

CREATE TABLE hymn.team_member_roles (
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    member_id UUID NOT NULL REFERENCES hymn.team_members(id) ON DELETE CASCADE,
    role_id UUID NOT NULL REFERENCES hymn.team_roles(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (member_id, role_id)
);

CREATE TABLE hymn.acl_entries (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    node_id UUID NOT NULL REFERENCES hymn.permission_nodes(id) ON DELETE CASCADE,
    subject_type TEXT NOT NULL CHECK (subject_type IN ('role', 'member')),
    role_id UUID REFERENCES hymn.team_roles(id) ON DELETE CASCADE,
    member_id UUID REFERENCES hymn.team_members(id) ON DELETE CASCADE,
    permission TEXT NOT NULL CHECK (permission IN ('deny', 'read', 'use', 'approve', 'manage')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (
        (subject_type = 'role' AND role_id IS NOT NULL AND member_id IS NULL) OR
        (subject_type = 'member' AND member_id IS NOT NULL AND role_id IS NULL)
    )
);

CREATE UNIQUE INDEX idx_acl_entries_node_role ON hymn.acl_entries (node_id, role_id) WHERE role_id IS NOT NULL;
CREATE UNIQUE INDEX idx_acl_entries_node_member ON hymn.acl_entries (node_id, member_id) WHERE member_id IS NOT NULL;
CREATE INDEX idx_permission_nodes_team_parent ON hymn.permission_nodes (team_id, parent_id);
CREATE INDEX idx_team_member_roles_team_role ON hymn.team_member_roles (team_id, role_id);
CREATE INDEX idx_acl_entries_team ON hymn.acl_entries (team_id);

-- +goose Down
DROP TABLE IF EXISTS hymn.acl_entries;
DROP TABLE IF EXISTS hymn.team_member_roles;
DROP TABLE IF EXISTS hymn.team_roles;
DROP TABLE IF EXISTS hymn.permission_nodes;
