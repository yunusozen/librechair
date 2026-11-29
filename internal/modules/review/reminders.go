package review

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/librechair/librechair/internal/modules/review/db"
	"github.com/librechair/librechair/internal/platform/confinfo"
	"github.com/librechair/librechair/internal/platform/events"
	"github.com/librechair/librechair/internal/platform/httpx"
	"github.com/librechair/librechair/internal/platform/subinfo"
)

const (
	overdueInterval = 3 * 24 * time.Hour
	maxOverdue      = 3
)

// reminderKind decides which automatic reminder (if any) is due for an open assignment.
func reminderKind(a db.ReviewAssignment, due time.Time, daysBefore int, now time.Time) (dueSoon, overdue bool) {
	if now.After(due) {
		if int(a.OverdueReminders) >= maxOverdue {
			return false, false
		}
		// the first overdue reminder goes out right after the due date; later ones every 3 days
		if a.OverdueReminders > 0 && a.LastReminderAt != nil && now.Sub(*a.LastReminderAt) < overdueInterval {
			return false, false
		}
		return false, true
	}
	if daysBefore <= 0 || a.DueSoonSentAt != nil {
		return false, false
	}
	if !now.Before(due.Add(-time.Duration(daysBefore) * 24 * time.Hour)) {
		return true, false
	}
	return false, false
}

// RunReminders sends the automatic reminders that are due now. It is idempotent: bookkeeping is
// updated in the same transaction as the event.
func (s *Service) RunReminders(ctx context.Context) error {
	as, err := s.q.ListOpenAssignments(ctx)
	if err != nil {
		return err
	}
	now := s.now()
	subs := map[uuid.UUID]*subinfo.Submission{}
	confs := map[uuid.UUID]*confinfo.Conference{}
	for _, a := range as {
		sp, ok := subs[a.SubmissionID]
		if !ok {
			sub, err := s.subs.ByID(ctx, a.SubmissionID)
			switch {
			case errors.Is(err, httpx.ErrNotFound):
			case err != nil:
				return err
			default:
				sp = &sub
			}
			subs[a.SubmissionID] = sp
		}
		if sp == nil || sp.Status == subWithdrawn {
			continue
		}
		cp, ok := confs[sp.ConferenceID]
		if !ok {
			c, err := s.confs.ByID(ctx, sp.ConferenceID)
			if err != nil {
				return err
			}
			cp = &c
			confs[sp.ConferenceID] = cp
		}
		if !reviewOpen(*cp) {
			continue
		}
		due := effectiveDue(a, *cp)
		if due == nil {
			continue
		}
		dueSoon, overdue := reminderKind(a, *due, cp.ReminderDaysBefore, now)
		if !dueSoon && !overdue {
			continue
		}
		if err := s.sendReminder(ctx, *cp, *sp, a, overdue, dueSoon, overdue, now); err != nil {
			slog.ErrorContext(ctx, "review: reminder failed", "assignment", a.ID, "err", err)
		}
	}
	return nil
}

// sendReminder publishes ReviewReminderDue and records it. countDueSoon/countOverdue update the
// automatic reminder bookkeeping (both false for a manual reminder).
func (s *Service) sendReminder(ctx context.Context, c confinfo.Conference, sub subinfo.Submission, a db.ReviewAssignment,
	overdue, countDueSoon, countOverdue bool, now time.Time) error {
	users, err := s.people.UsersByIDs(ctx, []uuid.UUID{a.ReviewerID})
	if err != nil {
		return err
	}
	u, ok := users[a.ReviewerID]
	if !ok || u.Email == "" {
		return nil
	}
	return inTx(ctx, s, func(tx pgx.Tx, q *db.Queries) error {
		cur, err := q.GetAssignmentForUpdate(ctx, a.ID)
		if err != nil {
			return err
		}
		if countDueSoon && cur.DueSoonSentAt != nil || countOverdue && cur.ReminderCount != a.ReminderCount {
			return nil // sent concurrently
		}
		if err := q.RecordReminder(ctx, db.RecordReminderParams{ID: a.ID, SentAt: now, DueSoon: countDueSoon, Overdue: countOverdue}); err != nil {
			return err
		}
		return s.bus.Publish(ctx, tx, events.ReviewReminderDue{
			AssignmentID: a.ID, ConferenceID: c.ID, ConferenceName: c.Name, Acronym: c.Acronym, Timezone: c.Timezone,
			Number: sub.Number, Title: sub.Title, ReviewerEmail: u.Email, ReviewerName: strings.TrimSpace(u.FullName()),
			DueAt: utc(effectiveDue(cur, c)), Overdue: overdue,
		})
	})
}

// ---------- periodic job ----------

type reminderArgs struct{}

func (reminderArgs) Kind() string { return "review_reminders" }

func (reminderArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{UniqueOpts: river.UniqueOpts{ByPeriod: time.Hour}}
}

type reminderWorker struct {
	river.WorkerDefaults[reminderArgs]
	svc *Service
}

func (w *reminderWorker) Work(ctx context.Context, _ *river.Job[reminderArgs]) error {
	return w.svc.RunReminders(ctx)
}
