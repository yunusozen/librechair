package notification

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/librechair/librechair/internal/platform/events"
	"github.com/librechair/librechair/internal/platform/httpx"
	"github.com/librechair/librechair/internal/platform/queue"
)

type Module struct {
	Service *Service
	h       *handler
}

// Routes mounts the generated router, so every operation in api/notification.yaml is served.
func (m *Module) Routes(r chi.Router) {
	HandlerWithOptions(m.h, ChiServerOptions{
		BaseRouter: r,
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			httpx.WriteError(w, r, httpx.BadRequest(err.Error()))
		},
	})
}

func NewModule(svc *Service, q *queue.Queue, bus *events.Bus) *Module {
	river.AddWorker(q.Workers, &deliverWorker{svc: svc})
	river.AddWorker(q.Workers, &announceDispatchWorker{svc: svc})
	q.Every(time.Minute, func() river.JobArgs { return announceDispatchArgs{} })

	link := func(path, token string) string { return svc.cfg.SiteURL + path + "?token=" + url.QueryEscape(token) }

	events.Subscribe(bus, "notification", func(ctx context.Context, e events.UserRegistered) error {
		return svc.sendSystem(ctx, "verify_email", e.Email, map[string]any{"Name": e.Name, "Link": link("/verify-email", e.Token)})
	})
	events.Subscribe(bus, "notification", func(ctx context.Context, e events.VerificationRequested) error {
		return svc.sendSystem(ctx, "verify_email", e.Email, map[string]any{"Name": e.Name, "Link": link("/verify-email", e.Token)})
	})
	events.Subscribe(bus, "notification", func(ctx context.Context, e events.PasswordResetRequested) error {
		return svc.sendSystem(ctx, "reset_password", e.Email, map[string]any{"Name": e.Name, "Link": link("/reset-password", e.Token)})
	})
	events.Subscribe(bus, "notification", func(ctx context.Context, e events.PasswordChanged) error {
		return svc.sendSystem(ctx, "password_changed", e.Email, map[string]any{"Name": e.Name, "Link": svc.cfg.SiteURL + "/forgot-password"})
	})
	subscribeConference(svc, bus)
	subscribeSubmission(svc, bus)
	subscribeReview(svc, bus)
	subscribeDecision(svc, bus)
	return &Module{Service: svc, h: &handler{svc: svc}}
}

func roleText(role string) string {
	if role == "chair" {
		return "Chair"
	}
	return "Program Committee member"
}

func subscribeConference(svc *Service, bus *events.Bus) {
	site := func(path string) string { return svc.cfg.SiteURL + path }

	events.Subscribe(bus, "notification", func(ctx context.Context, e events.ConferenceRequested) error {
		if err := svc.sendSystemTo(ctx, "conference_request_admin", uuid.NullUUID{}, e.AdminEmails, map[string]any{
			"Name": e.Name, "Acronym": e.Acronym, "RequesterName": e.RequesterName, "RequesterEmail": e.RequesterMail,
			"Link": site("/admin/requests/" + e.RequestID.String()),
		}); err != nil {
			return err
		}
		return svc.sendSystem(ctx, "conference_request_received", e.RequesterMail, map[string]any{
			"Name": e.RequesterName, "ConferenceName": e.Name, "Acronym": e.Acronym,
		})
	})
	events.Subscribe(bus, "notification", func(ctx context.Context, e events.ConferenceRequestDecided) error {
		data := map[string]any{"Name": e.RequesterName, "ConferenceName": e.Name, "Acronym": e.Acronym, "Note": e.Note}
		if e.Approved {
			data["Link"] = site("/conferences/" + url.PathEscape(e.ConferenceSlug) + "/manage")
			return svc.sendSystem(ctx, "conference_request_approved", e.RequesterMail, data)
		}
		return svc.sendSystem(ctx, "conference_request_rejected", e.RequesterMail, data)
	})
	events.Subscribe(bus, "notification", func(ctx context.Context, e events.CommitteeInvitationSent) error {
		return svc.sendSystemTo(ctx, "committee_invitation", uuid.NullUUID{UUID: e.ConferenceID, Valid: true}, []string{e.Email}, map[string]any{
			"Name": e.Name, "ConferenceName": e.ConferenceName, "Acronym": e.Acronym, "RoleText": roleText(e.Role),
			"InviterName": e.InviterName, "Message": e.Message, "Link": site("/invitations/" + url.PathEscape(e.Token)),
		})
	})
	events.Subscribe(bus, "notification", func(ctx context.Context, e events.CommitteeInvitationAnswered) error {
		name := e.Name
		if name == "" {
			name = e.Email
		}
		return svc.sendSystemTo(ctx, "invitation_answered", uuid.NullUUID{UUID: e.ConferenceID, Valid: true}, e.ChairEmails, map[string]any{
			"Acronym": e.Acronym, "InviteeName": name, "Email": e.Email, "Accepted": e.Accepted,
			"Link": svc.cfg.SiteURL + "/conferences/" + e.Slug + "/manage/committee",
		})
	})
	events.Subscribe(bus, "notification", func(ctx context.Context, e events.ConferenceCloned) error {
		if !e.CopyTemplates {
			return nil
		}
		return svc.CopyTemplates(ctx, e.SourceID, e.NewID)
	})
}

