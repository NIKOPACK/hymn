-- +goose Up
ALTER TABLE hymn.bug_reports
    ADD COLUMN replay_events_json TEXT NOT NULL DEFAULT '[]',
    ADD COLUMN replay_duration_ms INT NOT NULL DEFAULT 0 CHECK (replay_duration_ms >= 0 AND replay_duration_ms <= 60000),
    ADD COLUMN replay_event_count INT NOT NULL DEFAULT 0 CHECK (replay_event_count >= 0),
    ADD COLUMN replay_summary TEXT NOT NULL DEFAULT '',
    ADD COLUMN ai_fix_status TEXT NOT NULL DEFAULT 'none' CHECK (ai_fix_status IN ('none', 'queued', 'running', 'ready_for_retest', 'failed')),
    ADD COLUMN ai_fix_branch TEXT NOT NULL DEFAULT '',
    ADD COLUMN ai_fix_workspace_id UUID REFERENCES hymn.personal_workspaces(id) ON DELETE SET NULL,
    ADD COLUMN ai_fix_harness TEXT NOT NULL DEFAULT '' CHECK (ai_fix_harness IN ('', 'claude_code', 'codex', 't3_code')),
    ADD COLUMN ai_fix_prompt_summary TEXT NOT NULL DEFAULT '',
    ADD COLUMN ai_fix_preview_url TEXT NOT NULL DEFAULT '',
    ADD COLUMN ai_fix_triggered_by_member_id UUID REFERENCES hymn.team_members(id) ON DELETE SET NULL,
    ADD COLUMN ai_fix_triggered_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE hymn.bug_reports
    DROP COLUMN IF EXISTS ai_fix_triggered_at,
    DROP COLUMN IF EXISTS ai_fix_triggered_by_member_id,
    DROP COLUMN IF EXISTS ai_fix_preview_url,
    DROP COLUMN IF EXISTS ai_fix_prompt_summary,
    DROP COLUMN IF EXISTS ai_fix_harness,
    DROP COLUMN IF EXISTS ai_fix_workspace_id,
    DROP COLUMN IF EXISTS ai_fix_branch,
    DROP COLUMN IF EXISTS ai_fix_status,
    DROP COLUMN IF EXISTS replay_summary,
    DROP COLUMN IF EXISTS replay_event_count,
    DROP COLUMN IF EXISTS replay_duration_ms,
    DROP COLUMN IF EXISTS replay_events_json;
