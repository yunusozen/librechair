package conference

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/librechair/librechair/internal/modules/conference/db"
	"github.com/librechair/librechair/internal/platform/confinfo"
	"github.com/librechair/librechair/internal/platform/httpx"
)

var _ confinfo.Directory = (*Service)(nil)

func (s *Service) BySlug(ctx context.Context, slug string) (confinfo.Conference, error) {
	row, err := s.q.GetConferenceBySlug(ctx, slug)
	if err != nil {
		return confinfo.Conference{}, notFound(err)
	}
	return s.toInfo(ctx, row.Conference)
}

func (s *Service) ByID(ctx context.Context, id uuid.UUID) (confinfo.Conference, error) {
	row, err := s.q.GetConferenceByID(ctx, id)
	if err != nil {
		return confinfo.Conference{}, notFound(err)
	}
	return s.toInfo(ctx, row.Conference)
}

func (s *Service) ChairEmails(ctx context.Context, id uuid.UUID) ([]string, error) {
	return s.chairEmails(ctx, s.q, id)
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.ErrNotFound
	}
	return err
}

func (s *Service) toInfo(ctx context.Context, c db.Conference) (confinfo.Conference, error) {
	tracks, err := s.q.ListTracks(ctx, c.ID)
	if err != nil {
		return confinfo.Conference{}, err
	}
	topics, err := s.q.ListTopics(ctx, c.ID)
	if err != nil {
		return confinfo.Conference{}, err
	}
	info := confinfo.Conference{
		ID: c.ID, Slug: c.Slug, Name: c.Name, Acronym: c.Acronym, Status: c.Status, Timezone: c.Timezone,
		SubmissionDeadline: c.SubmissionDeadline, ReviewDeadline: c.ReviewDeadline, CameraReadyDeadline: c.CameraReadyDeadline,
		BlindReview: c.BlindReview, ReviewersPerPaper: int(c.ReviewersPerPaper), MaxUploadMB: int(c.MaxUploadMb),
		AllowSupplementary: c.AllowSupplementary, AuthorsSeeReviews: c.AuthorsSeeReviews, PCSeeOtherReviews: c.PcSeeOtherReviews,
		BiddingOpen: c.BiddingOpen, ReminderDaysBefore: int(c.ReminderDaysBefore), AIEnabled: c.AiEnabled,
		AIInstructions: c.AiInstructions, ContactEmail: c.ContactEmail, Location: c.Location,
		StartDate: infoDate(c.StartDate), EndDate: infoDate(c.EndDate), CertificateRecipients: c.CertificateRecipients,
	}
	for _, t := range tracks {
		info.Tracks = append(info.Tracks, confinfo.Item{ID: t.ID, Name: t.Name})
	}
	for _, t := range topics {
		info.Topics = append(info.Topics, confinfo.Item{ID: t.ID, Name: t.Name})
	}
	return info, nil
}

func infoDate(d pgtype.Date) *time.Time {
	if !d.Valid {
		return nil
	}
	t := d.Time
	return &t
}

func (s *Service) CommitteeMembers(ctx context.Context, id uuid.UUID) ([]confinfo.Member, error) {
	rows, err := s.q.ListMembers(ctx, id)
	if err != nil {
		return nil, err
	}
	topics, err := s.q.ListMemberTopics(ctx, id)
	if err != nil {
		return nil, err
	}
	byUser := map[uuid.UUID]*confinfo.Member{}
	var order []uuid.UUID
	for _, r := range rows {
		m := byUser[r.UserID]
		if m == nil {
			m = &confinfo.Member{UserID: r.UserID, TopicIDs: []uuid.UUID{}}
			byUser[r.UserID] = m
			order = append(order, r.UserID)
		}
		switch r.Role {
		case "chair":
			m.IsChair = true
		case "pc":
			m.IsPC = true
		}
		if r.MaxReviews.Valid {
			v := int(r.MaxReviews.Int16)
			m.MaxReviews = &v
		}
	}
	for _, t := range topics {
		if m := byUser[t.UserID]; m != nil {
			m.TopicIDs = append(m.TopicIDs, t.TopicID)
		}
	}
	people, err := s.people.UsersByIDs(ctx, order)
	if err != nil {
		return nil, err
	}
	out := make([]confinfo.Member, 0, len(order))
	for _, uid := range order {
		m := byUser[uid]
		if p, ok := people[uid]; ok {
			m.FirstName, m.LastName, m.Title, m.Email, m.Affiliation = p.FirstName, p.LastName, p.Title, p.Email, p.Affiliation
		}
		out = append(out, *m)
	}
	return out, nil
}
