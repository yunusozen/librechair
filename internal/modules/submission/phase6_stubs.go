package submission

// TEMPORARY stubs so the build stays green while phase 6 is implemented. Delete when implemented.

import (
	"net/http"

	"github.com/librechair/librechair/internal/platform/httpx"
)

var errNotImplemented = httpx.NewError(http.StatusNotImplemented, "not_implemented", "Not implemented yet.")

func (h *handler) ChairListDecisions(w http.ResponseWriter, r *http.Request, slug Slug) {
	httpx.WriteError(w, r, errNotImplemented)
}
func (h *handler) ChairSetDecisions(w http.ResponseWriter, r *http.Request, slug Slug) {
	httpx.WriteError(w, r, errNotImplemented)
}
func (h *handler) ChairNotifyDecisions(w http.ResponseWriter, r *http.Request, slug Slug) {
	httpx.WriteError(w, r, errNotImplemented)
}
func (h *handler) ChairMarkPresented(w http.ResponseWriter, r *http.Request, slug Slug) {
	httpx.WriteError(w, r, errNotImplemented)
}
