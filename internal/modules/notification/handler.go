package notification

import (
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/librechair/librechair/internal/platform/httpx"
)

type handler struct{ svc *Service }

var _ ServerInterface = (*handler)(nil)

func reply(w http.ResponseWriter, r *http.Request, status int, v any, err error) {
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, status, v)
}

func (h *handler) ListEmailTemplates(w http.ResponseWriter, r *http.Request, slug Slug) {
	out, err := h.svc.ListTemplates(r.Context(), slug)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) SaveEmailTemplate(w http.ResponseWriter, r *http.Request, slug Slug, key string) {
	var in MailTemplateInput
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.svc.SaveTemplate(r.Context(), slug, key, in)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) ResetEmailTemplate(w http.ResponseWriter, r *http.Request, slug Slug, key string) {
	if err := h.svc.ResetTemplate(r.Context(), slug, key); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (h *handler) PreviewEmailTemplate(w http.ResponseWriter, r *http.Request, slug Slug, key string) {
	var in MailTemplateInput
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.svc.PreviewTemplate(r.Context(), slug, key, in)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) SendBulkEmail(w http.ResponseWriter, r *http.Request, slug Slug) {
	var in SendBulkEmailJSONBody
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.svc.SendBulk(r.Context(), slug, in)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) ListConferenceEmails(w http.ResponseWriter, r *http.Request, slug Slug, params ListConferenceEmailsParams) {
	out, err := h.svc.ListEmails(r.Context(), slug, params)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) GetConferenceEmail(w http.ResponseWriter, r *http.Request, slug Slug, emailId openapi_types.UUID) {
	out, err := h.svc.GetEmail(r.Context(), slug, emailId)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) GetAnnouncementStatus(w http.ResponseWriter, r *http.Request, slug Slug) {
	out, err := h.svc.AnnouncementStatus(r.Context(), slug)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) Unsubscribe(w http.ResponseWriter, r *http.Request, token string) {
	if err := h.svc.Unsubscribe(r.Context(), token); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.NoContent(w)
}
