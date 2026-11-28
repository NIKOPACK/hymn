-- +goose Up
ALTER TABLE hymn.arena_topics
    DROP CONSTRAINT IF EXISTS arena_topics_status_check;

ALTER TABLE hymn.arena_topics
    ADD CONSTRAINT arena_topics_status_check
    CHECK (status IN ('open', 'adopting', 'adopted', 'archived'));

-- +goose Down
UPDATE hymn.arena_topics
SET status = 'open',
    adopted_candidate_id = NULL
WHERE status = 'adopting';

ALTER TABLE hymn.arena_topics
    DROP CONSTRAINT IF EXISTS arena_topics_status_check;

ALTER TABLE hymn.arena_topics
    ADD CONSTRAINT arena_topics_status_check
    CHECK (status IN ('open', 'adopted', 'archived'));
