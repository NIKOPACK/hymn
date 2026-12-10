-- name: ListQAPreviewCandidates :many
SELECT c.id,
       c.team_id,
       c.topic_id,
       t.title AS topic_title,
       t.repo_id,
       c.member_id,
       COALESCE(u.display_name, CASE WHEN tm.member_type = 'bot' THEN 'Bot' ELSE '' END)::TEXT AS member_display_name,
       c.branch_name,
       c.label,
       c.workspace_id,
       COALESCE(pw.status, '')::TEXT AS workspace_status,
       c.preview_route_slug,
       c.status AS candidate_status,
       (
           SELECT COUNT(*)::INT
           FROM hymn.bug_reports br
           INNER JOIN hymn.task_cards tc ON tc.id = br.task_id
           WHERE br.team_id = c.team_id
             AND tc.status <> 'done'
             AND (
                 br.candidate_id = c.id OR
                 (br.candidate_id IS NULL AND br.branch_name <> '' AND br.branch_name = c.branch_name)
             )
       ) AS open_bug_count,
       c.created_at,
       c.updated_at
FROM hymn.arena_candidates c
INNER JOIN hymn.arena_topics t ON t.id = c.topic_id
LEFT JOIN hymn.team_members tm ON tm.id = c.member_id
LEFT JOIN hymn.users u ON u.id = tm.user_id
LEFT JOIN hymn.personal_workspaces pw ON pw.id = c.workspace_id
WHERE c.team_id = $1
  AND t.status = 'open'
  AND c.status IN ('ready', 'exploring')
ORDER BY c.updated_at DESC, c.id ASC;

-- name: ListPreviewArtifactsForOpenTopics :many
SELECT pa.id,
       pa.team_id,
       pa.candidate_id,
       pa.artifact_type,
       pa.status,
       pa.preview_url,
       pa.screenshot_url,
       pa.commit_sha,
       pa.platform,
       pa.screenshots_json,
       pa.pixel_diff_heatmap_url,
       pa.recording_url,
       pa.install_binary_url,
       pa.openapi_diff_json,
       pa.perf_metrics_json,
       pa.sample_response_json,
       pa.created_by_member_id,
       pa.created_at
FROM hymn.preview_artifacts pa
INNER JOIN hymn.arena_candidates ac ON ac.id = pa.candidate_id
INNER JOIN hymn.arena_topics t ON t.id = ac.topic_id
WHERE pa.team_id = $1
  AND t.status = 'open'
  AND ac.status IN ('ready', 'exploring')
ORDER BY pa.created_at DESC, pa.id ASC;

-- name: CreateBugReport :one
INSERT INTO hymn.bug_reports (
    team_id,
    task_id,
    candidate_id,
    reporter_member_id,
    preview_url,
    branch_name,
    commit_sha,
    viewport,
    user_agent,
    repro_steps,
    screenshot_data_url,
    annotations_json,
    console_errors_json,
    network_errors_json,
    replay_events_json,
    replay_duration_ms,
    replay_event_count,
    replay_summary
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)
RETURNING id, team_id, task_id, candidate_id, reporter_member_id, preview_url, branch_name, commit_sha,
          viewport, user_agent, repro_steps, screenshot_data_url, annotations_json, console_errors_json,
          network_errors_json, replay_events_json, replay_duration_ms, replay_event_count, replay_summary,
          ai_fix_status, ai_fix_branch, ai_fix_workspace_id, ai_fix_harness, ai_fix_prompt_summary,
          ai_fix_preview_url, ai_fix_triggered_by_member_id, ai_fix_triggered_at, created_at;

