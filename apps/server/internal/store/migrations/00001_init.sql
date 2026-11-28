-- +goose Up
CREATE SCHEMA IF NOT EXISTS hymn;

CREATE TABLE hymn.users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email TEXT NOT NULL UNIQUE,
    display_name TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE hymn.team_spaces (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name TEXT NOT NULL,
    git_provider TEXT NOT NULL CHECK (git_provider IN ('github', 'gitlab', 'forgejo')),
    model_auth_mode TEXT NOT NULL CHECK (model_auth_mode IN ('byos', 'litellm_gateway')),
    byos_account_sharing TEXT NOT NULL DEFAULT 'strict_personal' CHECK (byos_account_sharing IN ('strict_personal', 'team_shared')),
    acl_mode TEXT NOT NULL DEFAULT 'egalitarian' CHECK (acl_mode IN ('egalitarian', 'tree_acl')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE hymn.team_members (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    member_type TEXT NOT NULL CHECK (member_type IN ('human', 'bot')),
    user_id UUID REFERENCES hymn.users(id) ON DELETE CASCADE,
    is_owner BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (
        (member_type = 'human' AND user_id IS NOT NULL) OR
        (member_type = 'bot' AND user_id IS NULL AND NOT is_owner)
    ),
    UNIQUE (team_id, user_id)
);

CREATE TABLE hymn.team_capabilities (
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    capability_key TEXT NOT NULL,
    enabled_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (team_id, capability_key)
);

-- +goose Down
DROP TABLE IF EXISTS hymn.team_capabilities;
DROP TABLE IF EXISTS hymn.team_members;
DROP TABLE IF EXISTS hymn.team_spaces;
DROP TABLE IF EXISTS hymn.users;
DROP SCHEMA IF EXISTS hymn;
