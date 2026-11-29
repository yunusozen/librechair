-- ---------- conference requests ----------

-- name: CreateConferenceRequest :one
INSERT INTO conference_requests (requested_by, name, acronym, series_name, organizer_institution, website, location,
    start_date, end_date, expected_submissions, description, committee)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
RETURNING *;

-- name: ListConferenceRequestsByUser :many
SELECT sqlc.embed(r), c.slug AS conference_slug
FROM conference_requests r LEFT JOIN conferences c ON c.id = r.conference_id
WHERE r.requested_by = $1
ORDER BY r.created_at DESC;

-- name: ListConferenceRequests :many
SELECT sqlc.embed(r), c.slug AS conference_slug
FROM conference_requests r LEFT JOIN conferences c ON c.id = r.conference_id
WHERE sqlc.narg(status)::text IS NULL OR r.status = sqlc.narg(status)::text
ORDER BY r.created_at DESC;

-- name: GetConferenceRequest :one
SELECT sqlc.embed(r), c.slug AS conference_slug
FROM conference_requests r LEFT JOIN conferences c ON c.id = r.conference_id
WHERE r.id = $1;

-- name: LockConferenceRequest :one
SELECT * FROM conference_requests WHERE id = $1 FOR UPDATE;

-- name: DecideConferenceRequest :exec
UPDATE conference_requests
SET status = $2, admin_note = $3, reviewed_by = $4, reviewed_at = now(), conference_id = $5
WHERE id = $1;

-- ---------- series ----------

-- name: ListSeries :many
SELECT s.id, s.name, s.slug, count(c.id)::int AS edition_count
FROM series s LEFT JOIN conferences c ON c.series_id = s.id
GROUP BY s.id
ORDER BY s.name;

-- name: GetSeries :one
SELECT * FROM series WHERE id = $1;

-- name: SeriesSlugExists :one
SELECT EXISTS (SELECT 1 FROM series WHERE slug = $1);

-- name: CreateSeries :one
INSERT INTO series (name, slug, created_by) VALUES ($1, $2, $3) RETURNING *;

-- ---------- conferences ----------

-- name: ConferenceSlugExists :one
SELECT EXISTS (SELECT 1 FROM conferences WHERE slug = $1);

