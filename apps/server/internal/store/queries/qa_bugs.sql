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
    network_errors_json
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
RETURNING id, team_id, task_id, candidate_id, reporter_member_id, preview_url, branch_name, commit_sha,
          viewport, user_agent, repro_steps, screenshot_data_url, annotations_json, console_errors_json,
          network_errors_json, created_at;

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
WHERE br.team_id = $1 AND br.id = $2;
