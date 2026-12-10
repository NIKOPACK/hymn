-- +goose Up
ALTER TABLE hymn.bug_reports ADD COLUMN ai_fix_dispatch_id uuid, ADD COLUMN ai_fix_dispatch_until timestamptz;
ALTER TABLE hymn.arena_candidates DROP CONSTRAINT arena_candidates_status_check;
ALTER TABLE hymn.arena_candidates ADD CONSTRAINT arena_candidates_status_check
  CHECK (status IN ('exploring', 'synthesizing', 'failed', 'ready', 'adopted', 'eliminated'));
UPDATE hymn.arena_candidates c SET status = 'failed'
FROM hymn.arena_syntheses s
WHERE s.result_candidate_id = c.id AND s.status = 'failed' AND c.status = 'synthesizing';
UPDATE hymn.arena_syntheses s SET status = 'ready'
FROM hymn.arena_candidates c
WHERE s.result_candidate_id = c.id AND c.status = 'ready' AND s.status = 'failed';

-- +goose Down
ALTER TABLE hymn.bug_reports DROP COLUMN ai_fix_dispatch_id, DROP COLUMN ai_fix_dispatch_until;
UPDATE hymn.arena_candidates SET status = 'synthesizing' WHERE status = 'failed';
ALTER TABLE hymn.arena_candidates DROP CONSTRAINT arena_candidates_status_check;
ALTER TABLE hymn.arena_candidates ADD CONSTRAINT arena_candidates_status_check
  CHECK (status IN ('exploring', 'synthesizing', 'ready', 'adopted', 'eliminated'));
