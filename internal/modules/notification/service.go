// Package notification renders emails from templates, records them in the outbox and delivers
// them through a background job (with retries).
package notification

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path"
	"strings"
	"text/template"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/librechair/librechair/internal/modules/identity"
	"github.com/librechair/librechair/internal/modules/notification/db"
	"github.com/librechair/librechair/internal/platform/authz"
	"github.com/librechair/librechair/internal/platform/config"
	"github.com/librechair/librechair/internal/platform/confinfo"
	pdb "github.com/librechair/librechair/internal/platform/db"
	"github.com/librechair/librechair/internal/platform/mailer"
	"github.com/librechair/librechair/internal/platform/queue"
	"github.com/librechair/librechair/internal/platform/reviewinfo"
	"github.com/librechair/librechair/internal/platform/subinfo"
)

//go:embed templates/*.tmpl
var templateFS embed.FS

// systemTemplates holds one template set per file: every file defines "subject" and "body",
// so they must not share a namespace (a shared set would keep only the last file's definitions).
var systemTemplates = func() map[string]*template.Template {
	files, err := fs.Glob(templateFS, "templates/*.tmpl")
	if err != nil {
		panic(err)
	}
	out := make(map[string]*template.Template, len(files))
	for _, f := range files {
		out[path.Base(f)] = template.Must(template.New(path.Base(f)).ParseFS(templateFS, f))
	}
	return out
}()

type Service struct {
	pool   *pgxpool.Pool
	q      *db.Queries
	queue  *queue.Queue
	mailer mailer.Mailer
	// announcer sends throttled announcements; defaults to mailer (see SetAnnouncementMailer).
	announcer mailer.Mailer
	cfg       config.Config

	// Set during wiring (SetDeps, SetReviews, SetAttachments); nil in tests of other modules.
	confs       confinfo.Directory
	resolver    authz.Resolver
	subs        subinfo.Directory
	people      People
	reviews     reviewinfo.Reader
	attachments AttachmentSource
}

// People resolves user accounts (submitter emails for bulk email). Implemented by identity.
type People interface {
	UsersByIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.PublicUser, error)
}

// AttachmentSource resolves outgoing_emails.attachment_document_ids into files to attach.
// Implemented by the document module; revoked documents are left out.
type AttachmentSource interface {
	Attachments(ctx context.Context, ids []uuid.UUID) ([]mailer.Attachment, error)
}

// Deps are the cross-module views the chair endpoints and decision emails need.
type Deps struct {
	Conferences confinfo.Directory
	Resolver    authz.Resolver
	Submissions subinfo.Directory
	People      People
}

func (s *Service) SetDeps(d Deps) {
	s.confs, s.resolver, s.subs, s.people = d.Conferences, d.Resolver, d.Submissions, d.People
}

// SetReviews supplies the reviews for decision emails and the pending_reviewers audience.
func (s *Service) SetReviews(r reviewinfo.Reader) { s.reviews = r }

// SetAttachments supplies the document attachments (set after the document module is built).
func (s *Service) SetAttachments(a AttachmentSource) { s.attachments = a }

func NewService(pool *pgxpool.Pool, q *queue.Queue, m mailer.Mailer, cfg config.Config) *Service {
	return &Service{pool: pool, q: db.New(pool), queue: q, mailer: m, announcer: m, cfg: cfg}
}

// SetAnnouncementMailer routes announcements to external lists through a separate provider.
func (s *Service) SetAnnouncementMailer(m mailer.Mailer) { s.announcer = m }

// Email is a rendered message ready for the outbox.
type Email struct {
	ConferenceID  uuid.NullUUID
	SubmissionID  uuid.NullUUID
	TemplateKey   string
	To, Cc        []string
	Subject, Body string
	DocumentIDs   []uuid.UUID
}

// Enqueue stores the email and schedules delivery in the same transaction.
func (s *Service) Enqueue(ctx context.Context, tx pgx.Tx, e Email) (uuid.UUID, error) {
	q := s.q.WithTx(tx)
	id, err := q.CreateOutgoingEmail(ctx, db.CreateOutgoingEmailParams{
		ConferenceID: e.ConferenceID, SubmissionID: e.SubmissionID, TemplateKey: e.TemplateKey,
		ToAddresses: e.To, CcAddresses: nonNil(e.Cc), Subject: e.Subject, BodyText: e.Body,
		AttachmentDocumentIds: nonNilIDs(e.DocumentIDs),
	})
	if err != nil {
		return uuid.Nil, err
	}
	_, err = s.queue.InsertTx(ctx, tx, deliverArgs{EmailID: id}, nil)
	return id, err
}

