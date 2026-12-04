-- +goose Up
CREATE TABLE hymn.managed_resources (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    permission_node_id UUID REFERENCES hymn.permission_nodes(id) ON DELETE SET NULL,
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('ssh', 'sql', 'container', 'http_api')),
    target_host TEXT NOT NULL DEFAULT '',
    target_port INT NOT NULL DEFAULT 0,
    target_user TEXT NOT NULL DEFAULT '',
    target_database TEXT NOT NULL DEFAULT '',
    base_url TEXT NOT NULL DEFAULT '',
    encrypted_secret TEXT NOT NULL DEFAULT '',
    host_key_fingerprint TEXT NOT NULL DEFAULT '',
    policy_json JSONB NOT NULL DEFAULT '{}',
    created_by_member_id UUID REFERENCES hymn.team_members(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (team_id, name)
);

CREATE TABLE hymn.proxy_audit_logs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    resource_id UUID REFERENCES hymn.managed_resources(id) ON DELETE SET NULL,
    member_id UUID REFERENCES hymn.team_members(id) ON DELETE SET NULL,
    kind TEXT NOT NULL CHECK (kind IN ('ssh', 'sql', 'container', 'http_api', 'model_budget')),
    action TEXT NOT NULL,
    request_summary TEXT NOT NULL DEFAULT '',
    decision TEXT NOT NULL CHECK (decision IN ('allowed', 'acl_denied', 'approval_required', 'policy_blocked', 'source_unavailable', 'budget_exceeded')),
    rewritten_summary TEXT NOT NULL DEFAULT '',
    error_message TEXT NOT NULL DEFAULT '',
    duration_ms BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE hymn.model_usage_ledger (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    member_id UUID REFERENCES hymn.team_members(id) ON DELETE SET NULL,
    model_name TEXT NOT NULL,
    provider_kind TEXT NOT NULL CHECK (provider_kind IN ('byos', 'litellm_gateway', 'local_llm')),
    input_tokens INT NOT NULL DEFAULT 0,
    output_tokens INT NOT NULL DEFAULT 0,
    cost_cents INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE hymn.local_llm_providers (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    provider_type TEXT NOT NULL CHECK (provider_type IN ('ollama', 'vllm', 'openai_compatible')),
    base_url TEXT NOT NULL,
    model_ids TEXT[] NOT NULL DEFAULT '{}',
    encrypted_api_key TEXT NOT NULL DEFAULT '',
    air_gapped_fallback BOOLEAN NOT NULL DEFAULT false,
    enabled BOOLEAN NOT NULL DEFAULT true,
    last_health_status TEXT NOT NULL DEFAULT 'unknown',
    last_checked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (team_id, name)
);

CREATE INDEX idx_managed_resources_team ON hymn.managed_resources (team_id, created_at ASC);
CREATE INDEX idx_proxy_audit_logs_team_created ON hymn.proxy_audit_logs (team_id, created_at DESC);
CREATE INDEX idx_model_usage_ledger_team_created ON hymn.model_usage_ledger (team_id, created_at DESC);
CREATE INDEX idx_local_llm_providers_team ON hymn.local_llm_providers (team_id, created_at ASC);

-- +goose Down
DROP TABLE IF EXISTS hymn.local_llm_providers;
DROP TABLE IF EXISTS hymn.model_usage_ledger;
DROP TABLE IF EXISTS hymn.proxy_audit_logs;
DROP TABLE IF EXISTS hymn.managed_resources;
