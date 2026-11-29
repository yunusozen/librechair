package review_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	openapi_types "github.com/oapi-codegen/runtime/types"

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
	t     *testing.T
	pool  *pgxpool.Pool
	ids   *identity.Service
	confs *conference.Service
	subs  *submission.Service
	svc   *review.Service
	mod   *review.Module

	adminCtx context.Context
	chairCtx context.Context
	clock    time.Time
}

func setup(t *testing.T) *env {
	pool := testutil.DB(t)
	q := queue.New()
	bus := events.NewBus(q)
	store, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ids := identity.NewService(pool, bus, time.Hour)
	confs := conference.NewService(pool, bus, ids, config.Config{})
	subs := submission.NewService(pool, bus, confs, confs, ids, store)
	svc := review.NewService(pool, bus, confs, subs, confs, ids)
	e := &env{t: t, pool: pool, ids: ids, confs: confs, subs: subs, svc: svc}
	e.mod = review.NewModule(svc, q, bus)
	notification.NewModule(notification.NewService(pool, q, nil, config.Config{SiteURL: "http://site"}), q, bus)
	if err := q.Build(pool, false, nil); err != nil {
		t.Fatal(err)
	}
	e.clock = time.Now()
	svc.SetClock(func() time.Time { return e.clock })
	e.adminCtx, _ = e.user("admin@example.org", "Ada", "", true)
	e.chairCtx, _ = e.user("chair@example.org", "Cem", "Chair Univ", false)
	return e
}

func (e *env) user(email, first, affiliation string, admin bool) (context.Context, *auth.User) {
	e.t.Helper()
	ctx := context.Background()
	if admin {
		if err := e.ids.CreateAdmin(ctx, email, "correct-horse-1", first, "Admin"); err != nil {
			e.t.Fatal(err)
		}
	} else if err := e.ids.Signup(ctx, identity.SignupInput{Email: email, Password: "correct-horse-1", FirstName: first, LastName: "Test", Affiliation: affiliation}); err != nil {
		e.t.Fatal(err)
	}
	pu, err := e.ids.UserByEmail(ctx, email)
	if err != nil {
		e.t.Fatal(err)
	}
	u := &auth.User{ID: pu.ID, Email: pu.Email, FirstName: pu.FirstName, LastName: pu.LastName, IsSiteAdmin: admin, EmailVerified: true}
	return auth.WithUser(ctx, u), u
}

// pc creates a user with the PC role in slug.
func (e *env) pc(slug, email, first, affiliation string) (context.Context, *auth.User) {
	ctx, u := e.user(email, first, affiliation, false)
	e.member(slug, u.ID, "pc")
	return ctx, u
}

func (e *env) member(slug string, uid uuid.UUID, role string) {
	e.exec(`INSERT INTO conference_members (conference_id, user_id, role) SELECT id, $2, $3 FROM conferences WHERE slug = $1`, slug, uid, role)
}

type conf struct {
	slug  string
	topic uuid.UUID
}

