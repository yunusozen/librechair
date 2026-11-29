-- +goose Up
-- Automatic reminder bookkeeping: "due soon" is sent once, "overdue" at most a few times.
-- reminder_count / last_reminder_at keep counting every reminder (automatic and manual).
ALTER TABLE review_assignments
    ADD COLUMN due_soon_sent_at  timestamptz,
    ADD COLUMN overdue_reminders smallint NOT NULL DEFAULT 0;
CREATE INDEX review_assignments_submission_idx ON review_assignments(submission_id, assigned_at);

-- +goose Down
DROP INDEX review_assignments_submission_idx;
ALTER TABLE review_assignments DROP COLUMN overdue_reminders, DROP COLUMN due_soon_sent_at;
