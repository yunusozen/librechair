package ai_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/librechair/librechair/internal/modules/ai"
	"github.com/librechair/librechair/internal/modules/conference"
	"github.com/librechair/librechair/internal/modules/identity"
	"github.com/librechair/librechair/internal/modules/notification"
	"github.com/librechair/librechair/internal/modules/review"
	"github.com/librechair/librechair/internal/modules/submission"
	"github.com/librechair/librechair/internal/platform/auth"
	"github.com/librechair/librechair/internal/platform/config"
	"github.com/librechair/librechair/internal/platform/events"
	"github.com/librechair/librechair/internal/platform/httpx"
	"github.com/librechair/librechair/internal/platform/queue"
	"github.com/librechair/librechair/internal/platform/storage"
	"github.com/librechair/librechair/internal/platform/testutil"
)

type env struct {
	t      *testing.T
	pool   *pgxpool.Pool
	ids    *identity.Service
	confs  *conference.Service
	subs   *submission.Service
	rev    *review.Service
	svc    *ai.Service
	router http.Handler

	adminCtx, chairCtx, authorCtx, pcCtx, outsiderCtx context.Context
	pc                                                *auth.User
	slug                                              string
	topic                                             uuid.UUID
}

func setup(t *testing.T, opts ai.Options) *env {
	pool := testutil.DB(t)
	q := queue.New()
	bus := events.NewBus(q)
	store, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, pool: pool, slug: "icai-2027"}
	e.ids = identity.NewService(pool, bus, time.Hour)
	e.confs = conference.NewService(pool, bus, e.ids, config.Config{})
	e.subs = submission.NewService(pool, bus, e.confs, e.confs, e.ids, store)
	e.rev = review.NewService(pool, bus, e.confs, e.subs, e.confs, e.ids)
	review.NewModule(e.rev, q, bus)
	var analyzer ai.Analyzer
	if opts.Available {
		analyzer = ai.FakeAnalyzer{}
	}
	e.svc = ai.NewService(pool, q, e.confs, e.subs, e.confs, analyzer, opts)
	mod := ai.NewModule(e.svc, q, bus)
	e.rev.SetAIReader(e.svc)
	notification.NewModule(notification.NewService(pool, q, nil, config.Config{SiteURL: "http://site"}), q, bus)
	if err := q.Build(pool, false, nil); err != nil {
		t.Fatal(err)
	}
	r := chi.NewRouter()
	mod.Routes(r)
	e.router = r

	e.adminCtx, _ = e.user("admin@example.org", "Ada", true)
	e.chairCtx, _ = e.user("chair@example.org", "Cem", false)
	e.authorCtx, _ = e.user("author@example.org", "Ayse", false)
	e.outsiderCtx, _ = e.user("out@example.org", "Otto", false)
	e.pcCtx, e.pc = e.user("pc@example.org", "Rita", false)
	e.newConf()
	e.exec(`INSERT INTO conference_members (conference_id, user_id, role) SELECT id, $2, 'pc' FROM conferences WHERE slug = $1`, e.slug, e.pc.ID)
	return e
}

func available() ai.Options { return ai.Options{Available: true, Model: ai.FakeModel, MaxPDFMB: 1} }

func (e *env) user(email, first string, admin bool) (context.Context, *auth.User) {
	e.t.Helper()
	ctx := context.Background()
	if admin {
		if err := e.ids.CreateAdmin(ctx, email, "correct-horse-1", first, "Admin"); err != nil {
			e.t.Fatal(err)
		}
	} else if err := e.ids.Signup(ctx, identity.SignupInput{Email: email, Password: "correct-horse-1", FirstName: first, LastName: "Test", Affiliation: first + " Univ"}); err != nil {
		e.t.Fatal(err)
	}
	pu, err := e.ids.UserByEmail(ctx, email)
	if err != nil {
		e.t.Fatal(err)
	}
	u := &auth.User{ID: pu.ID, Email: pu.Email, FirstName: pu.FirstName, LastName: pu.LastName, IsSiteAdmin: admin, EmailVerified: true}
	return auth.WithUser(ctx, u), u
}

