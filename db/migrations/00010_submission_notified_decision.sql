-- +goose Up
-- The decision as last emailed to the authors. Authors see this one (not the live status), so a
-- decision changed after notification stays hidden until the chairs notify again.
ALTER TABLE submissions
    ADD COLUMN notified_status text CHECK (notified_status IN ('accepted', 'rejected')),
    ADD COLUMN notified_note   text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE submissions DROP COLUMN notified_note, DROP COLUMN notified_status;
