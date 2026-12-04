-- +goose Up
CREATE TABLE hymn.pipeline_runs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    repo_id UUID REFERENCES hymn.git_repositories(id) ON DELETE SET NULL,
    branch_name TEXT NOT NULL,
    base_branch TEXT NOT NULL DEFAULT 'main',
    commit_sha TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'running', 'passed', 'warning', 'failed')),
    trigger_source TEXT NOT NULL DEFAULT 'manual' CHECK (trigger_source IN ('manual', 'arena_adopt', 'webhook', 'ci')),
    raw_config_yaml TEXT NOT NULL DEFAULT '',
    triggered_by_member_id UUID REFERENCES hymn.team_members(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_hymn_pipeline_runs_team ON hymn.pipeline_runs (team_id, created_at DESC);

CREATE TABLE hymn.pipeline_stages (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    run_id UUID NOT NULL REFERENCES hymn.pipeline_runs(id) ON DELETE CASCADE,
    stage_key TEXT NOT NULL,
    label TEXT NOT NULL,
    position INT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'running', 'passed', 'warning', 'failed')),
    summary TEXT NOT NULL DEFAULT '',
    raw_log TEXT NOT NULL DEFAULT '',
    metadata_json TEXT NOT NULL DEFAULT '{}',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (run_id, stage_key)
);

CREATE INDEX idx_hymn_pipeline_stages_run ON hymn.pipeline_stages (run_id, position ASC);

CREATE TABLE hymn.dco_check_results (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    repo_id UUID REFERENCES hymn.git_repositories(id) ON DELETE SET NULL,
    run_id UUID REFERENCES hymn.pipeline_runs(id) ON DELETE SET NULL,
    branch_name TEXT NOT NULL,
    base_branch TEXT NOT NULL,
    passed BOOLEAN NOT NULL DEFAULT false,
    total_commits INT NOT NULL DEFAULT 0 CHECK (total_commits >= 0),
    unsigned_commits_json TEXT NOT NULL DEFAULT '[]',
    checked_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_hymn_dco_check_results_team ON hymn.dco_check_results (team_id, checked_at DESC);

-- +goose Down
DROP TABLE IF EXISTS hymn.dco_check_results;
DROP TABLE IF EXISTS hymn.pipeline_stages;
DROP TABLE IF EXISTS hymn.pipeline_runs;
