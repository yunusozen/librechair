-- +goose Up
CREATE TABLE bids (
    submission_id uuid NOT NULL REFERENCES submissions(id) ON DELETE CASCADE,
    reviewer_id   uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    preference    text NOT NULL CHECK (preference IN ('eager', 'willing', 'pinch', 'no')),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (submission_id, reviewer_id)
);

CREATE TABLE conflicts (
    submission_id uuid NOT NULL REFERENCES submissions(id) ON DELETE CASCADE,
    user_id       uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    source        text NOT NULL CHECK (source IN ('author', 'reviewer', 'chair', 'auto')),
    reason        text NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (submission_id, user_id)
);

CREATE TABLE review_assignments (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    submission_id    uuid NOT NULL REFERENCES submissions(id) ON DELETE CASCADE,
    reviewer_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assigned_by      uuid REFERENCES users(id) ON DELETE SET NULL,
    status           text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'accepted', 'declined', 'completed')),
    decline_reason   text NOT NULL DEFAULT '',
    due_at           timestamptz,
    assigned_at      timestamptz NOT NULL DEFAULT now(),
    last_reminder_at timestamptz,
    reminder_count   smallint NOT NULL DEFAULT 0,
    UNIQUE (submission_id, reviewer_id)
);
CREATE INDEX review_assignments_reviewer_idx ON review_assignments(reviewer_id);

CREATE TABLE reviews (
    assignment_id         uuid PRIMARY KEY REFERENCES review_assignments(id) ON DELETE CASCADE,
    overall_score         smallint CHECK (overall_score BETWEEN -3 AND 3),
    confidence            smallint CHECK (confidence BETWEEN 1 AND 5),
    originality           smallint CHECK (originality BETWEEN 1 AND 5),
    technical_quality     smallint CHECK (technical_quality BETWEEN 1 AND 5),
    clarity               smallint CHECK (clarity BETWEEN 1 AND 5),
    relevance             smallint CHECK (relevance BETWEEN 1 AND 5),
    summary               text NOT NULL DEFAULT '',
    strengths             text NOT NULL DEFAULT '',
    weaknesses            text NOT NULL DEFAULT '',
    comments_to_authors   text NOT NULL DEFAULT '',
    confidential_comments text NOT NULL DEFAULT '',
    ai_draft_used         boolean NOT NULL DEFAULT false,
    status                text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'submitted')),
    submitted_at          timestamptz,
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE discussion_comments (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    submission_id uuid NOT NULL REFERENCES submissions(id) ON DELETE CASCADE,
    author_id     uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    body          text NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX discussion_comments_submission_idx ON discussion_comments(submission_id, created_at);

-- +goose Down
DROP TABLE discussion_comments;
DROP TABLE reviews;
DROP TABLE review_assignments;
DROP TABLE conflicts;
DROP TABLE bids;