func subscribeSubmission(svc *Service, bus *events.Bus) {
	ids := func(conf, sub uuid.UUID) (uuid.NullUUID, uuid.NullUUID) {
		return uuid.NullUUID{UUID: conf, Valid: true}, uuid.NullUUID{UUID: sub, Valid: true}
	}
	link := func(sub uuid.UUID) string { return svc.cfg.SiteURL + "/submissions/" + sub.String() }

	events.Subscribe(bus, "notification", func(ctx context.Context, e events.SubmissionCreated) error {
		conf, sub := ids(e.ConferenceID, e.SubmissionID)
		return svc.sendTo(ctx, "submission_received", conf, sub, e.Recipients, map[string]any{
			"ConferenceName": e.ConferenceName, "Acronym": e.Acronym, "Number": e.Number, "Title": e.Title,
			"AuthorNames": e.AuthorNames, "SubmitterName": e.SubmitterName, "Link": link(e.SubmissionID),
		})
	})
	events.Subscribe(bus, "notification", func(ctx context.Context, e events.SubmissionUpdated) error {
		conf, sub := ids(e.ConferenceID, e.SubmissionID)
		return svc.sendTo(ctx, "submission_updated", conf, sub, e.Recipients, map[string]any{
			"Acronym": e.Acronym, "Number": e.Number, "Title": e.Title, "Link": link(e.SubmissionID),
		})
	})
	events.Subscribe(bus, "notification", func(ctx context.Context, e events.SubmissionWithdrawn) error {
		conf, sub := ids(e.ConferenceID, e.SubmissionID)
		data := func() map[string]any {
			return map[string]any{"Acronym": e.Acronym, "Number": e.Number, "Title": e.Title, "Link": link(e.SubmissionID)}
		}
		var emails []Email
		for key, to := range map[string][]string{"submission_withdrawn": e.Recipients, "submission_withdrawn_chair": e.ChairEmails} {
			m, ok, err := svc.compose(ctx, key, conf, sub, to, data())
			if err != nil {
				return err
			}
			if ok {
				emails = append(emails, m)
			}
		}
		return svc.enqueueAll(ctx, emails)
	})
	events.Subscribe(bus, "notification", func(ctx context.Context, e events.PaperUploaded) error {
		if e.Kind != "camera_ready" {
			return nil
		}
		conf, sub := ids(e.ConferenceID, e.SubmissionID)
		return svc.sendTo(ctx, "camera_ready_received", conf, sub, e.Recipients, map[string]any{
			"Acronym": e.Acronym, "Number": e.Number, "Title": e.Title, "Version": e.Version, "Link": link(e.SubmissionID),
		})
	})
}
