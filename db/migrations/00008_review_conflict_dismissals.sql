-- +goose Up
-- A chair removed a conflict (typically an automatic same-affiliation one) for this pair:
-- automatic detection must not add it back.
CREATE TABLE conflict_dismissals (
    submission_id uuid NOT NULL REFERENCES submissions(id) ON DELETE CASCADE,
    user_id       uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    dismissed_by  uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (submission_id, user_id)
);

-- +goose Down
DROP TABLE conflict_dismissals;
