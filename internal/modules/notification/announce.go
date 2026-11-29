package notification

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/riverqueue/river"

	"github.com/librechair/librechair/internal/modules/notification/db"
	"github.com/librechair/librechair/internal/platform/auth"
	"github.com/librechair/librechair/internal/platform/confinfo"
	pdb "github.com/librechair/librechair/internal/platform/db"
	"github.com/librechair/librechair/internal/platform/httpx"
	"github.com/librechair/librechair/internal/platform/mailer"
)

// Announcements: a call for papers (or similar) to an external mailing list. Each address gets its
// own email with an unsubscribe link. The emails wait in the outbox (throttled = true) and a
// once-a-minute dispatcher hands a few of them to the delivery job, never more per UTC day than
// MAIL_ANNOUNCE_DAILY_LIMIT, so the provider's quota stays available for account and conference emails.

const announcementKey = "announcement"

// sendAnnouncement implements SendBulk for audience=external_list.
func (s *Service) sendAnnouncement(ctx context.Context, conf confinfo.Conference, in SendBulkEmailJSONBody) (BulkResult, error) {
	res := BulkResult{Sample: []string{}, Invalid: []string{}}
	if in.Recipients == nil || len(*in.Recipients) == 0 {
		return BulkResult{}, httpx.Validation(map[string]string{"recipients": "Add at least one recipient."})
	}
	var set recipientSet
	for _, r := range *in.Recipients {
		addr, ok := cleanAddress(r.Email)
		if !ok {
			if t := strings.TrimSpace(r.Email); t != "" {
				res.Invalid = append(res.Invalid, t)
			}
			continue
		}
		name := ""
		if r.Name != nil {
			name = *r.Name
		}
		set.add(addr, name)
	}
	if len(set.list) > maxBulkRecipients {
		return BulkResult{}, httpx.NewError(http.StatusUnprocessableEntity, "too_many_recipients",
			"A bulk email can go to at most 5000 recipients.")
	}

	emails := make([]string, len(set.list))
	for i, r := range set.list {
		emails[i] = r.Email
	}
	suppressed, err := s.q.SuppressedAmong(ctx, emails)
	if err != nil {
		return BulkResult{}, err
	}
	announced, err := s.q.AnnouncedAddresses(ctx, conf.ID)
	if err != nil {
		return BulkResult{}, err
	}
	skipSup := make(map[string]bool, len(suppressed))
	for _, e := range suppressed {
		skipSup[strings.ToLower(e)] = true
	}
	skipSent := make(map[string]bool, len(announced))
	for _, e := range announced {
		skipSent[e] = true
	}
	var list []recipient
	for _, r := range set.list {
		k := strings.ToLower(r.Email)
		switch {
		case skipSup[k]:
			res.SkippedSuppressed++
		case skipSent[k]:
			res.SkippedAlreadySent++
		default:
			list = append(list, r)
		}
	}
	res.Recipients = len(list)
	for i := 0; i < len(list) && i < bulkSampleSize; i++ {
		res.Sample = append(res.Sample, list[i].Email)
	}
	if in.DryRun || len(list) == 0 {
		return res, nil
	}

	confURL := s.cfg.SiteURL + "/conferences/" + url.PathEscape(conf.Slug)
	confNull := uuid.NullUUID{UUID: conf.ID, Valid: true}
	err = pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		for _, r := range list {
			name := r.Name
			if name == "" {
				name = "colleague"
			}
			token, _ := auth.NewToken()
			unsub := s.unsubscribeURL(token)
			data := map[string]any{"Name": name, "ConferenceName": conf.Name, "Acronym": conf.Acronym, "ConferenceURL": confURL,
				"UnsubscribeURL": unsub}
			subject, body, err := renderOverride(in.Subject, in.Body, data)
			if err != nil {
				return httpx.Validation(map[string]string{"body": err.Error()})
			}
			if !strings.Contains(body, unsub) {
				// The chair did not place {{.UnsubscribeURL}}: add a standard footer.
				body = strings.TrimRight(body, "\n") + "\n\n--\n" +
					"You received this announcement from " + s.cfg.SiteName + " on behalf of the " + conf.Acronym + " organisers.\n" +
					"To stop receiving announcements, open: " + unsub + "\n"
			}
			if _, err := q.CreateAnnouncementEmail(ctx, db.CreateAnnouncementEmailParams{
				ConferenceID: confNull, ToAddresses: []string{r.Email}, Subject: oneLine(subject), BodyText: body,
				UnsubscribeToken: pgtype.Text{String: token, Valid: true},
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return BulkResult{}, err
	}
	res.Sent = true
	return res, nil
}

func (s *Service) unsubscribeURL(token string) string { return s.cfg.SiteURL + "/unsubscribe/" + token }

// cleanAddress accepts a bare address ("a@b.org") or "Name <a@b.org>" and returns the address.
func cleanAddress(raw string) (string, bool) {
	raw = strings.Trim(strings.TrimSpace(raw), ";,")
	if raw == "" {
		return "", false
	}
	a, err := mail.ParseAddress(raw)
	if err != nil {
		return "", false
	}
	at := strings.LastIndexByte(a.Address, '@')
	if at < 1 || !strings.Contains(a.Address[at+1:], ".") || strings.ContainsAny(a.Address, " \t\r\n") {
		return "", false
	}
	return a.Address, true
}

func (s *Service) AnnouncementStatus(ctx context.Context, slug string) (MailAnnouncementStatus, error) {
	confID, err := s.chair(ctx, slug)
	if err != nil {
		return MailAnnouncementStatus{}, err
	}
	st, err := s.q.AnnouncementStats(ctx, confID)
	if err != nil {
		return MailAnnouncementStatus{}, err
	}
	today, err := s.q.CountThrottledDispatchedSince(ctx, startOfUTCDay(time.Now()))
	if err != nil {
		return MailAnnouncementStatus{}, err
	}
	return MailAnnouncementStatus{Waiting: int(st.Waiting), Sending: int(st.Sending), Sent: int(st.Sent), Failed: int(st.Failed),
		SentToday: int(today), DailyLimit: s.cfg.AnnounceDailyLimit, PerMinute: s.cfg.AnnouncePerMinute}, nil
}

func startOfUTCDay(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// --- unsubscribe ---

var errUnknownToken = httpx.ErrNotFound

// Unsubscribe puts the address an announcement was sent to on the suppression list and drops its
// undelivered announcements. Idempotent.
func (s *Service) Unsubscribe(ctx context.Context, token string) error {
	if token == "" || len(token) > 100 {
		return errUnknownToken
	}
	row, err := s.q.EmailByUnsubscribeToken(ctx, token)
	if errors.Is(err, pgx.ErrNoRows) {
		return errUnknownToken
	}
	if err != nil {
		return err
	}
	if len(row.ToAddresses) == 0 {
		return errUnknownToken
	}
	return s.suppress(ctx, row.ToAddresses[0], "unsubscribed")
}

func (s *Service) suppress(ctx context.Context, email, reason string) error {
	if err := s.q.AddSuppression(ctx, db.AddSuppressionParams{Email: email, Reason: reason}); err != nil {
		return err
	}
	_, err := s.q.CancelQueuedAnnouncements(ctx, db.CancelQueuedAnnouncementsParams{Email: email, Error: "not sent: address " + reason})
	return err
}

// OneClickUnsubscribe serves POST /unsubscribe/{token}: RFC 8058 one-click unsubscribe sent by mail
// clients (List-Unsubscribe-Post). It sits outside the CSRF-protected API because mail providers post
// without cookies; the unguessable token is the authorisation and the action is harmless and idempotent.
func (m *Module) OneClickUnsubscribe(w http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, 4096))
	err := m.Service.Unsubscribe(r.Context(), chi.URLParam(r, "token"))
	switch {
	case errors.Is(err, errUnknownToken):
		http.Error(w, "Unknown unsubscribe link.", http.StatusNotFound)
	case err != nil:
		slog.ErrorContext(r.Context(), "notification: one-click unsubscribe", "err", err)
		http.Error(w, "Something went wrong.", http.StatusInternalServerError)
	default:
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "You are unsubscribed.\n")
	}
}

