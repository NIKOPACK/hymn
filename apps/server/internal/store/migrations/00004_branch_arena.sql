-- +goose Up
CREATE TABLE hymn.arena_topics (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    repo_id UUID REFERENCES hymn.git_repositories(id) ON DELETE SET NULL,
    task_id UUID REFERENCES hymn.task_cards(id) ON DELETE SET NULL,
    title TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    base_branch TEXT NOT NULL DEFAULT 'main',
    base_commit_sha TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'adopted', 'archived')),
    adopted_candidate_id UUID,
    created_by_member_id UUID NOT NULL REFERENCES hymn.team_members(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_hymn_arena_topics_team ON hymn.arena_topics (team_id, created_at DESC);

CREATE TABLE hymn.arena_candidates (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    topic_id UUID NOT NULL REFERENCES hymn.arena_topics(id) ON DELETE CASCADE,
    member_id UUID NOT NULL REFERENCES hymn.team_members(id) ON DELETE CASCADE,
    branch_name TEXT NOT NULL,
    label TEXT NOT NULL,
    workspace_id UUID REFERENCES hymn.personal_workspaces(id) ON DELETE SET NULL,
    preview_container_id TEXT NOT NULL DEFAULT '',
    preview_route_slug TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'exploring' CHECK (status IN ('exploring', 'ready', 'adopted', 'eliminated')),
    cleanup_status TEXT NOT NULL DEFAULT 'none' CHECK (cleanup_status IN ('none', 'cleaned', 'cleanup_failed')),
    cleanup_error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (topic_id, branch_name)
);

CREATE UNIQUE INDEX idx_hymn_arena_candidates_slug
    ON hymn.arena_candidates (team_id, preview_route_slug)
    WHERE preview_route_slug <> '';

CREATE INDEX idx_hymn_arena_candidates_topic ON hymn.arena_candidates (topic_id, created_at ASC);

ALTER TABLE hymn.arena_topics
    ADD CONSTRAINT fk_arena_topics_adopted_candidate
    FOREIGN KEY (adopted_candidate_id)
    REFERENCES hymn.arena_candidates(id)
    ON DELETE SET NULL;

CREATE TABLE hymn.preview_artifacts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    candidate_id UUID NOT NULL REFERENCES hymn.arena_candidates(id) ON DELETE CASCADE,
    artifact_type TEXT NOT NULL CHECK (artifact_type IN ('web', 'api')),
    status TEXT NOT NULL CHECK (status IN ('building', 'ready', 'failed', 'destroyed')),
    preview_url TEXT NOT NULL DEFAULT '',
    screenshot_url TEXT NOT NULL DEFAULT '',
    openapi_diff_json TEXT NOT NULL DEFAULT '',
    perf_metrics_json TEXT NOT NULL DEFAULT '',
    sample_response_json TEXT NOT NULL DEFAULT '',
    created_by_member_id UUID NOT NULL REFERENCES hymn.team_members(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_hymn_preview_artifacts_candidate ON hymn.preview_artifacts (candidate_id, created_at DESC);

CREATE TABLE hymn.arena_pin_comments (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    topic_id UUID NOT NULL REFERENCES hymn.arena_topics(id) ON DELETE CASCADE,
    candidate_id UUID NOT NULL REFERENCES hymn.arena_candidates(id) ON DELETE CASCADE,
    author_member_id UUID NOT NULL REFERENCES hymn.team_members(id) ON DELETE CASCADE,
    artifact_id UUID REFERENCES hymn.preview_artifacts(id) ON DELETE SET NULL,
    x_pct DOUBLE PRECISION NOT NULL DEFAULT 50 CHECK (x_pct >= 0 AND x_pct <= 100),
    y_pct DOUBLE PRECISION NOT NULL DEFAULT 50 CHECK (y_pct >= 0 AND y_pct <= 100),
    anchor_path TEXT NOT NULL DEFAULT '',
    body TEXT NOT NULL,
    resolved BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_hymn_arena_pins_topic ON hymn.arena_pin_comments (topic_id, created_at ASC);

CREATE TABLE hymn.arena_votes (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    topic_id UUID NOT NULL REFERENCES hymn.arena_topics(id) ON DELETE CASCADE,
    candidate_id UUID NOT NULL REFERENCES hymn.arena_candidates(id) ON DELETE CASCADE,
    member_id UUID NOT NULL REFERENCES hymn.team_members(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (candidate_id, member_id)
);

CREATE INDEX idx_hymn_arena_votes_topic ON hymn.arena_votes (topic_id, candidate_id);

-- +goose Down
DROP TABLE IF EXISTS hymn.arena_votes;
DROP TABLE IF EXISTS hymn.arena_pin_comments;
DROP TABLE IF EXISTS hymn.preview_artifacts;
ALTER TABLE hymn.arena_topics DROP CONSTRAINT IF EXISTS fk_arena_topics_adopted_candidate;
DROP TABLE IF EXISTS hymn.arena_candidates;
DROP TABLE IF EXISTS hymn.arena_topics;
