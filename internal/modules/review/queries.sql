-- ---------- assignments ----------

-- name: ListAssignmentsBySubmissions :many
SELECT * FROM review_assignments WHERE submission_id = ANY(@submission_ids::uuid[]) ORDER BY assigned_at, id;

-- name: ListAssignmentsByReviewer :many
SELECT * FROM review_assignments WHERE reviewer_id = $1 ORDER BY assigned_at, id;

-- name: ListOpenAssignments :many
-- Assignments that may still need a reminder: not declined, review not submitted.
SELECT a.* FROM review_assignments a
LEFT JOIN reviews r ON r.assignment_id = a.id
WHERE a.status IN ('pending', 'accepted') AND (r.status IS NULL OR r.status <> 'submitted')
ORDER BY a.submission_id, a.assigned_at;

-- name: GetAssignment :one
SELECT * FROM review_assignments WHERE id = $1;

-- name: GetAssignmentForUpdate :one
SELECT * FROM review_assignments WHERE id = $1 FOR UPDATE;

-- name: GetAssignmentByPair :one
SELECT * FROM review_assignments WHERE submission_id = $1 AND reviewer_id = $2;

-- name: CreateAssignment :one
INSERT INTO review_assignments (submission_id, reviewer_id, assigned_by, due_at, assigned_at)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: DeleteAssignment :exec
DELETE FROM review_assignments WHERE id = $1;

-- name: SetAssignmentStatus :one
UPDATE review_assignments SET status = $2, decline_reason = $3 WHERE id = $1 RETURNING *;

-- name: SetAssignmentDue :exec
UPDATE review_assignments SET due_at = $2, due_soon_sent_at = NULL, overdue_reminders = 0 WHERE id = $1;

-- name: RecordReminder :exec
UPDATE review_assignments SET
    last_reminder_at  = @sent_at::timestamptz,
    reminder_count    = reminder_count + 1,
    due_soon_sent_at  = CASE WHEN @due_soon::boolean THEN @sent_at::timestamptz ELSE due_soon_sent_at END,
    overdue_reminders = overdue_reminders + CASE WHEN @overdue::boolean THEN 1 ELSE 0 END
WHERE id = @id;

-- ---------- reviews ----------

-- name: GetReview :one
SELECT * FROM reviews WHERE assignment_id = $1;

-- name: ListReviewsByAssignments :many
SELECT * FROM reviews WHERE assignment_id = ANY(@assignment_ids::uuid[]);

-- name: UpsertReview :one
INSERT INTO reviews (assignment_id, overall_score, confidence, originality, technical_quality, clarity, relevance,
    summary, strengths, weaknesses, comments_to_authors, confidential_comments, ai_draft_used, status, submitted_at, updated_at)
VALUES (@assignment_id, @overall_score, @confidence, @originality, @technical_quality, @clarity, @relevance,
    @summary, @strengths, @weaknesses, @comments_to_authors, @confidential_comments, @ai_draft_used, @status, @submitted_at, @now::timestamptz)
ON CONFLICT (assignment_id) DO UPDATE SET
    overall_score = EXCLUDED.overall_score, confidence = EXCLUDED.confidence, originality = EXCLUDED.originality,
    technical_quality = EXCLUDED.technical_quality, clarity = EXCLUDED.clarity, relevance = EXCLUDED.relevance,
    summary = EXCLUDED.summary, strengths = EXCLUDED.strengths, weaknesses = EXCLUDED.weaknesses,
    comments_to_authors = EXCLUDED.comments_to_authors, confidential_comments = EXCLUDED.confidential_comments,
    ai_draft_used = EXCLUDED.ai_draft_used, status = EXCLUDED.status,
    submitted_at = COALESCE(reviews.submitted_at, EXCLUDED.submitted_at), updated_at = EXCLUDED.updated_at
RETURNING *;

-- name: DeleteReview :exec
DELETE FROM reviews WHERE assignment_id = $1;

-- ---------- bids ----------

-- name: UpsertBid :exec
INSERT INTO bids (submission_id, reviewer_id, preference) VALUES ($1, $2, $3)
ON CONFLICT (submission_id, reviewer_id) DO UPDATE SET preference = EXCLUDED.preference, updated_at = now();

-- name: DeleteBid :exec
DELETE FROM bids WHERE submission_id = $1 AND reviewer_id = $2;

-- name: ListBidsBySubmissions :many
SELECT * FROM bids WHERE submission_id = ANY(@submission_ids::uuid[]) ORDER BY submission_id, reviewer_id;

-- ---------- conflicts ----------

-- name: ListConflictsBySubmissions :many
SELECT * FROM conflicts WHERE submission_id = ANY(@submission_ids::uuid[]) ORDER BY submission_id, created_at;

-- name: GetConflict :one
SELECT * FROM conflicts WHERE submission_id = $1 AND user_id = $2;

-- name: SetConflict :exec
-- Chair-set conflicts replace whatever was stored.
INSERT INTO conflicts (submission_id, user_id, source, reason) VALUES ($1, $2, $3, $4)
ON CONFLICT (submission_id, user_id) DO UPDATE SET source = EXCLUDED.source, reason = EXCLUDED.reason;

-- name: AddConflictIfAbsent :execrows
INSERT INTO conflicts (submission_id, user_id, source, reason) VALUES ($1, $2, $3, $4)
ON CONFLICT (submission_id, user_id) DO NOTHING;

-- name: AddAutoConflict :execrows
-- Automatic conflicts respect chair dismissals.
INSERT INTO conflicts (submission_id, user_id, source, reason)
SELECT @submission_id::uuid, @user_id::uuid, 'auto', @reason::text
WHERE NOT EXISTS (SELECT 1 FROM conflict_dismissals d WHERE d.submission_id = @submission_id::uuid AND d.user_id = @user_id::uuid)
ON CONFLICT (submission_id, user_id) DO NOTHING;

-- name: DeleteConflict :execrows
DELETE FROM conflicts WHERE submission_id = $1 AND user_id = $2;

-- name: DeleteAutoConflictsExcept :many
-- Removes automatic conflicts of a submission whose reason no longer applies.
DELETE FROM conflicts
WHERE submission_id = @submission_id AND source = 'auto' AND NOT (user_id = ANY(@keep::uuid[]))
RETURNING user_id;

-- name: DismissConflict :exec
INSERT INTO conflict_dismissals (submission_id, user_id, dismissed_by) VALUES ($1, $2, $3)
ON CONFLICT (submission_id, user_id) DO NOTHING;

-- name: ListDismissals :many
SELECT submission_id, user_id FROM conflict_dismissals WHERE submission_id = ANY(@submission_ids::uuid[]);

-- ---------- discussion ----------

-- name: ListComments :many
SELECT * FROM discussion_comments WHERE submission_id = $1 ORDER BY created_at, id;

-- name: CreateComment :one
INSERT INTO discussion_comments (submission_id, author_id, body, created_at) VALUES ($1, $2, $3, $4) RETURNING *;

-- ---------- author-facing ----------

-- name: ListOpenAssignmentsBySubmissions :many
-- Not declined, review not submitted.
SELECT a.* FROM review_assignments a
LEFT JOIN reviews r ON r.assignment_id = a.id
WHERE a.submission_id = ANY(@submission_ids::uuid[]) AND a.status IN ('pending', 'accepted')
  AND (r.status IS NULL OR r.status <> 'submitted')
ORDER BY a.reviewer_id;
