-- +goose Up
ALTER TABLE hymn.approval_requests VALIDATE CONSTRAINT approval_payload_protected;

-- +goose Down
-- Validation has no separate runtime behavior to reverse.
SELECT 1;
