-- name: ListPipelineRuns :many
SELECT id,
       team_id,
       repo_id,
       branch_name,
       base_branch,
       commit_sha,
       status,
       trigger_source,
       raw_config_yaml,
       triggered_by_member_id,
       created_at,
       updated_at
FROM hymn.pipeline_runs
WHERE team_id = $1
ORDER BY created_at DESC, id ASC
LIMIT 50;

-- name: GetPipelineRun :one
SELECT id,
       team_id,
       repo_id,
       branch_name,
       base_branch,
       commit_sha,
       status,
       trigger_source,
       raw_config_yaml,
       triggered_by_member_id,
       created_at,
       updated_at
FROM hymn.pipeline_runs
WHERE team_id = $1 AND id = $2;

-- name: GetPipelineRunForUpdate :one
SELECT id,
       team_id,
       repo_id,
       branch_name,
       base_branch,
       commit_sha,
       status,
       trigger_source,
       raw_config_yaml,
       triggered_by_member_id,
       created_at,
       updated_at
FROM hymn.pipeline_runs
WHERE team_id = $1 AND id = $2
FOR UPDATE;

-- name: CreatePipelineRun :one
INSERT INTO hymn.pipeline_runs (
    team_id,
    repo_id,
    branch_name,
    base_branch,
    commit_sha,
    status,
    trigger_source,
    raw_config_yaml,
    triggered_by_member_id
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING id, team_id, repo_id, branch_name, base_branch, commit_sha, status,
          trigger_source, raw_config_yaml, triggered_by_member_id, created_at, updated_at;

-- name: InsertPipelineStage :one
INSERT INTO hymn.pipeline_stages (
    run_id,
    stage_key,
    label,
    position,
    status,
    summary,
    raw_log,
    metadata_json
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id, run_id, stage_key, label, position, status, summary, raw_log, metadata_json, updated_at;

-- name: ListPipelineStagesForTeam :many
SELECT ps.id,
       ps.run_id,
       ps.stage_key,
       ps.label,
       ps.position,
       ps.status,
       ps.summary,
       ps.raw_log,
       ps.metadata_json,
       ps.updated_at
FROM hymn.pipeline_stages ps
INNER JOIN hymn.pipeline_runs pr ON pr.id = ps.run_id
WHERE pr.team_id = $1
ORDER BY ps.run_id ASC, ps.position ASC, ps.id ASC;

-- name: ListPipelineStagesByRun :many
SELECT ps.id,
       ps.run_id,
       ps.stage_key,
       ps.label,
       ps.position,
       ps.status,
       ps.summary,
       ps.raw_log,
       ps.metadata_json,
       ps.updated_at
FROM hymn.pipeline_stages ps
INNER JOIN hymn.pipeline_runs pr ON pr.id = ps.run_id
WHERE pr.team_id = $1 AND ps.run_id = $2
ORDER BY ps.position ASC, ps.id ASC;

-- name: GetPipelineStageForTeam :one
SELECT ps.id,
       ps.run_id,
       ps.stage_key,
       ps.label,
       ps.position,
       ps.status,
       ps.summary,
       ps.raw_log,
       ps.metadata_json,
       ps.updated_at
FROM hymn.pipeline_stages ps
INNER JOIN hymn.pipeline_runs pr ON pr.id = ps.run_id
WHERE pr.team_id = $1 AND ps.run_id = $2 AND ps.id = $3;

-- name: UpdatePipelineStage :one
UPDATE hymn.pipeline_stages ps
SET status = $3,
    summary = $4,
    raw_log = $5,
    metadata_json = $6,
    updated_at = now()
FROM hymn.pipeline_runs pr
WHERE ps.run_id = pr.id
  AND pr.team_id = $1
  AND ps.run_id = $2
  AND ps.id = $7
RETURNING ps.id, ps.run_id, ps.stage_key, ps.label, ps.position, ps.status,
          ps.summary, ps.raw_log, ps.metadata_json, ps.updated_at;

-- name: UpdatePipelineStageByKey :one
UPDATE hymn.pipeline_stages ps
SET status = $3,
    summary = $4,
    raw_log = $5,
    metadata_json = $6,
    updated_at = now()
FROM hymn.pipeline_runs pr
WHERE ps.run_id = pr.id
  AND pr.team_id = $1
  AND ps.run_id = $2
  AND ps.stage_key = $7
RETURNING ps.id, ps.run_id, ps.stage_key, ps.label, ps.position, ps.status,
          ps.summary, ps.raw_log, ps.metadata_json, ps.updated_at;

-- name: UpdatePipelineRunStatus :one
UPDATE hymn.pipeline_runs
SET status = $3,
    updated_at = now()
WHERE team_id = $1 AND id = $2
RETURNING id, team_id, repo_id, branch_name, base_branch, commit_sha, status,
          trigger_source, raw_config_yaml, triggered_by_member_id, created_at, updated_at;

-- name: CreateDCOCheckResult :one
INSERT INTO hymn.dco_check_results (
    team_id,
    repo_id,
    run_id,
    branch_name,
    base_branch,
    passed,
    total_commits,
    unsigned_commits_json,
    commit_sha
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING id, team_id, repo_id, run_id, branch_name, base_branch, passed,
          total_commits, unsigned_commits_json, checked_at, commit_sha;

-- name: ListDCOCheckResults :many
SELECT id,
       team_id,
       repo_id,
       run_id,
       branch_name,
       base_branch,
       passed,
       total_commits,
       unsigned_commits_json,
       checked_at,
       commit_sha
FROM hymn.dco_check_results
WHERE team_id = $1
ORDER BY checked_at DESC, id ASC
LIMIT 50;