// EnqueueNow is Enqueue in its own transaction.
func (s *Service) EnqueueNow(ctx context.Context, e Email) error {
	return pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := s.Enqueue(ctx, tx, e)
		return err
	})
}

// renderSystem renders one of the built-in templates (account emails).
func renderSystem(name string, data any) (subject, body string, err error) {
	t := systemTemplates[name+".tmpl"]
	if t == nil {
		return "", "", fmt.Errorf("unknown template %q", name)
	}
	var sb, bb bytes.Buffer
	if err := t.ExecuteTemplate(&sb, "subject", data); err != nil {
		return "", "", err
	}
	if err := t.ExecuteTemplate(&bb, "body", data); err != nil {
		return "", "", err
	}
	return sb.String(), bb.String(), nil
}

// renderOverride renders a conference's customised subject and body (Go text/template, same data
// keys as the built-in template). Unknown keys are an error so that a typo falls back to the default.
func renderOverride(subjectSrc, bodySrc string, data any) (subject, body string, err error) {
	if subject, err = renderStrict("subject", subjectSrc, data); err != nil {
		return "", "", err
	}
	if body, err = renderStrict("body", bodySrc, data); err != nil {
		return "", "", err
	}
	return subject, body, nil
}

// renderStrict parses and executes one chair-edited template; a key missing from data is an error.
// Output size, loop iterations and time are bounded (templimit.go).
func renderStrict(name, src string, data any) (string, error) {
	g := newGuard(maxEmailOutput)
	t, err := template.New(name).Option("missingkey=error").Parse(src)
	if err != nil {
		return "", err
	}
	return g.execute(t, data)
}

// render renders template name. Conference-scoped emails use the conference's override from
// email_templates when there is one; if it cannot be rendered, the built-in template is used.
func (s *Service) render(ctx context.Context, name string, conferenceID uuid.NullUUID, data map[string]any) (subject, body string, err error) {
	if conferenceID.Valid {
		o, err := s.q.GetEmailTemplateOverride(ctx, db.GetEmailTemplateOverrideParams{ConferenceID: conferenceID.UUID, Key: name})
		switch {
		case err == nil:
			subject, body, rerr := renderOverride(o.Subject, o.Body, data)
			if rerr == nil {
				return oneLine(subject), body, nil
			}
			slog.WarnContext(ctx, "notification: conference email template override failed, using the built-in template",
				"conference", conferenceID.UUID, "template", name, "err", rerr)
		case !errors.Is(err, pgx.ErrNoRows):
			return "", "", err
		}
	}
	subject, body, err = renderSystem(name, data)
	return oneLine(subject), body, err
}

// oneLine keeps a subject on a single header line.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func (s *Service) sendSystem(ctx context.Context, name, to string, data map[string]any) error {
	return s.sendSystemTo(ctx, name, uuid.NullUUID{}, []string{to}, data)
}

// sendSystemTo renders a template into one email addressed to every recipient in to.
func (s *Service) sendSystemTo(ctx context.Context, name string, conferenceID uuid.NullUUID, to []string, data map[string]any) error {
	return s.sendTo(ctx, name, conferenceID, uuid.NullUUID{}, to, data)
}

// sendTo is sendSystemTo that also links the email to a submission (email log).
func (s *Service) sendTo(ctx context.Context, name string, conferenceID, submissionID uuid.NullUUID, to []string, data map[string]any) error {
	e, ok, err := s.compose(ctx, name, conferenceID, submissionID, to, data)
	if err != nil || !ok {
		return err
	}
	return s.EnqueueNow(ctx, e)
}

// compose renders one email; ok is false when there are no recipients.
func (s *Service) compose(ctx context.Context, name string, conferenceID, submissionID uuid.NullUUID, to []string, data map[string]any) (Email, bool, error) {
	if len(to) == 0 {
		return Email{}, false, nil
	}
	data["SiteName"] = s.cfg.SiteName
	data["SiteURL"] = s.cfg.SiteURL
	subject, body, err := s.render(ctx, name, conferenceID, data)
	if err != nil {
		return Email{}, false, err
	}
	return Email{ConferenceID: conferenceID, SubmissionID: submissionID, TemplateKey: name, To: to, Subject: subject, Body: body}, true, nil
}

