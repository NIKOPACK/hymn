-- +goose Up
-- Remove historical command output from retained approval summaries.
UPDATE hymn.approval_requests
SET execution_result_json = (execution_result_json::jsonb - 'stdout' - 'stderr' - 'output')::text
WHERE kind IN ('ssh', 'container') AND execution_result_json <> '{}';

UPDATE hymn.approval_requests SET request_payload_json = '{}'
WHERE status IN ('rejected', 'expired', 'executed');

CREATE FUNCTION hymn.bot_reserved_role(text, text) RETURNS boolean
LANGUAGE sql IMMUTABLE AS
'SELECT lower($1) IN (''admin'', ''owner'', ''team_owner'') OR lower($2) IN (''admin'', ''team owner'')';

DELETE FROM hymn.team_member_roles b USING hymn.team_members m, hymn.team_roles r
WHERE b.member_id = m.id AND b.role_id = r.id AND m.member_type = 'bot'
  AND hymn.bot_reserved_role(r.slug, r.name);

-- +goose StatementBegin
CREATE FUNCTION hymn.guard_bot_role_binding() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE role_row hymn.team_roles%ROWTYPE;
BEGIN
    SELECT * INTO STRICT role_row FROM hymn.team_roles WHERE id = NEW.role_id FOR SHARE;
    IF hymn.bot_reserved_role(role_row.slug, role_row.name)
       AND EXISTS (SELECT 1 FROM hymn.team_members WHERE id = NEW.member_id AND member_type = 'bot') THEN
        RAISE EXCEPTION 'bot cannot hold reserved role' USING ERRCODE = '23514', CONSTRAINT = 'bot_reserved_role';
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER guard_bot_role_binding BEFORE INSERT OR UPDATE ON hymn.team_member_roles
FOR EACH ROW EXECUTE FUNCTION hymn.guard_bot_role_binding();

-- +goose StatementBegin
CREATE FUNCTION hymn.guard_bot_role_rename() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF hymn.bot_reserved_role(NEW.slug, NEW.name) AND EXISTS (
        SELECT 1 FROM hymn.team_member_roles b JOIN hymn.team_members m ON m.id = b.member_id
        WHERE b.role_id = NEW.id AND m.member_type = 'bot'
    ) THEN
        RAISE EXCEPTION 'bot cannot hold reserved role' USING ERRCODE = '23514', CONSTRAINT = 'bot_reserved_role';
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER guard_bot_role_rename BEFORE UPDATE OF name, slug ON hymn.team_roles
FOR EACH ROW EXECUTE FUNCTION hymn.guard_bot_role_rename();

-- +goose Down
DROP TRIGGER guard_bot_role_rename ON hymn.team_roles;
DROP FUNCTION hymn.guard_bot_role_rename();
DROP TRIGGER guard_bot_role_binding ON hymn.team_member_roles;
DROP FUNCTION hymn.guard_bot_role_binding();
DROP FUNCTION hymn.bot_reserved_role(text, text);
