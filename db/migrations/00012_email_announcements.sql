-- Announcements (calls for papers) to an external mailing list: throttled delivery under a daily
-- quota, one-click unsubscribe and a site-wide suppression list. Additive only: existing emails
-- keep throttled = false and are delivered as before.

-- +goose Up
ALTER TABLE outgoing_emails ADD COLUMN throttled boolean NOT NULL DEFAULT false;
ALTER TABLE outgoing_emails ADD COLUMN dispatched_at timestamptz;
ALTER TABLE outgoing_emails ADD COLUMN unsubscribe_token text;
CREATE UNIQUE INDEX outgoing_emails_unsubscribe_token_idx ON outgoing_emails(unsubscribe_token) WHERE unsubscribe_token IS NOT NULL;
CREATE INDEX outgoing_emails_throttled_pending_idx ON outgoing_emails(created_at) WHERE throttled AND dispatched_at IS NULL;
CREATE INDEX outgoing_emails_dispatched_idx ON outgoing_emails(dispatched_at) WHERE throttled AND dispatched_at IS NOT NULL;

-- Addresses that must not receive announcements again (unsubscribed or permanently bounced).
CREATE TABLE email_suppressions (
    email      citext PRIMARY KEY,
    reason     text NOT NULL CHECK (reason IN ('unsubscribed', 'bounced', 'manual')),
    created_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE email_suppressions;
DROP INDEX outgoing_emails_dispatched_idx;
DROP INDEX outgoing_emails_throttled_pending_idx;
DROP INDEX outgoing_emails_unsubscribe_token_idx;
ALTER TABLE outgoing_emails DROP COLUMN unsubscribe_token;
ALTER TABLE outgoing_emails DROP COLUMN dispatched_at;
ALTER TABLE outgoing_emails DROP COLUMN throttled;
