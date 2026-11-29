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

// Reviewer emails never contain author names (double-blind conferences).
func subscribeReview(svc *Service, bus *events.Bus) {
	conf := func(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: true} }
	reviewLink := func(id uuid.UUID) string { return svc.cfg.SiteURL + "/reviews/" + id.String() }

	events.Subscribe(bus, "notification", func(ctx context.Context, e events.ReviewerAssigned) error {
		return svc.sendSystemTo(ctx, "review_assigned", conf(e.ConferenceID), []string{e.ReviewerEmail}, map[string]any{
			"ReviewerName": e.ReviewerName, "ConferenceName": e.ConferenceName, "Acronym": e.Acronym, "Number": e.Number,
			"Title": e.Title, "DueDate": formatDue(e.DueAt, e.Timezone), "Link": reviewLink(e.AssignmentID),
		})
	})
	events.Subscribe(bus, "notification", func(ctx context.Context, e events.ReviewAssignmentDeclined) error {
		return svc.sendSystemTo(ctx, "review_declined_chair", conf(e.ConferenceID), e.ChairEmails, map[string]any{
			"ReviewerName": e.ReviewerName, "Reason": e.Reason, "Acronym": e.Acronym, "Number": e.Number, "Title": e.Title,
			// The event carries no submission id (catalog owned by the lead), so this links the review overview.
			"Link": svc.cfg.SiteURL + "/conferences/" + url.PathEscape(e.Slug) + "/manage/reviews/" + e.SubmissionID.String(),
		})
	})
	events.Subscribe(bus, "notification", func(ctx context.Context, e events.ReviewReminderDue) error {
		return svc.sendSystemTo(ctx, "review_reminder", conf(e.ConferenceID), []string{e.ReviewerEmail}, map[string]any{
			"ReviewerName": e.ReviewerName, "ConferenceName": e.ConferenceName, "Acronym": e.Acronym, "Number": e.Number,
			"Title": e.Title, "DueDate": formatDue(e.DueAt, e.Timezone), "Overdue": e.Overdue, "Link": reviewLink(e.AssignmentID),
		})
	})
}
