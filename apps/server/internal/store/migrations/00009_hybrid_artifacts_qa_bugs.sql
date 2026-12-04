-- +goose Up
ALTER TABLE hymn.preview_artifacts
    DROP CONSTRAINT IF EXISTS preview_artifacts_artifact_type_check;

ALTER TABLE hymn.preview_artifacts
    ADD CONSTRAINT preview_artifacts_artifact_type_check
    CHECK (artifact_type IN ('web', 'api', 'mobile', 'desktop'));

ALTER TABLE hymn.preview_artifacts
    ADD COLUMN commit_sha TEXT NOT NULL DEFAULT '',
    ADD COLUMN platform TEXT NOT NULL DEFAULT '',
    ADD COLUMN screenshots_json TEXT NOT NULL DEFAULT '[]',
    ADD COLUMN pixel_diff_heatmap_url TEXT NOT NULL DEFAULT '',
    ADD COLUMN recording_url TEXT NOT NULL DEFAULT '',
    ADD COLUMN install_binary_url TEXT NOT NULL DEFAULT '';

ALTER TABLE hymn.git_repositories
    ADD COLUMN encrypted_ci_webhook_secret TEXT NOT NULL DEFAULT '';

CREATE TABLE hymn.bug_reports (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    task_id UUID NOT NULL REFERENCES hymn.task_cards(id) ON DELETE CASCADE,
    candidate_id UUID REFERENCES hymn.arena_candidates(id) ON DELETE SET NULL,
    reporter_member_id UUID NOT NULL REFERENCES hymn.team_members(id) ON DELETE CASCADE,
    preview_url TEXT NOT NULL DEFAULT '',
    branch_name TEXT NOT NULL DEFAULT '',
    commit_sha TEXT NOT NULL DEFAULT '',
    viewport TEXT NOT NULL DEFAULT '',
    user_agent TEXT NOT NULL DEFAULT '',
    repro_steps TEXT NOT NULL DEFAULT '',
    screenshot_data_url TEXT NOT NULL DEFAULT '',
    annotations_json TEXT NOT NULL DEFAULT '[]',
    console_errors_json TEXT NOT NULL DEFAULT '[]',
    network_errors_json TEXT NOT NULL DEFAULT '[]',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_hymn_bug_reports_team ON hymn.bug_reports (team_id, created_at DESC);
CREATE INDEX idx_hymn_bug_reports_task ON hymn.bug_reports (task_id);

-- +goose Down
DROP TABLE IF EXISTS hymn.bug_reports;

ALTER TABLE hymn.git_repositories
    DROP COLUMN IF EXISTS encrypted_ci_webhook_secret;

DELETE FROM hymn.preview_artifacts
WHERE artifact_type IN ('mobile', 'desktop');

ALTER TABLE hymn.preview_artifacts
    DROP CONSTRAINT IF EXISTS preview_artifacts_artifact_type_check;

ALTER TABLE hymn.preview_artifacts
    ADD CONSTRAINT preview_artifacts_artifact_type_check
    CHECK (artifact_type IN ('web', 'api'));

ALTER TABLE hymn.preview_artifacts
    DROP COLUMN IF EXISTS install_binary_url,
    DROP COLUMN IF EXISTS recording_url,
    DROP COLUMN IF EXISTS pixel_diff_heatmap_url,
    DROP COLUMN IF EXISTS screenshots_json,
    DROP COLUMN IF EXISTS platform,
    DROP COLUMN IF EXISTS commit_sha;
