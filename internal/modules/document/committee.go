package document

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/librechair/librechair/internal/modules/document/db"
	"github.com/librechair/librechair/internal/platform/confinfo"
)

// Roles printed on committee certificates.
const (
	roleChair  = "Program Committee Chair"
	roleMember = "Program Committee Member"
)

// memberRole is the role of a committee member: chairs are Program Committee Chairs, everyone else
// on the committee is a Program Committee Member.
func memberRole(m confinfo.Member) string {
	if m.IsChair {
		return roleChair
	}
	return roleMember
}

type committeeSkip = struct {
	Name   string    `json:"name"`
	Reason string    `json:"reason"`
	UserId uuid.UUID `json:"userId"`
}

// IssueCommitteeCertificates (re)issues certificates for the program committee: every chair and PC
// member when in.UserIds is empty, otherwise the listed members (others are reported as skipped).
func (s *Service) IssueCommitteeCertificates(ctx context.Context, slug string, in DocCommitteeIssueInput) (DocCommitteeIssueResult, error) {
	c, err := s.chair(ctx, slug)
	if err != nil {
		return DocCommitteeIssueResult{}, err
	}
	members, err := s.confs.CommitteeMembers(ctx, c.ID)
	if err != nil {
		return DocCommitteeIssueResult{}, err
	}
	res := DocCommitteeIssueResult{Skipped: []committeeSkip{}}
	targets := members
	if len(in.UserIds) > 0 {
		byID := make(map[uuid.UUID]confinfo.Member, len(members))
		for _, m := range members {
			byID[m.UserID] = m
		}
		targets = nil
		seen := map[uuid.UUID]bool{}
		for _, id := range in.UserIds {
			if seen[id] {
				continue
			}
			seen[id] = true
			m, ok := byID[id]
			if !ok {
				res.Skipped = append(res.Skipped, committeeSkip{UserId: id, Reason: "Not a member of this conference's committee."})
				continue
			}
			targets = append(targets, m)
		}
	}
	if len(targets) > maxPerCall {
		return DocCommitteeIssueResult{}, tooMany()
	}
	t, err := s.loadTemplate(ctx, c.ID, CommitteeCertificate)
	if err != nil {
		return DocCommitteeIssueResult{}, err
	}
	for _, m := range targets {
		name := strings.TrimSpace(m.FullName())
		if name == "" {
			res.Skipped = append(res.Skipped, committeeSkip{UserId: m.UserID, Name: m.Email, Reason: "The member has no name."})
			continue
		}
		emailed, err := s.issueCommitteeCertificate(ctx, c, t, m, in.SendEmail)
		if err != nil {
			if isUnavailable(err) {
				return DocCommitteeIssueResult{}, errPDFUnavailable
			}
			var te templateError
			if !errors.As(err, &te) {
				return DocCommitteeIssueResult{}, err
			}
			res.Skipped = append(res.Skipped, committeeSkip{UserId: m.UserID, Name: name, Reason: "The template could not be rendered: " + te.Error()})
			continue
		}
		res.Issued++
		if emailed {
			res.Emailed++
		}
	}
	return res, nil
}

func (s *Service) issueCommitteeCertificate(ctx context.Context, c confinfo.Conference, t tmpl, m confinfo.Member, sendEmail bool) (bool, error) {
	id, token := uuid.New(), uuid.New()
	name, role := strings.TrimSpace(m.FullName()), memberRole(m)
	qr, err := qrDataURI(s.verifyURL(token))
	if err != nil {
		return false, err
	}
	data := Data{RecipientName: name, Role: role, Conference: conferenceData(c), IssueDate: issueDate(s.now(), c.Timezone),
		VerifyURL: s.verifyURL(token), QRCode: qr}
	doc := db.CreateDocumentParams{ID: id, ConferenceID: c.ID, Kind: string(CommitteeCertificate), RecipientName: name,
		RecipientEmail: strings.TrimSpace(m.Email), PublicToken: token, UserID: uuid.NullUUID{UUID: m.UserID, Valid: true}, MemberRole: role}
	var to []string
	if doc.RecipientEmail != "" {
		to = []string{doc.RecipientEmail}
	}
	emailData := func() map[string]any {
		return map[string]any{"Name": name, "Role": role, "ConferenceName": c.Name, "Acronym": c.Acronym,
			"DocumentURL": s.publicURL(token), "VerifyURL": s.verifyURL(token)}
	}
	return s.store1(ctx, t, data, doc, func(q *db.Queries, tx pgx.Tx) error {
		_, err := q.RevokeMemberCertificates(ctx, db.RevokeMemberCertificatesParams{ConferenceID: c.ID, UserID: doc.UserID})
		return err
	}, sendEmail, "committee_certificate", to, emailData)
}
