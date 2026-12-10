-- name: CreateArenaTopic :one
INSERT INTO hymn.arena_topics (
    team_id,
    repo_id,
    task_id,
    title,
    description,
    base_branch,
    base_commit_sha,
    status,
    created_by_member_id
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING id, team_id, repo_id, task_id, title, description, base_branch, base_commit_sha,
          status, adopted_candidate_id, created_by_member_id, created_at, updated_at;

-- name: GetArenaTopic :one
SELECT t.id,
       t.team_id,
       t.repo_id,
       t.task_id,
       t.title,
       t.description,
       t.base_branch,
       t.base_commit_sha,
       t.status,
       t.adopted_candidate_id,
       (SELECT COUNT(*)::INT FROM hymn.arena_candidates c WHERE c.topic_id = t.id) AS candidate_count,
       (SELECT COUNT(*)::INT FROM hymn.arena_votes v WHERE v.topic_id = t.id) AS vote_count,
       t.created_by_member_id,
       t.created_at,
       t.updated_at
FROM hymn.arena_topics t
WHERE t.team_id = $1 AND t.id = $2;

-- name: GetArenaTopicForUpdate :one
SELECT id,
       team_id,
       repo_id,
       task_id,
       title,
       description,
       base_branch,
       base_commit_sha,
       status,
       adopted_candidate_id,
       created_by_member_id,
       created_at,
       updated_at
FROM hymn.arena_topics
WHERE team_id = $1 AND id = $2
FOR UPDATE;

-- name: ListArenaTopics :many
SELECT t.id,
       t.team_id,
       t.repo_id,
       t.task_id,
       t.title,
       t.description,
       t.base_branch,
       t.base_commit_sha,
       t.status,
       t.adopted_candidate_id,
       (SELECT COUNT(*)::INT FROM hymn.arena_candidates c WHERE c.topic_id = t.id) AS candidate_count,
       (SELECT COUNT(*)::INT FROM hymn.arena_votes v WHERE v.topic_id = t.id) AS vote_count,
       t.created_by_member_id,
       t.created_at,
       t.updated_at
FROM hymn.arena_topics t
WHERE t.team_id = $1
ORDER BY t.created_at DESC, t.id ASC;

-- name: BeginArenaTopicAdoption :one
UPDATE hymn.arena_topics
SET status = 'adopting',
    adopted_candidate_id = $3,
    updated_at = now()
WHERE team_id = $1 AND id = $2
  AND (status = 'open' OR (status = 'adopting' AND adopted_candidate_id = $3))
RETURNING id, team_id, repo_id, task_id, title, description, base_branch, base_commit_sha,
          status, adopted_candidate_id, created_by_member_id, created_at, updated_at;

-- name: AbortArenaTopicAdoption :one
UPDATE hymn.arena_topics
SET status = 'open',
    adopted_candidate_id = NULL,
    updated_at = now()
WHERE team_id = $1 AND id = $2 AND status = 'adopting' AND adopted_candidate_id = $3
RETURNING id, team_id, repo_id, task_id, title, description, base_branch, base_commit_sha,
          status, adopted_candidate_id, created_by_member_id, created_at, updated_at;

-- name: MarkArenaTopicAdopted :one
UPDATE hymn.arena_topics
SET status = 'adopted',
    adopted_candidate_id = $3,
    updated_at = now()
WHERE team_id = $1 AND id = $2
  AND (status = 'open' OR (status = 'adopting' AND adopted_candidate_id = $3))
RETURNING id, team_id, repo_id, task_id, title, description, base_branch, base_commit_sha,
          status, adopted_candidate_id, created_by_member_id, created_at, updated_at;

-- name: CreateArenaCandidate :one
INSERT INTO hymn.arena_candidates (
    team_id,
    topic_id,
    member_id,
    branch_name,
    label,
    workspace_id,
    preview_container_id,
    preview_route_slug,
    status
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING id, team_id, topic_id, member_id, branch_name, label, workspace_id,
          preview_container_id, preview_route_slug, status, cleanup_status, cleanup_error, created_at, updated_at;

-- name: LockArenaCandidateForArtifact :one
SELECT status, preview_container_id FROM hymn.arena_candidates
WHERE team_id = $1 AND id = $2 FOR UPDATE;

-- name: GetArenaCandidate :one
SELECT c.id,
       c.team_id,
       c.topic_id,
       c.member_id,
       COALESCE(u.display_name, CASE WHEN tm.member_type = 'bot' THEN 'Bot' ELSE '' END)::TEXT AS member_display_name,
       c.branch_name,
       c.label,
       c.workspace_id,
       c.preview_container_id,
       c.preview_route_slug,
       c.status,
       c.cleanup_status,
       c.cleanup_error,
       c.created_at,
       c.updated_at
FROM hymn.arena_candidates c
LEFT JOIN hymn.team_members tm ON tm.id = c.member_id
LEFT JOIN hymn.users u ON u.id = tm.user_id
WHERE c.team_id = $1 AND c.id = $2;

-- name: GetArenaCandidateByPreviewSlug :one
SELECT c.id,
       c.team_id,
       c.topic_id,
       c.member_id,
       COALESCE(u.display_name, CASE WHEN tm.member_type = 'bot' THEN 'Bot' ELSE '' END)::TEXT AS member_display_name,
       c.branch_name,
       c.label,
       c.workspace_id,
       c.preview_container_id,
       c.preview_route_slug,
       c.status,
       c.cleanup_status,
       c.cleanup_error,
       c.created_at,
       c.updated_at
FROM hymn.arena_candidates c
LEFT JOIN hymn.team_members tm ON tm.id = c.member_id
LEFT JOIN hymn.users u ON u.id = tm.user_id
WHERE c.team_id = $1 AND c.preview_route_slug = $2;

-- name: ListArenaCandidatesByTopic :many
SELECT c.id,
       c.team_id,
       c.topic_id,
       c.member_id,
       COALESCE(u.display_name, CASE WHEN tm.member_type = 'bot' THEN 'Bot' ELSE '' END)::TEXT AS member_display_name,
       c.branch_name,
       c.label,
       c.workspace_id,
       c.preview_container_id,
       c.preview_route_slug,
       c.status,
       c.cleanup_status,
       c.cleanup_error,
       c.created_at,
       c.updated_at
FROM hymn.arena_candidates c
LEFT JOIN hymn.team_members tm ON tm.id = c.member_id
LEFT JOIN hymn.users u ON u.id = tm.user_id
WHERE c.team_id = $1 AND c.topic_id = $2
ORDER BY c.created_at ASC, c.id ASC;

-- name: UpdateArenaCandidateMetadata :one
UPDATE hymn.arena_candidates
SET status = $3,
    preview_container_id = $4,
    updated_at = now()
WHERE team_id = $1 AND id = $2
RETURNING id, team_id, topic_id, member_id, branch_name, label, workspace_id,
          preview_container_id, preview_route_slug, status, cleanup_status, cleanup_error, created_at, updated_at;

-- name: MarkArenaCandidateAdopted :one
UPDATE hymn.arena_candidates
SET status = 'adopted',
    updated_at = now()
WHERE team_id = $1 AND id = $2 AND status IN ('ready', 'exploring')
RETURNING id, team_id, topic_id, member_id, branch_name, label, workspace_id,
          preview_container_id, preview_route_slug, status, cleanup_status, cleanup_error, created_at, updated_at;

-- name: MarkArenaCandidateEliminated :one
UPDATE hymn.arena_candidates
SET status = 'eliminated',
    updated_at = now()
WHERE team_id = $1 AND id = $2
RETURNING id, team_id, topic_id, member_id, branch_name, label, workspace_id,
          preview_container_id, preview_route_slug, status, cleanup_status, cleanup_error, created_at, updated_at;

-- name: UpdateArenaCandidateCleanup :one
UPDATE hymn.arena_candidates
SET cleanup_status = $3,
    cleanup_error = $4,
    updated_at = now()
WHERE team_id = $1 AND id = $2
RETURNING id, team_id, topic_id, member_id, branch_name, label, workspace_id,
          preview_container_id, preview_route_slug, status, cleanup_status, cleanup_error, created_at, updated_at;

-- name: CreatePreviewArtifact :one
INSERT INTO hymn.preview_artifacts (
    team_id,
    candidate_id,
    artifact_type,
    status,
    preview_url,
    screenshot_url,
    commit_sha,
    platform,
    screenshots_json,
    pixel_diff_heatmap_url,
    recording_url,
    install_binary_url,
    openapi_diff_json,
    perf_metrics_json,
    sample_response_json,
    created_by_member_id
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
RETURNING id, team_id, candidate_id, artifact_type, status, preview_url, screenshot_url,
          openapi_diff_json, perf_metrics_json, sample_response_json, created_by_member_id, created_at,
          commit_sha, platform, screenshots_json, pixel_diff_heatmap_url, recording_url, install_binary_url;

-- name: ListPreviewArtifactsByCandidate :many
SELECT id, team_id, candidate_id, artifact_type, status, preview_url, screenshot_url,
       openapi_diff_json, perf_metrics_json, sample_response_json, created_by_member_id, created_at,
       commit_sha, platform, screenshots_json, pixel_diff_heatmap_url, recording_url, install_binary_url
FROM hymn.preview_artifacts
WHERE team_id = $1 AND candidate_id = $2
ORDER BY created_at DESC, id ASC;

-- name: ListPreviewArtifactsByTopic :many
SELECT pa.id, pa.team_id, pa.candidate_id, pa.artifact_type, pa.status, pa.preview_url, pa.screenshot_url,
       pa.openapi_diff_json, pa.perf_metrics_json, pa.sample_response_json, pa.created_by_member_id, pa.created_at,
       pa.commit_sha, pa.platform, pa.screenshots_json, pa.pixel_diff_heatmap_url, pa.recording_url, pa.install_binary_url
FROM hymn.preview_artifacts pa
INNER JOIN hymn.arena_candidates ac ON ac.id = pa.candidate_id
WHERE pa.team_id = $1 AND ac.topic_id = $2
ORDER BY pa.created_at DESC, pa.id ASC;

-- name: FindOpenArenaCandidatesByBranch :many
SELECT c.id,
       c.team_id,
       c.topic_id,
       c.member_id,
       COALESCE(u.display_name, CASE WHEN tm.member_type = 'bot' THEN 'Bot' ELSE '' END)::TEXT AS member_display_name,
       c.branch_name,
       c.label,
       c.workspace_id,
       c.preview_container_id,
       c.preview_route_slug,
       c.status,
       c.cleanup_status,
       c.cleanup_error,
       c.created_at,
       c.updated_at,
       t.repo_id AS topic_repo_id
FROM hymn.arena_candidates c
INNER JOIN hymn.arena_topics t ON t.id = c.topic_id
LEFT JOIN hymn.team_members tm ON tm.id = c.member_id
LEFT JOIN hymn.users u ON u.id = tm.user_id
WHERE c.team_id = $1
  AND c.branch_name = $2
  AND t.status = 'open'
  AND c.status <> 'eliminated'
ORDER BY c.created_at DESC, c.id ASC;

-- name: GetArenaCandidateByTopicAndBranch :one
SELECT c.id,
       c.team_id,
       c.topic_id,
       c.member_id,
       COALESCE(u.display_name, CASE WHEN tm.member_type = 'bot' THEN 'Bot' ELSE '' END)::TEXT AS member_display_name,
       c.branch_name,
       c.label,
       c.workspace_id,
       c.preview_container_id,
       c.preview_route_slug,
       c.status,
       c.cleanup_status,
       c.cleanup_error,
       c.created_at,
       c.updated_at
FROM hymn.arena_candidates c
LEFT JOIN hymn.team_members tm ON tm.id = c.member_id
LEFT JOIN hymn.users u ON u.id = tm.user_id
WHERE c.team_id = $1 AND c.topic_id = $2 AND c.branch_name = $3;

-- name: MarkCandidatePreviewArtifactsDestroyed :exec
UPDATE hymn.preview_artifacts
SET status = 'destroyed'
WHERE team_id = $1 AND candidate_id = $2 AND status <> 'destroyed';

-- name: CreateArenaPinComment :one
INSERT INTO hymn.arena_pin_comments (
    team_id,
    topic_id,
    candidate_id,
    author_member_id,
    artifact_id,
    x_pct,
    y_pct,
    anchor_path,
    body
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING id, team_id, topic_id, candidate_id, author_member_id, artifact_id,
          x_pct, y_pct, anchor_path, body, resolved, created_at, updated_at;

-- name: GetArenaPinComment :one
SELECT p.id,
       p.team_id,
       p.topic_id,
       p.candidate_id,
       p.author_member_id,
       COALESCE(u.display_name, CASE WHEN tm.member_type = 'bot' THEN 'Bot' ELSE '' END)::TEXT AS author_display_name,
       p.artifact_id,
       p.x_pct,
       p.y_pct,
       p.anchor_path,
       p.body,
       p.resolved,
       p.created_at,
       p.updated_at
FROM hymn.arena_pin_comments p
LEFT JOIN hymn.team_members tm ON tm.id = p.author_member_id
LEFT JOIN hymn.users u ON u.id = tm.user_id
WHERE p.team_id = $1 AND p.id = $2;

-- name: ListArenaPinCommentsByTopic :many
SELECT p.id,
       p.team_id,
       p.topic_id,
       p.candidate_id,
       p.author_member_id,
       COALESCE(u.display_name, CASE WHEN tm.member_type = 'bot' THEN 'Bot' ELSE '' END)::TEXT AS author_display_name,
       p.artifact_id,
       p.x_pct,
       p.y_pct,
       p.anchor_path,
       p.body,
       p.resolved,
       p.created_at,
       p.updated_at
FROM hymn.arena_pin_comments p
LEFT JOIN hymn.team_members tm ON tm.id = p.author_member_id
LEFT JOIN hymn.users u ON u.id = tm.user_id
WHERE p.team_id = $1 AND p.topic_id = $2
ORDER BY p.created_at ASC, p.id ASC;

-- name: UpdateArenaPinComment :one
UPDATE hymn.arena_pin_comments
SET body = $3,
    resolved = $4,
    updated_at = now()
WHERE team_id = $1 AND id = $2
RETURNING id, team_id, topic_id, candidate_id, author_member_id, artifact_id,
          x_pct, y_pct, anchor_path, body, resolved, created_at, updated_at;

-- name: UpsertArenaVote :exec
INSERT INTO hymn.arena_votes (team_id, topic_id, candidate_id, member_id)
VALUES ($1, $2, $3, $4)
ON CONFLICT (candidate_id, member_id) DO NOTHING;

-- name: DeleteArenaVote :exec
DELETE FROM hymn.arena_votes
WHERE team_id = $1 AND candidate_id = $2 AND member_id = $3;

-- name: ListArenaVotesByTopic :many
SELECT id, team_id, topic_id, candidate_id, member_id, created_at
FROM hymn.arena_votes
WHERE team_id = $1 AND topic_id = $2
ORDER BY created_at ASC;

-- name: CountArenaCandidateVotes :one
SELECT COUNT(*)::INT AS vote_count
FROM hymn.arena_votes
WHERE team_id = $1 AND candidate_id = $2;
