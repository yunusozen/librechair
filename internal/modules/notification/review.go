package notification

import (
	"context"
	"net/url"
	"time"

	"github.com/google/uuid"

	"github.com/librechair/librechair/internal/platform/events"
)

// formatDue renders t in the conference time zone, e.g. "Friday, 12 March 2027, 23:59 (Europe/Istanbul)".
// An empty string means no due date.
func formatDue(t *time.Time, tz string) string {
	if t == nil {
		return ""
	}
	loc, err := time.LoadLocation(tz)
	if err != nil || tz == "" {
		loc, tz = time.UTC, "UTC"
	}
	return t.In(loc).Format("Monday, 2 January 2006, 15:04") + " (" + tz + ")"
}

// submissionByNumber resolves a paper number to its submission id, so that reviewer emails are linked
// to the paper in the email log (and hidden from chairs conflicted with it). The review events carry
// the number but not the submission id. Unknown (or no directory wired): no link.
func (s *Service) submissionByNumber(ctx context.Context, conferenceID uuid.UUID, number int) (uuid.NullUUID, error) {
	if s.subs == nil || number <= 0 {
		return uuid.NullUUID{}, nil
	}
	subs, err := s.subs.ByConference(ctx, conferenceID)
	if err != nil {
		return uuid.NullUUID{}, err
	}
	for _, sub := range subs {
		if sub.Number == number {
			return uuid.NullUUID{UUID: sub.ID, Valid: true}, nil
		}
	}
	return uuid.NullUUID{}, nil
}

// Reviewer emails never contain author names (double-blind conferences).
func subscribeReview(svc *Service, bus *events.Bus) {
	conf := func(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: true} }
	reviewLink := func(id uuid.UUID) string { return svc.cfg.SiteURL + "/reviews/" + id.String() }

	events.Subscribe(bus, "notification", func(ctx context.Context, e events.ReviewerAssigned) error {
		sub, err := svc.submissionByNumber(ctx, e.ConferenceID, e.Number)
		if err != nil {
			return err
		}
		return svc.sendTo(ctx, "review_assigned", conf(e.ConferenceID), sub, []string{e.ReviewerEmail}, map[string]any{
			"ReviewerName": e.ReviewerName, "ConferenceName": e.ConferenceName, "Acronym": e.Acronym, "Number": e.Number,
			"Title": e.Title, "DueDate": formatDue(e.DueAt, e.Timezone), "Link": reviewLink(e.AssignmentID),
		})
	})
	events.Subscribe(bus, "notification", func(ctx context.Context, e events.ReviewAssignmentDeclined) error {
		sub := uuid.NullUUID{UUID: e.SubmissionID, Valid: e.SubmissionID != uuid.Nil}
		return svc.sendTo(ctx, "review_declined_chair", conf(e.ConferenceID), sub, e.ChairEmails, map[string]any{
			"ReviewerName": e.ReviewerName, "Reason": e.Reason, "Acronym": e.Acronym, "Number": e.Number, "Title": e.Title,
			// The event carries no submission id (catalog owned by the lead), so this links the review overview.
			"Link": svc.cfg.SiteURL + "/conferences/" + url.PathEscape(e.Slug) + "/manage/reviews/" + e.SubmissionID.String(),
		})
	})
	events.Subscribe(bus, "notification", func(ctx context.Context, e events.ReviewReminderDue) error {
		sub, err := svc.submissionByNumber(ctx, e.ConferenceID, e.Number)
		if err != nil {
			return err
		}
		return svc.sendTo(ctx, "review_reminder", conf(e.ConferenceID), sub, []string{e.ReviewerEmail}, map[string]any{
			"ReviewerName": e.ReviewerName, "ConferenceName": e.ConferenceName, "Acronym": e.Acronym, "Number": e.Number,
			"Title": e.Title, "DueDate": formatDue(e.DueAt, e.Timezone), "Overdue": e.Overdue, "Link": reviewLink(e.AssignmentID),
		})
	})
}
