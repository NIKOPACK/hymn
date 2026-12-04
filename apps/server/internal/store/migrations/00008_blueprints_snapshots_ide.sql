-- +goose Up
CREATE TABLE hymn.workspace_blueprints (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    role_preset TEXT NOT NULL CHECK (role_preset IN ('dev', 'qa', 'doc', 'general')),
    language_stacks TEXT[] NOT NULL DEFAULT '{}',
    exposed_ports INT[] NOT NULL DEFAULT '{}',
    ai_tools_json JSONB NOT NULL DEFAULT '{}',
    shared_cache_paths TEXT[] NOT NULL DEFAULT '{}',
    cpu_millicores INT NOT NULL DEFAULT 2000 CHECK (cpu_millicores > 0),
    memory_mb INT NOT NULL DEFAULT 2048 CHECK (memory_mb >= 256),
    idle_timeout_minutes INT NOT NULL DEFAULT 30 CHECK (idle_timeout_minutes >= 5),
    source_snapshot_id UUID,
    created_by_member_id UUID REFERENCES hymn.team_members(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (team_id, name)
);

CREATE TABLE hymn.workspace_snapshots (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    source_workspace_id UUID REFERENCES hymn.personal_workspaces(id) ON DELETE SET NULL,
    creator_member_id UUID NOT NULL REFERENCES hymn.team_members(id) ON DELETE CASCADE,
    recipient_member_id UUID REFERENCES hymn.team_members(id) ON DELETE SET NULL,
    branch_name TEXT NOT NULL DEFAULT '',
    commit_sha TEXT NOT NULL DEFAULT '',
    handoff_note TEXT NOT NULL DEFAULT '',
    dirty_diff_summary TEXT NOT NULL DEFAULT '',
    untracked_files TEXT[] NOT NULL DEFAULT '{}',
    cache_paths TEXT[] NOT NULL DEFAULT '{}',
    sanitized_t3_state_json JSONB NOT NULL DEFAULT '{}',
    stripped_secret_paths TEXT[] NOT NULL DEFAULT '{}',
    size_bytes BIGINT NOT NULL DEFAULT 0 CHECK (size_bytes >= 0),
    status TEXT NOT NULL DEFAULT 'ready' CHECK (status IN ('ready', 'promoted', 'expired')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

ALTER TABLE hymn.workspace_blueprints
    ADD CONSTRAINT fk_workspace_blueprints_source_snapshot
    FOREIGN KEY (source_snapshot_id) REFERENCES hymn.workspace_snapshots(id) ON DELETE SET NULL;

CREATE TABLE hymn.workspace_ide_sessions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    workspace_id UUID NOT NULL REFERENCES hymn.personal_workspaces(id) ON DELETE CASCADE,
    member_id UUID NOT NULL REFERENCES hymn.team_members(id) ON DELETE CASCADE,
    client_kind TEXT NOT NULL CHECK (client_kind IN ('vscode', 'cursor', 'jetbrains', 'ssh_cli')),
    token_hash TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

ALTER TABLE hymn.personal_workspaces
    ADD COLUMN blueprint_id UUID REFERENCES hymn.workspace_blueprints(id) ON DELETE SET NULL,
    ADD COLUMN cloned_from_snapshot_id UUID REFERENCES hymn.workspace_snapshots(id) ON DELETE SET NULL;

CREATE INDEX idx_hymn_workspace_blueprints_team ON hymn.workspace_blueprints (team_id, created_at ASC);
CREATE INDEX idx_hymn_workspace_snapshots_team ON hymn.workspace_snapshots (team_id, created_at DESC);
CREATE INDEX idx_hymn_workspace_ide_sessions_ws ON hymn.workspace_ide_sessions (team_id, workspace_id, created_at DESC);

-- +goose Down
ALTER TABLE hymn.personal_workspaces
    DROP COLUMN IF EXISTS cloned_from_snapshot_id,
    DROP COLUMN IF EXISTS blueprint_id;

DROP TABLE IF EXISTS hymn.workspace_ide_sessions;

ALTER TABLE hymn.workspace_blueprints
    DROP CONSTRAINT IF EXISTS fk_workspace_blueprints_source_snapshot;

DROP TABLE IF EXISTS hymn.workspace_snapshots;
DROP TABLE IF EXISTS hymn.workspace_blueprints;
