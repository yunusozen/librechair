package identity

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/riverqueue/river"

	"github.com/librechair/librechair/internal/platform/auth"
	"github.com/librechair/librechair/internal/platform/httpx"
	"github.com/librechair/librechair/internal/platform/queue"
)

type Module struct {
	Service *Service
	h       *handler
}

func NewModule(svc *Service, q *queue.Queue, secureCookies bool) *Module {
	river.AddWorker(q.Workers, &cleanupWorker{svc: svc})
	q.Every(6*time.Hour, func() river.JobArgs { return cleanupArgs{} })
	return &Module{Service: svc, h: &handler{svc: svc, secureCookies: secureCookies}}
}

// SessionMiddleware attaches the signed-in user (if any) to the request context.
func (m *Module) SessionMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
			if u, err := m.Service.SessionUser(r.Context(), c.Value); err == nil {
				r = r.WithContext(auth.WithUser(r.Context(), u))
			}
		}
		next.ServeHTTP(w, r)
	})
}

// rateLimited lists credential and email-sending endpoints that get brute-force protection.
var rateLimited = map[string]bool{
	"/api/auth/login": true, "/api/auth/signup": true, "/api/auth/password/forgot": true,
	"/api/auth/password/reset": true, "/api/auth/resend-verification": true,
	"/api/auth/verify-email": true, "/api/auth/password/change": true,
}

// Routes mounts the generated router, so every operation in api/identity.yaml is served.
func (m *Module) Routes(r chi.Router) {
	limit := httpx.RateLimit(20, 10)
	HandlerWithOptions(m.h, ChiServerOptions{
		BaseRouter:       r,
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) { httpx.WriteError(w, r, httpx.BadRequest(err.Error())) },
		Middlewares: []MiddlewareFunc{func(next http.Handler) http.Handler {
			limited := limit(next)
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if rateLimited[r.URL.Path] {
					limited.ServeHTTP(w, r)
					return
				}
				next.ServeHTTP(w, r)
			})
		}},
	})
}

type cleanupArgs struct{}

func (cleanupArgs) Kind() string { return "identity_cleanup_sessions" }

type cleanupWorker struct {
	river.WorkerDefaults[cleanupArgs]
	svc *Service
}

func (w *cleanupWorker) Work(ctx context.Context, _ *river.Job[cleanupArgs]) error {
	if err := w.svc.q.DeleteExpiredSessions(ctx); err != nil {
		return err
	}
	slog.Debug("expired sessions cleaned")
	return nil
}
