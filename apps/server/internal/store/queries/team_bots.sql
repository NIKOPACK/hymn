-- name: LockTeamSpaceForBots :one
SELECT id
FROM hymn.team_spaces
WHERE id = $1
FOR UPDATE;

-- name: ListTeamBotProfiles :many
SELECT bp.member_id,
       bp.team_id,
       bp.display_name,
       bp.slug,
       bp.harness_type,
       bp.model_id,
       bp.status,
       bp.monthly_budget_cents,
       bp.egress_allowlist,
       bp.rules_readonly_locked,
       bp.max_concurrent_jobs,
       bp.created_by_member_id,
       bp.created_at,
       bp.updated_at,
       (
           SELECT COUNT(*)::INT
           FROM hymn.async_agent_jobs j
           WHERE j.team_id = bp.team_id
             AND j.bot_member_id = bp.member_id
             AND j.status IN ('running', 'validating_pr')
       ) AS running_job_count,
       (
           SELECT COUNT(*)::INT
           FROM hymn.async_agent_jobs j
           WHERE j.team_id = bp.team_id
             AND j.bot_member_id = bp.member_id
             AND j.status = 'queued'
       ) AS queued_job_count,
       (
           SELECT COALESCE(SUM(mul.cost_cents), 0)::BIGINT
           FROM hymn.model_usage_ledger mul
           WHERE mul.team_id = bp.team_id
             AND mul.member_id = bp.member_id
             AND mul.created_at >= sqlc.arg(month_start)::TIMESTAMPTZ
       ) AS month_spend_cents
FROM hymn.team_bot_profiles bp
WHERE bp.team_id = $1
ORDER BY bp.created_at ASC, bp.member_id ASC;

-- name: GetTeamBotProfile :one
SELECT bp.member_id,
       bp.team_id,
       bp.display_name,
       bp.slug,
       bp.harness_type,
       bp.model_id,
       bp.status,
       bp.monthly_budget_cents,
       bp.egress_allowlist,
       bp.rules_readonly_locked,
       bp.max_concurrent_jobs,
       bp.created_by_member_id,
       bp.created_at,
       bp.updated_at,
       (
           SELECT COUNT(*)::INT
           FROM hymn.async_agent_jobs j
           WHERE j.team_id = bp.team_id
             AND j.bot_member_id = bp.member_id
             AND j.status IN ('running', 'validating_pr')
       ) AS running_job_count,
       (
           SELECT COUNT(*)::INT
           FROM hymn.async_agent_jobs j
           WHERE j.team_id = bp.team_id
             AND j.bot_member_id = bp.member_id
             AND j.status = 'queued'
       ) AS queued_job_count,
       (
           SELECT COALESCE(SUM(mul.cost_cents), 0)::BIGINT
           FROM hymn.model_usage_ledger mul
           WHERE mul.team_id = bp.team_id
             AND mul.member_id = bp.member_id
             AND mul.created_at >= sqlc.arg(month_start)::TIMESTAMPTZ
       ) AS month_spend_cents
FROM hymn.team_bot_profiles bp
WHERE bp.team_id = $1 AND bp.member_id = $2;

-- name: GetTeamBotProfileForUpdate :one
SELECT member_id,
       team_id,
       display_name,
       slug,
       harness_type,
       model_id,
       status,
       monthly_budget_cents,
       egress_allowlist,
       rules_readonly_locked,
       max_concurrent_jobs,
       created_by_member_id,
       created_at,
       updated_at
FROM hymn.team_bot_profiles
WHERE team_id = $1 AND member_id = $2
FOR UPDATE;

-- name: CreateTeamBotProfile :one
INSERT INTO hymn.team_bot_profiles (
    member_id,
    team_id,
    display_name,
    slug,
    harness_type,
    model_id,
    status,
    monthly_budget_cents,
    egress_allowlist,
    rules_readonly_locked,
    max_concurrent_jobs,
    created_by_member_id
)
VALUES ($1, $2, $3, $4, $5, $6, 'idle', $7, $8, $9, $10, $11)
RETURNING member_id, team_id, display_name, slug, harness_type, model_id, status,
          monthly_budget_cents, egress_allowlist, rules_readonly_locked, max_concurrent_jobs,
          created_by_member_id, created_at, updated_at;

