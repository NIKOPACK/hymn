-- name: UpdatePipelineStagePosition :execrows
UPDATE hymn.pipeline_stages ps
SET position = $3,
    updated_at = now()
FROM hymn.pipeline_runs pr
WHERE ps.run_id = pr.id
  AND pr.team_id = $1
  AND ps.run_id = $2
  AND ps.id = $4;

-- name: ListTrustProofCards :many
SELECT tpc.id,
       tpc.team_id,
       tpc.repo_id,
       tpc.topic_id,
       tpc.candidate_id,
       tpc.pipeline_run_id,
       tpc.branch_name,
       tpc.base_branch,
       tpc.commit_sha,
       tpc.pr_number,
       tpc.builder_engine,
       tpc.verifier_engine,
       tpc.heterogeneous_verified,
       tpc.fallback_same_origin,
       tpc.verifier_readonly,
       tpc.verifier_egress_allowlisted,
       tpc.overall_status,
       tpc.acceptance_criteria_json,
       tpc.visual_contract_summary_json,
       tpc.qa_signals_json,
       tpc.top_risks_json,
       tpc.unverified_scopes_json,
       tpc.raw_diff_summary,
       tpc.raw_diff_line_count,
       tpc.diff_truncated,
       tpc.generated_by_member_id,
       COALESCE(u.display_name, bp.display_name, '') AS generated_by_name,
       tpc.created_at,
       tpc.updated_at
FROM hymn.trust_proof_cards tpc
LEFT JOIN hymn.team_members tm ON tm.id = tpc.generated_by_member_id
LEFT JOIN hymn.users u ON u.id = tm.user_id
LEFT JOIN hymn.team_bot_profiles bp ON bp.member_id = tm.id
WHERE tpc.team_id = $1
  AND (sqlc.narg('candidate_id')::UUID IS NULL OR tpc.candidate_id = sqlc.narg('candidate_id')::UUID)
  AND (sqlc.narg('pipeline_run_id')::UUID IS NULL OR tpc.pipeline_run_id = sqlc.narg('pipeline_run_id')::UUID)
  AND (sqlc.narg('branch_name')::TEXT IS NULL OR tpc.branch_name = sqlc.narg('branch_name')::TEXT)
ORDER BY tpc.created_at DESC, tpc.id ASC
LIMIT 50;

-- name: GetTrustProofCard :one
SELECT tpc.id,
       tpc.team_id,
       tpc.repo_id,
       tpc.topic_id,
       tpc.candidate_id,
       tpc.pipeline_run_id,
       tpc.branch_name,
       tpc.base_branch,
       tpc.commit_sha,
       tpc.pr_number,
       tpc.builder_engine,
       tpc.verifier_engine,
       tpc.heterogeneous_verified,
       tpc.fallback_same_origin,
       tpc.verifier_readonly,
       tpc.verifier_egress_allowlisted,
       tpc.overall_status,
       tpc.acceptance_criteria_json,
       tpc.visual_contract_summary_json,
       tpc.qa_signals_json,
       tpc.top_risks_json,
       tpc.unverified_scopes_json,
       tpc.raw_diff_summary,
       tpc.raw_diff_line_count,
       tpc.diff_truncated,
       tpc.generated_by_member_id,
       COALESCE(u.display_name, bp.display_name, '') AS generated_by_name,
       tpc.created_at,
       tpc.updated_at
FROM hymn.trust_proof_cards tpc
LEFT JOIN hymn.team_members tm ON tm.id = tpc.generated_by_member_id
LEFT JOIN hymn.users u ON u.id = tm.user_id
LEFT JOIN hymn.team_bot_profiles bp ON bp.member_id = tm.id
WHERE tpc.team_id = $1 AND tpc.id = $2;

-- name: CreateTrustProofCard :one
INSERT INTO hymn.trust_proof_cards (
    team_id,
    repo_id,
    topic_id,
    candidate_id,
    pipeline_run_id,
    branch_name,
    base_branch,
    commit_sha,
    pr_number,
    builder_engine,
    verifier_engine,
    heterogeneous_verified,
    fallback_same_origin,
    verifier_readonly,
    verifier_egress_allowlisted,
    overall_status,
    acceptance_criteria_json,
    visual_contract_summary_json,
    qa_signals_json,
    top_risks_json,
    unverified_scopes_json,
    raw_diff_summary,
    raw_diff_line_count,
    diff_truncated,
    generated_by_member_id
)
VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15,
    $16, $17, $18, $19, $20, $21, $22, $23, $24, $25
)
RETURNING id, team_id, repo_id, topic_id, candidate_id, pipeline_run_id, branch_name,
          base_branch, commit_sha, pr_number, builder_engine, verifier_engine,
          heterogeneous_verified, fallback_same_origin, verifier_readonly,
          verifier_egress_allowlisted, overall_status, acceptance_criteria_json,
          visual_contract_summary_json, qa_signals_json, top_risks_json,
          unverified_scopes_json, raw_diff_summary, raw_diff_line_count,
          diff_truncated, generated_by_member_id, created_at, updated_at;