// ComposeEmail renders a conference-scoped template (the conference's override, if any) into one
// email addressed to every recipient in to, with documentIDs attached (resolved at delivery).
// ok is false when there are no recipients. Store it with Enqueue.
func (s *Service) ComposeEmail(ctx context.Context, name string, conferenceID, submissionID uuid.NullUUID, to []string,
	data map[string]any, documentIDs []uuid.UUID) (Email, bool, error) {
	e, ok, err := s.compose(ctx, name, conferenceID, submissionID, to, data)
	e.DocumentIDs = documentIDs
	return e, ok, err
}

// enqueueAll stores several emails atomically, so a retried event never sends only some of them twice.
func (s *Service) enqueueAll(ctx context.Context, emails []Email) error {
	return pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		for _, e := range emails {
			if _, err := s.Enqueue(ctx, tx, e); err != nil {
				return err
			}
		}
		return nil
	})
}

// CopyTemplates copies a conference's email template overrides to another conference (cloning).
func (s *Service) CopyTemplates(ctx context.Context, sourceID, newID uuid.UUID) error {
	return s.q.CopyEmailTemplates(ctx, db.CopyEmailTemplatesParams{NewConferenceID: newID, SourceConferenceID: sourceID})
}

// --- delivery job ---

type deliverArgs struct {
	EmailID uuid.UUID `json:"emailId"`
}

func (deliverArgs) Kind() string { return "notification_deliver_email" }

type deliverWorker struct {
	river.WorkerDefaults[deliverArgs]
	svc *Service
}

func (w *deliverWorker) Work(ctx context.Context, job *river.Job[deliverArgs]) error {
	e, err := w.svc.q.GetOutgoingEmail(ctx, job.Args.EmailID)
	if err != nil {
		return err
	}
	if e.Status != "queued" {
		return nil // sent, or failed for good (e.g. an announcement cancelled by an unsubscribe)
	}
	msg := mailer.Message{To: e.ToAddresses, Cc: e.CcAddresses, Subject: e.Subject, Text: e.BodyText}
	if e.Throttled {
		if len(e.ToAddresses) > 0 {
			suppressed, err := w.svc.q.IsSuppressed(ctx, e.ToAddresses[0])
			if err != nil {
				return err
			}
			if suppressed {
				return w.svc.q.MarkEmailFailed(ctx, db.MarkEmailFailedParams{ID: e.ID, Status: "failed", Error: "not sent: address unsubscribed or bounced"})
			}
		}
		msg.Headers = w.svc.announcementHeaders(e)
		msg.ReplyTo = w.svc.announcementReplyTo(ctx, e)
	}
	if len(e.AttachmentDocumentIds) > 0 {
		if w.svc.attachments == nil {
			return errors.New("notification: email has attachments but no attachment source is configured")
		}
		if msg.Attachments, err = w.svc.attachments.Attachments(ctx, e.AttachmentDocumentIds); err != nil {
			return fmt.Errorf("notification: resolve attachments: %w", err)
		}
	}
	send := w.svc.mailer
	if e.Throttled {
		send = w.svc.announcer
	}
	if err := send.Send(ctx, msg); err != nil {
		if isUndeliverable(err) {
			// Retrying cannot help and would spend the provider's quota.
			_ = w.svc.q.MarkEmailFailed(ctx, db.MarkEmailFailedParams{ID: e.ID, Status: "failed", Error: err.Error()})
			if e.Throttled && len(e.ToAddresses) > 0 {
				if serr := w.svc.suppress(ctx, e.ToAddresses[0], "bounced"); serr != nil {
					return serr
				}
			}
			return river.JobCancel(err)
		}
		if e.Throttled && isRateLimited(err) {
			// Back to the waiting queue; the dispatcher hands it out again later. Not a failure.
			if rerr := w.svc.q.ReleaseThrottledEmail(ctx, db.ReleaseThrottledEmailParams{ID: e.ID, Error: err.Error()}); rerr != nil {
				return rerr
			}
			return river.JobCancel(err)
		}
		status := "queued"
		if job.Attempt >= job.MaxAttempts {
			status = "failed"
		}
		_ = w.svc.q.MarkEmailFailed(ctx, db.MarkEmailFailedParams{ID: e.ID, Status: status, Error: err.Error()})
		return err
	}
	return w.svc.q.MarkEmailSent(ctx, e.ID)
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func nonNilIDs(s []uuid.UUID) []uuid.UUID {
	if s == nil {
		return []uuid.UUID{}
	}
	return s
}
