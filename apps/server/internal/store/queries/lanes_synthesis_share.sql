-- name: LockTeamSpaceForFileLanes :one
SELECT id
FROM hymn.team_spaces
WHERE id = $1
FOR UPDATE;

-- name: ListActiveFileLaneClaims :many
SELECT c.id,
       c.team_id,
       c.workspace_id,
       c.member_id,
       COALESCE(u.display_name, bp.display_name, CASE WHEN tm.member_type = 'bot' THEN 'Bot' ELSE '' END)::TEXT AS member_display_name,
       c.task_id,
       c.branch_name,
       c.lane_mode,
       c.paths,
       c.harness_type,
       c.last_heartbeat_at,
       c.expires_at,
       c.created_at,
       c.updated_at
FROM hymn.file_lane_claims c
LEFT JOIN hymn.team_members tm ON tm.id = c.member_id
LEFT JOIN hymn.users u ON u.id = tm.user_id
LEFT JOIN hymn.team_bot_profiles bp ON bp.member_id = tm.id
WHERE c.team_id = $1
  AND c.expires_at > $2
  AND (sqlc.arg(branch_name)::TEXT = '' OR c.branch_name = sqlc.arg(branch_name)::TEXT)
ORDER BY c.updated_at DESC, c.id ASC;

-- name: GetFileLaneClaim :one
SELECT c.id,
       c.team_id,
       c.workspace_id,
       c.member_id,
       COALESCE(u.display_name, bp.display_name, CASE WHEN tm.member_type = 'bot' THEN 'Bot' ELSE '' END)::TEXT AS member_display_name,
       c.task_id,
       c.branch_name,
       c.lane_mode,
       c.paths,
       c.harness_type,
       c.last_heartbeat_at,
       c.expires_at,
       c.created_at,
       c.updated_at
FROM hymn.file_lane_claims c
LEFT JOIN hymn.team_members tm ON tm.id = c.member_id
LEFT JOIN hymn.users u ON u.id = tm.user_id
LEFT JOIN hymn.team_bot_profiles bp ON bp.member_id = tm.id
WHERE c.team_id = $1 AND c.id = $2;

-- name: FindCallerFileLaneClaim :one
SELECT c.id,
       c.team_id,
       c.workspace_id,
       c.member_id,
       c.task_id,
       c.branch_name,
       c.lane_mode,
       c.paths,
       c.harness_type,
       c.last_heartbeat_at,
       c.expires_at,
       c.created_at,
       c.updated_at
FROM hymn.file_lane_claims c
WHERE c.team_id = $1
  AND c.member_id = $2
  AND c.lane_mode = $3
  AND c.expires_at > $4
  AND (
      ($5::UUID IS NOT NULL AND c.workspace_id = $5::UUID)
      OR ($5::UUID IS NULL AND c.workspace_id IS NULL AND c.branch_name = $6)
  )
ORDER BY c.updated_at DESC
LIMIT 1
FOR UPDATE;

