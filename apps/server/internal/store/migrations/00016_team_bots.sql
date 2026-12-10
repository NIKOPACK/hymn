-- +goose Up
CREATE TABLE hymn.team_bot_profiles (
    member_id UUID PRIMARY KEY REFERENCES hymn.team_members(id) ON DELETE CASCADE,
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    display_name TEXT NOT NULL,
    slug TEXT NOT NULL,
    harness_type TEXT NOT NULL DEFAULT 'claude_code' CHECK (harness_type IN ('claude_code', 'codex', 'openhands')),
    model_id TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'idle' CHECK (status IN ('idle', 'running', 'paused')),
    monthly_budget_cents INT NOT NULL DEFAULT 0 CHECK (monthly_budget_cents >= 0),
    egress_allowlist TEXT[] NOT NULL DEFAULT '{}',
    rules_readonly_locked BOOLEAN NOT NULL DEFAULT true,
    max_concurrent_jobs INT NOT NULL DEFAULT 1 CHECK (max_concurrent_jobs >= 1 AND max_concurrent_jobs <= 4),
    created_by_member_id UUID REFERENCES hymn.team_members(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (team_id, slug)
);

CREATE INDEX idx_hymn_team_bot_profiles_team
    ON hymn.team_bot_profiles (team_id, created_at ASC);

CREATE TABLE hymn.async_agent_jobs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    bot_member_id UUID NOT NULL REFERENCES hymn.team_members(id) ON DELETE CASCADE,
    sponsor_member_id UUID NOT NULL REFERENCES hymn.team_members(id) ON DELETE RESTRICT,
    task_id UUID REFERENCES hymn.task_cards(id) ON DELETE SET NULL,
    bug_id UUID REFERENCES hymn.bug_reports(id) ON DELETE SET NULL,
    repo_id UUID REFERENCES hymn.git_repositories(id) ON DELETE SET NULL,
    title TEXT NOT NULL,
    instructions TEXT NOT NULL DEFAULT '',
    base_branch TEXT NOT NULL DEFAULT 'main',
    working_branch TEXT NOT NULL DEFAULT '',
    priority TEXT NOT NULL DEFAULT 'normal' CHECK (priority IN ('urgent', 'high', 'normal', 'low')),
    queue_position INT NOT NULL DEFAULT 0 CHECK (queue_position >= 0),
    depends_on_job_id UUID REFERENCES hymn.async_agent_jobs(id) ON DELETE SET NULL,
    status TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'validating_pr', 'pr_opened', 'conflict_handoff', 'cancelled', 'failed')),
    status_detail TEXT NOT NULL DEFAULT '',
    pr_number INT NOT NULL DEFAULT 0 CHECK (pr_number >= 0),
    pr_url TEXT NOT NULL DEFAULT '',
    pr_commit_sha TEXT NOT NULL DEFAULT '',
    snapshot_id UUID REFERENCES hymn.workspace_snapshots(id) ON DELETE SET NULL,
    file_lane_claim_id UUID REFERENCES hymn.file_lane_claims(id) ON DELETE SET NULL,
    target_paths TEXT[] NOT NULL DEFAULT '{}',
    touched_paths TEXT[] NOT NULL DEFAULT '{}',
    rule_violation_blocked BOOLEAN NOT NULL DEFAULT false,
    egress_policy_applied BOOLEAN NOT NULL DEFAULT true,
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ,
    cancelled_by_member_id UUID REFERENCES hymn.team_members(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_hymn_async_agent_jobs_bot_status
    ON hymn.async_agent_jobs (team_id, bot_member_id, status, created_at ASC);

CREATE INDEX idx_hymn_async_agent_jobs_team_status
    ON hymn.async_agent_jobs (team_id, status, created_at DESC);

CREATE TABLE hymn.rule_proposals (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    bot_member_id UUID REFERENCES hymn.team_members(id) ON DELETE SET NULL,
    job_id UUID REFERENCES hymn.async_agent_jobs(id) ON DELETE SET NULL,
    target_file TEXT NOT NULL,
    summary TEXT NOT NULL,
    diff_snippet TEXT NOT NULL DEFAULT '',
    rationale TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'accepted', 'rejected')),
    decided_by_member_id UUID REFERENCES hymn.team_members(id) ON DELETE SET NULL,
    decision_note TEXT NOT NULL DEFAULT '',
    decided_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_hymn_rule_proposals_team_status
    ON hymn.rule_proposals (team_id, status, created_at DESC);

-- +goose Down
DROP INDEX IF EXISTS hymn.idx_hymn_rule_proposals_team_status;
DROP TABLE IF EXISTS hymn.rule_proposals;

DROP INDEX IF EXISTS hymn.idx_hymn_async_agent_jobs_team_status;
DROP INDEX IF EXISTS hymn.idx_hymn_async_agent_jobs_bot_status;
DROP TABLE IF EXISTS hymn.async_agent_jobs;

DROP INDEX IF EXISTS hymn.idx_hymn_team_bot_profiles_team;
DROP TABLE IF EXISTS hymn.team_bot_profiles;
