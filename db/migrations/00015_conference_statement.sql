-- +goose Up
-- Conference statement: a general, verifiable letter about the conference with no paper or person.
ALTER TABLE document_templates DROP CONSTRAINT document_templates_kind_check;
ALTER TABLE document_templates ADD CONSTRAINT document_templates_kind_check
    CHECK (kind IN ('acceptance_letter', 'certificate', 'committee_certificate', 'conference_statement'));

ALTER TABLE issued_documents DROP CONSTRAINT issued_documents_kind_check;
ALTER TABLE issued_documents ADD CONSTRAINT issued_documents_kind_check
    CHECK (kind IN ('acceptance_letter', 'certificate', 'committee_certificate', 'conference_statement'));
ALTER TABLE issued_documents DROP CONSTRAINT issued_documents_owner_check;
ALTER TABLE issued_documents ADD CONSTRAINT issued_documents_owner_check
    CHECK ((kind IN ('committee_certificate', 'conference_statement')) = (submission_id IS NULL));

-- +goose Down
DELETE FROM issued_documents WHERE kind = 'conference_statement';
DELETE FROM document_templates WHERE kind = 'conference_statement';
ALTER TABLE issued_documents DROP CONSTRAINT issued_documents_owner_check;
ALTER TABLE issued_documents ADD CONSTRAINT issued_documents_owner_check
    CHECK ((kind = 'committee_certificate') = (submission_id IS NULL));
ALTER TABLE issued_documents DROP CONSTRAINT issued_documents_kind_check;
ALTER TABLE issued_documents ADD CONSTRAINT issued_documents_kind_check
    CHECK (kind IN ('acceptance_letter', 'certificate', 'committee_certificate'));
ALTER TABLE document_templates DROP CONSTRAINT document_templates_kind_check;
ALTER TABLE document_templates ADD CONSTRAINT document_templates_kind_check
    CHECK (kind IN ('acceptance_letter', 'certificate', 'committee_certificate'));
