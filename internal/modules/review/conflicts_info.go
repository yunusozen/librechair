package review

import (
	"context"

	"github.com/google/uuid"
)

// ConflictedSubmissionIDs implements reviewinfo.Reader: the submissions of the conference (withdrawn
// included) userID is conflicted with, by hard conflict (submitter or listed author, by account or
// email) or by a stored conflict of any source.
func (s *Service) ConflictedSubmissionIDs(ctx context.Context, conferenceID, userID uuid.UUID) ([]uuid.UUID, error) {
	subs, err := s.subs.ByConference(ctx, conferenceID)
	if err != nil {
		return nil, err
	}
	if len(subs) == 0 {
		return []uuid.UUID{}, nil
	}
	email := ""
	users, err := s.people.UsersByIDs(ctx, []uuid.UUID{userID})
	if err != nil {
		return nil, err
	}
	if u, ok := users[userID]; ok {
		email = u.Email
	}
	ids := make([]uuid.UUID, 0, len(subs))
	for _, sub := range subs {
		ids = append(ids, sub.ID)
	}
	stored, err := s.q.ListConflictsBySubmissions(ctx, ids)
	if err != nil {
		return nil, err
	}
	conflicted := map[uuid.UUID]bool{}
	for _, c := range stored {
		if c.UserID == userID {
			conflicted[c.SubmissionID] = true
		}
	}
	out := []uuid.UUID{}
	for _, sub := range subs {
		if conflicted[sub.ID] || hardConflict(sub, userID, email) {
			out = append(out, sub.ID)
		}
	}
	return out, nil
}