-- name: UpdateTeamBotProfile :one
UPDATE hymn.team_bot_profiles
SET display_name = $3,
    harness_type = $4,
    model_id = $5,
    status = $6,
    monthly_budget_cents = $7,
    egress_allowlist = $8,
    rules_readonly_locked = $9,
    max_concurrent_jobs = $10,
    updated_at = now()
WHERE team_id = $1 AND member_id = $2
RETURNING member_id, team_id, display_name, slug, harness_type, model_id, status,
          monthly_budget_cents, egress_allowlist, rules_readonly_locked, max_concurrent_jobs,
          created_by_member_id, created_at, updated_at;

-- name: UpdateTeamBotProfileStatus :exec
UPDATE hymn.team_bot_profiles
SET status = $3,
    updated_at = now()
WHERE team_id = $1 AND member_id = $2;

-- name: DeleteBotTeamMember :execrows
DELETE FROM hymn.team_members
WHERE team_id = $1 AND id = $2 AND member_type = 'bot';

-- name: CountBotActiveJobs :one
SELECT COUNT(*)::INT
FROM hymn.async_agent_jobs
WHERE team_id = $1
  AND bot_member_id = $2
  AND status IN ('running', 'validating_pr');

-- name: CountDependentJobsBlockingBotDelete :one
SELECT COUNT(*)::INT
FROM hymn.async_agent_jobs dep
JOIN hymn.async_agent_jobs parent ON parent.id = dep.depends_on_job_id
WHERE dep.team_id = $1
  AND parent.team_id = $1
  AND parent.bot_member_id = $2
  AND dep.bot_member_id <> $2
  AND parent.status <> 'pr_opened'
  AND dep.status IN ('queued', 'running', 'validating_pr');

-- name: GetBotMonthSpendCents :one
SELECT COALESCE(SUM(cost_cents), 0)::BIGINT
FROM hymn.model_usage_ledger
WHERE team_id = $1
  AND member_id = $2
  AND created_at >= $3;

-- name: ListAsyncAgentJobs :many
SELECT j.id,
       j.team_id,
       j.bot_member_id,
       COALESCE(bp.display_name, 'Bot')::TEXT AS bot_display_name,
       COALESCE(bp.slug, '')::TEXT AS bot_slug,
       j.sponsor_member_id,
       COALESCE(su.display_name, '')::TEXT AS sponsor_display_name,
       j.task_id,
       j.bug_id,
       j.repo_id,
       j.title,
       j.instructions,
       j.base_branch,
       j.working_branch,
       j.priority,
       j.queue_position,
       j.depends_on_job_id,
       j.status,
       j.status_detail,
       j.pr_number,
       j.pr_url,
       j.pr_commit_sha,
       j.snapshot_id,
       j.file_lane_claim_id,
       j.target_paths,
       j.touched_paths,
       j.rule_violation_blocked,
       j.egress_policy_applied,
       j.started_at,
       j.finished_at,
       j.cancelled_by_member_id,
       j.created_at,
       j.updated_at
FROM hymn.async_agent_jobs j
LEFT JOIN hymn.team_bot_profiles bp ON bp.member_id = j.bot_member_id
LEFT JOIN hymn.team_members stm ON stm.id = j.sponsor_member_id
LEFT JOIN hymn.users su ON su.id = stm.user_id
WHERE j.team_id = $1
  AND (sqlc.narg('bot_member_id')::UUID IS NULL OR j.bot_member_id = sqlc.narg('bot_member_id')::UUID)
  AND (sqlc.narg('status')::TEXT IS NULL OR j.status = sqlc.narg('status')::TEXT)
ORDER BY CASE WHEN j.status = 'queued' THEN 0 ELSE 1 END,
         j.queue_position ASC,
         j.created_at DESC,
         j.id ASC;

