-- +goose Up
CREATE TABLE document_templates (
    conference_id         uuid NOT NULL REFERENCES conferences(id) ON DELETE CASCADE,
    kind                  text NOT NULL CHECK (kind IN ('acceptance_letter', 'certificate')),
    html                  text NOT NULL,
    css                   text NOT NULL DEFAULT '',
    landscape             boolean NOT NULL DEFAULT false,
    background_storage_key text NOT NULL DEFAULT '',
    signature_storage_key  text NOT NULL DEFAULT '',
    signer_name           text NOT NULL DEFAULT '',
    signer_title          text NOT NULL DEFAULT '',
    updated_at            timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (conference_id, kind)
);

CREATE TABLE issued_documents (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    conference_id   uuid NOT NULL REFERENCES conferences(id) ON DELETE CASCADE,
    submission_id   uuid NOT NULL REFERENCES submissions(id) ON DELETE CASCADE,
    author_id       uuid REFERENCES authors(id) ON DELETE SET NULL,
    kind            text NOT NULL CHECK (kind IN ('acceptance_letter', 'certificate')),
    recipient_name  text NOT NULL,
    recipient_email text NOT NULL DEFAULT '',
    public_token    uuid NOT NULL UNIQUE DEFAULT gen_random_uuid(),
    storage_key     text NOT NULL,
    issued_at       timestamptz NOT NULL DEFAULT now(),
    emailed_at      timestamptz,
    download_count  integer NOT NULL DEFAULT 0,
    revoked_at      timestamptz
);
CREATE INDEX issued_documents_submission_idx ON issued_documents(submission_id);

-- +goose Down
DROP TABLE issued_documents;
DROP TABLE document_templates;
