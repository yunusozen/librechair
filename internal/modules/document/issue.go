package document

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/librechair/librechair/internal/modules/document/db"
	"github.com/librechair/librechair/internal/platform/confinfo"
	pdb "github.com/librechair/librechair/internal/platform/db"
	"github.com/librechair/librechair/internal/platform/events"
	"github.com/librechair/librechair/internal/platform/httpx"
	"github.com/librechair/librechair/internal/platform/mailer"
	"github.com/librechair/librechair/internal/platform/subinfo"
)

type skippedItem = struct {
	Number       int       `json:"number"`
	Reason       string    `json:"reason"`
	SubmissionId uuid.UUID `json:"submissionId"`
}

func newResult() DocIssueResult { return DocIssueResult{Skipped: []skippedItem{}} }

func (r *DocIssueResult) skip(sub subinfo.Submission, reason string) {
	r.Skipped = append(r.Skipped, skippedItem{SubmissionId: sub.ID, Number: sub.Number, Reason: reason})
}

// selectSubs picks the submissions to issue for: every eligible one when ids is empty, otherwise
// the listed ones (ineligible or unknown ids are reported as skipped).
func selectSubs(all []subinfo.Submission, ids []uuid.UUID, eligible func(subinfo.Submission) string, res *DocIssueResult) []subinfo.Submission {
	var out []subinfo.Submission
	if len(ids) == 0 {
		for _, sub := range all {
			if eligible(sub) == "" {
				out = append(out, sub)
			}
		}
		return out
	}
	byID := make(map[uuid.UUID]subinfo.Submission, len(all))
	for _, sub := range all {
		byID[sub.ID] = sub
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		sub, ok := byID[id]
		if !ok {
			res.Skipped = append(res.Skipped, skippedItem{SubmissionId: id, Reason: "Not a submission of this conference."})
			continue
		}
		if reason := eligible(sub); reason != "" {
			res.skip(sub, reason)
			continue
		}
		out = append(out, sub)
	}
	return out
}

func tooMany() error {
	return httpx.NewError(http.StatusUnprocessableEntity, "too_many_documents",
		fmt.Sprintf("At most %d documents can be issued at once. Select fewer papers and repeat.", maxPerCall))
}

func authorNames(sub subinfo.Submission) string {
	names := make([]string, 0, len(sub.Authors))
	for _, a := range sub.Authors {
		names = append(names, strings.TrimSpace(a.FullName()))
	}
	return strings.Join(names, ", ")
}

func (s *Service) publicURL(token uuid.UUID) string {
	return s.cfg.SiteURL + "/api/public/documents/" + token.String() + "/pdf"
}

func (s *Service) verifyURL(token uuid.UUID) string {
	return s.cfg.SiteURL + "/verify/" + token.String()
}

// --- acceptance letters ---

func (s *Service) IssueLetters(ctx context.Context, slug string, in DocIssueInput) (DocIssueResult, error) {
	c, err := s.chair(ctx, slug)
	if err != nil {
		return DocIssueResult{}, err
	}
	all, err := s.subs.ByConference(ctx, c.ID)
	if err != nil {
		return DocIssueResult{}, err
	}
	res := newResult()
	targets := selectSubs(all, in.SubmissionIds, letterIneligible, &res)
	if len(targets) > maxPerCall {
		return DocIssueResult{}, tooMany()
	}
	t, err := s.loadTemplate(ctx, c.ID, AcceptanceLetter)
	if err != nil {
		return DocIssueResult{}, err
	}
	for _, sub := range targets {
		emailed, err := s.issueLetter(ctx, c, t, sub, in.SendEmail, "")
		if err != nil {
			if isUnavailable(err) {
				return DocIssueResult{}, errPDFUnavailable
			}
			var te templateError
			if !errors.As(err, &te) {
				return DocIssueResult{}, err
			}
			res.skip(sub, "The template could not be rendered: "+te.Error())
			continue
		}
		res.Issued++
		if emailed {
			res.Emailed++
		}
	}
	return res, nil
}

// notifiedAccepted: the authors have been told the paper is accepted, and that is still the decision.
// Documents are derived for the authors, so they follow the notified decision, never the recorded one
// (which chairs may change freely before notifying).
func notifiedAccepted(sub subinfo.Submission) bool {
	return sub.Status != "withdrawn" && sub.NotifiedStatus == "accepted"
}

