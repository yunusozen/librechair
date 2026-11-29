package review

import (
	"io"
	"log/slog"
	"net/http"
	"strconv"

	openapi_types "github.com/oapi-codegen/runtime/types"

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

func noContent(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.NoContent(w)
}

// decode reads a JSON body; on failure it writes the error and returns false.
func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := httpx.Decode(r, dst); err != nil {
		httpx.WriteError(w, r, err)
		return false
	}
	return true
}

// ---------- reviewer ----------

func (h *handler) ListMyReviewAssignments(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.ListMine(r.Context())
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) GetReviewerHome(w http.ResponseWriter, r *http.Request, slug Slug) {
	out, err := h.svc.Home(r.Context(), slug)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) ListPapersForBidding(w http.ResponseWriter, r *http.Request, slug Slug) {
	out, err := h.svc.BiddingList(r.Context(), slug)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) SetBid(w http.ResponseWriter, r *http.Request, slug Slug, submissionId SubmissionId) {
	var in SetBidJSONRequestBody
	if decode(w, r, &in) {
		noContent(w, r, h.svc.SetBid(r.Context(), slug, submissionId, in.Preference))
	}
}

func (h *handler) DeclareConflict(w http.ResponseWriter, r *http.Request, slug Slug, submissionId SubmissionId) {
	var in DeclareConflictJSONRequestBody
	if decode(w, r, &in) {
		noContent(w, r, h.svc.DeclareConflict(r.Context(), slug, submissionId, in.Conflict, in.Reason))
	}
}

func (h *handler) GetReviewWorkspace(w http.ResponseWriter, r *http.Request, assignmentId AssignmentId) {
	out, err := h.svc.Workspace(r.Context(), assignmentId)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) RespondToAssignment(w http.ResponseWriter, r *http.Request, assignmentId AssignmentId) {
	var in RespondToAssignmentJSONRequestBody
	if decode(w, r, &in) {
		out, err := h.svc.Respond(r.Context(), assignmentId, in.Accept, in.Reason)
		reply(w, r, http.StatusOK, out, err)
	}
}

func (h *handler) SaveReview(w http.ResponseWriter, r *http.Request, assignmentId AssignmentId) {
	var in SaveReviewJSONRequestBody
	if decode(w, r, &in) {
		out, err := h.svc.SaveReview(r.Context(), assignmentId, in)
		reply(w, r, http.StatusOK, out, err)
	}
}

func (h *handler) DownloadReviewFile(w http.ResponseWriter, r *http.Request, assignmentId AssignmentId, fileId openapi_types.UUID) {
	d, err := h.svc.Download(r.Context(), assignmentId, fileId)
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
		slog.WarnContext(r.Context(), "review: download interrupted", "file", fileId, "err", err)
	}
}

func (h *handler) ListDiscussion(w http.ResponseWriter, r *http.Request, slug Slug, submissionId SubmissionId) {
	out, err := h.svc.ListDiscussion(r.Context(), slug, submissionId)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) PostDiscussionComment(w http.ResponseWriter, r *http.Request, slug Slug, submissionId SubmissionId) {
	var in PostDiscussionCommentJSONRequestBody
	if decode(w, r, &in) {
		out, err := h.svc.PostComment(r.Context(), slug, submissionId, in.Body)
		reply(w, r, http.StatusCreated, out, err)
	}
}

// ---------- chair ----------

func (h *handler) ChairReviewOverview(w http.ResponseWriter, r *http.Request, slug Slug) {
	out, err := h.svc.Overview(r.Context(), slug)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) ChairAssignmentData(w http.ResponseWriter, r *http.Request, slug Slug) {
	out, err := h.svc.AssignmentData(r.Context(), slug)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) ChairAssignReviewer(w http.ResponseWriter, r *http.Request, slug Slug) {
	var in ChairAssignReviewerJSONRequestBody
	if decode(w, r, &in) {
		out, err := h.svc.Assign(r.Context(), slug, in.SubmissionId, in.ReviewerId, in.DueAt)
		reply(w, r, http.StatusCreated, out, err)
	}
}

func (h *handler) ChairAutoAssign(w http.ResponseWriter, r *http.Request, slug Slug) {
	var in ChairAutoAssignJSONRequestBody
	if decode(w, r, &in) {
		out, err := h.svc.AutoAssign(r.Context(), slug, in.DryRun, in.ReviewersPerPaper)
		reply(w, r, http.StatusOK, out, err)
	}
}

func (h *handler) ChairSetConflict(w http.ResponseWriter, r *http.Request, slug Slug) {
	var in ChairSetConflictJSONRequestBody
	if decode(w, r, &in) {
		noContent(w, r, h.svc.SetConflict(r.Context(), slug, in.SubmissionId, in.UserId, in.Conflict, in.Reason))
	}
}

func (h *handler) ChairPaperReviews(w http.ResponseWriter, r *http.Request, slug Slug, submissionId SubmissionId) {
	out, err := h.svc.PaperReviews(r.Context(), slug, submissionId)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) ChairUnassign(w http.ResponseWriter, r *http.Request, assignmentId AssignmentId, params ChairUnassignParams) {
	noContent(w, r, h.svc.Unassign(r.Context(), assignmentId, params.Force != nil && *params.Force))
}

func (h *handler) ChairUpdateAssignment(w http.ResponseWriter, r *http.Request, assignmentId AssignmentId) {
	var in ChairUpdateAssignmentJSONRequestBody
	if decode(w, r, &in) {
		noContent(w, r, h.svc.UpdateAssignment(r.Context(), assignmentId, in.DueAt))
	}
}

func (h *handler) ChairRemindReviewer(w http.ResponseWriter, r *http.Request, assignmentId AssignmentId) {
	noContent(w, r, h.svc.Remind(r.Context(), assignmentId))
}

// ---------- authors ----------

func (h *handler) GetReviewsForAuthors(w http.ResponseWriter, r *http.Request, submissionId SubmissionId) {
	out, err := h.svc.ReviewsForAuthors(r.Context(), submissionId)
	reply(w, r, http.StatusOK, out, err)
}