// unsubscribeLink matches the unsubscribe link in an announcement's footer.
var unsubscribeLink = regexp.MustCompile(`/unsubscribe/[A-Za-z0-9_-]+`)

// --- dispatcher ---

type announceDispatchArgs struct{}

func (announceDispatchArgs) Kind() string { return "notification_dispatch_announcements" }

type announceDispatchWorker struct {
	river.WorkerDefaults[announceDispatchArgs]
	svc *Service
}

func (w *announceDispatchWorker) Work(ctx context.Context, _ *river.Job[announceDispatchArgs]) error {
	_, err := w.svc.dispatchAnnouncements(ctx, time.Now())
	return err
}

// dispatchAnnouncements hands up to AnnouncePerMinute waiting announcements to the delivery job,
// spread over the coming minute, within what is left of today's limit. It returns how many it handed over.
func (s *Service) dispatchAnnouncements(ctx context.Context, now time.Time) (int, error) {
	limit, perMinute := s.cfg.AnnounceDailyLimit, s.cfg.AnnouncePerMinute
	if limit <= 0 || perMinute <= 0 {
		return 0, nil
	}
	n := 0
	err := pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		// One dispatcher at a time, so two runs cannot both see the same remaining budget.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext('notification_dispatch_announcements'))"); err != nil {
			return err
		}
		q := s.q.WithTx(tx)
		used, err := q.CountThrottledDispatchedSince(ctx, startOfUTCDay(now))
		if err != nil {
			return err
		}
		take := min(perMinute, limit-int(used))
		if take <= 0 {
			return nil
		}
		ids, err := q.ClaimThrottledEmails(ctx, int32(take))
		if err != nil {
			return err
		}
		gap := time.Minute / time.Duration(len(ids)+1)
		for i, id := range ids {
			opts := &river.InsertOpts{ScheduledAt: now.Add(time.Duration(i) * gap)}
			if _, err := s.queue.InsertTx(ctx, tx, deliverArgs{EmailID: id}, opts); err != nil {
				return err
			}
		}
		n = len(ids)
		return nil
	})
	return n, err
}

