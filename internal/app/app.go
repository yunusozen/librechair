// Package app wires platform services and modules together.
package app

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/librechair/librechair/internal/modules/ai"
	"github.com/librechair/librechair/internal/modules/conference"
	"github.com/librechair/librechair/internal/modules/document"
	"github.com/librechair/librechair/internal/modules/identity"
	"github.com/librechair/librechair/internal/modules/notification"
	"github.com/librechair/librechair/internal/modules/review"
	"github.com/librechair/librechair/internal/modules/submission"
	"github.com/librechair/librechair/internal/platform/auth"
	"github.com/librechair/librechair/internal/platform/config"
	"github.com/librechair/librechair/internal/platform/events"
	"github.com/librechair/librechair/internal/platform/httpx"
	"github.com/librechair/librechair/internal/platform/mailer"
	"github.com/librechair/librechair/internal/platform/pdf"
	"github.com/librechair/librechair/internal/platform/queue"
	"github.com/librechair/librechair/internal/platform/storage"
)

type App struct {
	Cfg        config.Config
	Pool       *pgxpool.Pool
	Queue      *queue.Queue
	Bus        *events.Bus
	Identity   *identity.Module
	Conference *conference.Module
	Notify     *notification.Module
	Submission *submission.Module
	Review     *review.Module
	AI         *ai.Module
	Document   *document.Module
	Storage    storage.Storage
}

// New builds every module. work=true lets this process execute background jobs.
func New(cfg config.Config, pool *pgxpool.Pool, work bool) (*App, error) {
	q := queue.New()
	bus := events.NewBus(q)
	store, err := storage.NewLocal(cfg.StorageDir)
	if err != nil {
		return nil, err
	}
	a := &App{Cfg: cfg, Pool: pool, Queue: q, Bus: bus, Storage: store}
	a.Identity = identity.NewModule(identity.NewService(pool, bus, cfg.SessionTTL), q, cfg.SecureCookies)
	a.Conference = conference.NewModule(conference.NewService(pool, bus, a.Identity.Service, cfg))
	a.Submission = submission.NewModule(submission.NewService(pool, bus, a.Conference.Service, a.Conference.Resolver(), a.Identity.Service, store))
	a.Review = review.NewModule(review.NewService(pool, bus, a.Conference.Service, a.Submission.Service, a.Conference.Resolver(), a.Identity.Service), q, bus)
	analyzer, aiOpts := ai.AnalyzerFromConfig(cfg)
	a.AI = ai.NewModule(ai.NewService(pool, q, a.Conference.Service, a.Submission.Service, a.Conference.Resolver(), analyzer, aiOpts), q, bus)
	a.Review.Service.SetAIReader(a.AI.Service)
	a.Submission.Service.SetConflictChecker(a.Review.Service)
	a.AI.Service.SetConflictChecker(a.Review.Service)
	mainMailer := mailer.New(cfg)
	notifySvc := notification.NewService(pool, q, mainMailer, cfg)
	notifySvc.SetAnnouncementMailer(mailer.NewAnnouncer(cfg, mainMailer))
	a.Notify = notification.NewModule(notifySvc, q, bus)
	a.Notify.Service.SetDeps(notification.Deps{Conferences: a.Conference.Service, Resolver: a.Conference.Resolver(),
		Submissions: a.Submission.Service, People: a.Identity.Service})
	a.Notify.Service.SetReviews(a.Review.Service)
	a.Document = document.NewModule(document.NewService(pool, store, pdf.New(cfg), a.Conference.Service, a.Conference.Resolver(),
		a.Submission.Service, a.Identity.Service, a.Notify.Service, cfg), bus)
	a.Notify.Service.SetAttachments(a.Document.Service)

	if err := q.Build(pool, work, slog.Default()); err != nil {
		return nil, err
	}
	return a, nil
}

// Router serves the JSON API under /api and the React SPA for everything else.
func (a *App) Router(spa fs.FS) http.Handler {
	r := chi.NewRouter()
	r.Use(httpx.Recover, httpx.SecurityHeaders)

	// API: modules register full paths (/api/...) as written in their OpenAPI specs.
	r.Group(func(api chi.Router) {
		api.Use(httpx.Logger, auth.CSRF(a.Cfg.SecureCookies), a.Identity.SessionMiddleware)
		api.Get("/api/health", func(w http.ResponseWriter, r *http.Request) {
			if err := a.Pool.Ping(r.Context()); err != nil {
				httpx.WriteError(w, r, err)
				return
			}
			httpx.JSON(w, 200, map[string]string{"status": "ok"})
		})
		a.Identity.Routes(api)
		a.Conference.Routes(api)
		a.Submission.Routes(api)
		a.Review.Routes(api)
		a.AI.Routes(api)
		a.Notify.Routes(api)
		a.Document.Routes(api)
		api.HandleFunc("/api/*", func(w http.ResponseWriter, r *http.Request) { httpx.WriteError(w, r, httpx.ErrNotFound) })
	})

	// RFC 8058 one-click unsubscribe (List-Unsubscribe-Post); mail providers post without cookies, so
	// this is outside the CSRF-protected API group. GET /unsubscribe/{token} is the SPA page.
	r.With(httpx.Logger).Post("/unsubscribe/{token}", a.Notify.OneClickUnsubscribe)

	r.Handle("/*", spaHandler(spa))
	return r
}

// spaCSP restricts what the React app may load: own scripts only, Google Fonts, data/blob images,
// blob frames (PDF previews), no plugins, no framing by other sites.
const spaCSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; " +
	"font-src 'self' https://fonts.gstatic.com; img-src 'self' data: blob:; frame-src 'self' blob:; " +
	"connect-src 'self'; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'"

// spaHandler serves built assets and falls back to index.html for client-side routes.
func spaHandler(spa fs.FS) http.Handler {
	files := http.FileServerFS(spa)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p != "" {
			if f, err := spa.Open(p); err == nil {
				f.Close()
				if strings.HasPrefix(p, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		index, err := fs.ReadFile(spa, "index.html")
		if err != nil {
			http.Error(w, "Frontend not built. Run `make web-build`, or use the Vite dev server (make web-dev).", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Security-Policy", spaCSP)
		_, _ = w.Write(index)
	})
}

func (a *App) StartWorker(ctx context.Context) error { return a.Queue.Start(ctx) }
func (a *App) StopWorker(ctx context.Context) error  { return a.Queue.Stop(ctx) }
