-- name: ListLocalLLMProviders :many
SELECT id,
       team_id,
       name,
       provider_type,
       base_url,
       model_ids,
       encrypted_api_key,
       air_gapped_fallback,
       enabled,
       last_health_status,
       last_checked_at,
       created_at,
       updated_at
FROM hymn.local_llm_providers
WHERE team_id = $1
ORDER BY created_at ASC, name ASC;

-- name: GetLocalLLMProvider :one
SELECT id,
       team_id,
       name,
       provider_type,
       base_url,
       model_ids,
       encrypted_api_key,
       air_gapped_fallback,
       enabled,
       last_health_status,
       last_checked_at,
       created_at,
       updated_at
FROM hymn.local_llm_providers
WHERE team_id = $1 AND id = $2;

-- name: GetLocalLLMProviderForUpdate :one
SELECT id,
       team_id,
       name,
       provider_type,
       base_url,
       model_ids,
       encrypted_api_key,
       air_gapped_fallback,
       enabled,
       last_health_status,
       last_checked_at,
       created_at,
       updated_at
FROM hymn.local_llm_providers
WHERE team_id = $1 AND id = $2
FOR UPDATE;

-- name: CreateLocalLLMProvider :one
INSERT INTO hymn.local_llm_providers (
    team_id,
    name,
    provider_type,
    base_url,
    model_ids,
    encrypted_api_key,
    air_gapped_fallback,
    enabled
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id,
          team_id,
          name,
          provider_type,
          base_url,
          model_ids,
          encrypted_api_key,
          air_gapped_fallback,
          enabled,
          last_health_status,
          last_checked_at,
          created_at,
          updated_at;

-- name: UpdateLocalLLMProvider :one
UPDATE hymn.local_llm_providers
SET name = $3,
    provider_type = $4,
    base_url = $5,
    model_ids = $6,
    encrypted_api_key = $7,
    air_gapped_fallback = $8,
    enabled = $9,
    updated_at = now()
WHERE team_id = $1 AND id = $2
RETURNING id,
          team_id,
          name,
          provider_type,
          base_url,
          model_ids,
          encrypted_api_key,
          air_gapped_fallback,
          enabled,
          last_health_status,
          last_checked_at,
          created_at,
          updated_at;

-- name: UpdateLocalLLMProviderHealth :one
UPDATE hymn.local_llm_providers
SET last_health_status = $3,
    model_ids = $4,
    last_checked_at = now(),
    updated_at = now()
WHERE team_id = $1 AND id = $2
RETURNING id,
          team_id,
          name,
          provider_type,
          base_url,
          model_ids,
          encrypted_api_key,
          air_gapped_fallback,
          enabled,
          last_health_status,
          last_checked_at,
          created_at,
          updated_at;

-- name: DeleteLocalLLMProvider :execrows
DELETE FROM hymn.local_llm_providers
WHERE team_id = $1 AND id = $2;
