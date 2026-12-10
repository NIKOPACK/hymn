-- +goose Up
CREATE TABLE hymn.approval_requests (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES hymn.team_spaces(id) ON DELETE CASCADE,
    resource_id UUID REFERENCES hymn.managed_resources(id) ON DELETE SET NULL,
    resource_name TEXT NOT NULL DEFAULT '',
    permission_node_path TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('ssh', 'sql', 'container', 'http')),
    requester_member_id UUID NOT NULL REFERENCES hymn.team_members(id) ON DELETE CASCADE,
    workspace_id UUID REFERENCES hymn.personal_workspaces(id) ON DELETE SET NULL,
    requester_harness TEXT NOT NULL DEFAULT '',
    action_summary TEXT NOT NULL,
    request_payload_json TEXT NOT NULL DEFAULT '{}',
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected', 'expired', 'executed')),
    timeout_seconds INT NOT NULL DEFAULT 300 CHECK (timeout_seconds >= 30 AND timeout_seconds <= 3600),
    expires_at TIMESTAMPTZ NOT NULL,
    decided_by_member_id UUID REFERENCES hymn.team_members(id) ON DELETE SET NULL,
    decision_note TEXT NOT NULL DEFAULT '',
    decided_at TIMESTAMPTZ,
    executed_at TIMESTAMPTZ,
    execution_status TEXT NOT NULL DEFAULT '' CHECK (execution_status IN ('', 'succeeded', 'failed', 'blocked')),
    execution_result_json TEXT NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_hymn_approval_requests_team_status
    ON hymn.approval_requests (team_id, status, created_at DESC);

CREATE INDEX idx_hymn_approval_requests_expires
    ON hymn.approval_requests (team_id, expires_at)
    WHERE status IN ('pending', 'approved');

ALTER TABLE hymn.proxy_audit_logs
    DROP CONSTRAINT IF EXISTS proxy_audit_logs_decision_check,
    ADD CONSTRAINT proxy_audit_logs_decision_check
        CHECK (decision IN (
            'allowed',
            'acl_denied',
            'approval_required',
            'approval_granted',
            'approval_rejected',
            'approval_expired',
            'policy_blocked',
            'source_unavailable',
            'budget_exceeded'
        ));

-- +goose Down
DELETE FROM hymn.proxy_audit_logs
WHERE decision IN ('approval_granted', 'approval_rejected', 'approval_expired');

ALTER TABLE hymn.proxy_audit_logs
    DROP CONSTRAINT IF EXISTS proxy_audit_logs_decision_check,
    ADD CONSTRAINT proxy_audit_logs_decision_check
        CHECK (decision IN (
            'allowed',
            'acl_denied',
            'approval_required',
            'policy_blocked',
            'source_unavailable',
            'budget_exceeded'
        ));

DROP TABLE IF EXISTS hymn.approval_requests;
