-- +goose Up
ALTER TABLE hymn.users
    ADD COLUMN password_hash TEXT NOT NULL DEFAULT '';

CREATE TABLE hymn.sessions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES hymn.users(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_hymn_sessions_user_id ON hymn.sessions (user_id);
CREATE INDEX idx_hymn_sessions_expires_at ON hymn.sessions (expires_at);

CREATE TABLE hymn.team_invites (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    code TEXT NOT NULL UNIQUE,
    created_by_member_id UUID NOT NULL REFERENCES hymn.team_members(id) ON DELETE CASCADE,
    max_uses INT NOT NULL DEFAULT 5 CHECK (max_uses > 0),
    use_count INT NOT NULL DEFAULT 0 CHECK (use_count >= 0 AND use_count <= max_uses),
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_hymn_team_invites_team_created ON hymn.team_invites (team_id, created_at DESC);

CREATE TABLE hymn.team_model_configs (
    team_id UUID PRIMARY KEY REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    gateway_base_url TEXT NOT NULL DEFAULT '',
    default_model TEXT NOT NULL DEFAULT '',
    rpm_limit INT NOT NULL DEFAULT 0 CHECK (rpm_limit >= 0),
    monthly_budget_cents INT NOT NULL DEFAULT 0 CHECK (monthly_budget_cents >= 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS hymn.team_model_configs;
DROP TABLE IF EXISTS hymn.team_invites;
DROP TABLE IF EXISTS hymn.sessions;
ALTER TABLE hymn.users
    DROP COLUMN IF EXISTS password_hash;