// newConf creates an open, double-blind conference with AI enabled and one topic.
func (e *env) newConf() {
	e.t.Helper()
	d := func(s string) openapi_types.Date {
		t, _ := time.Parse("2006-01-02", s)
		return openapi_types.Date{Time: t}
	}
	req, err := e.confs.CreateRequest(e.chairCtx, conference.ConfRequestInput{Name: "International Conference on AI", Acronym: "ICAI 2027",
		SeriesName: "ICAI", OrganizerInstitution: "Uni", StartDate: d("2027-04-10"), EndDate: d("2027-04-12"), Description: "CFP"})
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.confs.Approve(e.adminCtx, req.Id, conference.ConfApproveInput{Slug: e.slug}); err != nil {
		e.t.Fatal(err)
	}
	tp, err := e.confs.CreateTopic(e.chairCtx, e.slug, "Machine learning")
	if err != nil {
		e.t.Fatal(err)
	}
	e.topic = tp.Id
	e.exec(`UPDATE conferences SET status = 'open', submission_deadline = now() + interval '7 days', blind_review = 'double',
		ai_enabled = true, ai_instructions = 'Focus on reproducibility.' WHERE slug = $1`, e.slug)
}

func (e *env) setAI(enabled bool) {
	e.exec(`UPDATE conferences SET ai_enabled = $2 WHERE slug = $1`, e.slug, enabled)
}

