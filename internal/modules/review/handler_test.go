package review_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

func (e *env) router() http.Handler {
	r := chi.NewRouter()
	e.mod.Routes(r)
	return r
}

func do(h http.Handler, ctx context.Context, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body)).WithContext(ctx)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHandlerDownloadAndErrors(t *testing.T) {
	e := setup(t)
	w := e.world()
	ref := e.assign(w, w.p1.Id, w.r1.ID)
	h := e.router()

	rec := do(h, w.r1Ctx, http.MethodGet, "/api/review-assignments/"+ref.Id.String(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("workspace: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "Ayse") || !strings.Contains(rec.Body.String(), `"authors":null`) {
		t.Fatalf("double-blind JSON: %s", rec.Body)
	}
	var ws struct {
		Files []struct{ Id string } `json:"files"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &ws)
	rec = do(h, w.r1Ctx, http.MethodGet, "/api/review-assignments/"+ref.Id.String()+"/files/"+ws.Files[0].Id, "")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Disposition") != `attachment; filename="ICAI2027_paper_1.pdf"` ||
		rec.Header().Get("Cache-Control") != "private, no-store" || !bytes.Equal(rec.Body.Bytes(), pdfBytes) {
		t.Fatalf("download: %d %v", rec.Code, rec.Header())
	}
	if rec := do(h, w.r2Ctx, http.MethodGet, "/api/review-assignments/"+ref.Id.String()+"/files/"+ws.Files[0].Id, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("other reviewer download: %d", rec.Code)
	}
	// validation errors use camelCase field keys
	rec = do(h, w.r1Ctx, http.MethodPut, "/api/review-assignments/"+ref.Id.String()+"/review",
		`{"summary":"","strengths":"","weaknesses":"","commentsToAuthors":"","confidentialComments":"","aiDraftUsed":false,"submit":true}`)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"commentsToAuthors"`) || !strings.Contains(rec.Body.String(), `"overallScore"`) {
		t.Fatalf("validation: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, w.outsiderCtx, http.MethodGet, "/api/conferences/"+w.c.slug+"/review/papers", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("outsider: %d", rec.Code)
	}
	if rec := do(h, w.r1Ctx, http.MethodPut, "/api/conferences/"+w.c.slug+"/review/papers/"+w.p1.Id.String()+"/bid", `{"preference":"eager"}`); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), "bidding_closed") {
		t.Fatalf("bid closed: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, e.chairCtx, http.MethodPost, "/api/conferences/"+w.c.slug+"/review/auto-assign", `{"dryRun":true}`); rec.Code != http.StatusOK {
		t.Fatalf("auto-assign: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, e.chairCtx, http.MethodDelete, "/api/review-assignments/"+ref.Id.String()+"/manage?force=false", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("unassign: %d %s", rec.Code, rec.Body)
	}
}
