package conference

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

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
		AIInstructions: c.AiInstructions, ContactEmail: c.ContactEmail,
	}
	for _, t := range tracks {
		info.Tracks = append(info.Tracks, confinfo.Item{ID: t.ID, Name: t.Name})
	}
	for _, t := range topics {
		info.Topics = append(info.Topics, confinfo.Item{ID: t.ID, Name: t.Name})
	}
	return info, nil
}