-- name: CreateConference :one
INSERT INTO conferences (series_id, name, acronym, slug, description, website, location, contact_email,
    organizer_institution, start_date, end_date, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
RETURNING *;

-- name: InsertClonedConference :one
INSERT INTO conferences (series_id, name, acronym, slug, description, website, location, contact_email,
    organizer_institution, start_date, end_date, submission_deadline, review_deadline, notification_date,
    camera_ready_deadline, timezone, status, blind_review, reviewers_per_paper, max_upload_mb, allow_supplementary,
    authors_see_reviews, pc_see_other_reviews, bidding_open, reminder_days_before, certificate_recipients,
    ai_enabled, ai_instructions, settings, cloned_from, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, 'draft', $17, $18, $19, $20,
    $21, $22, false, $23, $24, $25, $26, $27, $28, $29)
RETURNING *;

-- name: GetConferenceBySlug :one
SELECT sqlc.embed(c), s.name AS series_name
FROM conferences c LEFT JOIN series s ON s.id = c.series_id
WHERE c.slug = $1;

-- name: GetConferenceByID :one
SELECT sqlc.embed(c), s.name AS series_name
FROM conferences c LEFT JOIN series s ON s.id = c.series_id
WHERE c.id = $1;

-- name: LockConference :exec
SELECT id FROM conferences WHERE id = $1 FOR UPDATE;

-- name: ListPublicConferences :many
SELECT sqlc.embed(c), s.name AS series_name
FROM conferences c LEFT JOIN series s ON s.id = c.series_id
WHERE c.status NOT IN ('draft', 'archived')
ORDER BY c.start_date DESC NULLS LAST, c.created_at DESC;

-- name: ListUserConferences :many
SELECT sqlc.embed(c), s.name AS series_name, array_agg(m.role ORDER BY m.role)::text[] AS roles
FROM conference_members m
JOIN conferences c ON c.id = m.conference_id
LEFT JOIN series s ON s.id = c.series_id
WHERE m.user_id = $1
GROUP BY c.id, s.name
ORDER BY c.start_date DESC NULLS LAST, c.created_at DESC;

-- name: UpdateConferenceSettings :exec
UPDATE conferences SET
    name = $2, acronym = $3, description = $4, website = $5, location = $6, contact_email = $7,
    organizer_institution = $8, start_date = $9, end_date = $10, submission_deadline = $11, review_deadline = $12,
    notification_date = $13, camera_ready_deadline = $14, timezone = $15, status = $16, blind_review = $17,
    reviewers_per_paper = $18, max_upload_mb = $19, allow_supplementary = $20, authors_see_reviews = $21,
    pc_see_other_reviews = $22, bidding_open = $23, reminder_days_before = $24, certificate_recipients = $25,
    ai_enabled = $26, ai_instructions = $27, updated_at = now()
WHERE id = $1;

-- name: SetConferenceSeries :exec
UPDATE conferences SET series_id = $2, updated_at = now() WHERE id = $1;

-- ---------- tracks ----------

-- name: ListTracks :many
SELECT * FROM tracks WHERE conference_id = $1 ORDER BY position, name;

-- name: CreateTrack :one
INSERT INTO tracks (conference_id, name, description, position) VALUES ($1, $2, $3, $4) RETURNING *;

-- name: UpdateTrack :one
UPDATE tracks SET name = $3, description = $4, position = $5
WHERE id = $1 AND conference_id = $2
RETURNING *;

-- name: DeleteTrack :execrows
DELETE FROM tracks WHERE id = $1 AND conference_id = $2;

-- name: CopyTracks :exec
INSERT INTO tracks (conference_id, name, description, position)
SELECT @new_conference_id::uuid, name, description, position FROM tracks WHERE conference_id = @source_conference_id::uuid;

-- ---------- topics ----------

-- name: ListTopics :many
SELECT * FROM topics WHERE conference_id = $1 ORDER BY name;

-- name: CreateTopic :one
INSERT INTO topics (conference_id, name) VALUES ($1, $2) RETURNING *;

-- name: DeleteTopic :execrows
DELETE FROM topics WHERE id = $1 AND conference_id = $2;

-- name: CountConferenceTopics :one
SELECT count(*)::int FROM topics WHERE conference_id = $1 AND id = ANY(@ids::uuid[]);

-- name: CopyTopics :exec
INSERT INTO topics (conference_id, name)
SELECT @new_conference_id::uuid, name FROM topics WHERE conference_id = @source_conference_id::uuid;

-- ---------- members ----------

-- name: ListMembers :many
SELECT user_id, role, max_reviews, added_at FROM conference_members WHERE conference_id = $1 ORDER BY added_at, user_id;

-- name: ListMemberTopics :many
SELECT user_id, topic_id FROM member_topics WHERE conference_id = $1;

-- name: GetUserRoles :many
SELECT role FROM conference_members WHERE conference_id = $1 AND user_id = $2 ORDER BY role;

-- name: AddMember :exec
INSERT INTO conference_members (conference_id, user_id, role, max_reviews) VALUES ($1, $2, $3, $4)
ON CONFLICT (conference_id, user_id, role) DO NOTHING;

-- name: DeleteMemberRole :exec
DELETE FROM conference_members WHERE conference_id = $1 AND user_id = $2 AND role = $3;

-- name: DeleteMember :execrows
DELETE FROM conference_members WHERE conference_id = $1 AND user_id = $2;

-- name: SetMemberMaxReviews :exec
UPDATE conference_members SET max_reviews = $3 WHERE conference_id = $1 AND user_id = $2;

-- name: CountChairs :one
SELECT count(*)::int FROM conference_members WHERE conference_id = $1 AND role = 'chair';

-- name: ListChairIDs :many
SELECT user_id FROM conference_members WHERE conference_id = $1 AND role = 'chair' ORDER BY added_at;

-- name: DeleteMemberTopics :exec
DELETE FROM member_topics WHERE conference_id = $1 AND user_id = $2;

-- name: AddMemberTopics :exec
INSERT INTO member_topics (conference_id, user_id, topic_id)
SELECT @conference_id::uuid, @user_id::uuid, unnest(@topic_ids::uuid[])
ON CONFLICT DO NOTHING;

-- name: CopyMembers :exec
INSERT INTO conference_members (conference_id, user_id, role, max_reviews)
SELECT @new_conference_id::uuid, user_id, role, max_reviews FROM conference_members
WHERE conference_id = @source_conference_id::uuid AND role = ANY(@roles::text[])
ON CONFLICT (conference_id, user_id, role) DO NOTHING;

-- CopyMemberTopics copies expertise of users who are members of the new conference, matching topics by name.
-- name: CopyMemberTopics :exec
INSERT INTO member_topics (conference_id, user_id, topic_id)
SELECT @new_conference_id::uuid, mt.user_id, nt.id
FROM member_topics mt
JOIN topics ot ON ot.id = mt.topic_id
JOIN topics nt ON nt.conference_id = @new_conference_id::uuid AND nt.name = ot.name
WHERE mt.conference_id = @source_conference_id::uuid
  AND EXISTS (SELECT 1 FROM conference_members m WHERE m.conference_id = @new_conference_id::uuid AND m.user_id = mt.user_id)
ON CONFLICT DO NOTHING;

-- ---------- invitations ----------

-- name: CreateInvitation :one
INSERT INTO invitations (conference_id, email, name, role, message, token_hash, invited_by)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: ListInvitations :many
SELECT * FROM invitations WHERE conference_id = $1 ORDER BY created_at DESC;

-- name: PendingInvitationEmails :many
SELECT lower(email::text)::text AS email FROM invitations
WHERE conference_id = $1 AND status = 'pending' AND lower(email::text) = ANY(@emails::text[]);

-- name: LockInvitation :one
SELECT * FROM invitations WHERE id = $1 AND conference_id = $2 FOR UPDATE;

-- name: GetInvitationByToken :one
SELECT * FROM invitations WHERE token_hash = $1;

-- name: LockInvitationByToken :one
SELECT * FROM invitations WHERE token_hash = $1 FOR UPDATE;

-- name: SetInvitationToken :exec
UPDATE invitations SET token_hash = $2 WHERE id = $1;

-- name: SetInvitationStatus :exec
UPDATE invitations
SET status = @status::text,
    responded_at = CASE WHEN @status::text IN ('accepted', 'declined') THEN now() ELSE responded_at END
WHERE id = @id;
