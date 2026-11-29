-- +goose Up
-- Acceptance letters issued automatically from a DecisionNotified event remember the event they came
-- from, so a redelivered event does not issue (and email) a second letter.
ALTER TABLE issued_documents ADD COLUMN event_key text NOT NULL DEFAULT '';
CREATE INDEX issued_documents_event_key_idx ON issued_documents(event_key) WHERE event_key <> '';
CREATE INDEX issued_documents_conference_idx ON issued_documents(conference_id, issued_at DESC);

-- +goose Down
DROP INDEX issued_documents_conference_idx;
DROP INDEX issued_documents_event_key_idx;
ALTER TABLE issued_documents DROP COLUMN event_key;
