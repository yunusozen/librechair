-- +goose Up
CREATE TABLE submissions (
    id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    conference_id        uuid NOT NULL REFERENCES conferences(id) ON DELETE CASCADE,
    track_id             uuid REFERENCES tracks(id) ON DELETE SET NULL,
    number               integer NOT NULL,
    title                text NOT NULL,
    abstract             text NOT NULL,
    keywords             text[] NOT NULL DEFAULT '{}',
    submitter_id         uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    status               text NOT NULL DEFAULT 'submitted'
        CHECK (status IN ('submitted', 'accepted', 'rejected', 'withdrawn')),
    decision_note        text NOT NULL DEFAULT '',
    decided_at           timestamptz,
    decision_notified_at timestamptz,
    presented            boolean NOT NULL DEFAULT false,
    presented_at         timestamptz,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    UNIQUE (conference_id, number)
);
CREATE INDEX submissions_submitter_idx ON submissions(submitter_id);

CREATE TABLE submission_topics (
    submission_id uuid NOT NULL REFERENCES submissions(id) ON DELETE CASCADE,
    topic_id      uuid NOT NULL REFERENCES topics(id) ON DELETE CASCADE,
    PRIMARY KEY (submission_id, topic_id)
);

CREATE TABLE authors (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    submission_id    uuid NOT NULL REFERENCES submissions(id) ON DELETE CASCADE,
    user_id          uuid REFERENCES users(id) ON DELETE SET NULL,
    first_name       text NOT NULL,
    last_name        text NOT NULL,
    email            citext NOT NULL,
    affiliation      text NOT NULL,
    country          text NOT NULL DEFAULT '',
    is_corresponding boolean NOT NULL DEFAULT false,
    is_presenter     boolean NOT NULL DEFAULT false,
    position         smallint NOT NULL DEFAULT 0
);
CREATE INDEX authors_submission_idx ON authors(submission_id);
CREATE INDEX authors_email_idx ON authors(email);
CREATE INDEX authors_user_idx ON authors(user_id);

CREATE TABLE submission_files (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    submission_id uuid NOT NULL REFERENCES submissions(id) ON DELETE CASCADE,
    kind          text NOT NULL CHECK (kind IN ('paper', 'camera_ready', 'supplementary')),
    storage_key   text NOT NULL,
    original_name text NOT NULL,
    content_type  text NOT NULL,
    size_bytes    bigint NOT NULL,
    sha256        text NOT NULL,
    version       smallint NOT NULL,
    uploaded_by   uuid REFERENCES users(id) ON DELETE SET NULL,
    uploaded_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (submission_id, kind, version)
);

-- +goose Down
DROP TABLE submission_files;
DROP TABLE authors;
DROP TABLE submission_topics;
DROP TABLE submissions;
