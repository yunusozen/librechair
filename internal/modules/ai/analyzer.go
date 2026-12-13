package ai

import (
	"context"
	"errors"
	"strings"

	"github.com/librechair/librechair/internal/platform/aiinfo"
)

// Analyzer turns one paper into the structured result reviewers and chairs see.
type Analyzer interface {
	Analyze(ctx context.Context, in Input) (Output, error)
}

// Input is everything the model gets about one paper.
type Input struct {
	PDF               []byte
	Title             string
	Abstract          string
	Keywords          []string
	ConferenceName    string
	ConferenceTopics  []string // the call for papers' topics (scope)
	PaperTopics       []string // topics the authors chose
	Track             string
	DoubleBlind       bool
	ChairInstructions string
}

// Output of a successful analysis. Tokens are what the provider billed for the call.
type Output struct {
	Result       aiinfo.Result
	Model        string
	InputTokens  int
	OutputTokens int
}

// permanentError fails an analysis without retrying; Message is shown to chairs.
type permanentError struct{ Message string }

func (e *permanentError) Error() string { return e.Message }

func permanent(msg string) error { return &permanentError{Message: msg} }

// retryableError is retried by the job queue; Message is shown to chairs when attempts run out.
type retryableError struct {
	Message string
	Err     error
}

func (e *retryableError) Error() string {
	if e.Err != nil {
		return e.Message + ": " + e.Err.Error()
	}
	return e.Message
}
func (e *retryableError) Unwrap() error { return e.Err }

// userMessage is the chair-facing text for err (never internal details).
func userMessage(err error) string {
	var p *permanentError
	if errors.As(err, &p) {
		return p.Message
	}
	var r *retryableError
	if errors.As(err, &r) {
		return r.Message
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "The AI analysis timed out."
	}
	return "The AI analysis failed unexpectedly."
}

// normalize trims the model output, drops empty list entries and clamps scores to the review scale.
func normalize(r aiinfo.Result) aiinfo.Result {
	r.Summary = strings.TrimSpace(r.Summary)
	r.KeyPoints = cleanList(r.KeyPoints)
	if len(r.KeyPoints) > 8 {
		r.KeyPoints = r.KeyPoints[:8]
	}
	d := &r.Draft
	for _, s := range []*string{&d.Summary, &d.Strengths, &d.Weaknesses, &d.CommentsToAuthors, &d.ConfidentialComments} {
		*s = strings.TrimSpace(*s)
	}
	d.OverallScore = clamp(d.OverallScore, -3, 3)
	d.Confidence = clamp(d.Confidence, 1, 5)
	d.Originality = clamp(d.Originality, 1, 5)
	d.TechnicalQuality = clamp(d.TechnicalQuality, 1, 5)
	d.Clarity = clamp(d.Clarity, 1, 5)
	d.Relevance = clamp(d.Relevance, 1, 5)
	r.Warnings.Anonymity = cleanList(r.Warnings.Anonymity)
	r.Warnings.Scope = cleanList(r.Warnings.Scope)
	r.Warnings.Format = cleanList(r.Warnings.Format)
	t := &r.Tr
	t.Summary = strings.TrimSpace(t.Summary)
	t.KeyPoints = cleanList(t.KeyPoints)
	for _, s := range []*string{&t.Draft.Summary, &t.Draft.Strengths, &t.Draft.Weaknesses, &t.Draft.CommentsToAuthors, &t.Draft.ConfidentialComments} {
		*s = strings.TrimSpace(*s)
	}
	t.Warnings.Anonymity = cleanList(t.Warnings.Anonymity)
	t.Warnings.Scope = cleanList(t.Warnings.Scope)
	t.Warnings.Format = cleanList(t.Warnings.Format)
	return r
}

func clamp(v *int, lo, hi int) *int {
	if v == nil {
		return nil
	}
	x := min(max(*v, lo), hi)
	return &x
}

func cleanList(in []string) []string {
	out := []string{}
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func warningCount(w aiinfo.Warnings) int { return len(w.Anonymity) + len(w.Scope) + len(w.Format) }
