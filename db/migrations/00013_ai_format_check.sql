-- +goose Up
-- Camera-ready format checks: per-conference rules (+ an optional model paper PDF) and one result per submission.
CREATE TABLE ai_format_rules (
    conference_id uuid PRIMARY KEY REFERENCES conferences(id) ON DELETE CASCADE,
    rules         text NOT NULL DEFAULT '',
    template_name text NOT NULL DEFAULT '',
    template_pdf  bytea,
    updated_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE ai_format_checks (
    submission_id  uuid PRIMARY KEY REFERENCES submissions(id) ON DELETE CASCADE,
    source_file_id uuid REFERENCES submission_files(id) ON DELETE SET NULL,
    status         text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'running', 'done', 'failed', 'skipped')),
    model          text NOT NULL DEFAULT '',
    result         jsonb NOT NULL DEFAULT '{}',
    error          text NOT NULL DEFAULT '',
    input_tokens   integer NOT NULL DEFAULT 0,
    output_tokens  integer NOT NULL DEFAULT 0,
    created_at     timestamptz NOT NULL DEFAULT now(),
    completed_at   timestamptz
);

-- +goose Down
DROP TABLE ai_format_checks;
DROP TABLE ai_format_rules;
