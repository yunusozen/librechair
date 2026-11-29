-- +goose Up
-- Per-conference overrides of built-in email templates (Go text/template syntax).
CREATE TABLE email_templates (
    conference_id uuid NOT NULL REFERENCES conferences(id) ON DELETE CASCADE,
    key           text NOT NULL,
    subject       text NOT NULL,
    body          text NOT NULL,
    updated_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (conference_id, key)
);

-- Outbox: every email is recorded here, then delivered by a worker job.
CREATE TABLE outgoing_emails (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    conference_id  uuid REFERENCES conferences(id) ON DELETE SET NULL,
    submission_id  uuid REFERENCES submissions(id) ON DELETE SET NULL,
    template_key   text NOT NULL DEFAULT '',
    to_addresses   text[] NOT NULL,
    cc_addresses   text[] NOT NULL DEFAULT '{}',
    subject        text NOT NULL,
    body_text      text NOT NULL,
    attachment_document_ids uuid[] NOT NULL DEFAULT '{}',
    status         text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'sent', 'failed')),
    error          text NOT NULL DEFAULT '',
    attempts       smallint NOT NULL DEFAULT 0,
    created_at     timestamptz NOT NULL DEFAULT now(),
    sent_at        timestamptz
);
CREATE INDEX outgoing_emails_conference_idx ON outgoing_emails(conference_id, created_at DESC);

-- +goose Down
DROP TABLE outgoing_emails;
DROP TABLE email_templates;