-- name: ListBugReports :many
SELECT br.id,
       br.team_id,
       br.task_id,
       br.candidate_id,
       br.reporter_member_id,
       COALESCE(u.display_name, CASE WHEN tm.member_type = 'bot' THEN 'Bot' ELSE '' END)::TEXT AS reporter_display_name,
       br.preview_url,
       br.branch_name,
       br.commit_sha,
       br.viewport,
       br.user_agent,
       br.repro_steps,
       br.screenshot_data_url,
       br.annotations_json,
       br.console_errors_json,
       br.network_errors_json,
       '[]'::TEXT AS replay_events_json,
       br.replay_duration_ms,
       br.replay_event_count,
       br.replay_summary,
       br.ai_fix_status,
       br.ai_fix_branch,
       br.ai_fix_workspace_id,
       br.ai_fix_harness,
       br.ai_fix_prompt_summary,
       br.ai_fix_preview_url,
       br.ai_fix_triggered_by_member_id,
       COALESCE(au.display_name, CASE WHEN atm.member_type = 'bot' THEN 'Bot' ELSE '' END)::TEXT AS ai_fix_triggered_by_name,
       br.ai_fix_triggered_at,
       br.created_at,
       tc.seq_number AS task_seq_number,
       tc.title AS task_title,
       tc.description AS task_description,
       tc.status AS task_status,
       tc.priority AS task_priority,
       tc.repo_id AS task_repo_id
FROM hymn.bug_reports br
INNER JOIN hymn.task_cards tc ON tc.id = br.task_id
LEFT JOIN hymn.team_members tm ON tm.id = br.reporter_member_id
LEFT JOIN hymn.users u ON u.id = tm.user_id
LEFT JOIN hymn.team_members atm ON atm.id = br.ai_fix_triggered_by_member_id
LEFT JOIN hymn.users au ON au.id = atm.user_id
WHERE br.team_id = $1
ORDER BY br.created_at DESC, br.id ASC;

-- name: GetBugReport :one
SELECT br.id,
       br.team_id,
       br.task_id,
       br.candidate_id,
       br.reporter_member_id,
       COALESCE(u.display_name, CASE WHEN tm.member_type = 'bot' THEN 'Bot' ELSE '' END)::TEXT AS reporter_display_name,
       br.preview_url,
       br.branch_name,
       br.commit_sha,
       br.viewport,
       br.user_agent,
       br.repro_steps,
       br.screenshot_data_url,
       br.annotations_json,
       br.console_errors_json,
       br.network_errors_json,
       br.replay_events_json,
       br.replay_duration_ms,
       br.replay_event_count,
       br.replay_summary,
       br.ai_fix_status,
       br.ai_fix_branch,
       br.ai_fix_workspace_id,
       br.ai_fix_harness,
       br.ai_fix_prompt_summary,
       br.ai_fix_preview_url,
       br.ai_fix_triggered_by_member_id,
       COALESCE(au.display_name, CASE WHEN atm.member_type = 'bot' THEN 'Bot' ELSE '' END)::TEXT AS ai_fix_triggered_by_name,
       br.ai_fix_triggered_at,
       br.created_at,
       tc.seq_number AS task_seq_number,
       tc.title AS task_title,
       tc.description AS task_description,
       tc.status AS task_status,
       tc.priority AS task_priority,
       tc.repo_id AS task_repo_id
FROM hymn.bug_reports br
INNER JOIN hymn.task_cards tc ON tc.id = br.task_id
LEFT JOIN hymn.team_members tm ON tm.id = br.reporter_member_id
LEFT JOIN hymn.users u ON u.id = tm.user_id
LEFT JOIN hymn.team_members atm ON atm.id = br.ai_fix_triggered_by_member_id
LEFT JOIN hymn.users au ON au.id = atm.user_id
WHERE br.team_id = $1 AND br.id = $2;

-- name: GetBugReportByTask :one
SELECT br.id,
       br.team_id,
       br.task_id,
       br.candidate_id,
       br.reporter_member_id,
       COALESCE(u.display_name, CASE WHEN tm.member_type = 'bot' THEN 'Bot' ELSE '' END)::TEXT AS reporter_display_name,
       br.preview_url,
       br.branch_name,
       br.commit_sha,
       br.viewport,
       br.user_agent,
       br.repro_steps,
       br.screenshot_data_url,
       br.annotations_json,
       br.console_errors_json,
       br.network_errors_json,
       br.replay_events_json,
       br.replay_duration_ms,
       br.replay_event_count,
       br.replay_summary,
       br.ai_fix_status,
       br.ai_fix_branch,
       br.ai_fix_workspace_id,
       br.ai_fix_harness,
       br.ai_fix_prompt_summary,
       br.ai_fix_preview_url,
       br.ai_fix_triggered_by_member_id,
       COALESCE(au.display_name, CASE WHEN atm.member_type = 'bot' THEN 'Bot' ELSE '' END)::TEXT AS ai_fix_triggered_by_name,
       br.ai_fix_triggered_at,
       br.created_at,
       tc.seq_number AS task_seq_number,
       tc.title AS task_title,
       tc.description AS task_description,
       tc.status AS task_status,
       tc.priority AS task_priority,
       tc.repo_id AS task_repo_id
