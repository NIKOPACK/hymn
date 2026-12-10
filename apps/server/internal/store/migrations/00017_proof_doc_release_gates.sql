-- +goose Up
ALTER TABLE hymn.pipeline_runs
    DROP CONSTRAINT IF EXISTS pipeline_runs_status_check;
ALTER TABLE hymn.pipeline_runs
    ADD CONSTRAINT pipeline_runs_status_check
    CHECK (status IN ('pending', 'running', 'waiting_approval', 'passed', 'warning', 'failed'));

ALTER TABLE hymn.pipeline_stages
    DROP CONSTRAINT IF EXISTS pipeline_stages_status_check;
ALTER TABLE hymn.pipeline_stages
    ADD CONSTRAINT pipeline_stages_status_check
    CHECK (status IN ('pending', 'running', 'waiting_approval', 'passed', 'warning', 'failed'));

CREATE TABLE hymn.trust_proof_cards (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    repo_id UUID REFERENCES hymn.git_repositories(id) ON DELETE SET NULL,
    topic_id UUID REFERENCES hymn.arena_topics(id) ON DELETE SET NULL,
    candidate_id UUID REFERENCES hymn.arena_candidates(id) ON DELETE SET NULL,
    pipeline_run_id UUID REFERENCES hymn.pipeline_runs(id) ON DELETE SET NULL,
    branch_name TEXT NOT NULL,
    base_branch TEXT NOT NULL DEFAULT 'main',
    commit_sha TEXT NOT NULL DEFAULT '',
    pr_number INT NOT NULL DEFAULT 0 CHECK (pr_number >= 0),
    builder_engine TEXT NOT NULL CHECK (builder_engine IN ('claude_code', 'codex', 'local_llm', 'human')),
    verifier_engine TEXT NOT NULL CHECK (verifier_engine IN ('claude_code', 'codex', 'local_llm')),
    heterogeneous_verified BOOLEAN NOT NULL DEFAULT false,
    fallback_same_origin BOOLEAN NOT NULL DEFAULT false,
    verifier_readonly BOOLEAN NOT NULL DEFAULT true,
    verifier_egress_allowlisted BOOLEAN NOT NULL DEFAULT true,
    overall_status TEXT NOT NULL CHECK (overall_status IN ('verified', 'attention_required', 'failed')),
    acceptance_criteria_json TEXT NOT NULL DEFAULT '[]',
    visual_contract_summary_json TEXT NOT NULL DEFAULT '{}',
    qa_signals_json TEXT NOT NULL DEFAULT '{}',
    top_risks_json TEXT NOT NULL DEFAULT '[]',
    unverified_scopes_json TEXT NOT NULL DEFAULT '[]',
    raw_diff_summary TEXT NOT NULL DEFAULT '',
    raw_diff_line_count INT NOT NULL DEFAULT 0 CHECK (raw_diff_line_count >= 0),
    diff_truncated BOOLEAN NOT NULL DEFAULT false,
    generated_by_member_id UUID REFERENCES hymn.team_members(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_hymn_trust_proof_cards_team
    ON hymn.trust_proof_cards (team_id, created_at DESC);

CREATE INDEX idx_hymn_trust_proof_cards_candidate
    ON hymn.trust_proof_cards (team_id, candidate_id);

CREATE INDEX idx_hymn_trust_proof_cards_run
    ON hymn.trust_proof_cards (team_id, pipeline_run_id);

CREATE TABLE hymn.doc_check_rules (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    repo_id UUID REFERENCES hymn.git_repositories(id) ON DELETE SET NULL,
    name TEXT NOT NULL,
    source_glob TEXT NOT NULL,
    required_doc_globs TEXT[] NOT NULL DEFAULT '{}',
    enforcement TEXT NOT NULL DEFAULT 'warn' CHECK (enforcement IN ('warn', 'block')),
    enabled BOOLEAN NOT NULL DEFAULT true,
    created_by_member_id UUID REFERENCES hymn.team_members(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_hymn_doc_check_rules_team
    ON hymn.doc_check_rules (team_id, enabled, created_at ASC);

CREATE TABLE hymn.doc_check_results (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    repo_id UUID REFERENCES hymn.git_repositories(id) ON DELETE SET NULL,
    run_id UUID REFERENCES hymn.pipeline_runs(id) ON DELETE SET NULL,
    branch_name TEXT NOT NULL,
    commit_sha TEXT NOT NULL DEFAULT '',
    enforcement TEXT NOT NULL DEFAULT 'warn' CHECK (enforcement IN ('warn', 'block')),
    status TEXT NOT NULL CHECK (status IN ('passed', 'warning', 'failed')),
    broken_links_json TEXT NOT NULL DEFAULT '[]',
    lint_issues_json TEXT NOT NULL DEFAULT '[]',
    missing_doc_updates_json TEXT NOT NULL DEFAULT '[]',
    freshness_status TEXT NOT NULL DEFAULT 'unknown' CHECK (freshness_status IN ('fresh', 'stale', 'broken', 'unknown')),
    summary TEXT NOT NULL DEFAULT '',
    checked_by_member_id UUID REFERENCES hymn.team_members(id) ON DELETE SET NULL,
    checked_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_hymn_doc_check_results_branch
    ON hymn.doc_check_results (team_id, branch_name, checked_at DESC);

CREATE INDEX idx_hymn_doc_check_results_run
    ON hymn.doc_check_results (team_id, run_id);

CREATE TABLE hymn.release_records (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    repo_id UUID REFERENCES hymn.git_repositories(id) ON DELETE SET NULL,
    pipeline_run_id UUID REFERENCES hymn.pipeline_runs(id) ON DELETE SET NULL,
    target_environment TEXT NOT NULL,
    version_tag TEXT NOT NULL,
    commit_sha TEXT NOT NULL,
    branch_name TEXT NOT NULL DEFAULT 'main',
    image_or_artifact_ref TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'waiting_approval' CHECK (status IN ('waiting_approval', 'released', 'rejected', 'rolled_back')),
    previous_release_id UUID REFERENCES hymn.release_records(id) ON DELETE SET NULL,
    rolled_back_to_release_id UUID REFERENCES hymn.release_records(id) ON DELETE SET NULL,
    requested_by_member_id UUID REFERENCES hymn.team_members(id) ON DELETE SET NULL,
    approved_by_member_id UUID REFERENCES hymn.team_members(id) ON DELETE SET NULL,
    approved_at TIMESTAMPTZ,
    decision_note TEXT NOT NULL DEFAULT '',
    rolled_back_by_member_id UUID REFERENCES hymn.team_members(id) ON DELETE SET NULL,
    rolled_back_at TIMESTAMPTZ,
    rollback_reason TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_hymn_release_records_env
    ON hymn.release_records (team_id, target_environment, created_at DESC);

CREATE INDEX idx_hymn_release_records_status
    ON hymn.release_records (team_id, status, created_at DESC);

-- +goose Down
DROP INDEX IF EXISTS hymn.idx_hymn_release_records_status;
DROP INDEX IF EXISTS hymn.idx_hymn_release_records_env;
DROP TABLE IF EXISTS hymn.release_records;

DROP INDEX IF EXISTS hymn.idx_hymn_doc_check_results_run;
DROP INDEX IF EXISTS hymn.idx_hymn_doc_check_results_branch;
DROP TABLE IF EXISTS hymn.doc_check_results;

DROP INDEX IF EXISTS hymn.idx_hymn_doc_check_rules_team;
DROP TABLE IF EXISTS hymn.doc_check_rules;

DROP INDEX IF EXISTS hymn.idx_hymn_trust_proof_cards_run;
DROP INDEX IF EXISTS hymn.idx_hymn_trust_proof_cards_candidate;
DROP INDEX IF EXISTS hymn.idx_hymn_trust_proof_cards_team;
DROP TABLE IF EXISTS hymn.trust_proof_cards;

UPDATE hymn.pipeline_stages SET status = 'pending' WHERE status = 'waiting_approval';
UPDATE hymn.pipeline_runs SET status = 'pending' WHERE status = 'waiting_approval';

ALTER TABLE hymn.pipeline_stages
    DROP CONSTRAINT IF EXISTS pipeline_stages_status_check;
ALTER TABLE hymn.pipeline_stages
    ADD CONSTRAINT pipeline_stages_status_check
    CHECK (status IN ('pending', 'running', 'passed', 'warning', 'failed'));

ALTER TABLE hymn.pipeline_runs
    DROP CONSTRAINT IF EXISTS pipeline_runs_status_check;
ALTER TABLE hymn.pipeline_runs
    ADD CONSTRAINT pipeline_runs_status_check
    CHECK (status IN ('pending', 'running', 'passed', 'warning', 'failed'));
