package notification

import (
	"context"
	"net/url"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/librechair/librechair/internal/platform/events"
	"github.com/librechair/librechair/internal/platform/queue"
)

type Module struct{ Service *Service }

func NewModule(svc *Service, q *queue.Queue, bus *events.Bus) *Module {
	river.AddWorker(q.Workers, &deliverWorker{svc: svc})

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
	return &Module{Service: svc}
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
