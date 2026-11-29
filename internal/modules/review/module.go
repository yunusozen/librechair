package review

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/riverqueue/river"

	"github.com/librechair/librechair/internal/platform/events"
	"github.com/librechair/librechair/internal/platform/httpx"
	"github.com/librechair/librechair/internal/platform/queue"
)

type Module struct {
	Service *Service
	h       *handler
}

// NewModule registers the hourly reminder job and the submission event subscriptions.
func NewModule(svc *Service, q *queue.Queue, bus *events.Bus) *Module {
	river.AddWorker(q.Workers, &reminderWorker{svc: svc})
	q.Every(time.Hour, func() river.JobArgs { return reminderArgs{} })

	events.Subscribe(bus, "review", func(ctx context.Context, e events.SubmissionCreated) error {
		return svc.SyncSubmissionConflicts(ctx, e.SubmissionID)
	})
	events.Subscribe(bus, "review", func(ctx context.Context, e events.SubmissionUpdated) error {
		return svc.SyncSubmissionConflicts(ctx, e.SubmissionID)
	})
	// SubmissionWithdrawn needs no handler: withdrawn papers are filtered out on read, and their
	// assignments and reviews are kept for the record.
	return &Module{Service: svc, h: &handler{svc: svc}}
}

// Routes mounts the generated router, so every operation in api/review.yaml is served.
func (m *Module) Routes(r chi.Router) {
	HandlerWithOptions(m.h, ChiServerOptions{
		BaseRouter: r,
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			httpx.WriteError(w, r, httpx.BadRequest(err.Error()))
		},
	})
}