-- name: GetAsyncAgentJob :one
SELECT j.id,
       j.team_id,
       j.bot_member_id,
       COALESCE(bp.display_name, 'Bot')::TEXT AS bot_display_name,
       COALESCE(bp.slug, '')::TEXT AS bot_slug,
       j.sponsor_member_id,
       COALESCE(su.display_name, '')::TEXT AS sponsor_display_name,
       j.task_id,
       j.bug_id,
       j.repo_id,
       j.title,
       j.instructions,
       j.base_branch,
       j.working_branch,
       j.priority,
       j.queue_position,
       j.depends_on_job_id,
       j.status,
       j.status_detail,
       j.pr_number,
       j.pr_url,
       j.pr_commit_sha,
       j.snapshot_id,
       j.file_lane_claim_id,
       j.target_paths,
       j.touched_paths,
       j.rule_violation_blocked,
       j.egress_policy_applied,
       j.started_at,
       j.finished_at,
       j.cancelled_by_member_id,
       j.created_at,
       j.updated_at
FROM hymn.async_agent_jobs j
LEFT JOIN hymn.team_bot_profiles bp ON bp.member_id = j.bot_member_id
LEFT JOIN hymn.team_members stm ON stm.id = j.sponsor_member_id
LEFT JOIN hymn.users su ON su.id = stm.user_id
WHERE j.team_id = $1 AND j.id = $2;

-- name: GetAsyncAgentJobForUpdate :one
SELECT id,
       team_id,
       bot_member_id,
       sponsor_member_id,
       task_id,
       bug_id,
       repo_id,
       title,
       instructions,
       base_branch,
       working_branch,
       priority,
       queue_position,
       depends_on_job_id,
       status,
       status_detail,
       pr_number,
       pr_url,
       pr_commit_sha,
       snapshot_id,
       file_lane_claim_id,
       target_paths,
       touched_paths,
       rule_violation_blocked,
       egress_policy_applied,
       started_at,
       finished_at,
       cancelled_by_member_id,
       created_at,
       updated_at
FROM hymn.async_agent_jobs
WHERE team_id = $1 AND id = $2
FOR UPDATE;

-- name: CreateAsyncAgentJob :one
INSERT INTO hymn.async_agent_jobs (
    team_id,
    bot_member_id,
    sponsor_member_id,
    task_id,
    bug_id,
    repo_id,
    title,
    instructions,
    base_branch,
    working_branch,
    priority,
    queue_position,
    depends_on_job_id,
    status,
    target_paths,
    egress_policy_applied
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, 'queued', $14, true)
RETURNING id;

-- name: UpdateAsyncAgentJobWorkingBranch :exec
UPDATE hymn.async_agent_jobs
SET working_branch = $3,
    updated_at = now()
WHERE team_id = $1 AND id = $2;

-- name: UpdateAsyncAgentJobQueuePosition :exec
UPDATE hymn.async_agent_jobs
SET queue_position = $3,
    updated_at = now()
WHERE team_id = $1 AND id = $2;

-- name: StartAsyncAgentJob :exec
UPDATE hymn.async_agent_jobs
SET status = 'running',
    working_branch = $3,
    file_lane_claim_id = $4,
    queue_position = 0,
    started_at = $5,
    updated_at = now()
WHERE team_id = $1 AND id = $2;

-- name: StopAsyncAgentJob :exec
UPDATE hymn.async_agent_jobs
SET status = 'cancelled',
    status_detail = $3,
    cancelled_by_member_id = $4,
    finished_at = $5,
    queue_position = 0,
    file_lane_claim_id = NULL,
    updated_at = now()
WHERE team_id = $1 AND id = $2;

-- name: CompleteAsyncAgentJobConflict :execrows
UPDATE hymn.async_agent_jobs
SET status = 'conflict_handoff',
    status_detail = $3,
    snapshot_id = $4,
    touched_paths = $5,
    finished_at = $6,
    file_lane_claim_id = NULL,
    updated_at = now()
WHERE team_id = $1 AND id = $2 AND rule_violation_blocked = false;

-- name: CompleteAsyncAgentJobPR :execrows
UPDATE hymn.async_agent_jobs
SET status = 'pr_opened',
    status_detail = $3,
    pr_number = $4,
    pr_url = $5,
    pr_commit_sha = $6,
    touched_paths = $7,
    finished_at = $8,
    file_lane_claim_id = NULL,
    updated_at = now()