// letterIneligible returns why no acceptance letter can be issued for sub ("" when one can).
func letterIneligible(sub subinfo.Submission) string {
	switch {
	case sub.Status == "withdrawn":
		return "The paper was withdrawn."
	case sub.NotifiedStatus == "accepted":
		return ""
	case sub.Status == "accepted":
		return "Acceptance not yet notified to the authors."
	}
	return "The paper is not accepted."
}

// letterRecipients: submitter and corresponding authors (de-duplicated).
func (s *Service) letterRecipients(ctx context.Context, sub subinfo.Submission) ([]string, error) {
	users, err := s.people.UsersByIDs(ctx, []uuid.UUID{sub.SubmitterID})
	if err != nil {
		return nil, err
	}
	var out []string
	seen := map[string]bool{}
	add := func(e string) {
		e = strings.TrimSpace(e)
		if e != "" && !seen[strings.ToLower(e)] {
			seen[strings.ToLower(e)] = true
			out = append(out, e)
		}
	}
	if u, ok := users[sub.SubmitterID]; ok {
		add(u.Email)
	}
	for _, a := range sub.Authors {
		if a.IsCorresponding {
			add(a.Email)
		}
	}
	return out, nil
}

// issueLetter renders and stores a letter, revokes the previous one and optionally emails it.
// eventKey (automatic issuing) makes a redelivered event a no-op.
func (s *Service) issueLetter(ctx context.Context, c confinfo.Conference, t tmpl, sub subinfo.Submission, sendEmail bool, eventKey string) (bool, error) {
	id, token := uuid.New(), uuid.New()
	authors := authorNames(sub)
	qr, err := qrDataURI(s.verifyURL(token))
	if err != nil {
		return false, err
	}
	data := Data{RecipientName: authors, Authors: authors, Paper: PaperData{Title: sub.Title, Number: sub.Number},
		Conference: conferenceData(c), IssueDate: issueDate(s.now(), c.Timezone), VerifyURL: s.verifyURL(token), QRCode: qr}
	recipients, err := s.letterRecipients(ctx, sub)
	if err != nil {
		return false, err
	}
	doc := db.CreateDocumentParams{ID: id, ConferenceID: c.ID, SubmissionID: nullID(sub.ID), Kind: string(AcceptanceLetter),
		RecipientName: authors, RecipientEmail: strings.Join(recipients, ", "), PublicToken: token, EventKey: eventKey}
	emailData := func() map[string]any {
		return map[string]any{"ConferenceName": c.Name, "Acronym": c.Acronym, "Number": sub.Number, "Title": sub.Title,
			"AuthorNames": authors, "DocumentURL": s.publicURL(token), "VerifyURL": s.verifyURL(token),
			"Link": s.cfg.SiteURL + "/submissions/" + sub.ID.String()}
	}
	return s.store1(ctx, t, data, doc, func(q *db.Queries, tx pgx.Tx) error {
		_, err := q.RevokeLetters(ctx, nullID(sub.ID))
		return err
	}, sendEmail, "acceptance_letter", recipients, emailData)
}

// store1 renders the PDF, stores it and records the document (after prepare, e.g. revoking the
// previous one) in one transaction together with its email.
func (s *Service) store1(ctx context.Context, t tmpl, data Data, doc db.CreateDocumentParams, prepare func(*db.Queries, pgx.Tx) error,
	sendEmail bool, emailKey string, to []string, emailData func() map[string]any) (emailed bool, err error) {
	out, err := s.renderPDF(ctx, t, data)
	if err != nil {
		return false, err
	}
	doc.StorageKey = "documents/" + doc.ConferenceID.String() + "/" + doc.ID.String() + ".pdf"
	if _, err := s.store.Put(ctx, doc.StorageKey, bytes.NewReader(out)); err != nil {
		return false, err
	}
	err = pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if doc.EventKey != "" {
			done, err := q.EventDocumentExists(ctx, doc.EventKey)
			if err != nil {
				return err
			}
			if done {
				return errAlreadyIssued
			}
		}
		if err := prepare(q, tx); err != nil {
			return err
		}
		if _, err := q.CreateDocument(ctx, doc); err != nil {
			return err
		}
		if !sendEmail || len(to) == 0 {
			return nil
		}
		sent, err := s.queueEmail(ctx, tx, q, doc.ID, doc.ConferenceID, doc.SubmissionID, emailKey, to, emailData())
		emailed = sent
		return err
	})
	if err != nil {
		_ = s.store.Delete(ctx, doc.StorageKey)
		if errors.Is(err, errAlreadyIssued) {
			return false, nil
		}
		return false, err
	}
	return emailed, nil
}

