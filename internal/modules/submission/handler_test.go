package submission_test

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/librechair/librechair/internal/modules/submission"
)

func (e *env) router() http.Handler {
	r := chi.NewRouter()
	submission.NewModule(e.svc).Routes(r)
	return r
}

// multipartBody builds a form with the given text fields and one file part.
func multipartBody(t *testing.T, fields map[string]string, fileField, fileName string, content []byte) (*bytes.Buffer, string) {
	t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for k, v := range fields {
		_ = w.WriteField(k, v)
	}
	fw, err := w.CreateFormFile(fileField, fileName)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(content)
	_ = w.Close()
	return &b, w.FormDataContentType()
}

func do(h http.Handler, ctx context.Context, method, path string, body *bytes.Buffer, contentType string) *httptest.ResponseRecorder {
	if body == nil {
		body = &bytes.Buffer{}
	}
	req := httptest.NewRequest(method, path, body).WithContext(ctx)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var out struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out.Error.Code
}

func TestHandlerCreateAndDownload(t *testing.T) {
	e := setup(t)
	c := e.newConf("icai-2027")
	ctx, _ := e.user("sub@example.org", "Sam", false)
	h := e.router()
	data, _ := json.Marshal(validInput(c))

	body, ct := multipartBody(t, map[string]string{"data": string(data)}, "paper", "paper.pdf", pdfBytes)
	rec := do(h, ctx, http.MethodPost, "/api/conferences/icai-2027/submissions", body, ct)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	var d submission.SubDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil || d.Number != 1 || len(d.Files) != 1 {
		t.Fatalf("create body: %+v %v", d, err)
	}

	// non-PDF -> 422 on paper; malformed data -> 400
	body, ct = multipartBody(t, map[string]string{"data": string(data)}, "paper", "paper.pdf", []byte("<html>"))
	if rec := do(h, ctx, http.MethodPost, "/api/conferences/icai-2027/submissions", body, ct); rec.Code != http.StatusUnprocessableEntity || !bytes.Contains(rec.Body.Bytes(), []byte(`"paper"`)) {
		t.Fatalf("non-pdf: %d %s", rec.Code, rec.Body)
	}
	body, ct = multipartBody(t, map[string]string{"data": "{"}, "paper", "paper.pdf", pdfBytes)
	if rec := do(h, ctx, http.MethodPost, "/api/conferences/icai-2027/submissions", body, ct); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad data: %d %s", rec.Code, rec.Body)
	}

	// body over the limit (1 MB + 1 MB slack) -> 413 before the body is processed
	e.exec(`UPDATE conferences SET max_upload_mb = 1 WHERE slug = $1`, c.slug)
	big := append(append([]byte{}, pdfBytes...), make([]byte, 3<<20)...)
	body, ct = multipartBody(t, map[string]string{"data": string(data)}, "paper", "big.pdf", big)
	if rec := do(h, ctx, http.MethodPost, "/api/conferences/icai-2027/submissions", body, ct); rec.Code != http.StatusRequestEntityTooLarge || errorCode(t, rec) != "file_too_large" {
		t.Fatalf("too large: %d %s", rec.Code, rec.Body)
	}
	// a file just over the file limit but inside the slack is rejected by the service
	body, ct = multipartBody(t, map[string]string{"kind": "paper"}, "file", "v2.pdf", append(append([]byte{}, pdfBytes...), make([]byte, 1<<20)...))
	if rec := do(h, ctx, http.MethodPost, "/api/submissions/"+d.Id.String()+"/files", body, ct); rec.Code != http.StatusRequestEntityTooLarge || errorCode(t, rec) != "file_too_large" {
		t.Fatalf("file over limit: %d %s", rec.Code, rec.Body)
	}

	// new version through the handler
	body, ct = multipartBody(t, map[string]string{"kind": "paper"}, "file", "v2.pdf", pdfBytes)
	rec = do(h, ctx, http.MethodPost, "/api/submissions/"+d.Id.String()+"/files", body, ct)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	var f submission.SubFile
	_ = json.Unmarshal(rec.Body.Bytes(), &f)
	if f.Version != 2 {
		t.Fatalf("version: %+v", f)
	}

	// download
	rec = do(h, ctx, http.MethodGet, "/api/submissions/"+d.Id.String()+"/files/"+f.Id.String(), nil, "")
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), pdfBytes) {
		t.Fatalf("download: %d", rec.Code)
	}
	hd := rec.Header()
	if hd.Get("Content-Type") != "application/pdf" || hd.Get("Content-Length") != strconv.Itoa(len(pdfBytes)) ||
		hd.Get("Content-Disposition") != `attachment; filename="ICAI2027_paper_1_v2.pdf"` || hd.Get("Cache-Control") != "private, no-store" {
		t.Fatalf("headers: %v", hd)
	}
	strangerCtx, _ := e.user("eve@example.org", "Eve", false)
	if rec := do(h, strangerCtx, http.MethodGet, "/api/submissions/"+d.Id.String()+"/files/"+f.Id.String(), nil, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("stranger download: %d", rec.Code)
	}
	if rec := do(h, e.chairCtx, http.MethodGet, "/api/submissions/"+d.Id.String()+"/files/"+d.Files[0].Id.String(), nil, ""); rec.Code != http.StatusOK ||
		rec.Header().Get("Content-Disposition") != `attachment; filename="ICAI2027_paper_1_v1.pdf"` {
		t.Fatalf("chair download: %d %v", rec.Code, rec.Header())
	}
	if rec := do(h, strangerCtx, http.MethodGet, "/api/conferences/icai-2027/submissions", nil, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("stranger chair list: %d", rec.Code)
	}
	if rec := do(h, e.chairCtx, http.MethodGet, "/api/conferences/icai-2027/submissions?status=bogus", nil, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad status filter: %d", rec.Code)
	}
}

func TestConcurrentNumbering(t *testing.T) {
	e := setup(t)
	c := e.newConf("icai-2027")
	ctx, _ := e.user("sub@example.org", "Sam", false)
	const n = 8
	var wg sync.WaitGroup
	numbers := make([]int, n)
	errs := make([]error, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d, err := e.svc.Create(ctx, c.slug, validInput(c), pdf("p.pdf"))
			numbers[i], errs[i] = d.Number, err
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	sort.Ints(numbers)
	for i, num := range numbers {
		if num != i+1 {
			t.Fatalf("numbers: %v", numbers)
		}
	}
}
