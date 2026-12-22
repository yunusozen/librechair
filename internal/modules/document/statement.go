package document

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/librechair/librechair/internal/modules/document/db"
	"github.com/librechair/librechair/internal/platform/confinfo"
	"github.com/librechair/librechair/internal/platform/subinfo"
)

// statementRecipient is the recorded recipient of a conference statement, which names no person.
const statementRecipient = "To whom it may concern"

// statementStats counts the conference's submissions for the statement template. Submissions include
// withdrawn ones; authors of presented papers are counted once (by email, else by name).
func (s *Service) statementStats(ctx context.Context, conferenceID uuid.UUID) (StatsData, error) {
	subs, err := s.subs.ByConference(ctx, conferenceID)
	if err != nil {
		return StatsData{}, err
	}
	st := StatsData{Submissions: len(subs)}
	authors := map[string]bool{}
	for _, sub := range subs {
		if sub.Status != "accepted" {
			continue
		}
		st.Accepted++
		if !sub.Presented {
			continue
		}
		st.Presented++
		for _, a := range sub.Authors {
			key := strings.ToLower(strings.TrimSpace(a.Email))
			if key == "" {
				key = strings.ToLower(a.FullName())
			}
			authors[key] = true
		}
	}
	st.PresentedAuthors = len(authors)
	return st, nil
}

// statementData is the template data of a statement verified by token.
func (s *Service) statementData(ctx context.Context, c confinfo.Conference, token uuid.UUID) (Data, error) {
	stats, err := s.statementStats(ctx, c.ID)
	if err != nil {
		return Data{}, err
	}
	qr, err := qrDataURI(s.verifyURL(token))
	if err != nil {
		return Data{}, err
	}
	return Data{RecipientName: statementRecipient, Conference: conferenceData(c), Stats: stats,
		IssueDate: issueDate(s.now(), c.Timezone), VerifyURL: s.verifyURL(token), QRCode: qr}, nil
}

// IssueStatement publishes the conference statement from the saved template. There is one valid
// statement per conference: issuing again revokes the previous one.
func (s *Service) IssueStatement(ctx context.Context, slug string) (DocIssued, error) {
	c, err := s.chair(ctx, slug)
	if err != nil {
		return DocIssued{}, err
	}
	t, err := s.loadTemplate(ctx, c.ID, ConferenceStatement)
	if err != nil {
		return DocIssued{}, err
	}
	id, token := uuid.New(), uuid.New()
	data, err := s.statementData(ctx, c, token)
	if err != nil {
		return DocIssued{}, err
	}
	doc := db.CreateDocumentParams{ID: id, ConferenceID: c.ID, Kind: string(ConferenceStatement),
		RecipientName: statementRecipient, PublicToken: token}
	_, err = s.store1(ctx, t, data, doc, func(q *db.Queries, _ pgx.Tx) error {
		_, err := q.RevokeStatements(ctx, c.ID)
		return err
	}, false, "", nil, nil)
	if err != nil {
		if isUnavailable(err) {
			return DocIssued{}, errPDFUnavailable
		}
		var te templateError
		if errors.As(err, &te) {
			return DocIssued{}, validation(map[string]string{"html": te.Error()})
		}
		return DocIssued{}, err
	}
	d, err := s.document(ctx, id)
	if err != nil {
		return DocIssued{}, err
	}
	return s.toIssued(d, subinfo.Submission{}), nil
}
