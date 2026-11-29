package submission

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/librechair/librechair/internal/platform/httpx"
)

type Module struct {
	Service *Service
	h       *handler
}

func NewModule(svc *Service) *Module {
	return &Module{Service: svc, h: &handler{svc: svc}}
}

// Routes mounts the generated router, so every operation in api/submission.yaml is served.
func (m *Module) Routes(r chi.Router) {
	HandlerWithOptions(m.h, ChiServerOptions{
		BaseRouter: r,
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			httpx.WriteError(w, r, httpx.BadRequest(err.Error()))
		},
	})
}
