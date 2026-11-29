// Package reviewinfo is the read-only view of reviews other modules need (decision emails, bulk-email
// audiences). Implemented by the review module. No authorization is applied.
package reviewinfo

import (
	"context"

	"github.com/google/uuid"
)

// AuthorReview is a submitted review as authors may see it (no confidential comments, no identity).
type AuthorReview struct {
	ReviewerLabel     string // "Reviewer 1"
	OverallScore      *int
	Confidence        *int
	Originality       *int
	TechnicalQuality  *int
	Clarity           *int
	Relevance         *int
	Summary           string
	Strengths         string
	Weaknesses        string
	CommentsToAuthors string
}

type Reader interface {
	// ForAuthors returns the submitted reviews of a submission in reviewer-label order.
	ForAuthors(ctx context.Context, submissionID uuid.UUID) ([]AuthorReview, error)
	// PendingReviewerIDs returns PC members of the conference with at least one non-declined,
	// unsubmitted assignment on an active paper.
	PendingReviewerIDs(ctx context.Context, conferenceID uuid.UUID) ([]uuid.UUID, error)
}