WHERE team_id = $1 AND id = $2 AND rule_violation_blocked = false;

-- name: MarkAsyncAgentJobRuleViolation :exec
UPDATE hymn.async_agent_jobs
SET status = 'failed',
    rule_violation_blocked = true,
    status_detail = $3,
    touched_paths = $4,
    finished_at = $5,
    queue_position = 0,
    file_lane_claim_id = NULL,
    updated_at = now()
WHERE team_id = $1 AND id = $2;

-- name: LinkTaskCardToBot :exec
UPDATE hymn.task_cards
SET assignee_member_id = $3,
    updated_at = now()
WHERE team_id = $1 AND id = $2;

-- name: LockBotTaskAssignee :one
SELECT assignee_member_id FROM hymn.task_cards WHERE team_id = $1 AND id = $2 FOR UPDATE;

-- name: CompleteTaskCardForBotPR :exec
UPDATE hymn.task_cards
SET branch_name = $3,
    pr_url = $4,
    pr_status = 'pr_open',
    status = CASE WHEN status IN ('todo', 'in_progress') THEN 'in_review' ELSE status END,
    updated_at = now()
WHERE team_id = $1 AND id = $2;

-- name: ListRuleProposals :many
SELECT rp.id,
       rp.team_id,
       rp.bot_member_id,
       COALESCE(bp.display_name, '')::TEXT AS bot_display_name,
       rp.job_id,
       rp.target_file,
       rp.summary,
       rp.diff_snippet,
       rp.rationale,
       rp.status,
       rp.decided_by_member_id,
       COALESCE(du.display_name, '')::TEXT AS decided_by_name,
       rp.decision_note,
       rp.decided_at,
       rp.created_at,
       rp.updated_at
FROM hymn.rule_proposals rp
LEFT JOIN hymn.team_bot_profiles bp ON bp.member_id = rp.bot_member_id
LEFT JOIN hymn.team_members dtm ON dtm.id = rp.decided_by_member_id
LEFT JOIN hymn.users du ON du.id = dtm.user_id
WHERE rp.team_id = $1
  AND (sqlc.narg('status')::TEXT IS NULL OR rp.status = sqlc.narg('status')::TEXT)
ORDER BY rp.created_at DESC, rp.id ASC;

-- name: GetRuleProposal :one
SELECT rp.id,
       rp.team_id,
       rp.bot_member_id,
       COALESCE(bp.display_name, '')::TEXT AS bot_display_name,
       rp.job_id,
       rp.target_file,
       rp.summary,
       rp.diff_snippet,
       rp.rationale,
       rp.status,
       rp.decided_by_member_id,
       COALESCE(du.display_name, '')::TEXT AS decided_by_name,
       rp.decision_note,
       rp.decided_at,
       rp.created_at,
       rp.updated_at
FROM hymn.rule_proposals rp
LEFT JOIN hymn.team_bot_profiles bp ON bp.member_id = rp.bot_member_id
LEFT JOIN hymn.team_members dtm ON dtm.id = rp.decided_by_member_id
LEFT JOIN hymn.users du ON du.id = dtm.user_id
WHERE rp.team_id = $1 AND rp.id = $2;

-- name: GetRuleProposalForUpdate :one
SELECT id,
       team_id,
       bot_member_id,
       job_id,
       target_file,
       summary,
       diff_snippet,
       rationale,
       status,
       decided_by_member_id,
       decision_note,
       decided_at,
       created_at,
       updated_at
FROM hymn.rule_proposals
WHERE team_id = $1 AND id = $2
FOR UPDATE;

-- name: CreateRuleProposal :one
INSERT INTO hymn.rule_proposals (
    team_id,
    bot_member_id,
    job_id,
    target_file,
    summary,
    diff_snippet,
    rationale,
    status
)
VALUES ($1, $2, $3, $4, $5, $6, $7, 'pending')
RETURNING id;

-- name: DecideRuleProposal :one
UPDATE hymn.rule_proposals
SET status = $3,
    decided_by_member_id = $4,
    decision_note = $5,
    decided_at = $6,
    updated_at = now()
WHERE team_id = $1 AND id = $2 AND status = 'pending'
RETURNING id;