var errAlreadyIssued = errors.New("document: already issued for this event")

func (s *Service) queueEmail(ctx context.Context, tx pgx.Tx, q *db.Queries, docID, confID uuid.UUID, subID uuid.NullUUID, key string, to []string, data map[string]any) (bool, error) {
	e, ok, err := s.notifier.ComposeEmail(ctx, key, uuid.NullUUID{UUID: confID, Valid: true}, subID,
		to, data, []uuid.UUID{docID})
	if err != nil || !ok {
		return false, err
	}
	if _, err := s.notifier.Enqueue(ctx, tx, e); err != nil {
		return false, err
	}
	return true, q.MarkEmailed(ctx, docID)
}

// --- certificates ---

func (s *Service) IssueCertificates(ctx context.Context, slug string, in DocIssueInput) (DocIssueResult, error) {
	c, err := s.chair(ctx, slug)
	if err != nil {
		return DocIssueResult{}, err
	}
	all, err := s.subs.ByConference(ctx, c.ID)
	if err != nil {
		return DocIssueResult{}, err
	}
	res := newResult()
	targets := selectSubs(all, in.SubmissionIds, func(sub subinfo.Submission) string {
		if reason := letterIneligible(sub); reason != "" {
			return reason
		}
		if !sub.Presented {
			return "The paper is not marked as presented."
		}
		return ""
	}, &res)

	type item struct {
		sub    subinfo.Submission
		author subinfo.Author
	}
	var items []item
	for _, sub := range targets {
		recips, note := certificateRecipients(c.CertificateRecipients, sub)
		if note != "" {
			res.skip(sub, note)
		}
		for _, a := range recips {
			items = append(items, item{sub, a})
		}
	}
	if len(items) > maxPerCall {
		return DocIssueResult{}, tooMany()
	}
	t, err := s.loadTemplate(ctx, c.ID, Certificate)
	if err != nil {
		return DocIssueResult{}, err
	}
	failed := map[uuid.UUID]bool{}
	for _, it := range items {
		emailed, err := s.issueCertificate(ctx, c, t, it.sub, it.author, in.SendEmail)
		if err != nil {
			if isUnavailable(err) {
				return DocIssueResult{}, errPDFUnavailable
			}
			var te templateError
			if !errors.As(err, &te) {
				return DocIssueResult{}, err
			}
			if !failed[it.sub.ID] {
				failed[it.sub.ID] = true
				res.skip(it.sub, "The template could not be rendered: "+te.Error())
			}
			continue
		}
		res.Issued++
		if emailed {
			res.Emailed++
		}
	}
	return res, nil
}

// certificateRecipients applies the conference setting: all authors, or the presenting authors
// (falling back to the corresponding authors when no presenter is marked; note says so).
func certificateRecipients(setting string, sub subinfo.Submission) (recipients []subinfo.Author, note string) {
	if setting == "all" {
		return sub.Authors, ""
	}
	for _, a := range sub.Authors {
		if a.IsPresenter {
			recipients = append(recipients, a)
		}
	}
	if len(recipients) > 0 {
		return recipients, ""
	}
	for _, a := range sub.Authors {
		if a.IsCorresponding {
			recipients = append(recipients, a)
		}
	}
	if len(recipients) == 0 {
		return nil, "No presenting or corresponding author is marked; no certificate was issued."
	}
	return recipients, "No presenting author is marked; certificates were issued to the corresponding authors instead."
}

