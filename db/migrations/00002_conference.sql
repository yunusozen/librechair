-- +goose Up
CREATE TABLE conference_requests (
    id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    requested_by          uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name                  text NOT NULL,
    acronym               text NOT NULL,
    series_name           text NOT NULL DEFAULT '',
    organizer_institution text NOT NULL,
    website               text NOT NULL DEFAULT '',
    location              text NOT NULL DEFAULT '',
    start_date            date NOT NULL,
    end_date              date NOT NULL,
    expected_submissions  integer,
    description           text NOT NULL,
    committee             text NOT NULL DEFAULT '',
    status                text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected')),
    admin_note            text NOT NULL DEFAULT '',
    reviewed_by           uuid REFERENCES users(id) ON DELETE SET NULL,
    reviewed_at           timestamptz,
    conference_id         uuid,
    created_at            timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE series (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name        text NOT NULL,
    slug        text NOT NULL UNIQUE,
    description text NOT NULL DEFAULT '',
    website     text NOT NULL DEFAULT '',
    created_by  uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE conferences (
    id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    series_id              uuid REFERENCES series(id) ON DELETE SET NULL,
    name                   text NOT NULL,
    acronym                text NOT NULL,
    slug                   text NOT NULL UNIQUE,
    description            text NOT NULL DEFAULT '',
    website                text NOT NULL DEFAULT '',
    location               text NOT NULL DEFAULT '',
    contact_email          text NOT NULL DEFAULT '',
    organizer_institution  text NOT NULL DEFAULT '',
    start_date             date,
    end_date               date,
    submission_deadline    timestamptz,
    review_deadline        timestamptz,
    notification_date      date,
    camera_ready_deadline  timestamptz,
    timezone               text NOT NULL DEFAULT 'Europe/Istanbul',
    status                 text NOT NULL DEFAULT 'draft'
        CHECK (status IN ('draft', 'open', 'review', 'decisions', 'camera_ready', 'finished', 'archived')),
    blind_review           text NOT NULL DEFAULT 'double' CHECK (blind_review IN ('single', 'double')),
    reviewers_per_paper    smallint NOT NULL DEFAULT 3,
    max_upload_mb          smallint NOT NULL DEFAULT 20,
    allow_supplementary    boolean NOT NULL DEFAULT false,
    authors_see_reviews    boolean NOT NULL DEFAULT true,
    pc_see_other_reviews   boolean NOT NULL DEFAULT true,
    bidding_open           boolean NOT NULL DEFAULT false,
    reminder_days_before   smallint NOT NULL DEFAULT 3,
    certificate_recipients text NOT NULL DEFAULT 'presenters' CHECK (certificate_recipients IN ('presenters', 'all')),
    ai_enabled             boolean NOT NULL DEFAULT false,
    ai_instructions        text NOT NULL DEFAULT '',
    settings               jsonb NOT NULL DEFAULT '{}',
    cloned_from            uuid REFERENCES conferences(id) ON DELETE SET NULL,
    created_by             uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at             timestamptz NOT NULL DEFAULT now(),
    updated_at             timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX conferences_series_idx ON conferences(series_id);

ALTER TABLE conference_requests
    ADD CONSTRAINT conference_requests_conference_fk FOREIGN KEY (conference_id) REFERENCES conferences(id) ON DELETE SET NULL;

CREATE TABLE tracks (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    conference_id uuid NOT NULL REFERENCES conferences(id) ON DELETE CASCADE,
    name          text NOT NULL,
    description   text NOT NULL DEFAULT '',
    position      integer NOT NULL DEFAULT 0
);
CREATE INDEX tracks_conference_idx ON tracks(conference_id);

CREATE TABLE topics (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    conference_id uuid NOT NULL REFERENCES conferences(id) ON DELETE CASCADE,
    name          text NOT NULL,
    UNIQUE (conference_id, name)
);

CREATE TABLE conference_members (
    conference_id uuid NOT NULL REFERENCES conferences(id) ON DELETE CASCADE,
    user_id       uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role          text NOT NULL CHECK (role IN ('chair', 'pc')),
    max_reviews   smallint,
    added_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (conference_id, user_id, role)
);
CREATE INDEX conference_members_user_idx ON conference_members(user_id);

-- Reviewer areas of expertise
CREATE TABLE member_topics (
    conference_id uuid NOT NULL REFERENCES conferences(id) ON DELETE CASCADE,
    user_id       uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    topic_id      uuid NOT NULL REFERENCES topics(id) ON DELETE CASCADE,
    PRIMARY KEY (conference_id, user_id, topic_id)
);

CREATE TABLE invitations (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    conference_id uuid NOT NULL REFERENCES conferences(id) ON DELETE CASCADE,
    email         citext NOT NULL,
    name          text NOT NULL DEFAULT '',
    role          text NOT NULL DEFAULT 'pc' CHECK (role IN ('chair', 'pc')),
    message       text NOT NULL DEFAULT '',
    token_hash    bytea NOT NULL UNIQUE,
    status        text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'accepted', 'declined', 'revoked')),
    invited_by    uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    responded_at  timestamptz
);
CREATE INDEX invitations_conference_idx ON invitations(conference_id);

-- +goose Down
DROP TABLE invitations;
DROP TABLE member_topics;
DROP TABLE conference_members;
DROP TABLE topics;
DROP TABLE tracks;
ALTER TABLE conference_requests DROP CONSTRAINT conference_requests_conference_fk;
DROP TABLE conferences;
DROP TABLE series;
DROP TABLE conference_requests;
