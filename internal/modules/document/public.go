package document

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/librechair/librechair/internal/modules/document/db"
	"github.com/librechair/librechair/internal/platform/auth"
	"github.com/librechair/librechair/internal/platform/httpx"
	"github.com/librechair/librechair/internal/platform/subinfo"
)

func (s *Service) toIssued(d db.IssuedDocument, sub subinfo.Submission) DocIssued {
	var subID, userID *uuid.UUID
	if d.SubmissionID.Valid {
		subID = &d.SubmissionID.UUID
	}
	if d.UserID.Valid {
		userID = &d.UserID.UUID
	}
	return DocIssued{
		Id: d.ID, Kind: DocKind(d.Kind), SubmissionId: subID, UserId: userID, Role: optional(d.MemberRole), Number: sub.Number, Title: sub.Title,
		RecipientName: d.RecipientName, RecipientEmail: d.RecipientEmail, IssuedAt: d.IssuedAt, EmailedAt: d.EmailedAt,
		DownloadCount: int(d.DownloadCount), Revoked: d.RevokedAt != nil,
		PublicUrl: s.publicURL(d.PublicToken), VerifyUrl: s.verifyURL(d.PublicToken),
	}
}

// ListIssued lists a conference's documents for chairs, newest first.
func (s *Service) ListIssued(ctx context.Context, slug string, kind *DocKind) ([]DocIssued, error) {
	c, err := s.chair(ctx, slug)
	if err != nil {
		return nil, err
	}
	var k pgtype.Text
	if kind != nil {
		if !kind.Valid() {
			return nil, httpx.BadRequest("Unknown document kind.")
		}
		k = pgtype.Text{String: string(*kind), Valid: true}
	}
	docs, err := s.q.ListConferenceDocuments(ctx, db.ListConferenceDocumentsParams{ConferenceID: c.ID, Kind: k})
	if err != nil {
		return nil, err
	}
	subs, err := s.subs.ByConference(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	byID := make(map[uuid.UUID]subinfo.Submission, len(subs))
	for _, sub := range subs {
		byID[sub.ID] = sub
	}
	out := make([]DocIssued, 0, len(docs))
	for _, d := range docs {
		out = append(out, s.toIssued(d, byID[d.SubmissionID.UUID]))
	}
	return out, nil
}

// ListForSubmission returns the non-revoked documents of a submission to its authors and the chairs;
// anyone else gets 404.
func (s *Service) ListForSubmission(ctx context.Context, submissionID uuid.UUID) ([]DocIssued, error) {
	u, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	sub, err := s.subs.ByID(ctx, submissionID)
	if err != nil {
		return nil, err
	}
	if isAuthor(u, sub) {
		// Authors only see documents while their paper is notified as accepted (defence in depth:
		// letters are only issued after notification and revoked when a rejection is notified).
		// An author who is also a chair of the conference keeps the chairs' view.
		if !notifiedAccepted(sub) {
			if _, err := s.chairOf(ctx, sub.ConferenceID); err != nil {
				var he *httpx.Error
				if errors.As(err, &he) {
					return []DocIssued{}, nil
				}
				return nil, err
			}
		}
	} else {
		if _, err := s.chairOf(ctx, sub.ConferenceID); err != nil {
			var he *httpx.Error
			if errors.As(err, &he) {
				return nil, httpx.ErrNotFound
			}
			return nil, err
		}
	}
	docs, err := s.q.ListSubmissionDocuments(ctx, nullID(sub.ID))
	if err != nil {
		return nil, err
	}
	out := make([]DocIssued, 0, len(docs))
	for _, d := range docs {
		out = append(out, s.toIssued(d, sub))
	}
	return out, nil
}

func isAuthor(u *auth.User, sub subinfo.Submission) bool {
	if sub.SubmitterID == u.ID {
		return true
	}
	for _, a := range sub.Authors {
		if (a.UserID.Valid && a.UserID.UUID == u.ID) || (u.EmailVerified && a.Email != "" && strings.EqualFold(a.Email, u.Email)) {
			return true
		}
	}
	return false
}

func (s *Service) byToken(ctx context.Context, token string) (db.IssuedDocument, error) {
	t, err := uuid.Parse(token)
	if err != nil {
		return db.IssuedDocument{}, httpx.ErrNotFound
	}
	d, err := s.q.GetDocumentByToken(ctx, t)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.IssuedDocument{}, httpx.ErrNotFound
	}
	return d, err
}

// Verify returns the public verification data of a document.
func (s *Service) Verify(ctx context.Context, token string) (DocVerification, error) {
	d, err := s.byToken(ctx, token)
	if err != nil {
		return DocVerification{}, err
	}
	c, err := s.confs.ByID(ctx, d.ConferenceID)
	if err != nil {
		return DocVerification{}, err
	}
	var sub subinfo.Submission
	if d.SubmissionID.Valid {
		if sub, err = s.subs.ByID(ctx, d.SubmissionID.UUID); err != nil {
			return DocVerification{}, err
		}
	}
	cd := conferenceData(c)
	v := DocVerification{
		Valid: d.RevokedAt == nil, Revoked: d.RevokedAt != nil, Kind: DocKind(d.Kind), RecipientName: d.RecipientName,
		ConferenceName: c.Name, ConferenceAcronym: c.Acronym, ConferenceDates: optional(cd.Dates), ConferenceLocation: optional(cd.Location),
		PaperTitle: sub.Title, PaperNumber: sub.Number, Role: optional(d.MemberRole), IssuedAt: d.IssuedAt,
	}
	if v.Valid {
		u := s.publicURL(d.PublicToken)
		v.PdfUrl = &u
	}
	return v, nil
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

var errRevoked = httpx.NewError(http.StatusGone, "revoked", "This document has been revoked by the conference chairs.")

// Download opens the PDF of a non-revoked document and counts the download. Close the reader.
func (s *Service) Download(ctx context.Context, token string) (io.ReadCloser, string, error) {
	d, err := s.byToken(ctx, token)
	if err != nil {
		return nil, "", err
	}
	if d.RevokedAt != nil {
		return nil, "", errRevoked
	}
	name, err := s.filename(ctx, d)
	if err != nil {
		return nil, "", err
	}
	rc, err := s.store.Open(ctx, d.StorageKey)
	if err != nil {
		return nil, "", err
	}
	if err := s.q.CountDownload(ctx, d.ID); err != nil {
		rc.Close()
		return nil, "", err
	}
	return rc, name, nil
}
