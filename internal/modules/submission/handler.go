package submission

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"strconv"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/librechair/librechair/internal/platform/httpx"
)

// multipartMemory is how much of a multipart body is kept in memory; larger parts spill to temp files.
const multipartMemory = 4 << 20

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

// parseMultipart limits the body to limit bytes and parses it; the caller must call cleanup.
func parseMultipart(w http.ResponseWriter, r *http.Request, limit int64) (cleanup func(), err error) {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	if err := r.ParseMultipartForm(multipartMemory); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return nil, httpx.NewError(http.StatusRequestEntityTooLarge, "file_too_large",
				"The upload is too large. The maximum file size is "+strconv.FormatInt(limit/bytesPerMB-uploadSlackMB, 10)+" MB.")
		}
		return nil, httpx.BadRequest("Expected a multipart/form-data upload.")
	}
	return func() { _ = r.MultipartForm.RemoveAll() }, nil
}

// formFile returns the uploaded part name, or nil when it is missing. Close the returned file.
func formFile(r *http.Request, name string) (*Upload, multipart.File, error) {
	f, hdr, err := r.FormFile(name)
	if errors.Is(err, http.ErrMissingFile) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, httpx.BadRequest("Could not read the uploaded file.")
	}
	return &Upload{Name: hdr.Filename, Size: hdr.Size, Body: f}, f, nil
}

func (h *handler) GetSubmissionSettings(w http.ResponseWriter, r *http.Request, slug Slug) {
	out, err := h.svc.Settings(r.Context(), slug)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) ChairListSubmissions(w http.ResponseWriter, r *http.Request, slug Slug, params ChairListSubmissionsParams) {
	out, err := h.svc.ChairList(r.Context(), slug, params.Status)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) CreateSubmission(w http.ResponseWriter, r *http.Request, slug Slug) {
	limit, err := h.svc.CreateLimit(r.Context(), slug)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	cleanup, err := parseMultipart(w, r, limit)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	defer cleanup()
	var in SubInput
	dec := json.NewDecoder(bytes.NewReader([]byte(r.FormValue("data"))))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		httpx.WriteError(w, r, httpx.BadRequest("The data part must be a JSON submission: "+err.Error()))
		return
	}
	paper, f, err := formFile(r, "paper")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if f != nil {
		defer f.Close()
	}
	out, err := h.svc.Create(r.Context(), slug, in, paper)
	reply(w, r, http.StatusCreated, out, err)
}

func (h *handler) ListMySubmissions(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.ListMine(r.Context())
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) GetSubmission(w http.ResponseWriter, r *http.Request, submissionId SubmissionId) {
	out, err := h.svc.Get(r.Context(), submissionId)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) UpdateSubmission(w http.ResponseWriter, r *http.Request, submissionId SubmissionId) {
	var in SubInput
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.svc.Update(r.Context(), submissionId, in)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) WithdrawSubmission(w http.ResponseWriter, r *http.Request, submissionId SubmissionId) {
	out, err := h.svc.Withdraw(r.Context(), submissionId)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) UploadSubmissionFile(w http.ResponseWriter, r *http.Request, submissionId SubmissionId) {
	limit, err := h.svc.UploadLimit(r.Context(), submissionId)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	cleanup, err := parseMultipart(w, r, limit)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	defer cleanup()
	up, f, err := formFile(r, "file")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if f != nil {
		defer f.Close()
	}
	out, err := h.svc.Upload(r.Context(), submissionId, r.FormValue("kind"), up)
	reply(w, r, http.StatusCreated, out, err)
}

func (h *handler) DownloadSubmissionFile(w http.ResponseWriter, r *http.Request, submissionId SubmissionId, fileId openapi_types.UUID) {
	d, err := h.svc.Open(r.Context(), submissionId, fileId)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	defer d.Body.Close()
	hd := w.Header()
	hd.Set("Content-Type", d.ContentType)
	hd.Set("Content-Length", strconv.FormatInt(d.Size, 10))
	hd.Set("Content-Disposition", `attachment; filename="`+d.Filename+`"`)
	hd.Set("Cache-Control", "private, no-store")
	hd.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	if _, err := io.Copy(w, d.Body); err != nil {
		slog.WarnContext(r.Context(), "submission: download interrupted", "file", fileId, "err", err)
	}
}

// ---------- decisions ----------

func (h *handler) ChairListDecisions(w http.ResponseWriter, r *http.Request, slug Slug) {
	out, err := h.svc.ListDecisions(r.Context(), slug)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) ChairSetDecisions(w http.ResponseWriter, r *http.Request, slug Slug) {
	var in ChairSetDecisionsJSONRequestBody
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items := make([]DecisionInput, 0, len(in.Items))
	for _, it := range in.Items {
		items = append(items, DecisionInput{SubmissionID: it.SubmissionId, Decision: string(it.Decision), Note: it.Note})
	}
	out, err := h.svc.SetDecisions(r.Context(), slug, items)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) ChairNotifyDecisions(w http.ResponseWriter, r *http.Request, slug Slug) {
	var in ChairNotifyDecisionsJSONRequestBody
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	notified, skipped, err := h.svc.NotifyDecisions(r.Context(), slug, in.SubmissionIds)
	reply(w, r, http.StatusOK, map[string]int{"notified": notified, "skipped": skipped}, err)
}

func (h *handler) ChairMarkPresented(w http.ResponseWriter, r *http.Request, slug Slug) {
	var in ChairMarkPresentedJSONRequestBody
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	n, err := h.svc.MarkPresented(r.Context(), slug, in.SubmissionIds, in.Presented)
	reply(w, r, http.StatusOK, map[string]int{"updated": n}, err)
}

func (h *handler) ListConferenceDirectory(w http.ResponseWriter, r *http.Request, slug Slug) {
	out, err := h.svc.ConferenceDirectory(r.Context(), slug)
	w.Header().Set("Cache-Control", "no-store")
	reply(w, r, http.StatusOK, out, err)
}
