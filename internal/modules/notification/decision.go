package notification

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/librechair/librechair/internal/platform/events"
	"github.com/librechair/librechair/internal/platform/reviewinfo"
)

func subscribeDecision(svc *Service, bus *events.Bus) {
	events.Subscribe(bus, "notification", func(ctx context.Context, e events.DecisionNotified) error {
		return svc.sendDecision(ctx, e)
	})
}

// sendDecision emails the decision to the authors: the chairs' note, the reviews when the conference
// lets authors see them, and (accepted) the camera-ready deadline.
func (s *Service) sendDecision(ctx context.Context, e events.DecisionNotified) error {
	key := "decision_rejected"
	if e.Decision == "accepted" {
		key = "decision_accepted"
	}
	data := map[string]any{
		"ConferenceName": e.ConferenceName, "Acronym": e.Acronym, "Number": e.Number, "Title": e.Title,
		"AuthorNames": e.AuthorNames, "Note": strings.TrimSpace(e.Note), "Reviews": "",
		"Link": s.cfg.SiteURL + "/submissions/" + e.SubmissionID.String(),
	}
	if key == "decision_accepted" {
		data["CameraReadyDeadline"] = ""
	}
	if s.confs != nil {
		conf, err := s.confs.ByID(ctx, e.ConferenceID)
		if err != nil {
			return err
		}
		if key == "decision_accepted" {
			data["CameraReadyDeadline"] = formatDue(conf.CameraReadyDeadline, conf.Timezone)
		}
		if conf.AuthorsSeeReviews && s.reviews != nil {
			reviews, err := s.reviews.ForAuthors(ctx, e.SubmissionID)
			if err != nil {
				return err
			}
			data["Reviews"] = formatReviews(reviews)
		}
	}
	return s.sendTo(ctx, key, uuid.NullUUID{UUID: e.ConferenceID, Valid: true}, uuid.NullUUID{UUID: e.SubmissionID, Valid: true}, e.Recipients, data)
}

const reviewSeparator = "\n\n----------------------------------------\n\n"

// formatReviews renders reviews as plain text for the {{.Reviews}} placeholder ("" when there are none).
func formatReviews(reviews []reviewinfo.AuthorReview) string {
	parts := make([]string, 0, len(reviews))
	for i, r := range reviews {
		label := strings.TrimSpace(r.ReviewerLabel)
		if label == "" {
			label = fmt.Sprintf("Reviewer %d", i+1)
		}
		var b strings.Builder
		b.WriteString(label)
		if r.OverallScore != nil {
			b.WriteString("\nOverall evaluation: " + scoreText(*r.OverallScore))
		}
		for _, sec := range []struct{ title, text string }{
			{"Summary", r.Summary}, {"Strengths", r.Strengths}, {"Weaknesses", r.Weaknesses}, {"Comments to the authors", r.CommentsToAuthors},
		} {
			if t := strings.TrimSpace(sec.text); t != "" {
				b.WriteString("\n\n" + sec.title + ":\n" + t)
			}
		}
		parts = append(parts, b.String())
	}
	return strings.Join(parts, reviewSeparator)
}