func (s *Service) issueCertificate(ctx context.Context, c confinfo.Conference, t tmpl, sub subinfo.Submission, a subinfo.Author, sendEmail bool) (bool, error) {
	id, token := uuid.New(), uuid.New()
	name := strings.TrimSpace(a.FullName())
	qr, err := qrDataURI(s.verifyURL(token))
	if err != nil {
		return false, err
	}
	data := Data{RecipientName: name, Authors: authorNames(sub), IsPresenter: a.IsPresenter, Paper: PaperData{Title: sub.Title, Number: sub.Number},
		Conference: conferenceData(c), IssueDate: issueDate(s.now(), c.Timezone), VerifyURL: s.verifyURL(token), QRCode: qr}
	doc := db.CreateDocumentParams{ID: id, ConferenceID: c.ID, SubmissionID: nullID(sub.ID), AuthorID: uuid.NullUUID{UUID: a.ID, Valid: true},
		Kind: string(Certificate), RecipientName: name, RecipientEmail: strings.TrimSpace(a.Email), PublicToken: token}
	var to []string
	if doc.RecipientEmail != "" {
		to = []string{doc.RecipientEmail}
	}
	emailData := func() map[string]any {
		return map[string]any{"Name": name, "ConferenceName": c.Name, "Acronym": c.Acronym, "Number": sub.Number, "Title": sub.Title,
			"DocumentURL": s.publicURL(token), "VerifyURL": s.verifyURL(token)}
	}
	return s.store1(ctx, t, data, doc, func(q *db.Queries, tx pgx.Tx) error {
		_, err := q.RevokeAuthorCertificates(ctx, db.RevokeAuthorCertificatesParams{SubmissionID: nullID(sub.ID), AuthorID: doc.AuthorID})
		return err
	}, sendEmail, "certificate", to, emailData)
}

// --- revoke / resend ---

func (s *Service) Revoke(ctx context.Context, id uuid.UUID) error {
	d, err := s.document(ctx, id)
	if err != nil {
		return err
	}
	if _, err := s.chairOf(ctx, d.ConferenceID); err != nil {
		return err
	}
	return s.q.RevokeDocument(ctx, id)
}

func (s *Service) Resend(ctx context.Context, id uuid.UUID) error {
	d, err := s.document(ctx, id)
	if err != nil {
		return err
	}
	c, err := s.chairOf(ctx, d.ConferenceID)
	if err != nil {
		return err
	}
	if d.RevokedAt != nil {
		return httpx.NewError(http.StatusConflict, "revoked", "This document has been revoked and cannot be sent.")
	}
	var key string
	var to []string
	data := map[string]any{"ConferenceName": c.Name, "Acronym": c.Acronym,
		"DocumentURL": s.publicURL(d.PublicToken), "VerifyURL": s.verifyURL(d.PublicToken)}
	var sub subinfo.Submission
	if d.SubmissionID.Valid {
		if sub, err = s.subs.ByID(ctx, d.SubmissionID.UUID); err != nil {
			return err
		}
		data["Number"], data["Title"] = sub.Number, sub.Title
	}
	switch DocKind(d.Kind) {
	case ConferenceStatement:
		return httpx.NewError(http.StatusUnprocessableEntity, "no_recipient", "A conference statement has no recipient; share its link instead.")
	case CommitteeCertificate:
		key = "committee_certificate"
		if d.RecipientEmail != "" {
			to = []string{d.RecipientEmail}
		}
		data["Name"], data["Role"] = d.RecipientName, d.MemberRole
	case AcceptanceLetter:
		key = "acceptance_letter"
		if to, err = s.letterRecipients(ctx, sub); err != nil {
			return err
		}
		data["AuthorNames"] = authorNames(sub)
		data["Link"] = s.cfg.SiteURL + "/submissions/" + sub.ID.String()
	default:
		key = "certificate"
		if d.RecipientEmail != "" {
			to = []string{d.RecipientEmail}
		}
		data["Name"] = d.RecipientName
	}
	if len(to) == 0 {
		return httpx.NewError(http.StatusUnprocessableEntity, "no_recipient", "The document has no recipient email address.")
	}
	return pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := s.queueEmail(ctx, tx, s.q.WithTx(tx), d.ID, d.ConferenceID, d.SubmissionID, key, to, data)
		return err
	})
}

func (s *Service) document(ctx context.Context, id uuid.UUID) (db.IssuedDocument, error) {
	d, err := s.q.GetDocument(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.IssuedDocument{}, httpx.ErrNotFound
	}
	return d, err
}

// --- automatic letters ---