-- name: ListDocCheckRules :many
SELECT id,
       team_id,
       repo_id,
       name,
       source_glob,
       required_doc_globs,
       enforcement,
       enabled,
       created_by_member_id,
       created_at,
       updated_at
FROM hymn.doc_check_rules
WHERE team_id = $1
ORDER BY created_at ASC, id ASC;

-- name: GetDocCheckRule :one
SELECT id,
       team_id,
       repo_id,
       name,
       source_glob,
       required_doc_globs,
       enforcement,
       enabled,
       created_by_member_id,
       created_at,
       updated_at
FROM hymn.doc_check_rules
WHERE team_id = $1 AND id = $2;

-- name: CreateDocCheckRule :one
INSERT INTO hymn.doc_check_rules (
    team_id,
    repo_id,
    name,
    source_glob,
    required_doc_globs,
    enforcement,
    enabled,
    created_by_member_id
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id, team_id, repo_id, name, source_glob, required_doc_globs,
          enforcement, enabled, created_by_member_id, created_at, updated_at;

-- name: DeleteDocCheckRule :execrows
DELETE FROM hymn.doc_check_rules
WHERE team_id = $1 AND id = $2;

-- name: ListDocCheckResults :many
SELECT id,
       team_id,
       repo_id,
       run_id,
       branch_name,
       commit_sha,
       enforcement,
       status,
       broken_links_json,
       lint_issues_json,
       missing_doc_updates_json,
       freshness_status,
       summary,
       checked_by_member_id,
       checked_at,
       verified_diff,
       base_branch
FROM hymn.doc_check_results
WHERE team_id = $1
  AND (sqlc.narg('branch_name')::TEXT IS NULL OR branch_name = sqlc.narg('branch_name')::TEXT)
  AND (sqlc.narg('run_id')::UUID IS NULL OR run_id = sqlc.narg('run_id')::UUID)
  AND (sqlc.narg('repo_id')::UUID IS NULL OR repo_id = sqlc.narg('repo_id')::UUID)
ORDER BY checked_at DESC, id ASC
LIMIT 50;

-- name: CreateDocCheckResult :one
INSERT INTO hymn.doc_check_results (
    team_id,
    repo_id,
    run_id,
    branch_name,
    commit_sha,
    enforcement,
    status,
    broken_links_json,
    lint_issues_json,
    missing_doc_updates_json,
    freshness_status,
    summary,
    checked_by_member_id,
    verified_diff,
    base_branch
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
RETURNING id, team_id, repo_id, run_id, branch_name, commit_sha, enforcement,
          status, broken_links_json, lint_issues_json, missing_doc_updates_json,
          freshness_status, summary, checked_by_member_id, checked_at, verified_diff, base_branch;

-- name: ListReleaseRecords :many
SELECT rr.id,
       rr.team_id,
       rr.repo_id,
       rr.pipeline_run_id,
       rr.target_environment,
       rr.version_tag,
       rr.commit_sha,
       rr.branch_name,
       rr.image_or_artifact_ref,
       rr.status,
       rr.previous_release_id,
       rr.rolled_back_to_release_id,
       rr.requested_by_member_id,
       COALESCE(ru.display_name, '') AS requested_by_name,
       rr.approved_by_member_id,
       COALESCE(au.display_name, '') AS approved_by_name,
       rr.approved_at,
       rr.decision_note,
       rr.rolled_back_by_member_id,
       COALESCE(rbu.display_name, '') AS rolled_back_by_name,
       rr.rolled_back_at,
       rr.rollback_reason,
       rr.created_at,
       rr.updated_at,
       (active.id IS NOT NULL)::boolean AS is_active
FROM hymn.release_records rr
LEFT JOIN hymn.active_release_records active ON active.id = rr.id
LEFT JOIN hymn.team_members rtm ON rtm.id = rr.requested_by_member_id
LEFT JOIN hymn.users ru ON ru.id = rtm.user_id
LEFT JOIN hymn.team_members atm ON atm.id = rr.approved_by_member_id
LEFT JOIN hymn.users au ON au.id = atm.user_id
LEFT JOIN hymn.team_members rbtm ON rbtm.id = rr.rolled_back_by_member_id
LEFT JOIN hymn.users rbu ON rbu.id = rbtm.user_id
WHERE rr.team_id = $1
  AND (sqlc.narg('target_environment')::TEXT IS NULL OR rr.target_environment = sqlc.narg('target_environment')::TEXT)
  AND (sqlc.narg('status')::TEXT IS NULL OR rr.status = sqlc.narg('status')::TEXT)
ORDER BY rr.created_at DESC, rr.id ASC
LIMIT 100;

-- name: GetReleaseRecord :one
SELECT rr.id,
       rr.team_id,
       rr.repo_id,
       rr.pipeline_run_id,
       rr.target_environment,
       rr.version_tag,
       rr.commit_sha,
       rr.branch_name,
       rr.image_or_artifact_ref,
       rr.status,
       rr.previous_release_id,
       rr.rolled_back_to_release_id,
       rr.requested_by_member_id,
       COALESCE(ru.display_name, '') AS requested_by_name,
       rr.approved_by_member_id,
       COALESCE(au.display_name, '') AS approved_by_name,
       rr.approved_at,
       rr.decision_note,
       rr.rolled_back_by_member_id,
       COALESCE(rbu.display_name, '') AS rolled_back_by_name,
       rr.rolled_back_at,
       rr.rollback_reason,
       rr.created_at,
       rr.updated_at,
       (active.id IS NOT NULL)::boolean AS is_active
FROM hymn.release_records rr
LEFT JOIN hymn.active_release_records active ON active.id = rr.id
LEFT JOIN hymn.team_members rtm ON rtm.id = rr.requested_by_member_id
LEFT JOIN hymn.users ru ON ru.id = rtm.user_id
LEFT JOIN hymn.team_members atm ON atm.id = rr.approved_by_member_id
LEFT JOIN hymn.users au ON au.id = atm.user_id
LEFT JOIN hymn.team_members rbtm ON rbtm.id = rr.rolled_back_by_member_id
LEFT JOIN hymn.users rbu ON rbu.id = rbtm.user_id
WHERE rr.team_id = $1 AND rr.id = $2;

-- name: GetReleaseRecordForUpdate :one
SELECT id,
       team_id,
       repo_id,
       pipeline_run_id,
       target_environment,
       version_tag,
       commit_sha,
       branch_name,
       image_or_artifact_ref,
       status,
       previous_release_id,
       rolled_back_to_release_id,
       requested_by_member_id,
       approved_by_member_id,
       approved_at,
       decision_note,
       rolled_back_by_member_id,
       rolled_back_at,
       rollback_reason,
       created_at,
       updated_at
FROM hymn.release_records
WHERE team_id = $1 AND id = $2
FOR UPDATE;

-- name: GetLatestReleasedForEnvironment :one
SELECT id
FROM hymn.active_release_records
WHERE team_id = $1
  AND target_environment = $2
  AND repo_id IS NOT DISTINCT FROM sqlc.narg('repo_id')::uuid;

-- name: CreateReleaseRecord :one
INSERT INTO hymn.release_records (
    team_id,
    repo_id,
    pipeline_run_id,
    target_environment,
    version_tag,
    commit_sha,
    branch_name,
    image_or_artifact_ref,
    status,
    previous_release_id,
    requested_by_member_id,
    approved_by_member_id,
    approved_at,
    decision_note
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
RETURNING id, team_id, repo_id, pipeline_run_id, target_environment, version_tag,
          commit_sha, branch_name, image_or_artifact_ref, status,
          previous_release_id, rolled_back_to_release_id, requested_by_member_id,
          approved_by_member_id, approved_at, decision_note,
          rolled_back_by_member_id, rolled_back_at, rollback_reason,
          created_at, updated_at;

-- name: LockTeamSpaceForReleases :one
SELECT id
FROM hymn.team_spaces
WHERE id = $1
FOR UPDATE;

-- name: DecideReleaseRecord :one
UPDATE hymn.release_records
SET status = $3,
    approved_by_member_id = $4,
    approved_at = $5,
    decision_note = $6,
    previous_release_id = sqlc.narg(previous_release_id)::UUID,
    updated_at = $5
WHERE team_id = $1 AND id = $2
RETURNING id, team_id, repo_id, pipeline_run_id, target_environment, version_tag,
          commit_sha, branch_name, image_or_artifact_ref, status,
          previous_release_id, rolled_back_to_release_id, requested_by_member_id,
          approved_by_member_id, approved_at, decision_note,
          rolled_back_by_member_id, rolled_back_at, rollback_reason,
          created_at, updated_at;

-- name: MarkReleaseRolledBack :one
UPDATE hymn.release_records
SET status = 'rolled_back',
    rolled_back_to_release_id = $3,
    rolled_back_by_member_id = $4,
    rolled_back_at = $5,
    rollback_reason = $6,
    updated_at = $5
WHERE team_id = $1 AND id = $2
RETURNING id, team_id, repo_id, pipeline_run_id, target_environment, version_tag,
          commit_sha, branch_name, image_or_artifact_ref, status,
          previous_release_id, rolled_back_to_release_id, requested_by_member_id,
          approved_by_member_id, approved_at, decision_note,
          rolled_back_by_member_id, rolled_back_at, rollback_reason,
          created_at, updated_at;
