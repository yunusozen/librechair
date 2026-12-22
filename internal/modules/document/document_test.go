package document

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/librechair/librechair/internal/modules/identity"
	"github.com/librechair/librechair/internal/modules/notification"
	"github.com/librechair/librechair/internal/platform/auth"
	"github.com/librechair/librechair/internal/platform/authz"
	"github.com/librechair/librechair/internal/platform/config"
	"github.com/librechair/librechair/internal/platform/confinfo"
	"github.com/librechair/librechair/internal/platform/events"
	"github.com/librechair/librechair/internal/platform/httpx"
	"github.com/librechair/librechair/internal/platform/pdf"
	"github.com/librechair/librechair/internal/platform/queue"
	"github.com/librechair/librechair/internal/platform/storage"
	"github.com/librechair/librechair/internal/platform/subinfo"
	"github.com/librechair/librechair/internal/platform/testutil"
)

// fakeRenderer records the HTML it was given and returns a tiny PDF.
type fakeRenderer struct {
	pages       []string
	unavailable bool
}

func (f *fakeRenderer) HTMLToPDF(_ context.Context, html string, _ bool) ([]byte, error) {
	if f.unavailable {
		return nil, pdf.ErrUnavailable
	}
	f.pages = append(f.pages, html)
	return []byte("%PDF-1.7 fake"), nil
}

type world struct {
	t       *testing.T
	pool    *pgxpool.Pool
	svc     *Service
	notify  *notification.Service
	render  *fakeRenderer
	store   storage.Storage
	conf    confinfo.Conference
	subs    []subinfo.Submission
	members []confinfo.Member
	users   map[uuid.UUID]identity.PublicUser
	chairID uuid.UUID
	chair   context.Context
}

func newWorld(t *testing.T) *world {
	pool := testutil.DB(t)
	store, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	start, end := time.Date(2027, 4, 10, 0, 0, 0, 0, time.UTC), time.Date(2027, 4, 12, 0, 0, 0, 0, time.UTC)
	w := &world{t: t, pool: pool, store: store, render: &fakeRenderer{}, users: map[uuid.UUID]identity.PublicUser{}}
	w.conf = confinfo.Conference{ID: uuid.New(), Slug: "icai-2027", Name: "International Conference on AI", Acronym: "ICAI 2027",
		Timezone: "Europe/Istanbul", Location: "Istanbul", StartDate: &start, EndDate: &end, CertificateRecipients: "presenters"}
	w.exec(`INSERT INTO conferences (id, name, acronym, slug) VALUES ($1, $2, $3, $4)`, w.conf.ID, w.conf.Name, w.conf.Acronym, w.conf.Slug)
	q := queue.New()
	bus := events.NewBus(q)
	cfg := config.Config{SiteName: "LibreChair", SiteURL: "http://site"}
	w.notify = notification.NewService(pool, q, nil, cfg)
	notification.NewModule(w.notify, q, bus)
	w.svc = NewService(pool, store, w.render, confDir{w}, resolver{w}, subDir{w}, people{w}, w.notify, cfg)
	NewModule(w.svc, bus)
	if err := q.Build(pool, false, nil); err != nil {
		t.Fatal(err)
	}
	chair := w.user("chair@example.org", "Cem", "Chair")
	w.chairID = chair.ID
	w.chair = auth.WithUser(context.Background(), &auth.User{ID: chair.ID, Email: chair.Email, EmailVerified: true})
	return w
}

