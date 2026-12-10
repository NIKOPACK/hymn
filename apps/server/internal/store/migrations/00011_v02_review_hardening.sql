-- +goose Up
ALTER TABLE hymn.managed_resources
    DROP CONSTRAINT IF EXISTS managed_resources_permission_node_id_fkey,
    ADD CONSTRAINT managed_resources_permission_node_id_fkey
        FOREIGN KEY (permission_node_id) REFERENCES hymn.permission_nodes(id) ON DELETE RESTRICT;

ALTER TABLE hymn.proxy_audit_logs
    ADD COLUMN IF NOT EXISTS permission_node_path TEXT NOT NULL DEFAULT '';

UPDATE hymn.proxy_audit_logs pal
SET permission_node_path = pn.path
FROM hymn.managed_resources mr
INNER JOIN hymn.permission_nodes pn ON pn.id = mr.permission_node_id
WHERE pal.resource_id = mr.id
  AND pal.permission_node_path = '';

UPDATE hymn.proxy_audit_logs
SET permission_node_path = '/team/workspaces'
WHERE kind = 'model_budget'
  AND permission_node_path = '';

ALTER TABLE hymn.workspace_snapshots
    ADD COLUMN IF NOT EXISTS untracked_file_contents_json JSONB NOT NULL DEFAULT '{}';

ALTER TABLE hymn.workspace_ide_sessions
    ADD COLUMN IF NOT EXISTS external_token_id TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS ssh_public_key TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE hymn.workspace_ide_sessions
    DROP COLUMN IF EXISTS ssh_public_key,
    DROP COLUMN IF EXISTS external_token_id;

ALTER TABLE hymn.workspace_snapshots
    DROP COLUMN IF EXISTS untracked_file_contents_json;

ALTER TABLE hymn.proxy_audit_logs
    DROP COLUMN IF EXISTS permission_node_path;

ALTER TABLE hymn.managed_resources
    DROP CONSTRAINT IF EXISTS managed_resources_permission_node_id_fkey,
    ADD CONSTRAINT managed_resources_permission_node_id_fkey
        FOREIGN KEY (permission_node_id) REFERENCES hymn.permission_nodes(id) ON DELETE SET NULL;
