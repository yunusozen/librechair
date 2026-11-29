-- ---------- submissions ----------

-- name: LockConferenceNumbering :exec
-- Serializes number allocation per conference until the transaction ends.
SELECT pg_advisory_xact_lock(hashtext('submission_number'), hashtext(CAST(sqlc.arg(conference_id)::uuid AS text)));

-- name: NextSubmissionNumber :one
SELECT (COALESCE(MAX(number), 0) + 1)::int FROM submissions WHERE conference_id = $1;

-- name: CreateSubmission :one
INSERT INTO submissions (id, conference_id, track_id, number, title, abstract, keywords, submitter_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: GetSubmission :one
SELECT * FROM submissions WHERE id = $1;

-- name: GetSubmissionForUpdate :one
SELECT * FROM submissions WHERE id = $1 FOR UPDATE;

-- name: UpdateSubmission :one
UPDATE submissions SET title = $2, abstract = $3, keywords = $4, track_id = $5, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: WithdrawSubmission :one
-- Authors may withdraw until a decision was notified; an unnotified decision is not revealed by refusing.
UPDATE submissions SET status = 'withdrawn', updated_at = now()
WHERE id = $1 AND status <> 'withdrawn' AND notified_status IS NULL
RETURNING *;

-- name: TouchSubmission :exec
UPDATE submissions SET updated_at = now() WHERE id = $1;

-- name: ListMySubmissions :many
SELECT s.* FROM submissions s
WHERE s.submitter_id = @user_id::uuid
   OR EXISTS (SELECT 1 FROM authors a WHERE a.submission_id = s.id AND (a.user_id = @user_id::uuid OR a.email = @email::citext))
ORDER BY s.created_at DESC, s.number DESC;

-- name: ListConferenceSubmissions :many
SELECT * FROM submissions
WHERE conference_id = @conference_id AND (sqlc.narg(status)::text IS NULL OR status = sqlc.narg(status)::text)
ORDER BY number;

-- name: IsListedAuthor :one
SELECT EXISTS (
    SELECT 1 FROM authors WHERE submission_id = @submission_id AND (user_id = @user_id::uuid OR email = @email::citext)
);

-- ---------- decisions ----------

-- name: ListSubmissionsForUpdate :many
SELECT * FROM submissions WHERE conference_id = @conference_id AND id = ANY(@ids::uuid[]) ORDER BY id FOR UPDATE;

-- name: SetDecision :one
-- decided_at is kept when nothing changes and cleared when the decision is cleared.
UPDATE submissions SET
    decided_at    = CASE WHEN @status::text = 'submitted' THEN NULL
                         WHEN status = @status::text AND decision_note = @note::text AND decided_at IS NOT NULL THEN decided_at
                         ELSE @now::timestamptz END,
    status        = @status::text,
    decision_note = @note::text,
    updated_at    = @now::timestamptz
WHERE id = @id AND status <> 'withdrawn'
RETURNING *;

-- name: MarkDecisionNotified :one
UPDATE submissions SET decision_notified_at = @now::timestamptz, notified_status = status, notified_note = decision_note
WHERE id = @id AND status IN ('accepted', 'rejected')
RETURNING *;

-- name: SetPresented :execrows
UPDATE submissions SET presented = @presented::boolean,
    presented_at = CASE WHEN @presented::boolean THEN COALESCE(presented_at, @now::timestamptz) ELSE NULL END,
    updated_at = @now::timestamptz
WHERE conference_id = @conference_id AND id = ANY(@ids::uuid[]) AND status = 'accepted';

-- name: SubmissionsWithCameraReady :many
SELECT DISTINCT submission_id FROM submission_files WHERE kind = 'camera_ready' AND submission_id = ANY(@submission_ids::uuid[]);

-- ---------- authors ----------

-- name: DeleteAuthors :exec
DELETE FROM authors WHERE submission_id = $1;

-- name: CreateAuthor :exec
INSERT INTO authors (submission_id, user_id, first_name, last_name, email, affiliation, country, is_corresponding, is_presenter, position)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- name: ListAuthors :many
SELECT * FROM authors WHERE submission_id = ANY(@submission_ids::uuid[]) ORDER BY submission_id, position;

-- ---------- topics ----------

-- name: DeleteSubmissionTopics :exec
DELETE FROM submission_topics WHERE submission_id = $1;

-- name: AddSubmissionTopic :exec
INSERT INTO submission_topics (submission_id, topic_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: ListSubmissionTopicIDs :many
SELECT topic_id FROM submission_topics WHERE submission_id = $1;

-- ---------- files ----------

-- name: NextFileVersion :one
SELECT (COALESCE(MAX(version), 0) + 1)::int FROM submission_files WHERE submission_id = $1 AND kind = $2;

-- name: CreateFile :one
INSERT INTO submission_files (submission_id, kind, storage_key, original_name, content_type, size_bytes, sha256, version, uploaded_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: ListFiles :many
SELECT * FROM submission_files WHERE submission_id = $1
ORDER BY CASE kind WHEN 'paper' THEN 0 WHEN 'supplementary' THEN 1 ELSE 2 END, version DESC;

-- name: GetFile :one
SELECT * FROM submission_files WHERE id = $1 AND submission_id = $2;

-- name: SubmissionsWithPaper :many
SELECT DISTINCT submission_id FROM submission_files WHERE kind = 'paper' AND submission_id = ANY(@submission_ids::uuid[]);

-- ---------- directory (read API for other modules) ----------

-- name: ListFilesForSubmissions :many
SELECT * FROM submission_files WHERE submission_id = ANY(@submission_ids::uuid[])
ORDER BY submission_id, CASE kind WHEN 'paper' THEN 0 WHEN 'supplementary' THEN 1 ELSE 2 END, version DESC;

-- name: ListTopicsForSubmissions :many
SELECT submission_id, topic_id FROM submission_topics WHERE submission_id = ANY(@submission_ids::uuid[]);
