// Package notification renders emails from templates, records them in the outbox and delivers
// them through a background job (with retries).
package notification

import (
	"bytes"
	"context"
	"embed"
	"fmt"
	"io/fs"
	"path"
	"text/template"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/librechair/librechair/internal/modules/notification/db"
	"github.com/librechair/librechair/internal/platform/config"
	pdb "github.com/librechair/librechair/internal/platform/db"
	"github.com/librechair/librechair/internal/platform/mailer"
	"github.com/librechair/librechair/internal/platform/queue"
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
	cfg    config.Config
}

func NewService(pool *pgxpool.Pool, q *queue.Queue, m mailer.Mailer, cfg config.Config) *Service {
	return &Service{pool: pool, q: db.New(pool), queue: q, mailer: m, cfg: cfg}
}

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

func (s *Service) sendSystem(ctx context.Context, name, to string, data map[string]any) error {
	return s.sendSystemTo(ctx, name, uuid.NullUUID{}, []string{to}, data)
}

// sendSystemTo renders a built-in template into one email addressed to every recipient in to.
func (s *Service) sendSystemTo(ctx context.Context, name string, conferenceID uuid.NullUUID, to []string, data map[string]any) error {
	if len(to) == 0 {
		return nil
	}
	data["SiteName"] = s.cfg.SiteName
	data["SiteURL"] = s.cfg.SiteURL
	subject, body, err := renderSystem(name, data)
	if err != nil {
		return err
	}
	return s.EnqueueNow(ctx, Email{ConferenceID: conferenceID, TemplateKey: name, To: to, Subject: subject, Body: body})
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
	if e.Status == "sent" {
		return nil
	}
	msg := mailer.Message{To: e.ToAddresses, Cc: e.CcAddresses, Subject: e.Subject, Text: e.BodyText}
	// TODO(document module): resolve e.AttachmentDocumentIds into PDF attachments.
	if err := w.svc.mailer.Send(ctx, msg); err != nil {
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