func subscribe(s *Service, bus *events.Bus) {
	events.Subscribe(bus, "document", func(ctx context.Context, e events.DecisionNotified) error {
		return s.onDecision(ctx, e)
	})
	events.Subscribe(bus, "document", func(ctx context.Context, e events.ConferenceCloned) error {
		if !e.CopyTemplates {
			return nil
		}
		return s.CopyTemplates(ctx, e.SourceID, e.NewID)
	})
}

// eventKey identifies one DecisionNotified delivery (the same payload on retry).
func eventKey(e events.DecisionNotified) string {
	b, _ := json.Marshal(e)
	h := sha256.Sum256(b)
	return "decision:" + hex.EncodeToString(h[:])
}

// onDecision issues (or re-issues) and emails the acceptance letter of a newly accepted paper.
// A redelivered event finds its letter by event key and does nothing. A notified rejection revokes
// the paper's letters and certificates (a decision changed after an earlier acceptance).
func (s *Service) onDecision(ctx context.Context, e events.DecisionNotified) error {
	if e.Decision == "rejected" {
		revoked, err := s.q.RevokeSubmissionDocuments(ctx, nullID(e.SubmissionID)) // idempotent
		if err == nil && len(revoked) > 0 {
			slog.InfoContext(ctx, "document: rejection notified, documents revoked", "submission", e.SubmissionID, "count", len(revoked))
		}
		return err
	}
	if e.Decision != "accepted" {
		return nil
	}
	key := eventKey(e)
	if done, err := s.q.EventDocumentExists(ctx, key); err != nil || done {
		return err
	}
	sub, err := s.subs.ByID(ctx, e.SubmissionID)
	if errors.Is(err, httpx.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if sub.Status != "accepted" || !notifiedAccepted(sub) {
		return nil // decision changed since; the chairs will notify again
	}
	c, err := s.confs.ByID(ctx, e.ConferenceID)
	if err != nil {
		return err
	}
	t, err := s.loadTemplate(ctx, c.ID, AcceptanceLetter)
	if err != nil {
		return err
	}
	_, err = s.issueLetter(ctx, c, t, sub, true, key)
	var te templateError
	if isUnavailable(err) || errors.As(err, &te) {
		// Retrying cannot help (renderer missing, or the template fails or exceeds its output/time
		// limits); the chairs can fix the template and issue the letter from the documents page.
		slog.WarnContext(ctx, "document: automatic acceptance letter not issued", "submission", sub.ID, "err", err)
		return nil
	}
	return err
}

// --- email attachments ---

// Attachments implements notification.AttachmentSource: the PDFs of the given documents,
// leaving out revoked (and missing) ones.
func (s *Service) Attachments(ctx context.Context, ids []uuid.UUID) ([]mailer.Attachment, error) {
	docs, err := s.q.GetDocumentsByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	var out []mailer.Attachment
	for _, d := range docs {
		if d.RevokedAt != nil {
			continue
		}
		name, err := s.filename(ctx, d)
		if err != nil {
			return nil, err
		}
		b, err := s.readAll(ctx, d.StorageKey)
		if err != nil {
			return nil, err
		}
		out = append(out, mailer.Attachment{Filename: name, ContentType: "application/pdf", Data: b})
	}
	return out, nil
}

// filename: <acronym>-<kind>-<number>.pdf, e.g. ICAI-2027-acceptance-letter-42.pdf.
func (s *Service) filename(ctx context.Context, d db.IssuedDocument) (string, error) {
	c, err := s.confs.ByID(ctx, d.ConferenceID)
	if err != nil {
		return "", err
	}
	if DocKind(d.Kind) == ConferenceStatement {
		return fileSafe(c.Acronym) + "-conference-statement.pdf", nil
	}
	if !d.SubmissionID.Valid {
		return fileSafe(c.Acronym) + "-" + strings.ReplaceAll(d.Kind, "_", "-") + "-" + fileSafe(d.RecipientName) + ".pdf", nil
	}
	sub, err := s.subs.ByID(ctx, d.SubmissionID.UUID)
	if err != nil {
		return "", err
	}
	return fileSafe(c.Acronym) + "-" + strings.ReplaceAll(d.Kind, "_", "-") + "-" + fmt.Sprint(sub.Number) + ".pdf", nil
}

func fileSafe(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range s {
		ok := r < 128 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9')
		if ok {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "document"
	}
	return out
}

// nullID wraps a (non-nil) id for the nullable submission_id columns.
func nullID(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: true} }