func (e *env) exec(sql string, args ...any) {
	e.t.Helper()
	if _, err := e.pool.Exec(context.Background(), sql, args...); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) count(sql string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func pdf(size int) []byte {
	b := append([]byte("%PDF-1.7\n% test paper\n"), bytes.Repeat([]byte("x"), max(0, size-30))...)
	return append(b, []byte("\n%%EOF\n")...)
}

func (e *env) submit(title string, body []byte) submission.SubDetail {
	e.t.Helper()
	in := submission.SubInput{Title: title, Abstract: strings.Repeat("This paper studies automated reviewing. ", 3),
		Keywords: []string{"reviewing"}, TopicIds: []uuid.UUID{e.topic},
		Authors: []submission.SubAuthorInput{{FirstName: "Ayse", LastName: "Author", Email: "author@example.org", Affiliation: "Author Univ", Country: "TR", IsCorresponding: true}}}
	d, err := e.subs.Create(e.authorCtx, e.slug, in, &submission.Upload{Name: "paper.pdf", Size: int64(len(body)), Body: bytes.NewReader(body)})
	if err != nil {
		e.t.Fatal(err)
	}
	return d
}

func (e *env) upload(sub uuid.UUID, body []byte) submission.SubFile {
	e.t.Helper()
	f, err := e.subs.Upload(e.authorCtx, sub, "paper", &submission.Upload{Name: "v2.pdf", Size: int64(len(body)), Body: bytes.NewReader(body)})
	if err != nil {
		e.t.Fatal(err)
	}
	return f
}

// deliver runs the ai subscriber for the paper upload of file (what the event worker does).
func (e *env) deliver(sub uuid.UUID, file uuid.UUID) {
	e.t.Helper()
	if err := e.svc.OnPaperUploaded(context.Background(), sub, file, "paper"); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) jobs(sub uuid.UUID) int {
	return e.count(`SELECT count(*) FROM river_job WHERE kind = 'ai_analyze' AND args->>'submissionId' = $1`, sub.String())
}

func (e *env) status(sub uuid.UUID) (status, errMsg string) {
	e.t.Helper()
	if err := e.pool.QueryRow(context.Background(), `SELECT status, error FROM ai_analyses WHERE submission_id = $1`, sub).Scan(&status, &errMsg); err != nil {
		e.t.Fatal(err)
	}
	return status, errMsg
}

func (e *env) run(sub, file uuid.UUID, attempt, maxAttempts int) error {
	return e.svc.RunAnalysis(context.Background(), sub, file, attempt, maxAttempts)
}

func code(err error) string {
	var he *httpx.Error
	if errors.As(err, &he) {
		return he.Code
	}
	if err != nil {
		return "other: " + err.Error()
	}
	return ""
}

func paperID(d submission.SubDetail) uuid.UUID { return d.Files[0].Id }

// ---------------------------------------------------------------------------

func TestUploadQueuesAndJobCompletes(t *testing.T) {
	e := setup(t, available())
	p := e.submit("Learning to Review", pdf(2000))
	if n := e.count(`SELECT count(*) FROM ai_analyses`); n != 0 {
		t.Fatalf("row before event delivery: %d", n)
	}
	e.deliver(p.Id, paperID(p))
	if st, _ := e.status(p.Id); st != "pending" || e.jobs(p.Id) != 1 {
		t.Fatalf("after upload: %s, jobs %d", st, e.jobs(p.Id))
	}
	// duplicate delivery of the same event does not queue a second job while one is waiting
	e.deliver(p.Id, paperID(p))
	if e.jobs(p.Id) != 1 {
		t.Fatalf("duplicate job: %d", e.jobs(p.Id))
	}
	// non-paper kinds are ignored
	if err := e.svc.OnPaperUploaded(context.Background(), p.Id, uuid.New(), "supplementary"); err != nil || e.jobs(p.Id) != 1 {
		t.Fatalf("supplementary: %v", err)
	}

	if err := e.run(p.Id, paperID(p), 1, 4); err != nil {
		t.Fatal(err)
	}
	a, err := e.svc.Get(e.chairCtx, e.slug, p.Id)
	if err != nil {
		t.Fatal(err)
	}
	if a.Status != ai.Done || a.Summary == nil || !strings.HasPrefix(*a.Summary, "[Simulated AI output]") || a.Draft == nil ||
		len(a.KeyPoints) < 3 || a.Model == nil || *a.Model != ai.FakeModel || a.InputTokens == 0 || a.OutputTokens == 0 ||
		a.CompletedAt == nil || a.PaperVersion == nil || *a.PaperVersion != 1 || a.Error != nil {
		t.Fatalf("analysis: %+v", a)
	}
	if s := *a.Draft.OverallScore; s < -3 || s > 3 {
		t.Fatalf("score: %d", s)
	}
	// running the same job again (at-least-once delivery) does nothing
	if err := e.run(p.Id, paperID(p), 1, 4); err != nil {
		t.Fatal(err)
	}
	if st, _ := e.status(p.Id); st != "done" {
		t.Fatalf("rerun of finished job: %s", st)
	}
}

func TestNoQueueWhenDisabled(t *testing.T) {
	// conference AI switched off
	e := setup(t, available())
	e.setAI(false)
	p := e.submit("Paper", pdf(2000))
	e.deliver(p.Id, paperID(p))
	if e.count(`SELECT count(*) FROM ai_analyses`) != 0 || e.jobs(p.Id) != 0 {
		t.Fatal("queued although the conference disabled AI")
	}
	if _, err := e.svc.AnalyzeAll(e.chairCtx, e.slug); code(err) != "ai_unavailable" {
		t.Fatalf("analyze-all disabled: %v", err)
	}
	if err := e.svc.Rerun(e.chairCtx, e.slug, p.Id); code(err) != "ai_unavailable" {
		t.Fatalf("rerun disabled: %v", err)
	}
	ov, err := e.svc.List(e.chairCtx, e.slug)
	if err != nil || !ov.Available || ov.Enabled || len(ov.Items) != 1 || ov.Items[0].Status != ai.None {
		t.Fatalf("overview: %+v %v", ov, err)
	}
}

func TestNoProviderConfigured(t *testing.T) {
	e := setup(t, ai.Options{Available: false, Model: "claude-opus-5-5"})
	p := e.submit("Paper", pdf(2000))
	e.deliver(p.Id, paperID(p))
	if e.count(`SELECT count(*) FROM ai_analyses`) != 0 || e.jobs(p.Id) != 0 {
		t.Fatal("queued without a provider")
	}
	ov, err := e.svc.List(e.chairCtx, e.slug)
	if err != nil || ov.Available || !ov.Enabled || ov.Model != "claude-opus-5-5" {
		t.Fatalf("overview: %+v %v", ov, err)
	}
	if err := e.svc.Rerun(e.chairCtx, e.slug, p.Id); code(err) != "ai_unavailable" {
		t.Fatalf("rerun: %v", err)
	}
	if _, err := e.svc.AnalyzeAll(e.chairCtx, e.slug); code(err) != "ai_unavailable" {
		t.Fatalf("analyze-all: %v", err)
	}
}

func TestNewerUploadSupersedes(t *testing.T) {
	e := setup(t, available())
	p := e.submit("Paper", pdf(2000))
	v1 := paperID(p)
	e.deliver(p.Id, v1)
	v2 := e.upload(p.Id, pdf(3000))
	e.deliver(p.Id, v2.Id)
	if e.jobs(p.Id) != 2 {
		t.Fatalf("jobs: %d", e.jobs(p.Id))
	}
	// the job for v1 is a no-op
	if err := e.run(p.Id, v1, 1, 4); err != nil {
		t.Fatal(err)
	}
	if st, _ := e.status(p.Id); st != "pending" {
		t.Fatalf("superseded job changed the row: %s", st)
	}
	if err := e.run(p.Id, v2.Id, 1, 4); err != nil {
		t.Fatal(err)
	}
	a, _ := e.svc.Get(e.chairCtx, e.slug, p.Id)
	if a.Status != ai.Done || a.PaperVersion == nil || *a.PaperVersion != 2 {
		t.Fatalf("v2 analysis: %+v", a)
	}
}

func TestOversizedPDFSkipped(t *testing.T) {
	e := setup(t, available()) // MaxPDFMB = 1
	p := e.submit("Big Paper", pdf(1<<20+10))
	e.deliver(p.Id, paperID(p))
	if err := e.run(p.Id, paperID(p), 1, 4); err != nil {
		t.Fatal(err)
	}
	st, msg := e.status(p.Id)
	if st != "skipped" || !strings.Contains(msg, "larger than 1 MB") {
		t.Fatalf("oversized: %s %q", st, msg)
	}
}

type failingAnalyzer struct{ calls atomic.Int32 }

func (f *failingAnalyzer) Analyze(ctx context.Context, in ai.Input) (ai.Output, error) {
	f.calls.Add(1)
	return ai.Output{}, errors.New("dial tcp 10.0.0.1:443: connection refused (secret detail)")
}

func TestFailureRetriesThenFails(t *testing.T) {
	e := setup(t, available())
	fa := &failingAnalyzer{}
	e.svc.SetAnalyzer(fa)
	p := e.submit("Paper", pdf(2000))
	e.deliver(p.Id, paperID(p))
	for attempt := 1; attempt < 3; attempt++ {
		if err := e.run(p.Id, paperID(p), attempt, 3); err == nil {
			t.Fatalf("attempt %d: expected an error for the queue to retry", attempt)
		}
		if st, msg := e.status(p.Id); st != "pending" || !strings.Contains(msg, "Retrying") {
			t.Fatalf("after attempt %d: %s %q", attempt, st, msg)
		}
	}
	if err := e.run(p.Id, paperID(p), 3, 3); err != nil {
		t.Fatalf("last attempt should record the failure, got %v", err)
	}
	st, msg := e.status(p.Id)
	if st != "failed" || msg == "" || strings.Contains(msg, "secret") || strings.Contains(msg, "10.0.0.1") {
		t.Fatalf("failed: %s %q", st, msg)
	}
	if fa.calls.Load() != 3 {
		t.Fatalf("calls: %d", fa.calls.Load())
	}

	// analyze-all re-queues failed analyses
	e.svc.SetAnalyzer(ai.FakeAnalyzer{})
	e.exec(`DELETE FROM river_job WHERE kind = 'ai_analyze'`)
	n, err := e.svc.AnalyzeAll(e.chairCtx, e.slug)
	if err != nil || n != 1 {
		t.Fatalf("analyze-all: %d %v", n, err)
	}
	if st, msg := e.status(p.Id); st != "pending" || msg != "" {
		t.Fatalf("requeued: %s %q", st, msg)
	}
}

func TestChairEndpoints(t *testing.T) {
	e := setup(t, available())
	p1 := e.submit("First", pdf(2000))
	p2 := e.submit("Second", pdf(2000))
	e.deliver(p1.Id, paperID(p1))
	if err := e.run(p1.Id, paperID(p1), 1, 4); err != nil {
		t.Fatal(err)
	}
	h := e.router
	base := "/api/conferences/" + e.slug + "/ai"

	for _, ctx := range []context.Context{e.pcCtx, e.authorCtx, e.outsiderCtx} {
		if rec := do(h, ctx, http.MethodGet, base+"/analyses"); rec.Code != http.StatusForbidden {
			t.Fatalf("non-chair list: %d", rec.Code)
		}
		if rec := do(h, ctx, http.MethodPost, base+"/analyses/"+p1.Id.String()+"/rerun"); rec.Code != http.StatusForbidden {
			t.Fatalf("non-chair rerun: %d", rec.Code)
		}
		if rec := do(h, ctx, http.MethodPost, base+"/analyze-all"); rec.Code != http.StatusForbidden {
			t.Fatalf("non-chair analyze-all: %d", rec.Code)
		}
	}
	if rec := do(h, context.Background(), http.MethodGet, base+"/analyses"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", rec.Code)
	}

	// list (site admin passes as chair)
	rec := do(h, e.adminCtx, http.MethodGet, base+"/analyses")
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	var ov ai.AiOverview
	_ = json.Unmarshal(rec.Body.Bytes(), &ov)
	if !ov.Available || !ov.Enabled || ov.Model != ai.FakeModel || len(ov.Items) != 2 || ov.Items[0].Status != ai.Done ||
		ov.Items[1].Status != ai.None || ov.TotalInputTokens == 0 || ov.TotalInputTokens != ov.Items[0].InputTokens {
		t.Fatalf("overview: %s", rec.Body)
	}
	a, _ := e.svc.Get(e.chairCtx, e.slug, p1.Id)
	if ov.Items[0].WarningCount != len(a.Warnings.Anonymity)+len(a.Warnings.Scope)+len(a.Warnings.Format) {
		t.Fatalf("warning count: %d", ov.Items[0].WarningCount)
	}

	// get: full analysis incl. warnings; none for p2; 404 for unknown ids
	rec = do(h, e.chairCtx, http.MethodGet, base+"/analyses/"+p1.Id.String())
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"warnings":{"anonymity":[]`) || !strings.Contains(rec.Body.String(), `"paperVersion":1`) {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}
	rec = do(h, e.chairCtx, http.MethodGet, base+"/analyses/"+p2.Id.String())
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"none"`) || !strings.Contains(rec.Body.String(), `"keyPoints":[]`) {
		t.Fatalf("get none: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, e.chairCtx, http.MethodGet, base+"/analyses/"+uuid.NewString()); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown: %d", rec.Code)
	}

	// rerun: 202, row back to pending with the result cleared
	if rec := do(h, e.chairCtx, http.MethodPost, base+"/analyses/"+p1.Id.String()+"/rerun"); rec.Code != http.StatusAccepted {
		t.Fatalf("rerun: %d %s", rec.Code, rec.Body)
	}
	if a, _ := e.svc.Get(e.chairCtx, e.slug, p1.Id); a.Status != ai.Pending || a.Summary != nil || a.InputTokens == 0 {
		t.Fatalf("after rerun: %+v", a)
	}

	// analyze-all queues p2 (no analysis) but not p1 (pending)
	rec = do(h, e.chairCtx, http.MethodPost, base+"/analyze-all")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"queued":1}` {
		t.Fatalf("analyze-all: %d %s", rec.Code, rec.Body)
	}
	if st, _ := e.status(p2.Id); st != "pending" || e.jobs(p2.Id) != 1 {
		t.Fatalf("p2: %s", st)
	}

	// 409 rules
	e.exec(`DELETE FROM submission_files WHERE submission_id = $1`, p2.Id)
	if rec := do(h, e.chairCtx, http.MethodPost, base+"/analyses/"+p2.Id.String()+"/rerun"); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "no_paper") {
		t.Fatalf("no paper: %d %s", rec.Code, rec.Body)
	}
	e.setAI(false)
	if rec := do(h, e.chairCtx, http.MethodPost, base+"/analyses/"+p1.Id.String()+"/rerun"); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "ai_unavailable") {
		t.Fatalf("disabled rerun: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, e.chairCtx, http.MethodPost, base+"/analyze-all"); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "ai_unavailable") {
		t.Fatalf("disabled analyze-all: %d %s", rec.Code, rec.Body)
	}
}

func TestReviewWorkspaceShowsAI(t *testing.T) {
	e := setup(t, available())
	p := e.submit("Learning to Review", pdf(2000))
	e.exec(`UPDATE conferences SET status = 'review' WHERE slug = $1`, e.slug)
	ref, err := e.rev.Assign(e.chairCtx, e.slug, p.Id, e.pc.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	// no analysis yet -> null
	ws, err := e.rev.Workspace(e.pcCtx, ref.Id)
	if err != nil || ws.AiAnalysis != nil {
		t.Fatalf("before analysis: %+v %v", ws.AiAnalysis, err)
	}
	e.deliver(p.Id, paperID(p))
	if ws, _ = e.rev.Workspace(e.pcCtx, ref.Id); ws.AiAnalysis == nil || ws.AiAnalysis.Status != review.RevAiAssistStatusPending || ws.AiAnalysis.Draft != nil {
		t.Fatalf("pending: %+v", ws.AiAnalysis)
	}
	if err := e.run(p.Id, paperID(p), 1, 4); err != nil {
		t.Fatal(err)
	}
	ws, err = e.rev.Workspace(e.pcCtx, ref.Id)
	if err != nil {
		t.Fatal(err)
	}
	a := ws.AiAnalysis
	if a == nil || a.Status != review.RevAiAssistStatusDone || a.Summary == nil || a.Draft == nil || len(a.KeyPoints) == 0 ||
		a.GeneratedAt == nil || a.Model == nil {
		t.Fatalf("done: %+v", a)
	}
	raw, _ := json.Marshal(ws)
	if strings.Contains(string(raw), "warnings") || strings.Contains(string(raw), "anonymity") {
		t.Fatalf("warnings leaked to reviewer: %s", raw)
	}
	// conference disables AI -> null
	e.setAI(false)
	if ws, _ = e.rev.Workspace(e.pcCtx, ref.Id); ws.AiAnalysis != nil {
		t.Fatalf("disabled: %+v", ws.AiAnalysis)
	}
}

func do(h http.Handler, ctx context.Context, method, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// Security: chairs get no AI analysis of papers they are conflicted with (author or stored conflict).
func TestSecurityOKConflictedChairAI(t *testing.T) {
	e := setup(t, available())
	e.svc.SetConflictChecker(e.rev)
	stored := e.submit("A Paper The Chair Is Conflicted With", pdf(200))
	chair := auth.UserFrom(e.chairCtx)
	e.exec(`INSERT INTO conflicts (submission_id, user_id, source, reason) VALUES ($1, $2, 'chair', 'same lab')`, stored.Id, chair.ID)
	in := submission.SubInput{Title: "A Paper Written By The Chair", Abstract: strings.Repeat("This paper studies automated reviewing. ", 3),
		Keywords: []string{"reviewing"}, TopicIds: []uuid.UUID{e.topic},
		Authors: []submission.SubAuthorInput{{FirstName: "Cem", LastName: "Test", Email: "chair@example.org", Affiliation: "Cem Univ", IsCorresponding: true}}}
	body := pdf(200)
	own, err := e.subs.Create(e.chairCtx, e.slug, in, &submission.Upload{Name: "paper.pdf", Size: int64(len(body)), Body: bytes.NewReader(body)})
	if err != nil {
		t.Fatal(err)
	}
	other := e.submit("A Paper Without Any Conflict", pdf(200))
	for _, id := range []uuid.UUID{stored.Id, own.Id} {
		if _, err := e.svc.Get(e.chairCtx, e.slug, id); code(err) != "conflict" {
			t.Errorf("get analysis of conflicted paper: %v", err)
		}
		if err := e.svc.Rerun(e.chairCtx, e.slug, id); code(err) != "conflict" {
			t.Errorf("rerun analysis of conflicted paper: %v", err)
		}
	}
	if _, err := e.svc.Get(e.chairCtx, e.slug, other.Id); err != nil {
		t.Errorf("get analysis of unconflicted paper: %v", err)
	}
	ov, err := e.svc.List(e.chairCtx, e.slug)
	if err != nil {
		t.Fatal(err)
	}
	if len(ov.Items) != 1 || ov.Items[0].SubmissionId != other.Id {
		t.Errorf("overview lists conflicted papers: %+v", ov.Items)
	}
}
