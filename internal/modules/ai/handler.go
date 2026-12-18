package ai

import (
	"net/http"
	"path/filepath"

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

func (h *handler) ChairGetFormatRules(w http.ResponseWriter, r *http.Request, slug Slug) {
	out, err := h.svc.GetFormatRules(r.Context(), slug)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) ChairSetFormatRules(w http.ResponseWriter, r *http.Request, slug Slug) {
	var body ChairSetFormatRulesJSONBody
	if err := httpx.Decode(r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.svc.SetFormatRules(r.Context(), slug, body.Rules)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) ChairSetFormatTemplate(w http.ResponseWriter, r *http.Request, slug Slug, params ChairSetFormatTemplateParams) {
	name := ""
	if params.Name != nil {
		name = filepath.Base(*params.Name)
	}
	out, err := h.svc.SetFormatTemplate(r.Context(), slug, name, r.Body)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) ChairDeleteFormatTemplate(w http.ResponseWriter, r *http.Request, slug Slug) {
	if err := h.svc.DeleteFormatTemplate(r.Context(), slug); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) ChairListFormatChecks(w http.ResponseWriter, r *http.Request, slug Slug) {
	out, err := h.svc.ListFormatChecks(r.Context(), slug)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) ChairCheckAllFormats(w http.ResponseWriter, r *http.Request, slug Slug) {
	n, err := h.svc.CheckAllFormats(r.Context(), slug)
	reply(w, r, http.StatusOK, map[string]int{"queued": n}, err)
}

func (h *handler) ChairGetFormatCheck(w http.ResponseWriter, r *http.Request, slug Slug, submissionId SubmissionId) {
	out, err := h.svc.GetFormatCheck(r.Context(), slug, submissionId)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) ChairRerunFormatCheck(w http.ResponseWriter, r *http.Request, slug Slug, submissionId SubmissionId) {
	if err := h.svc.RerunFormatCheck(r.Context(), slug, submissionId); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}
