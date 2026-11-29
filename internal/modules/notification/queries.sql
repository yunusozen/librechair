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
