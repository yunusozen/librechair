package review

// TEMPORARY stub so the build stays green while phase 6 is implemented. Delete when implemented.

import (
	"net/http"

	"github.com/librechair/librechair/internal/platform/httpx"
)

func (h *handler) GetReviewsForAuthors(w http.ResponseWriter, r *http.Request, submissionId SubmissionId) {
	httpx.WriteError(w, r, httpx.NewError(http.StatusNotImplemented, "not_implemented", "Not implemented yet."))
}