// announcementHeaders returns the unsubscribe headers (Cloudflare requires an https link for them).
func (s *Service) announcementHeaders(e db.OutgoingEmail) map[string]string {
	if !e.UnsubscribeToken.Valid || !strings.HasPrefix(s.cfg.SiteURL, "https://") {
		return nil
	}
	return map[string]string{
		"List-Unsubscribe":      "<" + s.unsubscribeURL(e.UnsubscribeToken.String) + ">",
		"List-Unsubscribe-Post": "List-Unsubscribe=One-Click",
	}
}

// announcementReplyTo is the conference's contact address, so replies reach the organisers.
func (s *Service) announcementReplyTo(ctx context.Context, e db.OutgoingEmail) string {
	if s.confs == nil || !e.ConferenceID.Valid {
		return ""
	}
	c, err := s.confs.ByID(ctx, e.ConferenceID.UUID)
	if err != nil {
		slog.WarnContext(ctx, "notification: announcement reply-to lookup failed", "err", err)
		return ""
	}
	if a, ok := cleanAddress(c.ContactEmail); ok {
		return a
	}
	return ""
}

func isRateLimited(err error) bool {
	var r *mailer.RateLimitedError
	return errors.As(err, &r)
}

// isUndeliverable reports a permanent bounce or provider suppression of every recipient.
func isUndeliverable(err error) bool {
	var u *mailer.UndeliverableError
	return errors.As(err, &u)
}
