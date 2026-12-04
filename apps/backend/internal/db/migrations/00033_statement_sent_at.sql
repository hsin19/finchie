-- +goose Up

-- When the bank sent the statement's e-mail (ADR 0026): of two statements of an account covering the same
-- days, the one sent later stands. Null for an e-mail without a Date header, and for a statement stored
-- before, until its document is parsed again.
ALTER TABLE statements ADD COLUMN sent_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE statements DROP COLUMN sent_at;
