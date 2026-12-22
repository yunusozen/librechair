-- name: GetTemplate :one
SELECT * FROM document_templates WHERE conference_id = $1 AND kind = $2;

-- name: ListTemplates :many
SELECT * FROM document_templates WHERE conference_id = $1;

-- name: SaveTemplate :one
INSERT INTO document_templates (conference_id, kind, html, css, landscape, signer_name, signer_title)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (conference_id, kind) DO UPDATE SET html = EXCLUDED.html, css = EXCLUDED.css, landscape = EXCLUDED.landscape,
    signer_name = EXCLUDED.signer_name, signer_title = EXCLUDED.signer_title, updated_at = now()
RETURNING *;

-- name: ResetTemplate :exec
-- Back to the built-in html/css/orientation (empty html = default); images and signer are kept.
UPDATE document_templates SET html = '', css = '', landscape = @landscape, updated_at = now()
WHERE conference_id = @conference_id AND kind = @kind;

-- name: EnsureTemplate :exec
INSERT INTO document_templates (conference_id, kind, html, landscape) VALUES ($1, $2, '', $3)
ON CONFLICT (conference_id, kind) DO NOTHING;

-- name: SetBackgroundKey :exec
UPDATE document_templates SET background_storage_key = $3, updated_at = now() WHERE conference_id = $1 AND kind = $2;

-- name: SetSignatureKey :exec
UPDATE document_templates SET signature_storage_key = $3, updated_at = now() WHERE conference_id = $1 AND kind = $2;

-- name: CopyTemplates :exec
INSERT INTO document_templates (conference_id, kind, html, css, landscape, signer_name, signer_title)
SELECT @new_conference_id::uuid, kind, html, css, landscape, signer_name, signer_title
FROM document_templates WHERE conference_id = @source_conference_id::uuid
ON CONFLICT (conference_id, kind) DO NOTHING;

-- name: CreateDocument :one
INSERT INTO issued_documents (id, conference_id, submission_id, author_id, kind, recipient_name, recipient_email, public_token, storage_key, event_key, user_id, member_role)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
RETURNING *;

-- name: RevokeLetters :many
-- Revokes the current acceptance letter(s) of a submission (re-issue).
UPDATE issued_documents SET revoked_at = now()
WHERE submission_id = $1 AND kind = 'acceptance_letter' AND revoked_at IS NULL
RETURNING id;

-- name: RevokeAuthorCertificates :many
UPDATE issued_documents SET revoked_at = now()
WHERE submission_id = $1 AND author_id = $2 AND kind = 'certificate' AND revoked_at IS NULL
RETURNING id;

-- name: RevokeMemberCertificates :many
-- Re-issue: revokes the member's current committee certificate(s) of the conference.
UPDATE issued_documents SET revoked_at = now()
WHERE conference_id = $1 AND user_id = $2 AND kind = 'committee_certificate' AND revoked_at IS NULL
RETURNING id;

-- name: RevokeSubmissionDocuments :many
-- Revokes every valid letter and certificate of a submission (rejection notified after acceptance).
UPDATE issued_documents SET revoked_at = now()
WHERE submission_id = $1 AND revoked_at IS NULL
RETURNING id;

-- name: RevokeDocument :exec
UPDATE issued_documents SET revoked_at = now() WHERE id = $1 AND revoked_at IS NULL;

-- name: MarkEmailed :exec
UPDATE issued_documents SET emailed_at = now() WHERE id = $1;

-- name: GetDocument :one
SELECT * FROM issued_documents WHERE id = $1;

-- name: GetDocumentByToken :one
SELECT * FROM issued_documents WHERE public_token = $1;

-- name: GetDocumentsByIDs :many
SELECT * FROM issued_documents WHERE id = ANY(@ids::uuid[]);

-- name: CountDownload :exec
UPDATE issued_documents SET download_count = download_count + 1 WHERE id = $1;

-- name: ListConferenceDocuments :many
SELECT * FROM issued_documents
WHERE conference_id = @conference_id AND (sqlc.narg(kind)::text IS NULL OR kind = sqlc.narg(kind)::text)
ORDER BY issued_at DESC, id DESC;

-- name: ListSubmissionDocuments :many
SELECT * FROM issued_documents WHERE submission_id = $1 AND revoked_at IS NULL ORDER BY issued_at DESC;

-- name: EventDocumentExists :one
SELECT EXISTS (SELECT 1 FROM issued_documents WHERE event_key = $1 AND revoked_at IS NULL);

-- name: RevokeStatements :many
-- Re-issue: a conference has one valid statement.
UPDATE issued_documents SET revoked_at = now()
WHERE conference_id = $1 AND kind = 'conference_statement' AND revoked_at IS NULL
RETURNING id;
