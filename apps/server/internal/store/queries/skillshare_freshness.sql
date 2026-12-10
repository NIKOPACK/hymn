-- name: GetSkillshareConfig :one
SELECT id,
       team_id,
       repo_id,
       source_dir,
       targets,
       rules_readonly_locked,
       manifest_json,
       last_audit_status,
       last_audit_findings_json,
       last_synced_commit_sha,
       last_synced_at,
       updated_by_member_id,
       created_at,
       updated_at
FROM hymn.skillshare_configs
WHERE team_id = $1;

-- name: UpsertSkillshareConfig :one
INSERT INTO hymn.skillshare_configs (
    team_id,
    repo_id,
    source_dir,
    targets,
    rules_readonly_locked,
    manifest_json,
    last_audit_status,
    last_audit_findings_json,
    updated_by_member_id
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (team_id) DO UPDATE
SET repo_id = EXCLUDED.repo_id,
    source_dir = EXCLUDED.source_dir,
    targets = EXCLUDED.targets,
    rules_readonly_locked = EXCLUDED.rules_readonly_locked,
    manifest_json = EXCLUDED.manifest_json,
    last_audit_status = EXCLUDED.last_audit_status,
    last_audit_findings_json = EXCLUDED.last_audit_findings_json,
    updated_by_member_id = EXCLUDED.updated_by_member_id,
    updated_at = now()
RETURNING id,
          team_id,
          repo_id,
          source_dir,
          targets,
          rules_readonly_locked,
          manifest_json,
          last_audit_status,
          last_audit_findings_json,
          last_synced_commit_sha,
          last_synced_at,
          updated_by_member_id,
          created_at,
          updated_at;

-- name: UpdateSkillshareSyncState :one
UPDATE hymn.skillshare_configs
SET last_audit_status = $2,
    last_audit_findings_json = $3,
    last_synced_commit_sha = $4,
    last_synced_at = $5,
    updated_by_member_id = $6,
    updated_at = now()
WHERE team_id = $1
RETURNING id,
          team_id,
          repo_id,
          source_dir,
          targets,
          rules_readonly_locked,
          manifest_json,
          last_audit_status,
          last_audit_findings_json,
          last_synced_commit_sha,
          last_synced_at,
          updated_by_member_id,
          created_at,
          updated_at;

-- name: CreateSkillshareAuditRun :one
INSERT INTO hymn.skillshare_audit_runs (
    team_id,
    source_label,
    status,
    findings_json,
    blocked_count,
    warning_count,
    scanned_by_member_id
)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id,
          team_id,
          source_label,
          status,
          findings_json,
          blocked_count,
          warning_count,
          scanned_by_member_id,
          created_at;

-- name: ListSkillshareAuditRuns :many
SELECT id,
       team_id,
       source_label,
       status,
       findings_json,
       blocked_count,
       warning_count,
       scanned_by_member_id,
       created_at
FROM hymn.skillshare_audit_runs
WHERE team_id = $1
ORDER BY created_at DESC, id ASC
LIMIT $2;

-- name: ListContextFreshnessDocs :many
SELECT id,
       team_id,
       repo_id,
       doc_path,
       doc_kind,
       verified_at_commit_sha,
       latest_commit_sha,
       status,
       line_count,
       line_budget,
       watched_symbols_json,
       drift_reasons_json,
       sync_branch_name,
       last_checked_at,
       created_at,
       updated_at
FROM hymn.context_freshness_docs
WHERE team_id = $1
ORDER BY updated_at DESC, doc_path ASC;

-- name: GetContextFreshnessDoc :one
SELECT id,
       team_id,
       repo_id,
       doc_path,
       doc_kind,
       verified_at_commit_sha,
       latest_commit_sha,
       status,
       line_count,
       line_budget,
       watched_symbols_json,
       drift_reasons_json,
       sync_branch_name,
       last_checked_at,
       created_at,
       updated_at
FROM hymn.context_freshness_docs
WHERE team_id = $1 AND id = $2;

-- name: UpsertContextFreshnessDoc :one
INSERT INTO hymn.context_freshness_docs (
    team_id,
    repo_id,
    doc_path,
    doc_kind,
    verified_at_commit_sha,
    latest_commit_sha,
    status,
    line_count,
    line_budget,
    watched_symbols_json,
    drift_reasons_json,
    sync_branch_name,
    last_checked_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, now())
ON CONFLICT (team_id, doc_path) DO UPDATE
SET repo_id = EXCLUDED.repo_id,
    doc_kind = EXCLUDED.doc_kind,
    verified_at_commit_sha = EXCLUDED.verified_at_commit_sha,
    latest_commit_sha = EXCLUDED.latest_commit_sha,
    status = EXCLUDED.status,
    line_count = EXCLUDED.line_count,
    line_budget = EXCLUDED.line_budget,
    watched_symbols_json = EXCLUDED.watched_symbols_json,
    drift_reasons_json = EXCLUDED.drift_reasons_json,
    sync_branch_name = CASE WHEN EXCLUDED.sync_branch_name <> '' THEN EXCLUDED.sync_branch_name ELSE hymn.context_freshness_docs.sync_branch_name END,
    last_checked_at = now(),
    updated_at = now()
RETURNING id,
          team_id,
          repo_id,
          doc_path,
          doc_kind,
          verified_at_commit_sha,
          latest_commit_sha,
          status,
          line_count,
          line_budget,
          watched_symbols_json,
          drift_reasons_json,
          sync_branch_name,
          last_checked_at,
          created_at,
          updated_at;

-- name: UpdateContextFreshnessDocSync :one
UPDATE hymn.context_freshness_docs
SET verified_at_commit_sha = $3,
    status = $4,
    drift_reasons_json = $5,
    sync_branch_name = $6,
    last_checked_at = now(),
    updated_at = now()
WHERE team_id = $1 AND id = $2
RETURNING id,
          team_id,
          repo_id,
          doc_path,
          doc_kind,
          verified_at_commit_sha,
          latest_commit_sha,
          status,
          line_count,
          line_budget,
          watched_symbols_json,
          drift_reasons_json,
          sync_branch_name,
          last_checked_at,
          created_at,
          updated_at;

-- name: ListRuleLintDistillations :many
SELECT id,
       team_id,
       doc_id,
       rule_text,
       violation_count,
       target_linter,
       generated_lint_snippet,
       prompt_lines_saved,
       status,
       created_by_member_id,
       created_at,
       updated_at
FROM hymn.rule_lint_distillations
WHERE team_id = $1
ORDER BY created_at DESC, id ASC;

-- name: GetRuleLintDistillation :one
SELECT id,
       team_id,
       doc_id,
       rule_text,
       violation_count,
       target_linter,
       generated_lint_snippet,
       prompt_lines_saved,
       status,
       created_by_member_id,
       created_at,
       updated_at
FROM hymn.rule_lint_distillations
WHERE team_id = $1 AND id = $2;

-- name: CreateRuleLintDistillation :one
INSERT INTO hymn.rule_lint_distillations (
    team_id,
    doc_id,
    rule_text,
    violation_count,
    target_linter,
    generated_lint_snippet,
    prompt_lines_saved,
    status,
    created_by_member_id
)
VALUES ($1, $2, $3, $4, $5, $6, $7, 'proposed', $8)
RETURNING id,
          team_id,
          doc_id,
          rule_text,
          violation_count,
          target_linter,
          generated_lint_snippet,
          prompt_lines_saved,
          status,
          created_by_member_id,
          created_at,
          updated_at;

-- name: UpdateRuleLintDistillationStatus :one
UPDATE hymn.rule_lint_distillations
SET status = $3,
    updated_at = now()
WHERE team_id = $1 AND id = $2
RETURNING id,
          team_id,
          doc_id,
          rule_text,
          violation_count,
          target_linter,
          generated_lint_snippet,
          prompt_lines_saved,
          status,
          created_by_member_id,
          created_at,
          updated_at;
