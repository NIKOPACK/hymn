-- name: CreateGitRepository :one
INSERT INTO hymn.git_repositories (
    team_id,
    provider,
    name,
    remote_url,
    owner,
    repo_name,
    default_branch,
    encrypted_access_token
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id, team_id, provider, name, remote_url, owner, repo_name, default_branch,
          encrypted_access_token, last_synced_event_cursor, last_commit_sha, last_synced_at, created_at, encrypted_ci_webhook_secret;

-- name: ListGitRepositories :many
SELECT id, team_id, provider, name, remote_url, owner, repo_name, default_branch,
       encrypted_access_token, last_synced_event_cursor, last_commit_sha, last_synced_at, created_at, encrypted_ci_webhook_secret
FROM hymn.git_repositories
WHERE team_id = $1
ORDER BY created_at ASC, id ASC;

-- name: GetGitRepository :one
SELECT id, team_id, provider, name, remote_url, owner, repo_name, default_branch,
       encrypted_access_token, last_synced_event_cursor, last_commit_sha, last_synced_at, created_at, encrypted_ci_webhook_secret
FROM hymn.git_repositories
WHERE team_id = $1 AND id = $2;

-- name: GetGitRepositoryByID :one
SELECT id, team_id, provider, name, remote_url, owner, repo_name, default_branch,
       encrypted_access_token, last_synced_event_cursor, last_commit_sha, last_synced_at, created_at, encrypted_ci_webhook_secret
FROM hymn.git_repositories
WHERE id = $1;

-- name: SetGitRepositoryCIWebhookSecret :one
UPDATE hymn.git_repositories
SET encrypted_ci_webhook_secret = $3
WHERE team_id = $1 AND id = $2
RETURNING id, team_id, provider, name, remote_url, owner, repo_name, default_branch,
          encrypted_access_token, last_synced_event_cursor, last_commit_sha, last_synced_at, created_at, encrypted_ci_webhook_secret;

-- name: UpdateGitRepositoryBookmark :one
UPDATE hymn.git_repositories
SET last_synced_event_cursor = $2,
    last_commit_sha = $3,
    last_synced_at = now()
WHERE id = $1
RETURNING id, team_id, provider, name, remote_url, owner, repo_name, default_branch,
          encrypted_access_token, last_synced_event_cursor, last_commit_sha, last_synced_at, created_at, encrypted_ci_webhook_secret;

-- name: InsertGitSyncEvent :execrows
INSERT INTO hymn.git_sync_events (repo_id, external_event_id, event_type, cursor_value, commit_sha)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (repo_id, external_event_id) DO NOTHING;

-- name: ListGitSyncEvents :many
SELECT id, repo_id, external_event_id, event_type, cursor_value, commit_sha, created_at
FROM hymn.git_sync_events
WHERE repo_id = $1
ORDER BY created_at DESC;