// newConf creates an open, double-blind conference (acronym "ICAI 2027") with one topic.
func (e *env) newConf(slug string) conf {
	e.t.Helper()
	d := func(s string) openapi_types.Date {
		t, _ := time.Parse("2006-01-02", s)
		return openapi_types.Date{Time: t}
	}
	req, err := e.confs.CreateRequest(e.chairCtx, conference.ConfRequestInput{Name: "International Conference on AI", Acronym: "ICAI 2027",
		SeriesName: "ICAI " + slug, OrganizerInstitution: "Uni", StartDate: d("2027-04-10"), EndDate: d("2027-04-12"), Description: "CFP"})
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.confs.Approve(e.adminCtx, req.Id, conference.ConfApproveInput{Slug: slug}); err != nil {
		e.t.Fatal(err)
	}
	tp, err := e.confs.CreateTopic(e.chairCtx, slug, "Machine learning")
	if err != nil {
		e.t.Fatal(err)
	}
	e.exec(`UPDATE conferences SET status = 'open', submission_deadline = now() + interval '7 days', allow_supplementary = true,
		blind_review = 'double', reviewers_per_paper = 2 WHERE slug = $1`, slug)
	return conf{slug: slug, topic: tp.Id}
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

var pdfBytes = []byte("%PDF-1.7\n% test paper\n%%EOF\n")

type author struct{ first, email, affiliation string }

// submit creates a paper by ctx's user with the given authors (first is corresponding).
func (e *env) submit(ctx context.Context, c conf, title string, authors ...author) submission.SubDetail {
	e.t.Helper()
	in := submission.SubInput{Title: title, Abstract: strings.Repeat("This paper studies automated reviewing. ", 3),
		Keywords: []string{"reviewing"}, TopicIds: []uuid.UUID{c.topic}}
	for i, a := range authors {
		in.Authors = append(in.Authors, submission.SubAuthorInput{FirstName: a.first, LastName: "Author", Email: a.email,
			Affiliation: a.affiliation, Country: "TR", IsCorresponding: i == 0})
	}
	d, err := e.subs.Create(ctx, c.slug, in, &submission.Upload{Name: "My Secret Name.pdf", Size: int64(len(pdfBytes)), Body: bytes.NewReader(pdfBytes)})
	if err != nil {
		e.t.Fatal(err)
	}
	return d
}

func (e *env) events(eventType string) []map[string]any {
	e.t.Helper()
	rows, err := e.pool.Query(context.Background(),
		`SELECT args->'payload' FROM river_job WHERE args->>'type' = $1 AND args->>'subscriber' = 'notification' ORDER BY id`, eventType)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var raw []byte
		_ = rows.Scan(&raw)
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		out = append(out, m)
	}
	return out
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

func fields(err error) map[string]string {
	var he *httpx.Error
	if errors.As(err, &he) {
		return he.Fields
	}
	return nil
}

func ptr[T any](v T) *T { return &v }

func validReview(submit bool) review.RevReviewInput {
	return review.RevReviewInput{OverallScore: ptr(2), Confidence: ptr(4), Originality: ptr(3), Summary: "Sum",
		CommentsToAuthors: strings.Repeat("Solid work. ", 6), ConfidentialComments: "secret", Submit: submit}
}

// world: one conference with a chair (Cem), three PC members and two papers by an author.
type world struct {
	c                conf
	authorCtx        context.Context
	r1, r2, r3       *auth.User
	r1Ctx, r2Ctx     context.Context
	r3Ctx            context.Context
	p1, p2           submission.SubDetail
	outsiderCtx      context.Context
	chairOnlyCtx     context.Context
	chairOnly        *auth.User
	chairWhoReviews  *auth.User
	chairReviewerCtx context.Context
}

func (e *env) world() world {
	w := world{c: e.newConf("icai-2027")}
	w.authorCtx, _ = e.user("author@example.org", "Ayse", "Author Univ", false)
	w.r1Ctx, w.r1 = e.pc(w.c.slug, "r1@example.org", "Rita", "Uni One")
	w.r2Ctx, w.r2 = e.pc(w.c.slug, "r2@example.org", "Raj", "Uni Two")
	w.r3Ctx, w.r3 = e.pc(w.c.slug, "r3@example.org", "Rob", "Uni Three")
	w.outsiderCtx, _ = e.user("out@example.org", "Otto", "Nowhere", false)
	w.p1 = e.submit(w.authorCtx, w.c, "First Paper Title", author{"Ayse", "author@example.org", "Author Univ"})
	w.p2 = e.submit(w.authorCtx, w.c, "Second Paper Title", author{"Ayse", "author@example.org", "Author Univ"}, author{"Zed", "zed@example.org", "Zed Labs"})
	e.exec(`UPDATE conferences SET status = 'review' WHERE slug = $1`, w.c.slug)
	return w
}

func (e *env) assign(w world, sub uuid.UUID, reviewer uuid.UUID) review.RevAssignmentRef {
	e.t.Helper()
	e.clock = e.clock.Add(time.Millisecond) // distinct assignment times: stable "Reviewer N" labels
	ref, err := e.svc.Assign(e.chairCtx, w.c.slug, sub, reviewer, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	return ref
}

// ---------------------------------------------------------------------------

func TestAccess(t *testing.T) {
	e := setup(t)
	w := e.world()

	if _, err := e.svc.Home(w.outsiderCtx, w.c.slug); code(err) != "forbidden" {
		t.Fatalf("outsider home: %v", err)
	}
	if _, err := e.svc.BiddingList(w.outsiderCtx, w.c.slug); code(err) != "forbidden" {
		t.Fatalf("outsider papers: %v", err)
	}
	if _, err := e.svc.BiddingList(context.Background(), w.c.slug); code(err) != "unauthorized" {
		t.Fatalf("anonymous: %v", err)
	}
	if _, err := e.svc.Overview(w.r1Ctx, w.c.slug); code(err) != "forbidden" {
		t.Fatalf("reviewer overview: %v", err)
	}
	if _, err := e.svc.Assign(w.r1Ctx, w.c.slug, w.p1.Id, w.r1.ID, nil); code(err) != "forbidden" {
		t.Fatalf("reviewer assign: %v", err)
	}
	home, err := e.svc.Home(w.r1Ctx, w.c.slug)
	if err != nil || home.IsChair || home.BlindReview != review.RevHomeBlindReviewDouble || len(home.Assignments) != 0 {
		t.Fatalf("reviewer home: %+v %v", home, err)
	}
	// the chair (no PC role) uses chair endpoints but cannot be assigned
	if _, err := e.svc.Overview(e.chairCtx, w.c.slug); err != nil {
		t.Fatal(err)
	}
	chair, _ := e.ids.UserByEmail(context.Background(), "chair@example.org")
	if _, err := e.svc.Assign(e.chairCtx, w.c.slug, w.p1.Id, chair.ID, nil); fields(err)["reviewerId"] == "" {
		t.Fatalf("assign chair without PC role: %v", err)
	}
	if _, err := e.svc.Assign(e.chairCtx, w.c.slug, w.p1.Id, uuid.New(), nil); fields(err)["reviewerId"] == "" {
		t.Fatalf("assign stranger: %v", err)
	}
	// reviewer of another conference cannot see this one; assignment of another reviewer is 404
	ref := e.assign(w, w.p1.Id, w.r1.ID)
	if _, err := e.svc.Workspace(w.r2Ctx, ref.Id); code(err) != "not_found" {
		t.Fatalf("other reviewer workspace: %v", err)
	}
	if _, err := e.svc.Workspace(e.chairCtx, ref.Id); code(err) != "not_found" {
		t.Fatalf("chair workspace: %v", err)
	}
	if _, err := e.svc.SaveReview(w.r2Ctx, ref.Id, validReview(false)); code(err) != "not_found" {
		t.Fatalf("other reviewer save: %v", err)
	}
	if err := e.svc.Unassign(w.r1Ctx, ref.Id, false); code(err) != "not_found" {
		t.Fatalf("reviewer unassign: %v", err)
	}
	// losing the PC role hides the assignment
	e.exec(`DELETE FROM conference_members WHERE user_id = $1`, w.r1.ID)
	if _, err := e.svc.Workspace(w.r1Ctx, ref.Id); code(err) != "not_found" {
		t.Fatalf("former PC workspace: %v", err)
	}
	if mine, err := e.svc.ListMine(w.r1Ctx); err != nil || len(mine) != 0 {
		t.Fatalf("former PC list: %+v %v", mine, err)
	}
}

func TestHardConflict(t *testing.T) {
	e := setup(t)
	w := e.world()
	// r1 becomes a co-author by email (case-insensitive) of a new paper; r2 is its submitter
	e.exec(`UPDATE conferences SET status = 'open' WHERE slug = $1`, w.c.slug)
	p := e.submit(w.r2Ctx, w.c, "Paper by Reviewers", author{"Raj", "r2@example.org", "Uni Two"}, author{"Rita", "R1@Example.org", "Elsewhere"})

	for _, r := range []uuid.UUID{w.r1.ID, w.r2.ID} {
		if _, err := e.svc.Assign(e.chairCtx, w.c.slug, p.Id, r, nil); code(err) != "conflict" {
			t.Fatalf("assign author %v: %v", r, err)
		}
		if err := e.svc.SetConflict(e.chairCtx, w.c.slug, p.Id, r, false, ""); code(err) != "author_conflict" {
			t.Fatalf("remove author conflict: %v", err)
		}
	}
	if err := e.svc.DeclareConflict(w.r1Ctx, w.c.slug, p.Id, false, ""); code(err) != "conflict_not_editable" {
		t.Fatalf("retract author conflict: %v", err)
	}
	data, err := e.svc.AssignmentData(e.chairCtx, w.c.slug)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, c := range data.Conflicts {
		if c.SubmissionId == p.Id && c.Source == review.Author {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("author conflicts in assignment data: %+v", data.Conflicts)
	}
	papers, _ := e.svc.BiddingList(w.r1Ctx, w.c.slug)
	for _, bp := range papers {
		if bp.SubmissionId == p.Id && (!bp.Conflict || bp.ConflictEditable) {
			t.Fatalf("bidding conflict state: %+v", bp)
		}
	}
}

func TestAutoConflicts(t *testing.T) {
	e := setup(t)
	w := e.world()
	e.exec(`UPDATE conferences SET status = 'open' WHERE slug = $1`, w.c.slug)
	// an author at r3's affiliation (different case and spacing)
	p := e.submit(w.authorCtx, w.c, "Affiliated Paper", author{"Ayse", "author@example.org", "  uni three "})
	if n := e.count(`SELECT count(*) FROM river_job WHERE args->>'type' = 'submission.created' AND args->>'subscriber' = 'review'`); n != 3 {
		t.Fatalf("review subscribed to submission.created: %d", n)
	}
	// event delivery
	if err := e.svc.SyncSubmissionConflicts(context.Background(), p.Id); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM conflicts WHERE submission_id = $1 AND user_id = $2 AND source = 'auto'`, p.Id, w.r3.ID); n != 1 {
		t.Fatalf("auto conflict: %d", n)
	}
	if _, err := e.svc.Assign(e.chairCtx, w.c.slug, p.Id, w.r3.ID, nil); code(err) != "conflict" {
		t.Fatalf("assign auto-conflicted: %v", err)
	}
	if err := e.svc.DeclareConflict(w.r3Ctx, w.c.slug, p.Id, false, ""); code(err) != "conflict_not_editable" {
		t.Fatalf("reviewer retracts auto conflict: %v", err)
	}
	// chair dismisses: it never comes back automatically
	if err := e.svc.SetConflict(e.chairCtx, w.c.slug, p.Id, w.r3.ID, false, ""); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SyncSubmissionConflicts(context.Background(), p.Id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.AssignmentData(e.chairCtx, w.c.slug); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM conflicts WHERE submission_id = $1 AND user_id = $2`, p.Id, w.r3.ID); n != 0 {
		t.Fatalf("dismissed conflict came back: %d", n)
	}
	e.assign(w, p.Id, w.r3.ID)

	// a new PC member with a matching affiliation: detected lazily by the assignment data
	_, late := e.pc(w.c.slug, "late@example.org", "Lia", "UNI THREE")
	data, err := e.svc.AssignmentData(e.chairCtx, w.c.slug)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range data.Conflicts {
		found = found || (c.SubmissionId == p.Id && c.UserId == late.ID && c.Source == review.Auto)
	}
	if !found {
		t.Fatalf("lazy auto conflict missing: %+v", data.Conflicts)
	}
	// authors change: the automatic conflict no longer applies and is removed on update
	in := submission.SubInput{Title: "Affiliated Paper", Abstract: strings.Repeat("This paper studies automated reviewing. ", 3),
		Keywords: []string{"reviewing"}, TopicIds: []uuid.UUID{w.c.topic},
		Authors: []submission.SubAuthorInput{{FirstName: "Ayse", LastName: "Author", Email: "author@example.org", Affiliation: "Author Univ", IsCorresponding: true}}}
	if _, err := e.subs.Update(w.authorCtx, p.Id, in); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SyncSubmissionConflicts(context.Background(), p.Id); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM conflicts WHERE submission_id = $1 AND user_id = $2`, p.Id, late.ID); n != 0 {
		t.Fatalf("stale auto conflict kept: %d", n)
	}
}

func TestSelfDeclaredConflict(t *testing.T) {
	e := setup(t)
	w := e.world()
	ref1 := e.assign(w, w.p1.Id, w.r1.ID)
	if err := e.svc.DeclareConflict(w.r1Ctx, w.c.slug, w.p1.Id, true, "Former student"); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM review_assignments WHERE id = $1`, ref1.Id); n != 0 {
		t.Fatal("unsubmitted assignment kept after conflict")
	}
	papers, _ := e.svc.BiddingList(w.r1Ctx, w.c.slug)
	for _, bp := range papers {
		if bp.SubmissionId == w.p1.Id && (!bp.Conflict || !bp.ConflictEditable || *bp.ConflictReason != "Former student" || bp.Assigned) {
			t.Fatalf("bid paper: %+v", bp)
		}
	}
	// retract, then the reviewer can be assigned again
	if err := e.svc.DeclareConflict(w.r1Ctx, w.c.slug, w.p1.Id, false, ""); err != nil {
		t.Fatal(err)
	}
	e.assign(w, w.p1.Id, w.r1.ID)

	// a submitted review blocks a new conflict (reviewer or chair)
	ref2 := e.assign(w, w.p1.Id, w.r2.ID)
	if _, err := e.svc.SaveReview(w.r2Ctx, ref2.Id, validReview(true)); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.DeclareConflict(w.r2Ctx, w.c.slug, w.p1.Id, true, "x"); code(err) != "review_submitted" {
		t.Fatalf("declare with submitted review: %v", err)
	}
	if err := e.svc.SetConflict(e.chairCtx, w.c.slug, w.p1.Id, w.r2.ID, true, "x"); code(err) != "review_submitted" {
		t.Fatalf("chair conflict with submitted review: %v", err)
	}
	if n := e.count(`SELECT count(*) FROM conflicts WHERE submission_id = $1 AND user_id = $2`, w.p1.Id, w.r2.ID); n != 0 {
		t.Fatal("conflict stored despite 409")
	}
	// chair conflict removes r1's unsubmitted assignment; r1 cannot retract it
	if err := e.svc.SetConflict(e.chairCtx, w.c.slug, w.p1.Id, w.r1.ID, true, "Same lab"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.DeclareConflict(w.r1Ctx, w.c.slug, w.p1.Id, false, ""); code(err) != "conflict_not_editable" {
		t.Fatalf("retract chair conflict: %v", err)
	}
	if n := e.count(`SELECT count(*) FROM review_assignments WHERE submission_id = $1 AND reviewer_id = $2`, w.p1.Id, w.r1.ID); n != 0 {
		t.Fatal("assignment kept after chair conflict")
	}
	if err := e.svc.SetConflict(e.chairCtx, w.c.slug, w.p1.Id, w.outsiderUserID(e), true, ""); fields(err)["userId"] == "" {
		t.Fatalf("conflict for non-member: %v", err)
	}
}

func (w world) outsiderUserID(e *env) uuid.UUID {
	u, _ := e.ids.UserByEmail(context.Background(), "out@example.org")
	return u.ID
}

func TestBidding(t *testing.T) {
	e := setup(t)
	w := e.world()
	if err := e.svc.SetBid(w.r1Ctx, w.c.slug, w.p1.Id, ptr(review.Eager)); code(err) != "bidding_closed" {
		t.Fatalf("closed: %v", err)
	}
	e.exec(`UPDATE conferences SET bidding_open = true WHERE slug = $1`, w.c.slug)
	if err := e.svc.SetBid(w.r1Ctx, w.c.slug, w.p1.Id, ptr(review.Eager)); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SetBid(w.r1Ctx, w.c.slug, w.p2.Id, ptr(review.No)); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SetBid(w.r1Ctx, w.c.slug, w.p2.Id, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SetBid(w.r1Ctx, w.c.slug, w.p2.Id, ptr(review.RevPreference("maybe"))); fields(err)["preference"] == "" {
		t.Fatalf("bad preference: %v", err)
	}
	if err := e.svc.SetBid(w.outsiderCtx, w.c.slug, w.p1.Id, ptr(review.Eager)); code(err) != "forbidden" {
		t.Fatalf("outsider bid: %v", err)
	}
	papers, err := e.svc.BiddingList(w.r1Ctx, w.c.slug)
	if err != nil || len(papers) != 2 {
		t.Fatalf("papers: %v %v", papers, err)
	}
	if papers[0].MyBid == nil || *papers[0].MyBid != review.Eager || papers[1].MyBid != nil {
		t.Fatalf("bids: %+v", papers)
	}
	if papers[0].Authors != nil {
		t.Fatal("double-blind bidding list has authors")
	}
	// conflicted papers cannot be bid on
	if err := e.svc.DeclareConflict(w.r1Ctx, w.c.slug, w.p2.Id, true, ""); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SetBid(w.r1Ctx, w.c.slug, w.p2.Id, ptr(review.Willing)); code(err) != "conflict" {
		t.Fatalf("conflicted bid: %v", err)
	}
	// withdrawn papers disappear from the list and cannot be bid on
	if _, err := e.subs.Withdraw(w.authorCtx, w.p1.Id); err != nil {
		t.Fatal(err)
	}
	papers, _ = e.svc.BiddingList(w.r1Ctx, w.c.slug)
	if len(papers) != 1 || papers[0].SubmissionId != w.p2.Id {
		t.Fatalf("withdrawn still listed: %+v", papers)
	}
	if err := e.svc.SetBid(w.r1Ctx, w.c.slug, w.p1.Id, ptr(review.Eager)); code(err) != "paper_withdrawn" {
		t.Fatalf("bid on withdrawn: %v", err)
	}
	// single-blind: authors without emails
	e.exec(`UPDATE conferences SET blind_review = 'single' WHERE slug = $1`, w.c.slug)
	papers, _ = e.svc.BiddingList(w.r2Ctx, w.c.slug)
	raw, _ := json.Marshal(papers)
	if papers[0].Authors == nil || len(*papers[0].Authors) != 2 || (*papers[0].Authors)[1].Name != "Zed Author" || strings.Contains(string(raw), "@") {
		t.Fatalf("single-blind authors: %s", raw)
	}
}

func TestAssignAndRespond(t *testing.T) {
	e := setup(t)
	w := e.world()
	due := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	ref, err := e.svc.Assign(e.chairCtx, w.c.slug, w.p1.Id, w.r1.ID, &due)
	if err != nil || ref.Status != review.RevAssignmentStatusPending || ref.ReviewStatus != review.RevReviewStateNone {
		t.Fatalf("assign: %+v %v", ref, err)
	}
	ev := e.events("review.assigned")
	if len(ev) != 1 || ev[0]["reviewerEmail"] != "r1@example.org" || ev[0]["number"] != 1.0 || ev[0]["dueAt"] != "2027-03-01T12:00:00Z" || ev[0]["timezone"] != "Europe/Istanbul" {
		t.Fatalf("assigned event: %v", ev)
	}
	if _, err := e.svc.Assign(e.chairCtx, w.c.slug, w.p1.Id, w.r1.ID, nil); code(err) != "already_assigned" {
		t.Fatalf("duplicate: %v", err)
	}
	if _, err := e.svc.Respond(w.r1Ctx, ref.Id, false, "  "); fields(err)["reason"] == "" {
		t.Fatalf("decline without reason: %v", err)
	}
	sum, err := e.svc.Respond(w.r1Ctx, ref.Id, false, "On leave")
	if err != nil || sum.Status != review.RevAssignmentStatusDeclined || sum.DueAt == nil || !sum.DueAt.Equal(due) {
		t.Fatalf("decline: %+v %v", sum, err)
	}
	ev = e.events("review.assignment_declined")
	if len(ev) != 1 || ev[0]["reason"] != "On leave" || ev[0]["reviewerName"] != "Rita Test" || ev[0]["slug"] != w.c.slug {
		t.Fatalf("declined event: %v", ev)
	}
	if chairs := ev[0]["chairEmails"].([]any); len(chairs) == 0 || chairs[0] != "chair@example.org" {
		t.Fatalf("chair emails: %v", ev[0]["chairEmails"])
	}
	if _, err := e.svc.Respond(w.r1Ctx, ref.Id, true, ""); code(err) != "not_pending" {
		t.Fatalf("respond twice: %v", err)
	}
	// declined: no editing, no files, does not count towards load
	ws, err := e.svc.Workspace(w.r1Ctx, ref.Id)
	if err != nil || ws.CanEdit || len(ws.Files) != 0 {
		t.Fatalf("declined workspace: %+v %v", ws, err)
	}
	if _, err := e.svc.SaveReview(w.r1Ctx, ref.Id, validReview(false)); code(err) != "review_closed" {
		t.Fatalf("save declined: %v", err)
	}
	data, _ := e.svc.AssignmentData(e.chairCtx, w.c.slug)
	for _, r := range data.Reviewers {
		if r.UserId == w.r1.ID && r.Load != 0 {
			t.Fatalf("declined counted as load: %+v", r)
		}
	}
	// accept
	ref2 := e.assign(w, w.p1.Id, w.r2.ID)
	if sum, err := e.svc.Respond(w.r2Ctx, ref2.Id, true, ""); err != nil || sum.Status != review.RevAssignmentStatusAccepted || sum.DueAt != nil {
		t.Fatalf("accept: %+v %v", sum, err)
	}
	// chair updates the due date, then unassigns
	if err := e.svc.UpdateAssignment(e.chairCtx, ref2.Id, &due); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Unassign(e.chairCtx, ref2.Id, false); err != nil {
		t.Fatal(err)
	}
	// withdrawn papers cannot get reviewers
	if _, err := e.subs.Withdraw(w.authorCtx, w.p2.Id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Assign(e.chairCtx, w.c.slug, w.p2.Id, w.r3.ID, nil); code(err) != "paper_withdrawn" {
		t.Fatalf("assign withdrawn: %v", err)
	}
}

func TestReviewLifecycle(t *testing.T) {
	e := setup(t)
	w := e.world()
	ref := e.assign(w, w.p1.Id, w.r1.ID)

	bad := review.RevReviewInput{OverallScore: ptr(5), Clarity: ptr(0)}
	if f := fields(errOf(e.svc.SaveReview(w.r1Ctx, ref.Id, bad))); f["overallScore"] == "" || f["clarity"] == "" || len(f) != 2 {
		t.Fatalf("ranges: %v", f)
	}
	draft, err := e.svc.SaveReview(w.r1Ctx, ref.Id, review.RevReviewInput{Summary: "half done"})
	if err != nil || draft.Status != review.RevReviewStatusDraft || draft.SubmittedAt != nil {
		t.Fatalf("draft: %+v %v", draft, err)
	}
	ws, _ := e.svc.Workspace(w.r1Ctx, ref.Id)
	if ws.Assignment.Status != review.RevAssignmentStatusAccepted || ws.Assignment.ReviewStatus != review.RevReviewStateDraft || ws.CanDiscuss {
		t.Fatalf("draft accepts the assignment: %+v", ws.Assignment)
	}
	if f := fields(errOf(e.svc.SaveReview(w.r1Ctx, ref.Id, review.RevReviewInput{CommentsToAuthors: "short", Submit: true}))); f["overallScore"] == "" ||
		f["confidence"] == "" || f["commentsToAuthors"] == "" {
		t.Fatalf("submit validation: %v", f)
	}
	sub, err := e.svc.SaveReview(w.r1Ctx, ref.Id, validReview(true))
	if err != nil || sub.Status != review.RevReviewStatusSubmitted || sub.SubmittedAt == nil {
		t.Fatalf("submit: %+v %v", sub, err)
	}
	if n := e.count(`SELECT count(*) FROM river_job WHERE args->>'type' = 'review.submitted'`); n != 0 {
		t.Log("review.submitted has no subscribers; nothing enqueued")
	}
	ws, _ = e.svc.Workspace(w.r1Ctx, ref.Id)
	if ws.Assignment.Status != review.RevAssignmentStatusCompleted || !ws.CanDiscuss || !ws.CanEdit {
		t.Fatalf("after submit: %+v", ws)
	}
	// editing after submission keeps it submitted (and validated) and keeps the first submission time
	first := *sub.SubmittedAt
	e.clock = e.clock.Add(time.Hour)
	in := validReview(false)
	in.OverallScore = ptr(-1)
	edited, err := e.svc.SaveReview(w.r1Ctx, ref.Id, in)
	if err != nil || edited.Status != review.RevReviewStatusSubmitted || *edited.OverallScore != -1 || !edited.SubmittedAt.Equal(first) {
		t.Fatalf("edit: %+v %v", edited, err)
	}
	in.CommentsToAuthors = "too short now"
	if f := fields(errOf(e.svc.SaveReview(w.r1Ctx, ref.Id, in))); f["commentsToAuthors"] == "" {
		t.Fatalf("edit validation: %v", f)
	}
	// decisions phase: closed
	e.exec(`UPDATE conferences SET status = 'decisions' WHERE slug = $1`, w.c.slug)
	if _, err := e.svc.SaveReview(w.r1Ctx, ref.Id, validReview(true)); code(err) != "review_closed" {
		t.Fatalf("decisions phase: %v", err)
	}
	if ws, _ := e.svc.Workspace(w.r1Ctx, ref.Id); ws.CanEdit {
		t.Fatal("canEdit in decisions phase")
	}
	// unassign needs force once submitted
	e.exec(`UPDATE conferences SET status = 'review' WHERE slug = $1`, w.c.slug)
	if err := e.svc.Unassign(e.chairCtx, ref.Id, false); code(err) != "review_submitted" {
		t.Fatalf("unassign submitted: %v", err)
	}
	if err := e.svc.Remind(e.chairCtx, ref.Id); code(err) != "review_submitted" {
		t.Fatalf("remind submitted: %v", err)
	}
	if err := e.svc.Unassign(e.chairCtx, ref.Id, true); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM reviews WHERE assignment_id = $1`, ref.Id); n != 0 {
		t.Fatal("review kept after forced unassign")
	}
}

func errOf[T any](_ T, err error) error { return err }

func TestWorkspaceDoubleBlind(t *testing.T) {
	e := setup(t)
	w := e.world()
	ref := e.assign(w, w.p2.Id, w.r1.ID)
	ws, err := e.svc.Workspace(w.r1Ctx, ref.Id)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(ws)
	if ws.Paper.Authors != nil || strings.Contains(string(raw), "Zed") || strings.Contains(string(raw), "@") || strings.Contains(string(raw), "Secret") {
		t.Fatalf("double-blind workspace leaks: %s", raw)
	}
	if len(ws.Files) != 1 || ws.Files[0].Kind != review.Paper || ws.Paper.Number != 2 || len(ws.Paper.Topics) != 1 {
		t.Fatalf("workspace: %+v", ws)
	}
	dl, err := e.svc.Download(w.r1Ctx, ref.Id, ws.Files[0].Id)
	if err != nil {
		t.Fatal(err)
	}
	dl.Body.Close()
	if dl.Filename != "ICAI2027_paper_2.pdf" || dl.ContentType != "application/pdf" {
		t.Fatalf("download: %+v", dl)
	}
	if _, err := e.svc.Download(w.r2Ctx, ref.Id, ws.Files[0].Id); code(err) != "not_found" {
		t.Fatalf("other reviewer download: %v", err)
	}
	if _, err := e.svc.Download(w.r1Ctx, ref.Id, uuid.New()); code(err) != "not_found" {
		t.Fatalf("unknown file: %v", err)
	}
	e.exec(`UPDATE conferences SET blind_review = 'single' WHERE slug = $1`, w.c.slug)
	ws, _ = e.svc.Workspace(w.r1Ctx, ref.Id)
	raw, _ = json.Marshal(ws)
	if ws.Paper.Authors == nil || len(*ws.Paper.Authors) != 2 || strings.Contains(string(raw), "@") {
		t.Fatalf("single-blind workspace: %s", raw)
	}
	// withdrawn: hidden from the reviewer
	if _, err := e.subs.Withdraw(w.authorCtx, w.p2.Id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Workspace(w.r1Ctx, ref.Id); code(err) != "not_found" {
		t.Fatalf("withdrawn workspace: %v", err)
	}
	if mine, _ := e.svc.ListMine(w.r1Ctx); len(mine) != 0 {
		t.Fatalf("withdrawn in my reviews: %+v", mine)
	}
}

func TestOtherReviewsAndDiscussion(t *testing.T) {
	e := setup(t)
	w := e.world()
	// the chair also reviews (chair + PC)
	chair, _ := e.ids.UserByEmail(context.Background(), "chair@example.org")
	e.member(w.c.slug, chair.ID, "pc")
	a1 := e.assign(w, w.p1.Id, w.r1.ID)
	a2 := e.assign(w, w.p1.Id, w.r2.ID)
	a3 := e.assign(w, w.p1.Id, chair.ID)

	if _, err := e.svc.SaveReview(w.r1Ctx, a1.Id, validReview(true)); err != nil {
		t.Fatal(err)
	}
	// r2 has not submitted: no other reviews, no discussion
	ws2, _ := e.svc.Workspace(w.r2Ctx, a2.Id)
	if len(ws2.OtherReviews) != 0 || ws2.CanDiscuss {
		t.Fatalf("r2 before submitting: %+v", ws2)
	}
	if _, err := e.svc.ListDiscussion(w.r2Ctx, w.c.slug, w.p1.Id); code(err) != "forbidden" {
		t.Fatalf("r2 discussion: %v", err)
	}
	if _, err := e.svc.ListDiscussion(w.r3Ctx, w.c.slug, w.p1.Id); code(err) != "forbidden" {
		t.Fatalf("unassigned reviewer discussion: %v", err)
	}
	r2 := validReview(true)
	r2.OverallScore, r2.Confidence = ptr(-2), ptr(2)
	if _, err := e.svc.SaveReview(w.r2Ctx, a2.Id, r2); err != nil {
		t.Fatal(err)
	}
	ws2, _ = e.svc.Workspace(w.r2Ctx, a2.Id)
	if len(ws2.OtherReviews) != 1 || ws2.OtherReviews[0].ReviewerLabel != "Reviewer 1" || *ws2.OtherReviews[0].Review.OverallScore != 2 {
		t.Fatalf("other reviews: %+v", ws2.OtherReviews)
	}
	e.exec(`UPDATE conferences SET pc_see_other_reviews = false WHERE slug = $1`, w.c.slug)
	if ws2, _ = e.svc.Workspace(w.r2Ctx, a2.Id); len(ws2.OtherReviews) != 0 {
		t.Fatal("other reviews visible although disabled")
	}

	// discussion
	if _, err := e.svc.PostComment(w.r1Ctx, w.c.slug, w.p1.Id, "  "); fields(err)["body"] == "" {
		t.Fatalf("empty comment: %v", err)
	}
	c1, err := e.svc.PostComment(w.r1Ctx, w.c.slug, w.p1.Id, "I like it")
	if err != nil || c1.AuthorLabel != "Reviewer 1" || !c1.IsMine {
		t.Fatalf("r1 comment: %+v %v", c1, err)
	}
	e.clock = e.clock.Add(time.Second)
	if _, err := e.svc.PostComment(w.r2Ctx, w.c.slug, w.p1.Id, "I do not"); err != nil {
		t.Fatal(err)
	}
	e.clock = e.clock.Add(time.Second)
	if _, err := e.svc.PostComment(e.chairCtx, w.c.slug, w.p1.Id, "Please converge"); err != nil {
		t.Fatal(err)
	}
	e.clock = e.clock.Add(time.Second)
	if _, err := e.svc.PostComment(e.adminCtx, w.c.slug, w.p1.Id, "Admin here"); err != nil {
		t.Fatal(err)
	}
	labels := func(ctx context.Context) []string {
		cs, err := e.svc.ListDiscussion(ctx, w.c.slug, w.p1.Id)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, c := range cs {
			out = append(out, c.AuthorLabel)
		}
		return out
	}
	if got := strings.Join(labels(w.r2Ctx), "|"); got != "Reviewer 1|Reviewer 2|Reviewer 3|Chair" {
		t.Fatalf("reviewer labels: %s", got)
	}
	if got := strings.Join(labels(e.chairCtx), "|"); got != "Rita Test|Raj Test|Cem Test|Ada Admin" {
		t.Fatalf("chair labels: %s", got)
	}
	// conflicted users never see the discussion (even chairs)
	if err := e.svc.SetConflict(e.chairCtx, w.c.slug, w.p1.Id, w.r3.ID, true, "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.ListDiscussion(w.r3Ctx, w.c.slug, w.p1.Id); code(err) != "conflict" {
		t.Fatalf("conflicted discussion: %v", err)
	}
	_ = a3
}

func TestOverviewScores(t *testing.T) {
	e := setup(t)
	w := e.world()
	e.exec(`UPDATE conferences SET review_deadline = $2 WHERE slug = $1`, w.c.slug, e.clock.Add(-time.Hour))
	a1 := e.assign(w, w.p1.Id, w.r1.ID)
	a2 := e.assign(w, w.p1.Id, w.r2.ID)
	a3 := e.assign(w, w.p1.Id, w.r3.ID)
	e.assign(w, w.p2.Id, w.r3.ID)
	in := validReview(true)
	in.OverallScore, in.Confidence = ptr(3), ptr(5)
	if _, err := e.svc.SaveReview(w.r1Ctx, a1.Id, in); err != nil {
		t.Fatal(err)
	}
	in.OverallScore, in.Confidence = ptr(-1), ptr(1)
	if _, err := e.svc.SaveReview(w.r2Ctx, a2.Id, in); err != nil {
		t.Fatal(err)
	}
	// a draft never counts
	if _, err := e.svc.SaveReview(w.r3Ctx, a3.Id, review.RevReviewInput{OverallScore: ptr(-3), Confidence: ptr(5)}); err != nil {
		t.Fatal(err)
	}
	ov, err := e.svc.Overview(e.chairCtx, w.c.slug)
	if err != nil {
		t.Fatal(err)
	}
	if len(ov.Rows) != 2 || ov.ReviewersPerPaper != 2 {
		t.Fatalf("overview: %+v", ov)
	}
	r := ov.Rows[0]
	if r.SubmittedCount != 2 || *r.AverageScore != 1 || *r.ScoreSpread != 4 || r.TargetCount != 2 || len(r.Reviewers) != 3 {
		t.Fatalf("row: %+v", r)
	}
	if w := *r.WeightedScore; w < 2.33 || w > 2.34 { // (3*5 - 1*1) / 6
		t.Fatalf("weighted: %v", w)
	}
	if ov.Rows[1].AverageScore != nil || ov.Rows[1].SubmittedCount != 0 {
		t.Fatalf("row 2: %+v", ov.Rows[1])
	}
	tot := ov.Totals
	if tot.Papers != 2 || tot.FullyAssigned != 1 || tot.Assignments != 4 || tot.SubmittedReviews != 2 || tot.Overdue != 2 {
		t.Fatalf("totals: %+v", tot)
	}
	if !*r.Reviewers[2].Overdue || *r.Reviewers[0].Overdue || r.Reviewers[0].Name != "Rita Test" || *r.Reviewers[0].OverallScore != 3 {
		t.Fatalf("chips: %+v", r.Reviewers)
	}
	cp, err := e.svc.PaperReviews(e.chairCtx, w.c.slug, w.p1.Id)
	if err != nil || len(cp.Assignments) != 3 || cp.Assignments[0].Review.ConfidentialComments != "secret" || cp.Summary.SubmittedCount != 2 ||
		cp.Paper.Authors == nil || cp.AuthorNames != "Ayse Author" {
		t.Fatalf("chair paper: %+v %v", cp, err)
	}
	// withdrawn papers leave the overview
	if _, err := e.subs.Withdraw(w.authorCtx, w.p2.Id); err != nil {
		t.Fatal(err)
	}
	if ov, _ := e.svc.Overview(e.chairCtx, w.c.slug); len(ov.Rows) != 1 {
		t.Fatalf("withdrawn in overview: %d", len(ov.Rows))
	}
	// a chair who authored a paper does not see its reviewers
	e.exec(`UPDATE conferences SET status = 'open' WHERE slug = $1`, w.c.slug)
	chairCtx := e.chairCtx
	p3 := e.submit(chairCtx, w.c, "Chair Own Paper", author{"Cem", "chair@example.org", "Chair Univ"})
	// another chair assigns (the conflicted chair may not: 403 conflict)
	if _, err := e.svc.Assign(e.chairCtx, w.c.slug, p3.Id, w.r1.ID, nil); code(err) != "conflict" {
		t.Fatalf("chair assigns to own paper: %v", err)
	}
	if _, err := e.svc.Assign(e.adminCtx, w.c.slug, p3.Id, w.r1.ID, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.PaperReviews(e.chairCtx, w.c.slug, p3.Id); code(err) != "conflict" {
		t.Fatalf("chair own paper: %v", err)
	}
	ov, _ = e.svc.Overview(e.chairCtx, w.c.slug)
	for _, row := range ov.Rows {
		if row.SubmissionId == p3.Id && len(row.Reviewers) != 0 {
			t.Fatalf("chair sees reviewers of own paper: %+v", row)
		}
	}
	if ov, _ := e.svc.Overview(e.adminCtx, w.c.slug); len(ov.Rows[len(ov.Rows)-1].Reviewers) != 1 {
		t.Fatal("other chairs should see reviewers")
	}
}

func TestAutoAssign(t *testing.T) {
	e := setup(t)
	w := e.world()
	e.exec(`UPDATE conferences SET status = 'open' WHERE slug = $1`, w.c.slug)
	p3 := e.submit(w.authorCtx, w.c, "Third Paper Title", author{"Ayse", "author@example.org", "Author Univ"})
	e.exec(`UPDATE conferences SET status = 'review', bidding_open = true WHERE slug = $1`, w.c.slug)
	_, r4 := e.pc(w.c.slug, "r4@example.org", "Rae", "Uni Four")
	e.exec(`UPDATE conference_members SET max_reviews = 1 WHERE user_id = $1`, r4.ID)
	// r1 refuses paper 1; r2 is conflicted with paper 2; r3 has the topic and is eager on paper 3
	if err := e.svc.SetBid(w.r1Ctx, w.c.slug, w.p1.Id, ptr(review.No)); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SetConflict(e.chairCtx, w.c.slug, w.p2.Id, w.r2.ID, true, ""); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SetBid(w.r3Ctx, w.c.slug, p3.Id, ptr(review.Eager)); err != nil {
		t.Fatal(err)
	}
	e.exec(`INSERT INTO member_topics (conference_id, user_id, topic_id) SELECT id, $2, $3 FROM conferences WHERE slug = $1`, w.c.slug, w.r3.ID, w.c.topic)

	dry, err := e.svc.AutoAssign(e.chairCtx, w.c.slug, true, nil)
	if err != nil || dry.Created || len(dry.Proposals) != 6 || len(dry.Unfilled) != 0 {
		t.Fatalf("dry run: %+v %v", dry, err)
	}
	if n := e.count(`SELECT count(*) FROM review_assignments`); n != 0 {
		t.Fatal("dry run wrote assignments")
	}
	load := map[uuid.UUID]int{}
	for _, p := range dry.Proposals {
		load[p.ReviewerId]++
		if (p.SubmissionId == w.p1.Id && p.ReviewerId == w.r1.ID) || (p.SubmissionId == w.p2.Id && p.ReviewerId == w.r2.ID) {
			t.Fatalf("violates bid/conflict: %+v", p)
		}
		if p.SubmissionId == p3.Id && p.ReviewerId == w.r3.ID && p.Reason != "eager bid, 1 matching topic" {
			t.Fatalf("reason: %q", p.Reason)
		}
	}
	if load[r4.ID] != 1 || load[w.r1.ID] < 1 || load[w.r2.ID] < 1 || load[w.r3.ID] < 1 {
		t.Fatalf("load: %v", load)
	}
	res, err := e.svc.AutoAssign(e.chairCtx, w.c.slug, false, nil)
	if err != nil || !res.Created || len(res.Proposals) != 6 {
		t.Fatalf("apply: %+v %v", res, err)
	}
	if n := e.count(`SELECT count(*) FROM review_assignments`); n != 6 {
		t.Fatalf("assignments written: %d", n)
	}
	if n := len(e.events("review.assigned")); n != 6 {
		t.Fatalf("assigned events: %d", n)
	}
	// nothing left to do; a higher target reports what cannot be filled
	if again, _ := e.svc.AutoAssign(e.chairCtx, w.c.slug, true, nil); len(again.Proposals) != 0 {
		t.Fatalf("second run: %+v", again)
	}
	more, err := e.svc.AutoAssign(e.chairCtx, w.c.slug, true, ptr(5))
	if err != nil || len(more.Unfilled) != 3 {
		t.Fatalf("target 5: %+v %v", more, err)
	}
	if _, err := e.svc.AutoAssign(e.chairCtx, w.c.slug, true, ptr(11)); fields(err)["reviewersPerPaper"] == "" {
		t.Fatalf("bad target: %v", err)
	}
}

func TestReminders(t *testing.T) {
	e := setup(t)
	w := e.world()
	base := time.Date(2027, 3, 1, 9, 0, 0, 0, time.UTC)
	due := base.Add(10 * 24 * time.Hour)
	e.exec(`UPDATE conferences SET review_deadline = $2, reminder_days_before = 3 WHERE slug = $1`, w.c.slug, due)
	e.clock = base
	a1 := e.assign(w, w.p1.Id, w.r1.ID) // conference deadline
	a2 := e.assign(w, w.p2.Id, w.r2.ID)
	a3 := e.assign(w, w.p1.Id, w.r3.ID)
	if _, err := e.svc.SaveReview(w.r3Ctx, a3.Id, validReview(true)); err != nil { // submitted: never reminded
		t.Fatal(err)
	}
	if _, err := e.svc.Respond(w.r2Ctx, a2.Id, false, "busy"); err != nil { // declined: never reminded
		t.Fatal(err)
	}
	run := func(at time.Time) int {
		t.Helper()
		e.clock = at
		before := len(e.events("review.reminder_due"))
		if err := e.svc.RunReminders(context.Background()); err != nil {
			t.Fatal(err)
		}
		return len(e.events("review.reminder_due")) - before
	}
	if n := run(base.Add(6 * 24 * time.Hour)); n != 0 {
		t.Fatalf("too early: %d", n)
	}
	if n := run(due.Add(-2 * 24 * time.Hour)); n != 1 {
		t.Fatalf("due soon: %d", n)
	}
	ev := e.events("review.reminder_due")
	if ev[0]["overdue"] != false || ev[0]["reviewerEmail"] != "r1@example.org" || ev[0]["assignmentId"] != a1.Id.String() {
		t.Fatalf("due soon event: %v", ev[0])
	}
	if n := run(due.Add(-24 * time.Hour)); n != 0 {
		t.Fatalf("due soon twice: %d", n)
	}
	if n := run(due.Add(time.Hour)); n != 1 {
		t.Fatalf("first overdue: %d", n)
	}
	if e.events("review.reminder_due")[1]["overdue"] != true {
		t.Fatal("overdue flag")
	}
	if n := run(due.Add(2 * 24 * time.Hour)); n != 0 {
		t.Fatalf("overdue too soon: %d", n)
	}
	sent := 1
	for d := 4; d <= 30; d++ {
		sent += run(due.Add(time.Duration(d) * 24 * time.Hour))
	}
	if sent != 3 {
		t.Fatalf("overdue reminders: %d", sent)
	}
	if n := e.count(`SELECT reminder_count FROM review_assignments WHERE id = $1`, a1.Id); n != 4 {
		t.Fatalf("reminder_count: %d", n)
	}
	// manual reminder: always sent, counted
	if err := e.svc.Remind(e.chairCtx, a1.Id); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT reminder_count FROM review_assignments WHERE id = $1`, a1.Id); n != 5 {
		t.Fatalf("manual reminder count: %d", n)
	}
	if err := e.svc.Remind(e.chairCtx, a2.Id); code(err) != "assignment_declined" {
		t.Fatalf("remind declined: %v", err)
	}
	if err := e.svc.Remind(w.r1Ctx, a1.Id); code(err) != "not_found" {
		t.Fatalf("reviewer remind: %v", err)
	}
	// withdrawn papers and disabled reminders
	_, r4 := e.pc(w.c.slug, "r4@example.org", "Rae", "Uni Four")
	a4 := e.assign(w, w.p2.Id, r4.ID)
	if err := e.svc.UpdateAssignment(e.chairCtx, a4.Id, ptr(e.clock.Add(24*time.Hour))); err != nil {
		t.Fatal(err)
	}
	if _, err := e.subs.Withdraw(w.authorCtx, w.p2.Id); err != nil {
		t.Fatal(err)
	}
	if n := run(e.clock.Add(time.Hour)); n != 0 {
		t.Fatalf("withdrawn reminded: %d", n)
	}
}
