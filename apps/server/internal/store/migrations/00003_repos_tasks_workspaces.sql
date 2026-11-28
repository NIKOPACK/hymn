-- +goose Up
CREATE TABLE hymn.git_repositories (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    provider TEXT NOT NULL CHECK (provider IN ('github', 'gitlab', 'forgejo')),
    name TEXT NOT NULL,
    remote_url TEXT NOT NULL,
    owner TEXT NOT NULL,
    repo_name TEXT NOT NULL,
    default_branch TEXT NOT NULL DEFAULT 'main',
    encrypted_access_token TEXT NOT NULL DEFAULT '',
    last_synced_event_cursor TEXT NOT NULL DEFAULT '',
    last_commit_sha TEXT NOT NULL DEFAULT '',
    last_synced_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (team_id, owner, repo_name)
);

CREATE INDEX idx_hymn_git_repos_team ON hymn.git_repositories (team_id, created_at ASC);

CREATE TABLE hymn.git_sync_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    repo_id UUID NOT NULL REFERENCES hymn.git_repositories(id) ON DELETE CASCADE,
    external_event_id TEXT NOT NULL,
    event_type TEXT NOT NULL,
    cursor_value TEXT NOT NULL DEFAULT '',
    commit_sha TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (repo_id, external_event_id)
);

CREATE INDEX idx_hymn_git_sync_events_repo ON hymn.git_sync_events (repo_id, created_at DESC);

CREATE TABLE hymn.personal_workspaces (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    member_id UUID NOT NULL REFERENCES hymn.team_members(id) ON DELETE CASCADE,
    repo_id UUID REFERENCES hymn.git_repositories(id) ON DELETE SET NULL,
    name TEXT NOT NULL,
    branch_name TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('creating', 'running', 'sleeping', 'stopped', 'error')),
    harness_type TEXT NOT NULL DEFAULT 't3_code' CHECK (harness_type IN ('t3_code')),
    harness_url TEXT NOT NULL DEFAULT '',
    external_workspace_id TEXT NOT NULL DEFAULT '',
    credential_mount_policy TEXT NOT NULL CHECK (credential_mount_policy IN ('per_member_volume', 'team_shared_locked_volume', 'gateway_virtual_key_only')),
    direct_login_allowed BOOLEAN NOT NULL DEFAULT true,
    upstream_secrets_in_workspace BOOLEAN NOT NULL DEFAULT false,
    cpu_millicores INT NOT NULL DEFAULT 2000 CHECK (cpu_millicores >= 500 AND cpu_millicores <= 8000),
    memory_mb INT NOT NULL DEFAULT 2048 CHECK (memory_mb >= 512 AND memory_mb <= 8192),
    idle_timeout_minutes INT NOT NULL DEFAULT 30 CHECK (idle_timeout_minutes >= 5 AND idle_timeout_minutes <= 240),
    last_active_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_slept_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_hymn_workspaces_team_member ON hymn.personal_workspaces (team_id, member_id, updated_at DESC);
CREATE INDEX idx_hymn_workspaces_running_lru ON hymn.personal_workspaces (status, last_active_at ASC);

CREATE TABLE hymn.task_cards (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    repo_id UUID REFERENCES hymn.git_repositories(id) ON DELETE SET NULL,
    seq_number INT NOT NULL CHECK (seq_number > 0),
    external_issue_id TEXT NOT NULL DEFAULT '',
    title TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    kind TEXT NOT NULL DEFAULT 'task' CHECK (kind IN ('task', 'bug', 'doc')),
    status TEXT NOT NULL DEFAULT 'todo' CHECK (status IN ('todo', 'in_progress', 'in_review', 'done')),
    priority TEXT NOT NULL DEFAULT 'medium' CHECK (priority IN ('low', 'medium', 'high', 'urgent')),
    assignee_member_id UUID REFERENCES hymn.team_members(id) ON DELETE SET NULL,
    branch_name TEXT NOT NULL DEFAULT '',
    pr_url TEXT NOT NULL DEFAULT '',
    pr_status TEXT NOT NULL DEFAULT 'none' CHECK (pr_status IN ('none', 'pr_open', 'pr_merged', 'pr_closed')),
    workspace_id UUID REFERENCES hymn.personal_workspaces(id) ON DELETE SET NULL,
    created_by_member_id UUID NOT NULL REFERENCES hymn.team_members(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (team_id, seq_number)
);

CREATE UNIQUE INDEX idx_hymn_task_cards_external_issue
    ON hymn.task_cards (repo_id, external_issue_id)
    WHERE repo_id IS NOT NULL AND external_issue_id <> '';

CREATE INDEX idx_hymn_task_cards_team_status ON hymn.task_cards (team_id, status, seq_number DESC);

-- +goose Down
DROP TABLE IF EXISTS hymn.task_cards;
DROP TABLE IF EXISTS hymn.personal_workspaces;
DROP TABLE IF EXISTS hymn.git_sync_events;
DROP TABLE IF EXISTS hymn.git_repositories;
