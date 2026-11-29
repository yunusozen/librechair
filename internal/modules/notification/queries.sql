-- name: CreateOutgoingEmail :one
INSERT INTO outgoing_emails (conference_id, submission_id, template_key, to_addresses, cc_addresses, subject, body_text, attachment_document_ids)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id;

-- name: GetOutgoingEmail :one
SELECT * FROM outgoing_emails WHERE id = $1;

-- name: MarkEmailSent :exec
UPDATE outgoing_emails SET status = 'sent', sent_at = now(), error = '', attempts = attempts + 1 WHERE id = $1;

-- name: MarkEmailFailed :exec
UPDATE outgoing_emails SET status = $2, error = $3, attempts = attempts + 1 WHERE id = $1;

-- name: GetEmailTemplateOverride :one
SELECT * FROM email_templates WHERE conference_id = $1 AND key = $2;

-- name: CopyEmailTemplates :exec
INSERT INTO email_templates (conference_id, key, subject, body)
SELECT @new_conference_id::uuid, key, subject, body FROM email_templates WHERE conference_id = @source_conference_id::uuid
ON CONFLICT (conference_id, key) DO NOTHING;

-- name: ListEmailTemplateOverrides :many
SELECT * FROM email_templates WHERE conference_id = $1;

-- name: UpsertEmailTemplate :one
INSERT INTO email_templates (conference_id, key, subject, body)
VALUES ($1, $2, $3, $4)
ON CONFLICT (conference_id, key) DO UPDATE SET subject = EXCLUDED.subject, body = EXCLUDED.body, updated_at = now()
RETURNING *;

-- name: DeleteEmailTemplate :exec
DELETE FROM email_templates WHERE conference_id = $1 AND key = $2;

-- name: ListConferenceEmails :many
SELECT id, template_key, to_addresses, subject, status, error, submission_id, created_at, sent_at
FROM outgoing_emails
WHERE conference_id = @conference_id::uuid
  AND (sqlc.narg(template_key)::text IS NULL OR template_key = sqlc.narg(template_key)::text)
  AND (sqlc.narg(status)::text IS NULL OR status = sqlc.narg(status)::text)
  AND (@search::text = '' OR subject ILIKE '%' || @search::text || '%'
       OR array_to_string(to_addresses, ' ') ILIKE '%' || @search::text || '%')
  -- emails about papers the viewing chair is conflicted with are hidden
  AND (submission_id IS NULL OR NOT (submission_id = ANY(@hidden_submission_ids::uuid[])))
ORDER BY created_at DESC, id DESC
LIMIT @lim::int OFFSET @off::int;

-- name: CountConferenceEmails :one
SELECT count(*)::int
FROM outgoing_emails
WHERE conference_id = @conference_id::uuid
  AND (sqlc.narg(template_key)::text IS NULL OR template_key = sqlc.narg(template_key)::text)
  AND (sqlc.narg(status)::text IS NULL OR status = sqlc.narg(status)::text)
  AND (@search::text = '' OR subject ILIKE '%' || @search::text || '%'
       OR array_to_string(to_addresses, ' ') ILIKE '%' || @search::text || '%')
  AND (submission_id IS NULL OR NOT (submission_id = ANY(@hidden_submission_ids::uuid[])));

-- name: GetConferenceEmail :one
SELECT * FROM outgoing_emails WHERE id = $1 AND conference_id = $2;

-- --- announcements (throttled external mailing) ---

-- name: CreateAnnouncementEmail :one
INSERT INTO outgoing_emails (conference_id, template_key, to_addresses, subject, body_text, throttled, unsubscribe_token)
VALUES (@conference_id, 'announcement', @to_addresses, @subject, @body_text, true, @unsubscribe_token)
RETURNING id;

-- name: CountThrottledDispatchedSince :one
SELECT count(*)::int FROM outgoing_emails WHERE throttled AND dispatched_at >= @since::timestamptz;

-- name: ClaimThrottledEmails :many
UPDATE outgoing_emails SET dispatched_at = now()
WHERE id IN (
    SELECT id FROM outgoing_emails
    WHERE throttled AND dispatched_at IS NULL AND status = 'queued'
    ORDER BY created_at, id
    LIMIT @lim::int
    FOR UPDATE SKIP LOCKED
)
RETURNING id;

-- name: AnnouncedAddresses :many
-- Lower-cased addresses that already have an announcement for this conference (queued or sent).
SELECT DISTINCT lower(a)::text AS email
FROM outgoing_emails, unnest(to_addresses) AS a
WHERE conference_id = @conference_id::uuid AND template_key = 'announcement' AND status <> 'failed';

-- name: SuppressedAmong :many
SELECT email::text FROM email_suppressions WHERE email = ANY(@emails::citext[]);

-- name: IsSuppressed :one
SELECT EXISTS (SELECT 1 FROM email_suppressions WHERE email = @email::citext);

-- name: AddSuppression :exec
INSERT INTO email_suppressions (email, reason) VALUES (@email::citext, @reason) ON CONFLICT (email) DO NOTHING;

-- name: EmailByUnsubscribeToken :one
SELECT id, to_addresses FROM outgoing_emails WHERE unsubscribe_token = @token::text;

-- name: CancelQueuedAnnouncements :execrows
-- Drops undelivered announcements to a suppressed address (they never reach the worker).
UPDATE outgoing_emails SET status = 'failed', error = @error::text
WHERE throttled AND dispatched_at IS NULL AND status = 'queued'
  AND lower(to_addresses[1]) = lower(@email::text);

-- name: AnnouncementStats :one
SELECT
  count(*) FILTER (WHERE status = 'queued' AND dispatched_at IS NULL)::int AS waiting,
  count(*) FILTER (WHERE status = 'queued' AND dispatched_at IS NOT NULL)::int AS sending,
  count(*) FILTER (WHERE status = 'sent')::int AS sent,
  count(*) FILTER (WHERE status = 'failed')::int AS failed
FROM outgoing_emails
WHERE conference_id = @conference_id::uuid AND template_key = 'announcement';

-- name: ReleaseThrottledEmail :exec
-- Puts an announcement back in the waiting queue (e.g. the provider rate-limited it).
UPDATE outgoing_emails SET dispatched_at = NULL, error = @error::text WHERE id = @id AND throttled AND status = 'queued';
