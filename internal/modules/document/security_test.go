package document

// Pre-pilot security audit (document module), wired with the real identity, conference and submission
// services. Tests named TestSecurityFixed* pin bugs found by the audit and since fixed (formerly TestSecurityBug*, which demonstrated open bugs) and are expected to FAIL until the
// production code is fixed; TestSecurityOK* pin properties that hold.

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/librechair/librechair/internal/modules/conference"
	"github.com/librechair/librechair/internal/modules/identity"
	"github.com/librechair/librechair/internal/modules/notification"
	"github.com/librechair/librechair/internal/modules/submission"
	"github.com/librechair/librechair/internal/platform/auth"
	"github.com/librechair/librechair/internal/platform/config"
	"github.com/librechair/librechair/internal/platform/events"
	"github.com/librechair/librechair/internal/platform/queue"
	"github.com/librechair/librechair/internal/platform/storage"
	"github.com/librechair/librechair/internal/platform/testutil"
)

type secWorld struct {
	t        *testing.T
	ids      *identity.Service
	confs    *conference.Service
	subs     *submission.Service
	docs     *Service
	render   *fakeRenderer
	chair    context.Context
	author   context.Context
	slug     string
	paper    submission.SubDetail
	otherCtx context.Context
}

func secUser(t *testing.T, ids *identity.Service, email, first string, admin bool) context.Context {
	t.Helper()
	ctx := context.Background()
	if admin {
		if err := ids.CreateAdmin(ctx, email, "correct-horse-1", first, "Admin"); err != nil {
			t.Fatal(err)
		}
	} else if err := ids.Signup(ctx, identity.SignupInput{Email: email, Password: "correct-horse-1", FirstName: first, LastName: "Test", Affiliation: "Uni"}); err != nil {
		t.Fatal(err)
	}
	pu, err := ids.UserByEmail(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	return auth.WithUser(ctx, &auth.User{ID: pu.ID, Email: pu.Email, FirstName: pu.FirstName, LastName: pu.LastName, IsSiteAdmin: admin, EmailVerified: true})
}

func newSecWorld(t *testing.T) *secWorld {
	pool := testutil.DB(t)
	store, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	q := queue.New()
	bus := events.NewBus(q)
	cfg := config.Config{SiteName: "LibreChair", SiteURL: "http://site"}
	w := &secWorld{t: t, render: &fakeRenderer{}, slug: "icai-2027"}
	w.ids = identity.NewService(pool, bus, time.Hour)
	w.confs = conference.NewService(pool, bus, w.ids, cfg)
	w.subs = submission.NewService(pool, bus, w.confs, w.confs, w.ids, store)
	notify := notification.NewService(pool, q, nil, cfg)
	notification.NewModule(notify, q, bus)
	w.docs = NewService(pool, store, w.render, w.confs, w.confs, w.subs, w.ids, notify, cfg)
	NewModule(w.docs, bus)
	if err := q.Build(pool, false, nil); err != nil {
		t.Fatal(err)
	}
	admin := secUser(t, w.ids, "admin@example.org", "Ada", true)
	w.chair = secUser(t, w.ids, "chair@example.org", "Cem", false)
	w.author = secUser(t, w.ids, "sam@example.org", "Sam", false)
	w.otherCtx = secUser(t, w.ids, "out@example.org", "Otto", false)
	d := func(s string) openapi_types.Date {
		tm, _ := time.Parse("2006-01-02", s)
		return openapi_types.Date{Time: tm}
	}
	req, err := w.confs.CreateRequest(w.chair, conference.ConfRequestInput{Name: "International Conference on AI", Acronym: "ICAI 2027",
		OrganizerInstitution: "Uni", StartDate: d("2027-04-10"), EndDate: d("2027-04-12"), Description: "CFP"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.confs.Approve(admin, req.Id, conference.ConfApproveInput{Slug: w.slug}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `UPDATE conferences SET status = 'open', submission_deadline = now() + interval '7 days' WHERE slug = $1`, w.slug); err != nil {
		t.Fatal(err)
	}
	pdfBytes := []byte("%PDF-1.7\n%%EOF\n")
	w.paper, err = w.subs.Create(w.author, w.slug, submission.SubInput{Title: "A Paper Title", Abstract: strings.Repeat("Long enough abstract text. ", 3),
		Keywords: []string{"k"}, Authors: []submission.SubAuthorInput{{FirstName: "Sam", LastName: "Test", Email: "sam@example.org",
			Affiliation: "Uni", IsCorresponding: true, IsPresenter: true}}},
		&submission.Upload{Name: "p.pdf", Size: int64(len(pdfBytes)), Body: bytes.NewReader(pdfBytes)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `UPDATE conferences SET status = 'decisions' WHERE slug = $1`, w.slug); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *secWorld) decide(decision string) {
	w.t.Helper()
	if _, err := w.subs.SetDecisions(w.chair, w.slug, []submission.DecisionInput{{SubmissionID: w.paper.Id, Decision: decision}}); err != nil {
		w.t.Fatal(err)
	}
}

// notify notifies the decision and runs the document subscriber for it (no job worker in tests).
func (w *secWorld) notify(decision string) {
	w.t.Helper()
	if _, _, err := w.subs.NotifyDecisions(w.chair, w.slug, []uuid.UUID{w.paper.Id}); err != nil {
		w.t.Fatal(err)
	}
	c, _ := w.confs.BySlug(context.Background(), w.slug)
	if err := w.docs.onDecision(context.Background(), events.DecisionNotified{SubmissionID: w.paper.Id, ConferenceID: c.ID, Slug: w.slug,
		Decision: decision, Number: w.paper.Number, Title: w.paper.Title}); err != nil {
		w.t.Fatal(err)
	}
}

// BUG: letters can be issued for accepted papers before the decision is notified, and the authors
// see them at once in their documents list (decision leak), with or without the email.
func TestSecurityFixedLetterBeforeNotificationVisibleToAuthors(t *testing.T) {
	w := newSecWorld(t)
	w.decide("accepted")
	res, err := w.docs.IssueLetters(w.chair, w.slug, DocIssueInput{SubmissionIds: []uuid.UUID{}, SendEmail: false})
	if err != nil {
		t.Fatal(err)
	}
	if res.Issued != 0 {
		t.Errorf("acceptance letter issued for a paper whose decision was not notified (issued=%d)", res.Issued)
	}
	docs, err := w.docs.ListForSubmission(w.author, w.paper.Id)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := w.subs.Get(w.author, w.paper.Id); got.Status != submission.SubStatusSubmitted {
		t.Fatalf("precondition: author status %s", got.Status)
	}
	if len(docs) != 0 {
		t.Errorf("author sees %d document(s) (%s) while their status is still 'submitted'", len(docs), docs[0].Kind)
	}
}

// BUG: when an accepted-and-notified paper is later rejected and the rejection is notified, its
// acceptance letter stays valid (public verification page says valid).
func TestSecurityFixedLetterSurvivesRejection(t *testing.T) {
	w := newSecWorld(t)
	w.decide("accepted")
	w.notify("accepted")
	docs, err := w.docs.ListForSubmission(w.author, w.paper.Id)
	if err != nil || len(docs) != 1 {
		t.Fatalf("precondition: automatic letter: %+v %v", docs, err)
	}
	token := strings.TrimPrefix(docs[0].VerifyUrl, "http://site/verify/")
	w.decide("rejected")
	w.notify("rejected")
	if got, _ := w.subs.Get(w.author, w.paper.Id); got.Status != submission.SubStatusRejected {
		t.Fatalf("precondition: author status %s", got.Status)
	}
	v, err := w.docs.Verify(context.Background(), token)
	if err != nil {
		t.Fatal(err)
	}
	if v.Valid {
		t.Errorf("acceptance letter of a rejected (and notified) paper still verifies as valid")
	}
}

// BUG: chair document templates can trigger network requests from the PDF renderer: the CSP blocks
// sub-resources but not <meta http-equiv="refresh"> navigation (proved live: headless Chrome fetched
// http://127.0.0.1:8096/api/health from a preview). The template is passed through unchanged.
func TestSecurityFixedTemplateMetaRefreshNotStripped(t *testing.T) {
	w := newSecWorld(t)
	in := DocTemplateInput{Html: `<meta http-equiv="refresh" content="0;url=http://169.254.169.254/latest/meta-data/"><p>{{.RecipientName}}</p>`}
	if _, err := w.docs.PreviewTemplate(w.chair, w.slug, AcceptanceLetter, in); err != nil {
		t.Fatalf("preview: %v", err)
	}
	page := w.render.pages[len(w.render.pages)-1]
	if strings.Contains(strings.ToLower(page), `http-equiv="refresh"`) {
		t.Errorf("rendered page still contains a meta refresh to an internal URL")
	}
}

// BUG: document templates can produce unbounded output (range over an integer), so one chair request
// can exhaust server memory. 52 bytes of template here render to ~10 MB of HTML.
func TestSecurityFixedTemplateOutputUnbounded(t *testing.T) {
	w := newSecWorld(t)
	in := DocTemplateInput{Html: `{{range 1000}}{{range 1000}}0123456789{{end}}{{end}}`}
	_, err := w.docs.PreviewTemplate(w.chair, w.slug, AcceptanceLetter, in)
	if err == nil && len(w.render.pages) > 0 {
		if n := len(w.render.pages[len(w.render.pages)-1]); n > 2*maxHTMLLen {
			t.Errorf("a %d-byte template rendered %d bytes of HTML (no output limit)", len(in.Html), n)
		}
	}
}

// OK: documents of a submission are only listed to its authors and the conference chairs; another
// conference's chair cannot revoke/resend them.
func TestSecurityOKDocumentAccess(t *testing.T) {
	w := newSecWorld(t)
	w.decide("accepted")
	w.notify("accepted")
	docs, err := w.docs.ListForSubmission(w.chair, w.paper.Id)
	if err != nil || len(docs) != 1 {
		t.Fatalf("chair list: %+v %v", docs, err)
	}
	if _, err := w.docs.ListForSubmission(w.otherCtx, w.paper.Id); err == nil || !strings.Contains(err.Error(), "not_found") {
		t.Errorf("outsider list: %v", err)
	}
	if err := w.docs.Revoke(w.otherCtx, docs[0].Id); err == nil {
		t.Errorf("outsider revoked a document")
	}
	if err := w.docs.Resend(w.author, docs[0].Id); err == nil {
		t.Errorf("author resent a document (chair-only)")
	}
	if _, err := w.docs.Verify(context.Background(), "not-a-uuid"); err == nil {
		t.Errorf("malformed token accepted")
	}
}
