package conference

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/librechair/librechair/internal/platform/authz"
	"github.com/librechair/librechair/internal/platform/httpx"
)

type Module struct {
	Service *Service
	h       *handler
}

func NewModule(svc *Service) *Module {
	return &Module{Service: svc, h: &handler{svc: svc}}
}

// Resolver exposes conference role checks to other modules.
func (m *Module) Resolver() authz.Resolver { return m.Service }

// rateLimited reports endpoints that send email or accept guessable tokens.
func rateLimited(r *http.Request) bool {
	return strings.HasPrefix(r.URL.Path, "/api/invitations/") ||
		(r.Method == http.MethodPost && r.URL.Path == "/api/conference-requests")
}

// Routes mounts the generated router, so every operation in api/conference.yaml is served.
func (m *Module) Routes(r chi.Router) {
	limit := httpx.RateLimit(20, 10)
	HandlerWithOptions(m.h, ChiServerOptions{
		BaseRouter: r,
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			httpx.WriteError(w, r, httpx.BadRequest(err.Error()))
		},
		Middlewares: []MiddlewareFunc{func(next http.Handler) http.Handler {
			limited := limit(next)
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if rateLimited(r) {
					limited.ServeHTTP(w, r)
					return
				}
				next.ServeHTTP(w, r)
			})
		}},
	})
}
