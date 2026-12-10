-- name: AcquireTaskSequenceLock :exec
SELECT pg_advisory_xact_lock(7281902);

-- name: NextTeamTaskSeqNumber :one
SELECT COALESCE(MAX(seq_number), 0)::INT + 1 AS next_seq
FROM hymn.task_cards
WHERE team_id = $1;

-- name: CreateTaskCard :one
INSERT INTO hymn.task_cards (
    team_id,
    repo_id,
    seq_number,
    external_issue_id,
    title,
    description,
    kind,
    status,
    priority,
    assignee_member_id,
    branch_name,
    pr_url,
    pr_status,
    workspace_id,
    created_by_member_id
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
RETURNING id, team_id, repo_id, seq_number, external_issue_id, title, description, kind, status, priority,
          assignee_member_id, branch_name, pr_url, pr_status, workspace_id, created_by_member_id, created_at, updated_at;

-- name: ListTeamTaskCards :many
SELECT tc.id,
       tc.team_id,
       tc.repo_id,
       tc.seq_number,
       tc.external_issue_id,
       tc.title,
       tc.description,
       tc.kind,
       tc.status,
       tc.priority,
       tc.assignee_member_id,
       COALESCE(u.display_name, bp.display_name, CASE WHEN tm.member_type = 'bot' THEN 'Bot' ELSE '' END)::TEXT AS assignee_display_name,
       tc.branch_name,
       tc.pr_url,
       tc.pr_status,
       tc.workspace_id,
       tc.created_by_member_id,
       tc.created_at,
       tc.updated_at
FROM hymn.task_cards tc
LEFT JOIN hymn.team_members tm ON tm.id = tc.assignee_member_id
LEFT JOIN hymn.users u ON u.id = tm.user_id
LEFT JOIN hymn.team_bot_profiles bp ON bp.member_id = tm.id
WHERE tc.team_id = $1
ORDER BY tc.seq_number DESC;

-- name: GetTaskCard :one
SELECT tc.id,
       tc.team_id,
       tc.repo_id,
       tc.seq_number,
       tc.external_issue_id,
       tc.title,
       tc.description,
       tc.kind,
       tc.status,
       tc.priority,
       tc.assignee_member_id,
       COALESCE(u.display_name, bp.display_name, CASE WHEN tm.member_type = 'bot' THEN 'Bot' ELSE '' END)::TEXT AS assignee_display_name,
       tc.branch_name,
       tc.pr_url,
       tc.pr_status,
       tc.workspace_id,
       tc.created_by_member_id,
       tc.created_at,
       tc.updated_at
FROM hymn.task_cards tc
LEFT JOIN hymn.team_members tm ON tm.id = tc.assignee_member_id
LEFT JOIN hymn.users u ON u.id = tm.user_id
LEFT JOIN hymn.team_bot_profiles bp ON bp.member_id = tm.id
WHERE tc.team_id = $1 AND tc.id = $2;

-- name: GetTaskCardByExternalIssue :one
SELECT id, team_id, repo_id, seq_number, external_issue_id, title, description, kind, status, priority,
       assignee_member_id, branch_name, pr_url, pr_status, workspace_id, created_by_member_id, created_at, updated_at
FROM hymn.task_cards
WHERE repo_id = $1 AND external_issue_id = $2;

-- name: UpdateTaskCard :one
UPDATE hymn.task_cards
SET title = $3,
    description = $4,
    kind = $5,
    status = $6,
    priority = $7,
    assignee_member_id = $8,
    branch_name = $9,
    pr_url = $10,
    pr_status = $11,
    updated_at = now()
WHERE team_id = $1 AND id = $2
RETURNING id, team_id, repo_id, seq_number, external_issue_id, title, description, kind, status, priority,
          assignee_member_id, branch_name, pr_url, pr_status, workspace_id, created_by_member_id, created_at, updated_at;

-- name: LinkTaskBranchAndWorkspace :one
UPDATE hymn.task_cards
SET branch_name = $3,
    workspace_id = $4,
    status = $5,
    updated_at = now()
WHERE team_id = $1 AND id = $2
RETURNING id, team_id, repo_id, seq_number, external_issue_id, title, description, kind, status, priority,
          assignee_member_id, branch_name, pr_url, pr_status, workspace_id, created_by_member_id, created_at, updated_at;
