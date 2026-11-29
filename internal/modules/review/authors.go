package review

import (
	"context"
	"errors"
	"sort"

	"github.com/google/uuid"

	"github.com/librechair/librechair/internal/modules/review/db"
	"github.com/librechair/librechair/internal/platform/auth"
	"github.com/librechair/librechair/internal/platform/httpx"
	"github.com/librechair/librechair/internal/platform/reviewinfo"
	"github.com/librechair/librechair/internal/platform/subinfo"
)

var _ reviewinfo.Reader = (*Service)(nil)

// decisionVisibility is implemented by the submission service: whether the authors of a submission
// were notified of its decision. subinfo.Submission does not carry it, so it is discovered on the
// submission directory; without it authors never see reviews (fail closed).
type decisionVisibility interface {
	DecisionVisibleToAuthors(ctx context.Context, submissionID uuid.UUID) (bool, error)
}

// authorReviews returns the submitted reviews of sub as authors may see them: labelled like
// everywhere else in this module ("Reviewer N" by assignment order), without confidential comments
// or reviewer identities.
func (s *Service) authorReviews(ctx context.Context, sub subinfo.Submission) ([]reviewinfo.AuthorReview, error) {
	as, err := s.q.ListAssignmentsBySubmissions(ctx, []uuid.UUID{sub.ID})
	if err != nil {
		return nil, err
	}
	out := []reviewinfo.AuthorReview{}
	if len(as) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, 0, len(as))
	for _, a := range as {
		ids = append(ids, a.ID)
	}
	rs, err := s.q.ListReviewsByAssignments(ctx, ids)
	if err != nil {
		return nil, err
	}
	reviews := make(map[uuid.UUID]db.Review, len(rs))
	for _, r := range rs {
		reviews[r.AssignmentID] = r
	}
	labels := reviewerLabels(as)
	for _, a := range as { // assignment order = label order
		r, ok := reviews[a.ID]
		if !ok || a.Status == stDeclined || r.Status != reviewSubmitted {
			continue
		}
		out = append(out, reviewinfo.AuthorReview{
			ReviewerLabel: labels[a.ReviewerID], OverallScore: intPtr(r.OverallScore), Confidence: intPtr(r.Confidence),
			Originality: intPtr(r.Originality), TechnicalQuality: intPtr(r.TechnicalQuality), Clarity: intPtr(r.Clarity),
			Relevance: intPtr(r.Relevance), Summary: r.Summary, Strengths: r.Strengths, Weaknesses: r.Weaknesses,
			CommentsToAuthors: r.CommentsToAuthors,
		})
	}
	return out, nil
}

// ForAuthors implements reviewinfo.Reader (no authorization).
func (s *Service) ForAuthors(ctx context.Context, submissionID uuid.UUID) ([]reviewinfo.AuthorReview, error) {
	sub, err := s.subs.ByID(ctx, submissionID)
	if err != nil {
		return nil, err
	}
	return s.authorReviews(ctx, sub)
}

// PendingReviewerIDs implements reviewinfo.Reader: committee members with at least one non-declined,
// unsubmitted assignment on a non-withdrawn paper of the conference.
func (s *Service) PendingReviewerIDs(ctx context.Context, conferenceID uuid.UUID) ([]uuid.UUID, error) {
	subs, err := s.subs.ByConference(ctx, conferenceID)
	if err != nil {
		return nil, err
	}
	ids := []uuid.UUID{}
	for _, sub := range subs {
		if sub.Status != subWithdrawn {
			ids = append(ids, sub.ID)
		}
	}
	out := []uuid.UUID{}
	if len(ids) == 0 {
		return out, nil
	}
	members, err := s.confs.CommitteeMembers(ctx, conferenceID)
	if err != nil {
		return nil, err
	}
	isMember := make(map[uuid.UUID]bool, len(members))
	for _, m := range members {
		isMember[m.UserID] = true
	}
	as, err := s.q.ListOpenAssignmentsBySubmissions(ctx, ids)
	if err != nil {
		return nil, err
	}
	seen := map[uuid.UUID]bool{}
	for _, a := range as {
		if isMember[a.ReviewerID] && !seen[a.ReviewerID] {
			seen[a.ReviewerID] = true
			out = append(out, a.ReviewerID)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out, nil
}

// ReviewsForAuthors is the HTTP view. Chairs without a conflict of interest always get the reviews;
// authors only after the decision was notified and when the conference lets authors see reviews
// (otherwise an empty list); conflicted chairs get 403; everyone else 404.
func (s *Service) ReviewsForAuthors(ctx context.Context, submissionID uuid.UUID) ([]RevAuthorReview, error) {
	u, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	sub, err := s.subs.ByID(ctx, submissionID)
	if err != nil {
		return nil, err
	}
	conf, err := s.confs.ByID(ctx, sub.ConferenceID)
	if err != nil {
		return nil, err
	}
	isChair := false
	roles, err := s.roles.Resolve(ctx, conf.Slug)
	switch {
	case errors.Is(err, httpx.ErrNotFound): // draft hidden from the caller
	case err != nil:
		return nil, err
	default:
		isChair = roles.IsChair
	}
	isAuthor := hardConflict(sub, u.ID, u.Email)
	show := false
	switch {
	case isChair && !isAuthor:
		conflicts, err := s.storedConflicts(ctx, s.q, sub.ID)
		if err != nil {
			return nil, err
		}
		if _, ok := conflicts[u.ID]; ok {
			return nil, errChairConflict
		}
		show = true
	case isAuthor:
		if sub.Status == subWithdrawn || !conf.AuthorsSeeReviews {
			break
		}
		dv, ok := s.subs.(decisionVisibility)
		if !ok {
			break
		}
		if show, err = dv.DecisionVisibleToAuthors(ctx, sub.ID); err != nil {
			return nil, err
		}
	default:
		return nil, httpx.ErrNotFound
	}
	out := []RevAuthorReview{}
	if !show {
		return out, nil
	}
	rs, err := s.authorReviews(ctx, sub)
	if err != nil {
		return nil, err
	}
	for _, r := range rs {
		out = append(out, RevAuthorReview{ReviewerLabel: r.ReviewerLabel, OverallScore: r.OverallScore, Confidence: r.Confidence,
			Originality: r.Originality, TechnicalQuality: r.TechnicalQuality, Clarity: r.Clarity, Relevance: r.Relevance,
			Summary: r.Summary, Strengths: r.Strengths, Weaknesses: r.Weaknesses, CommentsToAuthors: r.CommentsToAuthors})
	}
	return out, nil
}