func (w *world) exec(sql string, args ...any) {
	w.t.Helper()
	if _, err := w.pool.Exec(context.Background(), sql, args...); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) count(sql string, args ...any) int {
	w.t.Helper()
	var n int
	if err := w.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

func (w *world) user(email, first, last string) identity.PublicUser {
	u := identity.PublicUser{ID: uuid.New(), Email: email, FirstName: first, LastName: last}
	w.exec(`INSERT INTO users (id, email, password_hash, first_name, last_name) VALUES ($1, $2, 'x', $3, $4)`, u.ID, email, first, last)
	w.users[u.ID] = u
	return u
}

func author(first, email string, corresponding, presenter bool) subinfo.Author {
	return subinfo.Author{ID: uuid.New(), FirstName: first, LastName: "Author", Email: email, IsCorresponding: corresponding, IsPresenter: presenter}
}

func (w *world) sub(status string, presented bool, submitter uuid.UUID, authors ...subinfo.Author) subinfo.Submission {
	s := subinfo.Submission{ID: uuid.New(), ConferenceID: w.conf.ID, Number: len(w.subs) + 1, Title: "Paper " + status,
		Status: status, Presented: presented, SubmitterID: submitter, Authors: authors}
	if status == "accepted" || status == "rejected" {
		s.NotifiedStatus = status // decided papers of the fixture are notified (documents follow NotifiedStatus)
	}
	w.exec(`INSERT INTO submissions (id, conference_id, number, title, abstract, submitter_id, status, presented) VALUES ($1, $2, $3, $4, '', $5, $6, $7)`,
		s.ID, s.ConferenceID, s.Number, s.Title, submitter, status, presented)
	for _, a := range authors {
		w.exec(`INSERT INTO authors (id, submission_id, first_name, last_name, email, affiliation) VALUES ($1, $2, $3, $4, $5, '')`,
			a.ID, s.ID, a.FirstName, a.LastName, a.Email)
	}
	w.subs = append(w.subs, s)
	return s
}

type confDir struct{ w *world }

func (d confDir) BySlug(_ context.Context, slug string) (confinfo.Conference, error) {
	if slug != d.w.conf.Slug {
		return confinfo.Conference{}, httpx.ErrNotFound
	}
	return d.w.conf, nil
}
func (d confDir) ByID(_ context.Context, id uuid.UUID) (confinfo.Conference, error) {
	if id != d.w.conf.ID {
		return confinfo.Conference{}, httpx.ErrNotFound
	}
	return d.w.conf, nil
}
func (d confDir) ChairEmails(context.Context, uuid.UUID) ([]string, error) { return nil, nil }
func (d confDir) CommitteeMembers(context.Context, uuid.UUID) ([]confinfo.Member, error) {
	return d.w.members, nil
}

type resolver struct{ w *world }

func (r resolver) Resolve(ctx context.Context, slug string) (authz.Roles, error) {
	if slug != r.w.conf.Slug {
		return authz.Roles{}, httpx.ErrNotFound
	}
	u := auth.UserFrom(ctx)
	chair := u != nil && u.ID == r.w.chairID
	return authz.Roles{ConferenceID: r.w.conf.ID, IsChair: chair, IsPC: chair}, nil
}

type subDir struct{ w *world }

func (d subDir) ByConference(context.Context, uuid.UUID) ([]subinfo.Submission, error) {
	return d.w.subs, nil
}
func (d subDir) ByID(_ context.Context, id uuid.UUID) (subinfo.Submission, error) {
	for _, s := range d.w.subs {
		if s.ID == id {
			return s, nil
		}
	}
	return subinfo.Submission{}, httpx.ErrNotFound
}
func (d subDir) OpenFile(context.Context, uuid.UUID, uuid.UUID) (subinfo.File, io.ReadCloser, error) {
	return subinfo.File{}, nil, httpx.ErrNotFound
}

type people struct{ w *world }

func (p people) UsersByIDs(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.PublicUser, error) {
	out := map[uuid.UUID]identity.PublicUser{}
	for _, id := range ids {
		if u, ok := p.w.users[id]; ok {
			out[id] = u
		}
	}
	return out, nil
}

func isStatus(t *testing.T, err error, status int) {
	t.Helper()
	var he *httpx.Error
	if !errors.As(err, &he) || he.Status != status {
		t.Fatalf("want %d, got %v", status, err)
	}
}

var pngBytes = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")

func TestTemplates(t *testing.T) {
	w := newWorld(t)
	ctx := w.chair
	list, err := w.svc.ListTemplates(ctx, w.conf.Slug)
	if err != nil || len(list) != 4 || !list[0].IsDefault || list[0].Landscape || !list[1].Landscape || len(list[0].Placeholders) < 15 {
		t.Fatalf("%+v %v", list, err)
	}
	// the defaults render with sample data
	for _, k := range []DocKind{AcceptanceLetter, Certificate, CommitteeCertificate, ConferenceStatement} {
		b := builtins[k]
		if err := w.svc.validateHTML(k, DocTemplateInput{Html: b.HTML, Css: b.CSS, Landscape: b.Landscape}); err != nil {
			t.Fatalf("%s default: %v", k, err)
		}
	}
	// validation
	for _, bad := range []string{"{{.Paper.Titel}}", "{{if .Paper}}", ""} {
		_, err := w.svc.SaveTemplate(ctx, w.conf.Slug, Certificate, DocTemplateInput{Html: bad})
		var he *httpx.Error
		if !errors.As(err, &he) || he.Status != 422 || he.Fields["html"] == "" {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	saved, err := w.svc.SaveTemplate(ctx, w.conf.Slug, Certificate, DocTemplateInput{Html: "<p>{{.RecipientName}}</p>", Css: "p{color:red}",
		Landscape: true, SignerName: "Prof. X", SignerTitle: "General Chair"})
	if err != nil || saved.IsDefault || saved.SignerName != "Prof. X" {
		t.Fatalf("%+v %v", saved, err)
	}
	// preview: unsaved text, page CSS and CSP injected
	out, err := w.svc.PreviewTemplate(ctx, w.conf.Slug, AcceptanceLetter, DocTemplateInput{Html: "<b>{{.Paper.Title}}</b>", Css: "b{}</style>"})
	page := w.render.pages[len(w.render.pages)-1]
	if err != nil || !bytes.HasPrefix(out, []byte("%PDF")) || !strings.Contains(page, "Graph Neural Networks") ||
		!strings.Contains(page, "size: A4 portrait") || !strings.Contains(page, "Content-Security-Policy") || strings.Contains(page, "b{}</style>") {
		t.Fatalf("preview %v\n%s", err, page)
	}
	w.render.unavailable = true
	_, err = w.svc.PreviewTemplate(ctx, w.conf.Slug, AcceptanceLetter, DocTemplateInput{Html: "x"})
	isStatus(t, err, 503)
	w.render.unavailable = false

	// assets: magic bytes, size; uploading creates the row from the default
	isStatus(t, w.svc.UploadAsset(ctx, w.conf.Slug, AcceptanceLetter, Background, []byte("GIF89a....")), 422)
	isStatus(t, w.svc.UploadAsset(ctx, w.conf.Slug, AcceptanceLetter, Background, append(pngBytes, make([]byte, MaxAssetBytes)...)), 413)
	if err := w.svc.UploadAsset(ctx, w.conf.Slug, AcceptanceLetter, Background, pngBytes); err != nil {
		t.Fatal(err)
	}
	list, _ = w.svc.ListTemplates(ctx, w.conf.Slug)
	if !list[0].IsDefault || !list[0].HasBackground || list[0].HasSignature {
		t.Fatalf("after upload %+v", list[0])
	}
	b, ct, err := w.svc.GetAsset(ctx, w.conf.Slug, AcceptanceLetter, Background)
	if err != nil || ct != "image/png" || !bytes.Equal(b, pngBytes) {
		t.Fatal(ct, err)
	}
	if _, err := w.svc.PreviewTemplate(ctx, w.conf.Slug, AcceptanceLetter, DocTemplateInput{Html: "x"}); err != nil {
		t.Fatal(err)
	}
	if page := w.render.pages[len(w.render.pages)-1]; !strings.Contains(page, `class="lc-background" src="data:image/png;base64,`) {
		t.Fatalf("background not embedded: %s", page)
	}
	if err := w.svc.DeleteAsset(ctx, w.conf.Slug, AcceptanceLetter, Background); err != nil {
		t.Fatal(err)
	}
	_, _, err = w.svc.GetAsset(ctx, w.conf.Slug, AcceptanceLetter, Background)
	isStatus(t, err, 404)
	// reset keeps signer
	if err := w.svc.ResetTemplate(ctx, w.conf.Slug, Certificate); err != nil {
		t.Fatal(err)
	}
	list, _ = w.svc.ListTemplates(ctx, w.conf.Slug)
	if !list[1].IsDefault || !list[1].Landscape || list[1].SignerName != "Prof. X" {
		t.Fatalf("reset %+v", list[1])
	}
	// non-chairs
	other := auth.WithUser(context.Background(), &auth.User{ID: uuid.New()})
	if _, err := w.svc.ListTemplates(other, w.conf.Slug); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatal(err)
	}
}

func TestIssueLettersAndPublic(t *testing.T) {
	w := newWorld(t)
	ctx := w.chair
	sam := w.user("sam@example.org", "Sam", "Submitter")
	acc := w.sub("accepted", false, sam.ID, author("Ada", "ada@example.org", true, true), author("Bob", "bob@example.org", false, false))
	acc2 := w.sub("accepted", false, sam.ID, author("Cy", "cy@example.org", true, false))
	rej := w.sub("rejected", false, sam.ID, author("Dan", "dan@example.org", true, false))

	res, err := w.svc.IssueLetters(ctx, w.conf.Slug, DocIssueInput{SubmissionIds: []uuid.UUID{}, SendEmail: true})
	if err != nil || res.Issued != 2 || res.Emailed != 2 || len(res.Skipped) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	page := w.render.pages[0]
	for _, want := range []string{"Ada Author, Bob Author", "Paper accepted", "10–12 April 2027", "http://site/verify/", "data:image/png;base64,"} {
		if !strings.Contains(page, want) {
			t.Fatalf("letter lacks %q", want)
		}
	}
	var to []string
	var body string
	if err := w.pool.QueryRow(context.Background(), `SELECT to_addresses, body_text FROM outgoing_emails WHERE submission_id = $1 AND template_key = 'acceptance_letter'
		AND cardinality(attachment_document_ids) = 1`, acc.ID).Scan(&to, &body); err != nil {
		t.Fatal(err)
	}
	if strings.Join(to, ",") != "sam@example.org,ada@example.org" || !strings.Contains(body, "/api/public/documents/") {
		t.Fatalf("%v %s", to, body)
	}

	// re-issue one: previous letter revoked; listed ineligible paper skipped
	res, err = w.svc.IssueLetters(ctx, w.conf.Slug, DocIssueInput{SubmissionIds: []uuid.UUID{acc.ID, rej.ID}})
	if err != nil || res.Issued != 1 || res.Emailed != 0 || len(res.Skipped) != 1 || res.Skipped[0].Number != rej.Number {
		t.Fatalf("%+v %v", res, err)
	}
	if w.count(`SELECT count(*) FROM issued_documents WHERE submission_id = $1 AND revoked_at IS NULL`, acc.ID) != 1 ||
		w.count(`SELECT count(*) FROM issued_documents WHERE submission_id = $1`, acc.ID) != 2 {
		t.Fatal("re-issue did not revoke")
	}
	docs, err := w.svc.ListIssued(ctx, w.conf.Slug, nil)
	if err != nil || len(docs) != 3 {
		t.Fatalf("%d %v", len(docs), err)
	}
	var current, old DocIssued
	for _, d := range docs {
		if d.SubmissionId != nil && *d.SubmissionId == acc.ID && d.Revoked {
			old = d
		} else if d.SubmissionId != nil && *d.SubmissionId == acc.ID {
			current = d
		}
	}
	token := strings.TrimSuffix(strings.TrimPrefix(current.PublicUrl, "http://site/api/public/documents/"), "/pdf")
	oldToken := strings.TrimPrefix(old.VerifyUrl, "http://site/verify/")

	// public endpoints through the router
	r := chi.NewRouter()
	NewModule(w.svc, events.NewBus(queue.New())).Routes(r)
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	rec := get("/api/public/documents/" + token)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"valid":true`) || !strings.Contains(rec.Body.String(), `"conferenceDates":"10–12 April 2027"`) {
		t.Fatalf("verify %d %s", rec.Code, rec.Body)
	}
	rec = get("/api/public/documents/" + token + "/pdf")
	if rec.Code != 200 || rec.Body.String() != "%PDF-1.7 fake" ||
		rec.Header().Get("Content-Disposition") != `inline; filename="ICAI-2027-acceptance-letter-1.pdf"` {
		t.Fatalf("pdf %d %v", rec.Code, rec.Header())
	}
	if w.count(`SELECT download_count FROM issued_documents WHERE id = $1`, current.Id) != 1 {
		t.Fatal("download not counted")
	}
	rec = get("/api/public/documents/" + oldToken)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"valid":false`) || !strings.Contains(rec.Body.String(), `"pdfUrl":null`) {
		t.Fatalf("revoked verify %s", rec.Body)
	}
	if rec = get("/api/public/documents/" + oldToken + "/pdf"); rec.Code != 410 || !strings.Contains(rec.Body.String(), `"revoked"`) {
		t.Fatalf("revoked pdf %d", rec.Code)
	}
	if rec = get("/api/public/documents/not-a-uuid"); rec.Code != 404 {
		t.Fatal(rec.Code)
	}
	if rec = get("/api/public/documents/" + uuid.NewString() + "/pdf"); rec.Code != 404 {
		t.Fatal(rec.Code)
	}

	// email attachments skip revoked documents
	atts, err := w.svc.Attachments(context.Background(), []uuid.UUID{current.Id, old.Id})
	if err != nil || len(atts) != 1 || atts[0].Filename != "ICAI-2027-acceptance-letter-1.pdf" {
		t.Fatalf("%+v %v", atts, err)
	}

	// revoke + resend
	if err := w.svc.Resend(ctx, current.Id); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.Revoke(ctx, current.Id); err != nil {
		t.Fatal(err)
	}
	isStatus(t, w.svc.Resend(ctx, current.Id), 409)

	// author list: authors see non-revoked ones, strangers 404
	samCtx := auth.WithUser(context.Background(), &auth.User{ID: sam.ID, Email: sam.Email})
	mine, err := w.svc.ListForSubmission(samCtx, acc2.ID)
	if err != nil || len(mine) != 1 || mine[0].Revoked {
		t.Fatalf("%+v %v", mine, err)
	}
	if mine, _ := w.svc.ListForSubmission(samCtx, acc.ID); len(mine) != 0 {
		t.Fatal("revoked documents listed")
	}
	byEmail := auth.WithUser(context.Background(), &auth.User{ID: uuid.New(), Email: "CY@example.org", EmailVerified: true})
	if mine, err := w.svc.ListForSubmission(byEmail, acc2.ID); err != nil || len(mine) != 1 {
		t.Fatal(err)
	}
	stranger := auth.WithUser(context.Background(), &auth.User{ID: uuid.New(), Email: "x@example.org"})
	if _, err := w.svc.ListForSubmission(stranger, acc2.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := w.svc.ListForSubmission(ctx, acc2.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.Revoke(stranger, mine[0].Id); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatal(err)
	}

	// renderer unavailable -> 503, nothing issued
	w.render.unavailable = true
	before := w.count(`SELECT count(*) FROM issued_documents`)
	_, err = w.svc.IssueLetters(ctx, w.conf.Slug, DocIssueInput{SubmissionIds: []uuid.UUID{acc2.ID}})
	isStatus(t, err, 503)
	if w.count(`SELECT count(*) FROM issued_documents`) != before {
		t.Fatal("issued without a PDF")
	}
}

func TestIssueCertificates(t *testing.T) {
	w := newWorld(t)
	ctx := w.chair
	sam := w.user("sam@example.org", "Sam", "Submitter")
	p1 := w.sub("accepted", true, sam.ID, author("Ada", "ada@example.org", true, true), author("Bob", "bob@example.org", false, false))
	p2 := w.sub("accepted", true, sam.ID, author("Cy", "cy@example.org", true, false), author("Dee", "", false, false))
	w.sub("accepted", false, sam.ID, author("Eve", "eve@example.org", true, true))

	res, err := w.svc.IssueCertificates(ctx, w.conf.Slug, DocIssueInput{SubmissionIds: []uuid.UUID{}, SendEmail: true})
	if err != nil || res.Issued != 2 || res.Emailed != 2 || len(res.Skipped) != 1 || res.Skipped[0].SubmissionId != p2.ID ||
		!strings.Contains(res.Skipped[0].Reason, "corresponding authors instead") {
		t.Fatalf("presenters: %+v %v", res, err)
	}
	if !strings.Contains(w.render.pages[0], "presented the paper") || !strings.Contains(w.render.pages[0], "Ada Author") ||
		!strings.Contains(w.render.pages[0], "size: A4 landscape") {
		t.Fatal("certificate page")
	}
	if w.count(`SELECT count(*) FROM outgoing_emails WHERE template_key = 'certificate' AND to_addresses = '{ada@example.org}'`) != 1 {
		t.Fatal("certificate email")
	}

	// all authors; re-issue revokes per author; author without email is issued but not emailed
	w.conf.CertificateRecipients = "all"
	res, err = w.svc.IssueCertificates(ctx, w.conf.Slug, DocIssueInput{SubmissionIds: []uuid.UUID{p1.ID, p2.ID}, SendEmail: true})
	if err != nil || res.Issued != 4 || res.Emailed != 3 || len(res.Skipped) != 0 {
		t.Fatalf("all: %+v %v", res, err)
	}
	if w.count(`SELECT count(*) FROM issued_documents WHERE kind = 'certificate' AND revoked_at IS NULL`) != 4 ||
		w.count(`SELECT count(*) FROM issued_documents WHERE kind = 'certificate' AND revoked_at IS NOT NULL`) != 2 {
		t.Fatal("re-issue revocation")
	}
	if w.count(`SELECT count(*) FROM issued_documents WHERE recipient_name = 'Bob Author'`) != 1 {
		t.Fatal("co-author certificate")
	}
	_ = p1
}

func TestAutoLetterIdempotent(t *testing.T) {
	w := newWorld(t)
	sam := w.user("sam@example.org", "Sam", "Submitter")
	acc := w.sub("accepted", false, sam.ID, author("Ada", "ada@example.org", true, true))
	e := events.DecisionNotified{SubmissionID: acc.ID, ConferenceID: w.conf.ID, Acronym: w.conf.Acronym, Number: acc.Number,
		Title: acc.Title, Decision: "accepted", Recipients: []string{"sam@example.org"}}
	ctx := context.Background()
	for i := 0; i < 3; i++ { // redelivery
		if err := w.svc.onDecision(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if n := w.count(`SELECT count(*) FROM issued_documents WHERE submission_id = $1`, acc.ID); n != 1 {
		t.Fatalf("%d letters", n)
	}
	if n := w.count(`SELECT count(*) FROM outgoing_emails WHERE template_key = 'acceptance_letter'`); n != 1 {
		t.Fatalf("%d emails", n)
	}
	if w.count(`SELECT count(*) FROM issued_documents WHERE emailed_at IS NOT NULL`) != 1 {
		t.Fatal("emailed_at")
	}
	// a notified rejection revokes the letter (idempotently); unavailable renderers do nothing
	// (and do not fail the event)
	e.Decision = "rejected"
	for i := 0; i < 2; i++ {
		if err := w.svc.onDecision(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if w.count(`SELECT count(*) FROM issued_documents WHERE submission_id = $1 AND revoked_at IS NULL`, acc.ID) != 0 {
		t.Fatal("letter of a rejected paper not revoked")
	}
	e.Decision, e.Note = "accepted", "new notification"
	w.render.unavailable = true
	if err := w.svc.onDecision(ctx, e); err != nil {
		t.Fatal(err)
	}
	w.render.unavailable = false
	// a new notification (different payload) re-issues and revokes the old letter
	if err := w.svc.onDecision(ctx, e); err != nil {
		t.Fatal(err)
	}
	if w.count(`SELECT count(*) FROM issued_documents WHERE submission_id = $1 AND revoked_at IS NULL`, acc.ID) != 1 ||
		w.count(`SELECT count(*) FROM issued_documents WHERE submission_id = $1`, acc.ID) != 2 {
		t.Fatal("re-notification")
	}
}

func TestFormatting(t *testing.T) {
	d := func(s string) *time.Time { v, _ := time.Parse("2006-01-02", s); return &v }
	cases := map[string]string{
		formatDates(d("2027-04-10"), d("2027-04-12")): "10–12 April 2027",
		formatDates(d("2027-04-28"), d("2027-05-02")): "28 April – 2 May 2027",
		formatDates(d("2027-12-30"), d("2028-01-02")): "30 December 2027 – 2 January 2028",
		formatDates(d("2027-04-10"), nil):             "10 April 2027",
		formatDates(nil, nil):                         "",
		fileSafe("ICAI 2027"):                         "ICAI-2027",
		fileSafe("Çağ/Konf"):                          "a-Konf",
		fileSafe("..."):                               "document",
	}
	for got, want := range cases {
		if got != want {
			t.Fatalf("%q != %q", got, want)
		}
	}
}

func TestIssueCommitteeCertificates(t *testing.T) {
	w := newWorld(t)
	ctx := w.chair
	chair := w.user("pcchair@example.org", "Pat", "Chair")
	ann := w.user("ann@example.org", "Ann", "Reviewer")
	nomail := w.user("", "Nils", "Nomail")
	w.members = []confinfo.Member{
		{UserID: chair.ID, FirstName: "Pat", LastName: "Chair", Email: chair.Email, IsChair: true, IsPC: true},
		{UserID: ann.ID, FirstName: "Ann", LastName: "Reviewer", Email: ann.Email, IsPC: true},
		{UserID: nomail.ID, FirstName: "Nils", LastName: "Nomail", IsPC: true},
	}

	res, err := w.svc.IssueCommitteeCertificates(ctx, w.conf.Slug, DocCommitteeIssueInput{UserIds: []uuid.UUID{}, SendEmail: true})
	if err != nil || res.Issued != 3 || res.Emailed != 2 || len(res.Skipped) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	pages := strings.Join(w.render.pages, "\n")
	if !strings.Contains(pages, "Program Committee Chair") || !strings.Contains(pages, "Program Committee Member") ||
		!strings.Contains(pages, "Pat Chair") || !strings.Contains(pages, "size: A4 landscape") {
		t.Fatal("committee certificate page")
	}
	if w.count(`SELECT count(*) FROM outgoing_emails WHERE template_key = 'committee_certificate' AND to_addresses = '{ann@example.org}'
		AND cardinality(attachment_document_ids) = 1`) != 1 {
		t.Fatal("committee certificate email")
	}

	// re-issue one member revokes only that member's previous certificate; unknown ids are skipped
	stranger := uuid.New()
	res, err = w.svc.IssueCommitteeCertificates(ctx, w.conf.Slug, DocCommitteeIssueInput{UserIds: []uuid.UUID{ann.ID, ann.ID, stranger}})
	if err != nil || res.Issued != 1 || res.Emailed != 0 || len(res.Skipped) != 1 || res.Skipped[0].UserId != stranger {
		t.Fatalf("%+v %v", res, err)
	}
	if w.count(`SELECT count(*) FROM issued_documents WHERE kind = 'committee_certificate' AND revoked_at IS NULL`) != 3 ||
		w.count(`SELECT count(*) FROM issued_documents WHERE kind = 'committee_certificate' AND revoked_at IS NOT NULL`) != 1 {
		t.Fatal("re-issue revocation")
	}

	docs, err := w.svc.ListIssued(ctx, w.conf.Slug, nil)
	if err != nil || len(docs) != 4 || docs[0].SubmissionId != nil || docs[0].UserId == nil || docs[0].Role == nil {
		t.Fatalf("%+v %v", docs, err)
	}
	// verification and download work without a paper
	var current DocIssued
	for _, d := range docs {
		if !d.Revoked && d.RecipientName == "Ann Reviewer" {
			current = d
		}
	}
	token := strings.TrimPrefix(current.VerifyUrl, "http://site/verify/")
	v, err := w.svc.Verify(context.Background(), token)
	if err != nil || !v.Valid || v.Role == nil || *v.Role != "Program Committee Member" || v.RecipientName != "Ann Reviewer" {
		t.Fatalf("%+v %v", v, err)
	}
	rc, name, err := w.svc.Download(context.Background(), token)
	if err != nil || name != "ICAI-2027-committee-certificate-Ann-Reviewer.pdf" {
		t.Fatalf("%q %v", name, err)
	}
	rc.Close()

	// resend; members without email cannot be resent
	if err := w.svc.Resend(ctx, current.Id); err != nil {
		t.Fatal(err)
	}
	for _, d := range docs {
		if d.RecipientName == "Nils Nomail" {
			isStatus(t, w.svc.Resend(ctx, d.Id), 422)
		}
	}

	// non-chairs cannot issue
	member := w.user("m@example.org", "M", "Member")
	_, err = w.svc.IssueCommitteeCertificates(auth.WithUser(context.Background(), &auth.User{ID: member.ID}), w.conf.Slug, DocCommitteeIssueInput{})
	if err == nil {
		t.Fatal("non-chair issued committee certificates")
	}
}

func TestConferenceStatement(t *testing.T) {
	w := newWorld(t)
	ctx := w.chair
	ann := w.user("ann@example.org", "Ann", "Author")
	w.sub("accepted", true, ann.ID, author("Ann", "ann@example.org", true, true), author("Bo", "bo@example.org", false, false))
	w.sub("accepted", true, ann.ID, author("Ann", "ANN@example.org", true, true))
	w.sub("accepted", false, ann.ID, author("Cy", "cy@example.org", true, true))
	w.sub("withdrawn", false, ann.ID, author("Di", "di@example.org", true, true))

	stats, err := w.svc.statementStats(ctx, w.conf.ID)
	if err != nil || stats != (StatsData{Submissions: 4, Accepted: 3, Presented: 2, PresentedAuthors: 2}) {
		t.Fatalf("%+v %v", stats, err)
	}

	first, err := w.svc.IssueStatement(ctx, w.conf.Slug)
	if err != nil || first.Kind != ConferenceStatement || first.SubmissionId != nil || first.UserId != nil {
		t.Fatalf("%+v %v", first, err)
	}
	page := w.render.pages[len(w.render.pages)-1]
	if !strings.Contains(page, "received 4 paper submissions, and 3 papers were accepted") ||
		!strings.Contains(page, "written by 2 authors") || !strings.Contains(page, "size: A4 portrait") {
		t.Fatal("statement page: " + page)
	}

	// publishing again leaves one valid statement
	second, err := w.svc.IssueStatement(ctx, w.conf.Slug)
	if err != nil || w.count(`SELECT count(*) FROM issued_documents WHERE kind = 'conference_statement' AND revoked_at IS NULL`) != 1 {
		t.Fatalf("%+v %v", second, err)
	}
	old, err := w.svc.Verify(context.Background(), strings.TrimPrefix(first.VerifyUrl, "http://site/verify/"))
	if err != nil || old.Valid || !old.Revoked {
		t.Fatalf("%+v %v", old, err)
	}
	token := strings.TrimPrefix(second.VerifyUrl, "http://site/verify/")
	v, err := w.svc.Verify(context.Background(), token)
	if err != nil || !v.Valid || v.Kind != ConferenceStatement {
		t.Fatalf("%+v %v", v, err)
	}
	rc, name, err := w.svc.Download(context.Background(), token)
	if err != nil || name != "ICAI-2027-conference-statement.pdf" {
		t.Fatalf("%q %v", name, err)
	}
	rc.Close()
	isStatus(t, w.svc.Resend(ctx, second.Id), 422)

	_, err = w.svc.IssueStatement(auth.WithUser(context.Background(), &auth.User{ID: ann.ID}), w.conf.Slug)
	if err == nil {
		t.Fatal("non-chair published a statement")
	}
}
