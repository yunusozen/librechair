-- +goose Up
-- Certificates for program committee members. They belong to a conference and a user, not to a paper:
-- submission_id becomes optional, and the member's user and role (as printed on the certificate) are kept.
ALTER TABLE document_templates DROP CONSTRAINT document_templates_kind_check;
ALTER TABLE document_templates ADD CONSTRAINT document_templates_kind_check
    CHECK (kind IN ('acceptance_letter', 'certificate', 'committee_certificate'));

ALTER TABLE issued_documents DROP CONSTRAINT issued_documents_kind_check;
ALTER TABLE issued_documents ADD CONSTRAINT issued_documents_kind_check
    CHECK (kind IN ('acceptance_letter', 'certificate', 'committee_certificate'));

ALTER TABLE issued_documents ALTER COLUMN submission_id DROP NOT NULL;
ALTER TABLE issued_documents ADD COLUMN user_id uuid REFERENCES users(id) ON DELETE SET NULL;
ALTER TABLE issued_documents ADD COLUMN member_role text NOT NULL DEFAULT '';
ALTER TABLE issued_documents ADD CONSTRAINT issued_documents_owner_check
    CHECK ((kind = 'committee_certificate') = (submission_id IS NULL));
CREATE INDEX issued_documents_user_idx ON issued_documents(conference_id, user_id) WHERE user_id IS NOT NULL;

-- +goose Down
DROP INDEX issued_documents_user_idx;
ALTER TABLE issued_documents DROP CONSTRAINT issued_documents_owner_check;
DELETE FROM issued_documents WHERE kind = 'committee_certificate';
DELETE FROM document_templates WHERE kind = 'committee_certificate';
ALTER TABLE issued_documents DROP COLUMN member_role;
ALTER TABLE issued_documents DROP COLUMN user_id;
ALTER TABLE issued_documents ALTER COLUMN submission_id SET NOT NULL;
ALTER TABLE issued_documents DROP CONSTRAINT issued_documents_kind_check;
ALTER TABLE issued_documents ADD CONSTRAINT issued_documents_kind_check CHECK (kind IN ('acceptance_letter', 'certificate'));
ALTER TABLE document_templates DROP CONSTRAINT document_templates_kind_check;
ALTER TABLE document_templates ADD CONSTRAINT document_templates_kind_check CHECK (kind IN ('acceptance_letter', 'certificate'));
