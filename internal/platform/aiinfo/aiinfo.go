// Package aiinfo is the read-only view of AI analyses that other modules (review) show to users.
// Implemented by the ai module.
package aiinfo

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Result is the structured output stored for a submission (ai_analyses.result).
type Result struct {
	Summary   string   `json:"summary"`
	KeyPoints []string `json:"keyPoints"`
	Draft     Draft    `json:"draft"`
	Warnings  Warnings `json:"warnings"`
	// Tr is the Turkish version of the texts above (for chairs). Empty for analyses made before it existed.
	Tr Translation `json:"tr"`
}

// Translation mirrors the text fields of Result (no scores).
type Translation struct {
	Summary   string    `json:"summary"`
	KeyPoints []string  `json:"keyPoints"`
	Draft     DraftText `json:"draft"`
	Warnings  Warnings  `json:"warnings"`
}

type DraftText struct {
	Summary              string `json:"summary"`
	Strengths            string `json:"strengths"`
	Weaknesses           string `json:"weaknesses"`
	CommentsToAuthors    string `json:"commentsToAuthors"`
	ConfidentialComments string `json:"confidentialComments"`
}

// Draft mirrors the review form so reviewers can start from it.
type Draft struct {
	Summary              string `json:"summary"`
	Strengths            string `json:"strengths"`
	Weaknesses           string `json:"weaknesses"`
	CommentsToAuthors    string `json:"commentsToAuthors"`
	ConfidentialComments string `json:"confidentialComments"`
	OverallScore         *int   `json:"overallScore"`     // -3..3
	Confidence           *int   `json:"confidence"`       // 1..5
	Originality          *int   `json:"originality"`      // 1..5
	TechnicalQuality     *int   `json:"technicalQuality"` // 1..5
	Clarity              *int   `json:"clarity"`          // 1..5
	Relevance            *int   `json:"relevance"`        // 1..5
}

// Warnings are for chairs only (anonymity problems may otherwise reveal identities).
type Warnings struct {
	Anonymity []string `json:"anonymity"`
	Scope     []string `json:"scope"`
	Format    []string `json:"format"`
}

type Analysis struct {
	SubmissionID uuid.UUID
	Status       string // pending | running | done | failed | skipped
	Model        string
	Result       Result
	Error        string
	CompletedAt  *time.Time
}

type Reader interface {
	// ForSubmission returns nil (no error) when no analysis exists.
	ForSubmission(ctx context.Context, submissionID uuid.UUID) (*Analysis, error)
}