FROM hymn.bug_reports br
INNER JOIN hymn.task_cards tc ON tc.id = br.task_id
LEFT JOIN hymn.team_members tm ON tm.id = br.reporter_member_id
LEFT JOIN hymn.users u ON u.id = tm.user_id
LEFT JOIN hymn.team_members atm ON atm.id = br.ai_fix_triggered_by_member_id
LEFT JOIN hymn.users au ON au.id = atm.user_id
WHERE br.team_id = $1 AND br.task_id = $2
ORDER BY br.created_at DESC, br.id ASC
LIMIT 1;

-- name: ReserveBugAIFix :one
UPDATE hymn.bug_reports SET ai_fix_dispatch_id = gen_random_uuid(), ai_fix_dispatch_until = now() + interval '5 minutes'
WHERE team_id = $1 AND id = $2 AND ai_fix_status <> 'running'
  AND (ai_fix_dispatch_until IS NULL OR ai_fix_dispatch_until <= now())
RETURNING ai_fix_dispatch_id;

-- name: ReleaseBugAIFixReservation :exec
UPDATE hymn.bug_reports SET ai_fix_dispatch_id = NULL, ai_fix_dispatch_until = NULL
WHERE team_id = $1 AND id = $2 AND ai_fix_dispatch_id = $3;

-- name: LockBugReportForAIFix :one
SELECT id, task_id, ai_fix_status, ai_fix_dispatch_id, COALESCE(ai_fix_dispatch_until > now(), false)::boolean AS dispatching
FROM hymn.bug_reports
WHERE team_id = $1 AND id = $2
FOR UPDATE;

-- name: UpdateBugReportAIFix :one
UPDATE hymn.bug_reports
SET ai_fix_status = $3,
    ai_fix_branch = $4,
    ai_fix_dispatch_id = NULL, ai_fix_dispatch_until = NULL,
    ai_fix_workspace_id = $5,
    ai_fix_harness = $6,
    ai_fix_prompt_summary = $7,
    ai_fix_triggered_by_member_id = $8,
    ai_fix_triggered_at = $9
WHERE team_id = $1 AND id = $2
RETURNING id;

-- name: LinkAIFixTask :execrows
UPDATE hymn.task_cards
SET branch_name = $3,
    workspace_id = COALESCE(sqlc.narg(workspace_id)::uuid, workspace_id),
    status = CASE WHEN status = 'todo' THEN 'in_progress' ELSE status END,
    updated_at = now()
WHERE team_id = $1 AND id = $2;

-- name: UpdateBugReportAIFixStatus :one
UPDATE hymn.bug_reports
SET ai_fix_status = $3,
    ai_fix_preview_url = CASE WHEN $4::BOOLEAN THEN $5 ELSE ai_fix_preview_url END
WHERE team_id = $1 AND id = $2
  AND (ai_fix_dispatch_until IS NULL OR ai_fix_dispatch_until <= now())
RETURNING id;
-- name: ListBugDiagnosticsForRedaction :many
SELECT id, preview_url, ai_fix_preview_url, console_errors_json, network_errors_json,
       replay_events_json, replay_summary, ai_fix_prompt_summary
FROM hymn.bug_reports
WHERE sqlc.narg(after_id)::uuid IS NULL OR id > sqlc.narg(after_id)::uuid
ORDER BY id LIMIT 16 FOR UPDATE;

-- name: ReplaceBugDiagnostics :exec
UPDATE hymn.bug_reports
SET preview_url = $2, ai_fix_preview_url = $3, console_errors_json = $4,
    network_errors_json = $5, replay_events_json = $6, replay_summary = $7, ai_fix_prompt_summary = $8
WHERE id = $1;