-- name: InsertFileLaneClaim :one
INSERT INTO hymn.file_lane_claims (
    team_id,
    workspace_id,
    member_id,
    task_id,
    branch_name,
    lane_mode,
    paths,
    harness_type,
    last_heartbeat_at,
    expires_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
RETURNING id, team_id, workspace_id, member_id, task_id, branch_name, lane_mode, paths, harness_type, last_heartbeat_at, expires_at, created_at, updated_at;

-- name: UpdateFileLaneClaim :one
UPDATE hymn.file_lane_claims
SET workspace_id = $3,
    task_id = $4,
    branch_name = $5,
    lane_mode = $6,
    paths = $7,
    harness_type = $8,
    last_heartbeat_at = $9,
    expires_at = $10,
    updated_at = $9
WHERE team_id = $1 AND id = $2
RETURNING id, team_id, workspace_id, member_id, task_id, branch_name, lane_mode, paths, harness_type, last_heartbeat_at, expires_at, created_at, updated_at;

-- name: DeleteFileLaneClaim :execrows
DELETE FROM hymn.file_lane_claims
WHERE team_id = $1 AND id = $2;

-- name: ListFileLaneCollisions :many
SELECT col.id,
       col.team_id,
       col.path,
       col.active_claim_id,
       col.colliding_claim_id,
       col.active_member_id,
       COALESCE(au.display_name, abp.display_name, CASE WHEN atm.member_type = 'bot' THEN 'Bot' ELSE '' END)::TEXT AS active_member_display_name,
       col.colliding_member_id,
       COALESCE(cu.display_name, cbp.display_name, CASE WHEN ctm.member_type = 'bot' THEN 'Bot' ELSE '' END)::TEXT AS colliding_member_display_name,
       COALESCE(ac.branch_name, '')::TEXT AS active_branch_name,
       COALESCE(cc.branch_name, '')::TEXT AS colliding_branch_name,
       col.severity,
       col.status,
       col.avoidance_hint,
       col.resolved_by_member_id,
       col.resolved_at,
       col.created_at,
       col.updated_at
FROM hymn.file_lane_collisions col
LEFT JOIN hymn.team_members atm ON atm.id = col.active_member_id
LEFT JOIN hymn.users au ON au.id = atm.user_id
LEFT JOIN hymn.team_bot_profiles abp ON abp.member_id = atm.id
LEFT JOIN hymn.team_members ctm ON ctm.id = col.colliding_member_id
LEFT JOIN hymn.users cu ON cu.id = ctm.user_id
LEFT JOIN hymn.team_bot_profiles cbp ON cbp.member_id = ctm.id
LEFT JOIN hymn.file_lane_claims ac ON ac.id = col.active_claim_id
LEFT JOIN hymn.file_lane_claims cc ON cc.id = col.colliding_claim_id
WHERE col.team_id = $1
  AND (
      col.status <> 'open'
      OR (ac.expires_at > sqlc.arg(now)::TIMESTAMPTZ AND cc.expires_at > sqlc.arg(now)::TIMESTAMPTZ)
  )
  AND (
      sqlc.arg(branch_name)::TEXT = ''
      OR ac.branch_name = sqlc.arg(branch_name)::TEXT
      OR cc.branch_name = sqlc.arg(branch_name)::TEXT
  )
ORDER BY CASE WHEN col.status = 'open' THEN 0 ELSE 1 END, col.created_at DESC, col.id ASC
LIMIT 100;

-- name: GetFileLaneCollision :one
SELECT col.id,
       col.team_id,
       col.path,
       col.active_claim_id,
       col.colliding_claim_id,
       col.active_member_id,
       COALESCE(au.display_name, abp.display_name, CASE WHEN atm.member_type = 'bot' THEN 'Bot' ELSE '' END)::TEXT AS active_member_display_name,
       col.colliding_member_id,
       COALESCE(cu.display_name, cbp.display_name, CASE WHEN ctm.member_type = 'bot' THEN 'Bot' ELSE '' END)::TEXT AS colliding_member_display_name,
       COALESCE(ac.branch_name, '')::TEXT AS active_branch_name,
       COALESCE(cc.branch_name, '')::TEXT AS colliding_branch_name,
       col.severity,
       col.status,
       col.avoidance_hint,
       col.resolved_by_member_id,
       col.resolved_at,
       col.created_at,
       col.updated_at
FROM hymn.file_lane_collisions col
LEFT JOIN hymn.team_members atm ON atm.id = col.active_member_id
LEFT JOIN hymn.users au ON au.id = atm.user_id
LEFT JOIN hymn.team_bot_profiles abp ON abp.member_id = atm.id
LEFT JOIN hymn.team_members ctm ON ctm.id = col.colliding_member_id
LEFT JOIN hymn.users cu ON cu.id = ctm.user_id
LEFT JOIN hymn.team_bot_profiles cbp ON cbp.member_id = ctm.id
LEFT JOIN hymn.file_lane_claims ac ON ac.id = col.active_claim_id
LEFT JOIN hymn.file_lane_claims cc ON cc.id = col.colliding_claim_id
WHERE col.team_id = $1 AND col.id = $2;

-- name: FindOpenFileLaneCollision :one
SELECT id
FROM hymn.file_lane_collisions
WHERE team_id = $1
  AND status IN ('open', 'acknowledged')
  AND path = $2
  AND (
      (active_claim_id = $3 AND colliding_claim_id = $4)
      OR (active_claim_id = $4 AND colliding_claim_id = $3)
  )
LIMIT 1;

-- name: InsertFileLaneCollision :one
INSERT INTO hymn.file_lane_collisions (
    team_id,
    path,
    active_claim_id,
    colliding_claim_id,
    active_member_id,
    colliding_member_id,
    severity,
    status,
    avoidance_hint
)
VALUES ($1, $2, $3, $4, $5, $6, $7, 'open', $8)
RETURNING id;

-- name: RefreshOpenFileLaneCollision :exec
UPDATE hymn.file_lane_collisions
SET active_claim_id = $3,
    colliding_claim_id = $4,
    active_member_id = $5,
    colliding_member_id = $6,
    severity = $7,
    avoidance_hint = $8,
    updated_at = $9
WHERE team_id = $1 AND id = $2;

-- name: ResolveFileLaneCollision :one
UPDATE hymn.file_lane_collisions
SET status = $3,
    resolved_by_member_id = $4,
    resolved_at = $5,
    updated_at = $6
WHERE team_id = $1 AND id = $2
RETURNING id;

-- name: ListOpenFileLaneCollisionsByClaim :many
SELECT id, path, active_claim_id, colliding_claim_id
FROM hymn.file_lane_collisions
WHERE team_id = $1
  AND status IN ('open', 'acknowledged')
  AND (active_claim_id = $2 OR colliding_claim_id = $2);

-- name: ResolveFileLaneCollisionsByIDs :exec
UPDATE hymn.file_lane_collisions
SET status = 'resolved',
    resolved_by_member_id = $2,
    resolved_at = $3,
    updated_at = $3
WHERE team_id = $1
  AND status IN ('open', 'acknowledged')
  AND id = ANY(sqlc.arg(ids)::UUID[]);

-- name: ResolveOpenFileLaneCollisionsByClaim :exec
UPDATE hymn.file_lane_collisions
SET status = 'resolved',
    resolved_by_member_id = $3,
    resolved_at = $4,
    updated_at = $4
WHERE team_id = $1
  AND status IN ('open', 'acknowledged')
  AND (active_claim_id = $2 OR colliding_claim_id = $2);

-- name: CreateArenaSynthesis :one
INSERT INTO hymn.arena_syntheses (
    team_id,
    topic_id,
    result_candidate_id,
    source_pin_ids,
    source_candidate_ids,
    synthesis_prompt,
    harness_type,
    status,
    created_by_member_id
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING id, team_id, topic_id, result_candidate_id, source_pin_ids, source_candidate_ids,
          synthesis_prompt, harness_type, status, created_by_member_id, created_at, updated_at;

-- name: ListArenaSynthesesByTopic :many
SELECT id, team_id, topic_id, result_candidate_id, source_pin_ids, source_candidate_ids,
       synthesis_prompt, harness_type, status, created_by_member_id, created_at, updated_at
FROM hymn.arena_syntheses
WHERE team_id = $1 AND topic_id = $2
ORDER BY created_at DESC, id ASC;

-- name: UpdateArenaSynthesisStatusByCandidate :exec
UPDATE hymn.arena_syntheses
SET status = $3,
    updated_at = now()
WHERE team_id = $1
  AND result_candidate_id = $2
  AND (status = 'synthesizing' OR (status = 'failed' AND $3 = 'ready'));

-- name: CreateArenaShareLink :one
INSERT INTO hymn.arena_share_links (
    team_id,
    topic_id,
    token_hash,
    access_code_hash,
    label,
    allow_pins,
    allow_votes,
    expires_at,
    created_by_member_id
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING id, team_id, topic_id, token_hash, access_code_hash, label, allow_pins, allow_votes,
          expires_at, revoked_at, failed_attempts, locked_until, created_by_member_id, last_accessed_at, created_at;

-- name: ListArenaShareLinksByTopic :many
SELECT l.id,
       l.team_id,
       l.topic_id,
       l.token_hash,
       l.access_code_hash,
       l.label,
       l.allow_pins,
       l.allow_votes,
       l.expires_at,
       l.revoked_at,
       l.failed_attempts,
       l.locked_until,
       l.created_by_member_id,
       l.last_accessed_at,
       l.created_at,
       (SELECT COUNT(*)::INT FROM hymn.arena_guest_pins gp WHERE gp.share_link_id = l.id) AS guest_pin_count,
       (SELECT COUNT(*)::INT FROM hymn.arena_guest_votes gv WHERE gv.share_link_id = l.id) AS guest_vote_count
FROM hymn.arena_share_links l
WHERE l.team_id = $1 AND l.topic_id = $2
ORDER BY l.created_at DESC, l.id ASC;

-- name: GetArenaShareLinkByID :one
SELECT l.id,
       l.team_id,
       l.topic_id,
       l.token_hash,
       l.access_code_hash,
       l.label,
       l.allow_pins,
       l.allow_votes,
       l.expires_at,
       l.revoked_at,
       l.failed_attempts,
       l.locked_until,
       l.created_by_member_id,
       l.last_accessed_at,
       l.created_at,
       (SELECT COUNT(*)::INT FROM hymn.arena_guest_pins gp WHERE gp.share_link_id = l.id) AS guest_pin_count,
       (SELECT COUNT(*)::INT FROM hymn.arena_guest_votes gv WHERE gv.share_link_id = l.id) AS guest_vote_count
FROM hymn.arena_share_links l
WHERE l.team_id = $1 AND l.id = $2;

-- name: GetArenaShareLinkByTokenHash :one
SELECT id,
       team_id,
       topic_id,
       token_hash,
       access_code_hash,
       label,
       allow_pins,
       allow_votes,
       expires_at,
       revoked_at,
       failed_attempts,
       locked_until,
       created_by_member_id,
       last_accessed_at,
       created_at
FROM hymn.arena_share_links
WHERE token_hash = $1;

-- name: GetArenaShareLinkByTokenHashForUpdate :one
SELECT id,
       team_id,
       topic_id,
       token_hash,
       access_code_hash,
       label,
       allow_pins,
       allow_votes,
       expires_at,
       revoked_at,
       failed_attempts,
       locked_until,
       created_by_member_id,
       last_accessed_at,
       created_at
FROM hymn.arena_share_links
WHERE token_hash = $1
FOR UPDATE;

-- name: RevokeArenaShareLink :one
UPDATE hymn.arena_share_links
SET revoked_at = $4
WHERE team_id = $1 AND topic_id = $2 AND id = $3 AND revoked_at IS NULL
RETURNING id;

-- name: RecordArenaShareLinkFailedAttempt :one
UPDATE hymn.arena_share_links
SET failed_attempts = CASE
        WHEN locked_until IS NOT NULL AND locked_until > sqlc.arg(now)::TIMESTAMPTZ THEN failed_attempts
        ELSE failed_attempts + 1
    END,
    locked_until = CASE
        WHEN locked_until IS NOT NULL AND locked_until > sqlc.arg(now)::TIMESTAMPTZ THEN locked_until
        WHEN failed_attempts + 1 >= 3 * sqlc.arg(lock_threshold)::INT THEN expires_at
        WHEN (failed_attempts + 1) % sqlc.arg(lock_threshold)::INT = 0 THEN sqlc.arg(lock_until)::TIMESTAMPTZ
        ELSE NULL
    END
WHERE id = sqlc.arg(id)
RETURNING id, team_id, topic_id, token_hash, access_code_hash, label, allow_pins, allow_votes,
          expires_at, revoked_at, failed_attempts, locked_until, created_by_member_id, last_accessed_at, created_at;

-- name: ResetArenaShareLinkAccess :one
UPDATE hymn.arena_share_links
SET locked_until = NULL,
    last_accessed_at = $2
WHERE id = $1
  AND revoked_at IS NULL
  AND expires_at > $2
  AND (locked_until IS NULL OR locked_until <= $2)
RETURNING id, team_id, topic_id, token_hash, access_code_hash, label, allow_pins, allow_votes,
          expires_at, revoked_at, failed_attempts, locked_until, created_by_member_id, last_accessed_at, created_at;

-- name: CreateArenaGuestPin :one
INSERT INTO hymn.arena_guest_pins (
    team_id,
    topic_id,
    candidate_id,
    share_link_id,
    guest_name,
    guest_key,
    x_pct,
    y_pct,
    body
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING id, team_id, topic_id, candidate_id, share_link_id, guest_name, guest_key, x_pct, y_pct, body, created_at;

-- name: ListArenaGuestPinsByTopic :many
SELECT id, team_id, topic_id, candidate_id, share_link_id, guest_name, guest_key, x_pct, y_pct, body, created_at
FROM hymn.arena_guest_pins
WHERE team_id = $1 AND topic_id = $2
ORDER BY created_at ASC, id ASC;

-- name: UpsertArenaGuestVote :exec
INSERT INTO hymn.arena_guest_votes (
    team_id,
    topic_id,
    candidate_id,
    share_link_id,
    guest_key,
    guest_name
)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (share_link_id, candidate_id, guest_key) DO NOTHING;

-- name: DeleteArenaGuestVote :exec
DELETE FROM hymn.arena_guest_votes
WHERE share_link_id = $1 AND candidate_id = $2 AND guest_key = $3;

-- name: CountArenaCandidateGuestVotes :one
SELECT COUNT(*)::INT AS vote_count
FROM hymn.arena_guest_votes
WHERE team_id = $1 AND candidate_id = $2;

-- name: ListArenaGuestVotesByTopic :many
SELECT id, team_id, topic_id, candidate_id, share_link_id, guest_key, guest_name, created_at
FROM hymn.arena_guest_votes
WHERE team_id = $1 AND topic_id = $2
ORDER BY created_at ASC, id ASC;
