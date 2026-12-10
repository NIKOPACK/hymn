-- +goose Up
ALTER TABLE hymn.approval_requests
ADD CONSTRAINT approval_payload_protected CHECK (
    CASE WHEN status IN ('pending', 'approved') THEN request_payload_json LIKE 'v1:%'
         ELSE request_payload_json = '{}' END
) NOT VALID;

-- +goose Down
ALTER TABLE hymn.approval_requests DROP CONSTRAINT approval_payload_protected;
