-- +goose Up
CREATE TABLE hymn.skillshare_configs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    repo_id UUID REFERENCES hymn.git_repositories(id) ON DELETE SET NULL,
    source_dir TEXT NOT NULL DEFAULT '.skillshare',
    targets TEXT[] NOT NULL DEFAULT ARRAY['claude_code','codex','local_ide']::TEXT[],
    rules_readonly_locked BOOLEAN NOT NULL DEFAULT true,
    manifest_json JSONB NOT NULL DEFAULT '{}',
    last_audit_status TEXT NOT NULL DEFAULT 'unchecked' CHECK (last_audit_status IN ('unchecked', 'passed', 'warning', 'blocked')),
    last_audit_findings_json TEXT NOT NULL DEFAULT '[]',
    last_synced_commit_sha TEXT NOT NULL DEFAULT '',
    last_synced_at TIMESTAMPTZ,
    updated_by_member_id UUID REFERENCES hymn.team_members(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (team_id)
);

CREATE TABLE hymn.skillshare_audit_runs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    source_label TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('passed', 'warning', 'blocked')),
    findings_json TEXT NOT NULL DEFAULT '[]',
    blocked_count INT NOT NULL DEFAULT 0 CHECK (blocked_count >= 0),
    warning_count INT NOT NULL DEFAULT 0 CHECK (warning_count >= 0),
    scanned_by_member_id UUID REFERENCES hymn.team_members(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_hymn_skillshare_audit_runs_team_created
    ON hymn.skillshare_audit_runs (team_id, created_at DESC);

CREATE TABLE hymn.context_freshness_docs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    repo_id UUID REFERENCES hymn.git_repositories(id) ON DELETE SET NULL,
    doc_path TEXT NOT NULL,
    doc_kind TEXT NOT NULL DEFAULT 'doc' CHECK (doc_kind IN ('rules', 'doc', 'feature_map')),
    verified_at_commit_sha TEXT NOT NULL DEFAULT '',
    latest_commit_sha TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'fresh' CHECK (status IN ('fresh', 'stale', 'broken')),
    line_count INT NOT NULL DEFAULT 0 CHECK (line_count >= 0),
    line_budget INT NOT NULL DEFAULT 100 CHECK (line_budget > 0),
    watched_symbols_json TEXT NOT NULL DEFAULT '[]',
    drift_reasons_json TEXT NOT NULL DEFAULT '[]',
    sync_branch_name TEXT NOT NULL DEFAULT '',
    last_checked_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (team_id, doc_path)
);

CREATE INDEX idx_hymn_context_freshness_docs_team_status
    ON hymn.context_freshness_docs (team_id, status, updated_at DESC);

CREATE TABLE hymn.rule_lint_distillations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    doc_id UUID REFERENCES hymn.context_freshness_docs(id) ON DELETE SET NULL,
    rule_text TEXT NOT NULL,
    violation_count INT NOT NULL DEFAULT 1 CHECK (violation_count >= 1),
    target_linter TEXT NOT NULL CHECK (target_linter IN ('golangci_lint', 'eslint', 'custom_script')),
    generated_lint_snippet TEXT NOT NULL,
    prompt_lines_saved INT NOT NULL DEFAULT 0 CHECK (prompt_lines_saved >= 0),
    status TEXT NOT NULL DEFAULT 'proposed' CHECK (status IN ('proposed', 'applied', 'dismissed')),
    created_by_member_id UUID REFERENCES hymn.team_members(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_hymn_rule_lint_distillations_team_created
    ON hymn.rule_lint_distillations (team_id, created_at DESC);

-- +goose Down
DROP TABLE IF EXISTS hymn.rule_lint_distillations;
DROP TABLE IF EXISTS hymn.context_freshness_docs;
DROP TABLE IF EXISTS hymn.skillshare_audit_runs;
DROP TABLE IF EXISTS hymn.skillshare_configs;
