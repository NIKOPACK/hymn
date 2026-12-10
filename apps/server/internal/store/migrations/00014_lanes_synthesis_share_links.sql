-- +goose Up
UPDATE hymn.arena_candidates
SET status = 'exploring'
WHERE status NOT IN ('exploring', 'synthesizing', 'ready', 'adopted', 'eliminated');

ALTER TABLE hymn.arena_candidates
    DROP CONSTRAINT IF EXISTS arena_candidates_status_check;

ALTER TABLE hymn.arena_candidates
    ADD CONSTRAINT arena_candidates_status_check
    CHECK (status IN ('exploring', 'synthesizing', 'ready', 'adopted', 'eliminated'));

CREATE TABLE hymn.file_lane_claims (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    workspace_id UUID REFERENCES hymn.personal_workspaces(id) ON DELETE CASCADE,
    member_id UUID NOT NULL REFERENCES hymn.team_members(id) ON DELETE CASCADE,
    task_id UUID REFERENCES hymn.task_cards(id) ON DELETE SET NULL,
    branch_name TEXT NOT NULL,
    lane_mode TEXT NOT NULL DEFAULT 'soft' CHECK (lane_mode IN ('soft', 'hard')),
    paths TEXT[] NOT NULL DEFAULT '{}',
    harness_type TEXT NOT NULL DEFAULT '',
    last_heartbeat_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_hymn_file_lane_claims_team_expires
    ON hymn.file_lane_claims (team_id, expires_at);

CREATE INDEX idx_hymn_file_lane_claims_team_branch
    ON hymn.file_lane_claims (team_id, branch_name);

CREATE TABLE hymn.file_lane_collisions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    path TEXT NOT NULL,
    active_claim_id UUID NOT NULL REFERENCES hymn.file_lane_claims(id) ON DELETE CASCADE,
    colliding_claim_id UUID NOT NULL REFERENCES hymn.file_lane_claims(id) ON DELETE CASCADE,
    active_member_id UUID NOT NULL REFERENCES hymn.team_members(id) ON DELETE CASCADE,
    colliding_member_id UUID NOT NULL REFERENCES hymn.team_members(id) ON DELETE CASCADE,
    severity TEXT NOT NULL DEFAULT 'warning' CHECK (severity IN ('warning', 'hard_block')),
    status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'acknowledged', 'resolved')),
    avoidance_hint TEXT NOT NULL DEFAULT '',
    resolved_by_member_id UUID REFERENCES hymn.team_members(id) ON DELETE SET NULL,
    resolved_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_hymn_file_lane_collisions_team_status
    ON hymn.file_lane_collisions (team_id, status, created_at DESC);

CREATE TABLE hymn.arena_syntheses (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    topic_id UUID NOT NULL REFERENCES hymn.arena_topics(id) ON DELETE CASCADE,
    result_candidate_id UUID NOT NULL REFERENCES hymn.arena_candidates(id) ON DELETE CASCADE,
    source_pin_ids UUID[] NOT NULL DEFAULT '{}',
    source_candidate_ids UUID[] NOT NULL DEFAULT '{}',
    synthesis_prompt TEXT NOT NULL,
    harness_type TEXT NOT NULL DEFAULT 'claude_code' CHECK (harness_type IN ('claude_code', 'codex', 't3_code')),
    status TEXT NOT NULL DEFAULT 'synthesizing' CHECK (status IN ('synthesizing', 'ready', 'failed')),
    created_by_member_id UUID REFERENCES hymn.team_members(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_hymn_arena_syntheses_team_topic
    ON hymn.arena_syntheses (team_id, topic_id, created_at DESC);

CREATE TABLE hymn.arena_share_links (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    topic_id UUID NOT NULL REFERENCES hymn.arena_topics(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE,
    access_code_hash TEXT NOT NULL,
    label TEXT NOT NULL DEFAULT '',
    allow_pins BOOLEAN NOT NULL DEFAULT true,
    allow_votes BOOLEAN NOT NULL DEFAULT true,
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    failed_attempts INT NOT NULL DEFAULT 0 CHECK (failed_attempts >= 0),
    locked_until TIMESTAMPTZ,
    created_by_member_id UUID REFERENCES hymn.team_members(id) ON DELETE SET NULL,
    last_accessed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_hymn_arena_share_links_team_topic
    ON hymn.arena_share_links (team_id, topic_id, created_at DESC);

CREATE TABLE hymn.arena_guest_pins (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    topic_id UUID NOT NULL REFERENCES hymn.arena_topics(id) ON DELETE CASCADE,
    candidate_id UUID NOT NULL REFERENCES hymn.arena_candidates(id) ON DELETE CASCADE,
    share_link_id UUID NOT NULL REFERENCES hymn.arena_share_links(id) ON DELETE CASCADE,
    guest_name TEXT NOT NULL,
    guest_key TEXT NOT NULL,
    x_pct DOUBLE PRECISION NOT NULL CHECK (x_pct >= 0 AND x_pct <= 100),
    y_pct DOUBLE PRECISION NOT NULL CHECK (y_pct >= 0 AND y_pct <= 100),
    body TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_hymn_arena_guest_pins_topic_cand
    ON hymn.arena_guest_pins (topic_id, candidate_id, created_at ASC);

CREATE TABLE hymn.arena_guest_votes (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    topic_id UUID NOT NULL REFERENCES hymn.arena_topics(id) ON DELETE CASCADE,
    candidate_id UUID NOT NULL REFERENCES hymn.arena_candidates(id) ON DELETE CASCADE,
    share_link_id UUID NOT NULL REFERENCES hymn.arena_share_links(id) ON DELETE CASCADE,
    guest_key TEXT NOT NULL,
    guest_name TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (share_link_id, candidate_id, guest_key)
);

-- +goose Down
DROP TABLE IF EXISTS hymn.arena_guest_votes;
DROP TABLE IF EXISTS hymn.arena_guest_pins;
DROP TABLE IF EXISTS hymn.arena_share_links;
DROP TABLE IF EXISTS hymn.arena_syntheses;
DROP TABLE IF EXISTS hymn.file_lane_collisions;
DROP TABLE IF EXISTS hymn.file_lane_claims;

UPDATE hymn.arena_candidates
SET status = 'exploring'
WHERE status = 'synthesizing';

ALTER TABLE hymn.arena_candidates
    DROP CONSTRAINT IF EXISTS arena_candidates_status_check;

ALTER TABLE hymn.arena_candidates
    ADD CONSTRAINT arena_candidates_status_check
    CHECK (status IN ('exploring', 'ready', 'adopted', 'eliminated'));
