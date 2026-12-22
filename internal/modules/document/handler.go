package document

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/librechair/librechair/internal/platform/events"
	"github.com/librechair/librechair/internal/platform/httpx"
)

type Module struct {
	Service *Service
	h       *handler
}

func NewModule(svc *Service, bus *events.Bus) *Module {
	subscribe(svc, bus)
	return &Module{Service: svc, h: &handler{svc: svc, publicLimit: httpx.RateLimit(60, 30)}}
}

// Routes mounts the generated router, so every operation in api/document.yaml is served.
func (m *Module) Routes(r chi.Router) {
	HandlerWithOptions(m.h, ChiServerOptions{
		BaseRouter: r,
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			httpx.WriteError(w, r, httpx.BadRequest(err.Error()))
		},
	})
}

type handler struct {
	svc         *Service
	publicLimit func(http.Handler) http.Handler // per-IP limit for the unauthenticated endpoints
}

var _ ServerInterface = (*handler)(nil)

func reply(w http.ResponseWriter, r *http.Request, status int, v any, err error) {
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, status, v)
}

func noContent(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func writePDF(w http.ResponseWriter, r *http.Request, b []byte, err error) {
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(b)
}

func (h *handler) ListDocumentTemplates(w http.ResponseWriter, r *http.Request, slug Slug) {
	out, err := h.svc.ListTemplates(r.Context(), slug)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) SaveDocumentTemplate(w http.ResponseWriter, r *http.Request, slug Slug, kind Kind) {
	var in DocTemplateInput
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.svc.SaveTemplate(r.Context(), slug, kind, in)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) ResetDocumentTemplate(w http.ResponseWriter, r *http.Request, slug Slug, kind Kind) {
	noContent(w, r, h.svc.ResetTemplate(r.Context(), slug, kind))
}

func (h *handler) PreviewDocumentTemplate(w http.ResponseWriter, r *http.Request, slug Slug, kind Kind) {
	var in DocTemplateInput
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.svc.PreviewTemplate(r.Context(), slug, kind, in)
	writePDF(w, r, out, err)
}

func (h *handler) GetDocumentAsset(w http.ResponseWriter, r *http.Request, slug Slug, kind Kind, asset Asset) {
	b, ct, err := h.svc.GetAsset(r.Context(), slug, kind, asset)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.Header().Set("Cache-Control", "private, no-store")
	_, _ = w.Write(b)
}

func (h *handler) UploadDocumentAsset(w http.ResponseWriter, r *http.Request, slug Slug, kind Kind, asset Asset) {
	r.Body = http.MaxBytesReader(w, r.Body, MaxAssetBytes+64<<10)
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			httpx.WriteError(w, r, errAssetTooLarge)
			return
		}
		httpx.WriteError(w, r, httpx.BadRequest("Expected a multipart/form-data upload with a file part."))
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	f, _, err := r.FormFile("file")
	if err != nil {
		httpx.WriteError(w, r, httpx.Validation(map[string]string{"file": "Choose an image to upload."}))
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxAssetBytes+1))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	noContent(w, r, h.svc.UploadAsset(r.Context(), slug, kind, asset, data))
}

func (h *handler) DeleteDocumentAsset(w http.ResponseWriter, r *http.Request, slug Slug, kind Kind, asset Asset) {
	noContent(w, r, h.svc.DeleteAsset(r.Context(), slug, kind, asset))
}

func (h *handler) ListIssuedDocuments(w http.ResponseWriter, r *http.Request, slug Slug, params ListIssuedDocumentsParams) {
	out, err := h.svc.ListIssued(r.Context(), slug, params.Kind)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) IssueAcceptanceLetters(w http.ResponseWriter, r *http.Request, slug Slug) {
	var in DocIssueInput
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.svc.IssueLetters(r.Context(), slug, in)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) IssueCertificates(w http.ResponseWriter, r *http.Request, slug Slug) {
	var in DocIssueInput
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.svc.IssueCertificates(r.Context(), slug, in)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) IssueCommitteeCertificates(w http.ResponseWriter, r *http.Request, slug Slug) {
	var in DocCommitteeIssueInput
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.svc.IssueCommitteeCertificates(r.Context(), slug, in)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) IssueStatement(w http.ResponseWriter, r *http.Request, slug Slug) {
	out, err := h.svc.IssueStatement(r.Context(), slug)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) RevokeDocument(w http.ResponseWriter, r *http.Request, documentId DocumentId) {
	noContent(w, r, h.svc.Revoke(r.Context(), documentId))
}

func (h *handler) ResendDocument(w http.ResponseWriter, r *http.Request, documentId DocumentId) {
	noContent(w, r, h.svc.Resend(r.Context(), documentId))
}

func (h *handler) ListSubmissionDocuments(w http.ResponseWriter, r *http.Request, submissionId openapi_types.UUID) {
	out, err := h.svc.ListForSubmission(r.Context(), submissionId)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) VerifyDocument(w http.ResponseWriter, r *http.Request, token Token) {
	h.publicLimit(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out, err := h.svc.Verify(r.Context(), token)
		reply(w, r, http.StatusOK, out, err)
	})).ServeHTTP(w, r)
}

func (h *handler) DownloadPublicDocument(w http.ResponseWriter, r *http.Request, token Token) {
	h.publicLimit(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rc, name, err := h.svc.Download(r.Context(), token)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		defer rc.Close()
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", `inline; filename="`+name+`"`)
		w.Header().Set("Cache-Control", "private, no-store")
		if _, err := io.Copy(w, rc); err != nil {
			slog.WarnContext(r.Context(), "document: download interrupted", "err", err)
		}
	})).ServeHTTP(w, r)
}
