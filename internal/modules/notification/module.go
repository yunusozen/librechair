package notification

import (
	"context"
	"net/url"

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
	return &Module{Service: svc}
}
