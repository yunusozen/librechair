package notification

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/librechair/librechair/internal/platform/auth"
	"github.com/librechair/librechair/internal/platform/mailer"
)

func ext(pairs ...string) *[]MailExternalRecipient {
	var out []MailExternalRecipient
	for i := 0; i+1 < len(pairs); i += 2 {
		name := pairs[i+1]
		out = append(out, MailExternalRecipient{Email: pairs[i], Name: &name})
	}
	return &out
}

func (w *world) deliver(id uuid.UUID) error {
	job := &river.Job[deliverArgs]{JobRow: &rivertype.JobRow{Attempt: 1, MaxAttempts: 8}, Args: deliverArgs{EmailID: id}}
	return (&deliverWorker{svc: w.svc}).Work(context.Background(), job)
}

func (w *world) announcementIDs(status string) []uuid.UUID {
	rows, err := w.pool.Query(context.Background(),
		`SELECT id FROM outgoing_emails WHERE template_key = 'announcement' AND status = $1 ORDER BY created_at, id`, status)
	if err != nil {
		w.t.Fatal(err)
	}
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			w.t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return ids
}

func TestAnnouncementToExternalList(t *testing.T) {
	w := newWorld(t)
	w.svc.cfg.SiteURL = "https://site"
	w.svc.cfg.AnnounceDailyLimit, w.svc.cfg.AnnouncePerMinute = 3, 2
	ctx := context.Background()

	in := SendBulkEmailJSONBody{Audience: ExternalList, Subject: "Call for papers: {{.Acronym}}",
		Body: "Dear {{.Name}},\nPlease submit to {{.ConferenceURL}}", DryRun: true,
		Recipients: ext("ada@uni.edu.tr", "Prof. Dr. Ada", "ADA@uni.edu.tr", "dup", "not-an-email", "", "bob@uni.edu.tr", "",
			"Cem <cem@uni.edu.tr>", "Cem", "dan@uni.edu.tr", "Dan", "eve@uni.edu.tr", "Eve")}

	// recipients are required for an external list, and only allowed with one
	empty := in
	empty.Recipients = nil
	fieldErr(t, mustErr(w.svc.SendBulk(w.chair, w.conf.Slug, empty)), "recipients")
	wrong := in
	wrong.Audience = PcMembers
	fieldErr(t, mustErr(w.svc.SendBulk(w.chair, w.conf.Slug, wrong)), "recipients")

	// only chairs
	stranger := auth.WithUser(ctx, &auth.User{ID: w.user("x@example.org", "X", "Y").ID, EmailVerified: true})
	if _, err := w.svc.SendBulk(stranger, w.conf.Slug, in); err == nil {
		t.Fatal("non-chair could send")
	}

	res, err := w.svc.SendBulk(w.chair, w.conf.Slug, in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Recipients != 5 || len(res.Invalid) != 1 || res.Invalid[0] != "not-an-email" || res.Sent {
		t.Fatalf("dry run: %+v", res)
	}
	if w.count(`SELECT count(*) FROM outgoing_emails`) != 0 {
		t.Fatal("dry run stored emails")
	}

	// a previously unsubscribed address is skipped
	w.exec(`INSERT INTO email_suppressions (email, reason) VALUES ('EVE@uni.edu.tr', 'unsubscribed')`)
	in.DryRun = false
	if res, err = w.svc.SendBulk(w.chair, w.conf.Slug, in); err != nil {
		t.Fatal(err)
	}
	if !res.Sent || res.Recipients != 4 || res.SkippedSuppressed != 1 {
		t.Fatalf("send: %+v", res)
	}
	// stored as throttled announcements, nothing handed to the delivery job yet
	if n := w.count(`SELECT count(*) FROM outgoing_emails WHERE template_key = 'announcement' AND throttled AND dispatched_at IS NULL AND unsubscribe_token IS NOT NULL`); n != 4 {
		t.Fatalf("%d waiting announcements", n)
	}
	if n := w.count(`SELECT count(*) FROM river_job WHERE kind = 'notification_deliver_email'`); n != 0 {
		t.Fatalf("%d delivery jobs before dispatch", n)
	}
	if w.count(`SELECT count(*) FROM outgoing_emails WHERE body_text LIKE 'Dear Prof. Dr. Ada,%https://site/conferences/icai-2027%To stop receiving announcements, open: https://site/unsubscribe/%'`) != 1 {
		t.Fatal("personalisation or unsubscribe footer missing")
	}

	// sending the same list again skips everyone already announced to
	if res, err = w.svc.SendBulk(w.chair, w.conf.Slug, in); err != nil {
		t.Fatal(err)
	}
	if res.Sent || res.Recipients != 0 || res.SkippedAlreadySent != 4 {
		t.Fatalf("resend: %+v", res)
	}

	// dispatcher: at most AnnouncePerMinute per run, at most AnnounceDailyLimit per UTC day
	now := time.Now()
	for i, want := range []int{2, 1, 0} {
		n, err := w.svc.dispatchAnnouncements(ctx, now)
		if err != nil || n != want {
			t.Fatalf("dispatch run %d: %d %v, want %d", i, n, err, want)
		}
	}
	if n := w.count(`SELECT count(*) FROM river_job WHERE kind = 'notification_deliver_email'`); n != 3 {
		t.Fatalf("%d delivery jobs after dispatch", n)
	}
	// next day the budget is back
	if n, err := w.svc.dispatchAnnouncements(ctx, now.Add(24*time.Hour)); err != nil || n != 1 {
		t.Fatalf("next day: %d %v", n, err)
	}
	// paused
	w.svc.cfg.AnnounceDailyLimit = 0
	if n, _ := w.svc.dispatchAnnouncements(ctx, now.Add(48*time.Hour)); n != 0 {
		t.Fatal("dispatched while paused")
	}

	// delivery carries the one-click unsubscribe headers
	queued := w.announcementIDs("queued")
	if len(queued) != 4 {
		t.Fatalf("%d queued", len(queued))
	}
	if err := w.deliver(queued[0]); err != nil {
		t.Fatal(err)
	}
	if len(w.mail.sent) != 1 {
		t.Fatalf("%d sent", len(w.mail.sent))
	}
	h := w.mail.sent[0].Headers
	if !strings.HasPrefix(h["List-Unsubscribe"], "<https://site/unsubscribe/") || h["List-Unsubscribe-Post"] != "List-Unsubscribe=One-Click" {
		t.Fatalf("headers %v", h)
	}

	// status for the chair
	st, err := w.svc.AnnouncementStatus(w.chair, w.conf.Slug)
	if err != nil || st.Sent != 1 || st.Sending != 3 || st.Waiting != 0 || st.PerMinute != 2 {
		t.Fatalf("status %+v %v", st, err)
	}

	// the email log hides the unsubscribe token from chairs
	d, err := w.svc.GetEmail(w.chair, w.conf.Slug, queued[0])
	if err != nil || !strings.Contains(d.Body, "/unsubscribe/…") {
		t.Fatalf("log body %q %v", d.Body, err)
	}

	// unsubscribe via the link of the delivered email; a still-queued announcement to the same
	// address would be skipped by the worker
	var token, to string
	if err := w.pool.QueryRow(ctx, `SELECT unsubscribe_token, to_addresses[1] FROM outgoing_emails WHERE id = $1`, queued[1]).Scan(&token, &to); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.Unsubscribe(ctx, "nope"); err == nil {
		t.Fatal("unknown token accepted")
	}
	if err := w.svc.Unsubscribe(ctx, token); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.Unsubscribe(ctx, token); err != nil {
		t.Fatal("unsubscribe is not idempotent:", err)
	}
	if err := w.deliver(queued[1]); err != nil {
		t.Fatal(err)
	}
	if len(w.mail.sent) != 1 {
		t.Fatal("sent to an unsubscribed address")
	}
	if w.count(`SELECT count(*) FROM outgoing_emails WHERE id = $1 AND status = 'failed'`, queued[1]) != 1 {
		t.Fatal("suppressed email not marked failed")
	}
	if w.count(`SELECT count(*) FROM email_suppressions WHERE email = $1 AND reason = 'unsubscribed'`, to) != 1 {
		t.Fatal("suppression not recorded")
	}

	// a permanent bounce is not retried and suppresses the address
	w.svc.announcer = bounceMailer{}
	err = w.deliver(queued[2])
	var cancel *river.JobCancelError
	if !errors.As(err, &cancel) {
		t.Fatalf("bounce should cancel the job, got %v", err)
	}
	if w.count(`SELECT count(*) FROM email_suppressions e JOIN outgoing_emails o ON lower(o.to_addresses[1]) = lower(e.email::text)
		WHERE o.id = $1 AND e.reason = 'bounced' AND o.status = 'failed'`, queued[2]) != 1 {
		t.Fatal("bounce not recorded")
	}

	// non-announcement emails are untouched by suppression (account emails must still arrive)
	w.svc.announcer = w.mail
	if err := w.svc.sendSystem(ctx, "password_changed", "eve@uni.edu.tr", map[string]any{"Name": "Eve", "Link": "x"}); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	if err := w.pool.QueryRow(ctx, `SELECT id FROM outgoing_emails WHERE template_key = 'password_changed'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if err := w.deliver(id); err != nil || len(w.mail.sent) != 2 || w.mail.sent[1].Headers != nil {
		t.Fatalf("system email: %v, %d sent", err, len(w.mail.sent))
	}
}

type bounceMailer struct{}

func (bounceMailer) Send(_ context.Context, m mailer.Message) error {
	return &mailer.UndeliverableError{Bounced: m.To}
}

func TestCleanAddress(t *testing.T) {
	for in, want := range map[string]string{
		" ada@uni.edu.tr ": "ada@uni.edu.tr", "Ada <ada@uni.edu.tr>": "ada@uni.edu.tr", "ada@uni.edu.tr;": "ada@uni.edu.tr",
		"ada@localhost": "", "ada": "", "": "", "a b@c.d": "",
	} {
		got, ok := cleanAddress(in)
		if got != want || ok != (want != "") {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
}

type rateLimitMailer struct{}

func (rateLimitMailer) Send(context.Context, mailer.Message) error {
	return &mailer.RateLimitedError{Detail: "HTTP 429"}
}

func TestAnnouncementFooterReplyToAndRateLimit(t *testing.T) {
	w := newWorld(t)
	w.svc.cfg.SiteURL = "https://site"
	w.svc.cfg.AnnounceDailyLimit, w.svc.cfg.AnnouncePerMinute = 100, 10
	w.conf.ContactEmail = "info@conf.example.org"
	ctx := context.Background()

	// {{.UnsubscribeURL}} placed by the chair replaces the English footer
	in := SendBulkEmailJSONBody{Audience: ExternalList, Subject: "Bildiri çağrısı",
		Body: "Sayın {{.Name}},\nDuyuru almak istemiyorsanız: {{.UnsubscribeURL}}", Recipients: ext("a@uni.edu.tr", "Hocam", "b@uni.edu.tr", "")}
	if _, err := w.svc.SendBulk(w.chair, w.conf.Slug, in); err != nil {
		t.Fatal(err)
	}
	if w.count(`SELECT count(*) FROM outgoing_emails WHERE body_text LIKE 'Sayın Hocam,%Duyuru almak istemiyorsanız: https://site/unsubscribe/%' AND body_text NOT LIKE '%You received%'`) != 1 {
		t.Fatal("custom unsubscribe placement not honoured")
	}
	// the placeholder is only known to external lists
	bad := SendBulkEmailJSONBody{Audience: PcMembers, Subject: "x", Body: "{{.UnsubscribeURL}}", DryRun: true}
	fieldErr(t, mustErr(w.svc.SendBulk(w.chair, w.conf.Slug, bad)), "body")

	if n, err := w.svc.dispatchAnnouncements(ctx, time.Now()); err != nil || n != 2 {
		t.Fatalf("dispatch %d %v", n, err)
	}
	ids := w.announcementIDs("queued")
	if err := w.deliver(ids[0]); err != nil {
		t.Fatal(err)
	}
	if got := w.mail.sent[0].ReplyTo; got != "info@conf.example.org" {
		t.Fatalf("reply-to %q", got)
	}

	// rate limited: back to waiting, not failed, and today's budget is freed
	w.svc.announcer = rateLimitMailer{}
	var cancel *river.JobCancelError
	if err := w.deliver(ids[1]); !errors.As(err, &cancel) {
		t.Fatalf("rate limit should cancel the job, got %v", err)
	}
	if w.count(`SELECT count(*) FROM outgoing_emails WHERE id = $1 AND status = 'queued' AND dispatched_at IS NULL`, ids[1]) != 1 {
		t.Fatal("rate-limited announcement not released")
	}
	if n, err := w.svc.dispatchAnnouncements(ctx, time.Now()); err != nil || n != 1 {
		t.Fatalf("re-dispatch %d %v", n, err)
	}
}
