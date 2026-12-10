-- +goose Up
CREATE VIEW hymn.active_release_records AS
SELECT DISTINCT ON (team_id, repo_id, target_environment)
       id, team_id, repo_id, target_environment
FROM hymn.release_records
WHERE status = 'released'
ORDER BY team_id, repo_id, target_environment, approved_at DESC NULLS LAST, created_at DESC, id ASC;

-- Replace legacy cross-repository predecessor links using the history at the time
-- the link was made. An independent repository's first release has no predecessor.
WITH invalid AS (
    SELECT r.id, r.team_id, r.repo_id, r.target_environment, r.created_at,
           COALESCE(r.approved_at, r.created_at) AS recorded_at
    FROM hymn.release_records r
    JOIN hymn.release_records previous ON previous.id = r.previous_release_id
    WHERE previous.repo_id IS DISTINCT FROM r.repo_id
       OR previous.team_id <> r.team_id OR previous.target_environment <> r.target_environment
)
UPDATE hymn.release_records r
SET previous_release_id = (
    SELECT candidate.id
    FROM hymn.release_records candidate
    WHERE candidate.team_id = invalid.team_id
      AND candidate.repo_id IS NOT DISTINCT FROM invalid.repo_id
      AND candidate.target_environment = invalid.target_environment
      AND candidate.status IN ('released', 'rolled_back')
      AND candidate.id <> invalid.id
      AND (candidate.approved_at < invalid.recorded_at OR
           (candidate.approved_at = invalid.recorded_at AND candidate.created_at < invalid.created_at))
      AND (candidate.rolled_back_at IS NULL OR candidate.rolled_back_at > invalid.recorded_at)
    ORDER BY candidate.approved_at DESC, candidate.created_at DESC, candidate.id ASC
    LIMIT 1
)
FROM invalid
WHERE r.id = invalid.id;

ALTER TABLE hymn.dco_check_results ADD COLUMN commit_sha TEXT NOT NULL DEFAULT '';
ALTER TABLE hymn.doc_check_results ADD COLUMN verified_diff BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE hymn.doc_check_results ADD COLUMN base_branch TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE hymn.doc_check_results DROP COLUMN base_branch;
ALTER TABLE hymn.doc_check_results DROP COLUMN verified_diff;
ALTER TABLE hymn.dco_check_results DROP COLUMN commit_sha;
DROP VIEW hymn.active_release_records;
