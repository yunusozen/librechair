package ai

import (
	"net/http"

	"github.com/librechair/librechair/internal/platform/httpx"
)

type handler struct {
	svc *Service
}

var _ ServerInterface = (*handler)(nil)

func reply(w http.ResponseWriter, r *http.Request, status int, v any, err error) {
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, status, v)
}

func (h *handler) ChairListAnalyses(w http.ResponseWriter, r *http.Request, slug Slug) {
	out, err := h.svc.List(r.Context(), slug)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) ChairGetAnalysis(w http.ResponseWriter, r *http.Request, slug Slug, submissionId SubmissionId) {
	out, err := h.svc.Get(r.Context(), slug, submissionId)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) ChairRerunAnalysis(w http.ResponseWriter, r *http.Request, slug Slug, submissionId SubmissionId) {
	if err := h.svc.Rerun(r.Context(), slug, submissionId); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (h *handler) ChairAnalyzeAll(w http.ResponseWriter, r *http.Request, slug Slug) {
	n, err := h.svc.AnalyzeAll(r.Context(), slug)
	reply(w, r, http.StatusOK, map[string]int{"queued": n}, err)
}
