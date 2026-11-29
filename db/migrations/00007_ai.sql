-- +goose Up
CREATE TABLE ai_analyses (
    submission_id  uuid PRIMARY KEY REFERENCES submissions(id) ON DELETE CASCADE,
    source_file_id uuid REFERENCES submission_files(id) ON DELETE SET NULL,
    status         text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'running', 'done', 'failed', 'skipped')),
    model          text NOT NULL DEFAULT '',
    -- summary, key_points[], review_draft{...}, warnings{anonymity[], scope[], format[]}
    result         jsonb NOT NULL DEFAULT '{}',
    error          text NOT NULL DEFAULT '',
    input_tokens   integer NOT NULL DEFAULT 0,
    output_tokens  integer NOT NULL DEFAULT 0,
    created_at     timestamptz NOT NULL DEFAULT now(),
    completed_at   timestamptz
);

-- +goose Down
DROP TABLE ai_analyses;
