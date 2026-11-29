package submission_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/librechair/librechair/internal/modules/conference"
	"github.com/librechair/librechair/internal/modules/identity"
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
	svc   *submission.Service
	store *storage.Local

	adminCtx context.Context
	chairCtx context.Context
}

func setup(t *testing.T) *env {
	pool := testutil.DB(t)
	q := queue.New()
	bus := events.NewBus(q)
	// Subscribers must exist for Publish to enqueue anything.
	events.Subscribe(bus, "test", func(context.Context, events.SubmissionCreated) error { return nil })
	events.Subscribe(bus, "test", func(context.Context, events.SubmissionUpdated) error { return nil })
	events.Subscribe(bus, "test", func(context.Context, events.SubmissionWithdrawn) error { return nil })
	events.Subscribe(bus, "test", func(context.Context, events.PaperUploaded) error { return nil })
	events.Subscribe(bus, "test", func(context.Context, events.DecisionNotified) error { return nil })
	if err := q.Build(pool, false, nil); err != nil {
		t.Fatal(err)
	}
	store, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ids := identity.NewService(pool, bus, time.Hour)
	confs := conference.NewService(pool, bus, ids, config.Config{})
	e := &env{t: t, pool: pool, ids: ids, confs: confs, store: store,
		svc: submission.NewService(pool, bus, confs, confs, ids, store)}
	e.adminCtx, _ = e.user("admin@example.org", "Ada", true)
	e.chairCtx, _ = e.user("chair@example.org", "Cem", false)
	return e
}

func (e *env) user(email, first string, admin bool) (context.Context, *auth.User) {
	e.t.Helper()
	ctx := context.Background()
	if admin {
		if err := e.ids.CreateAdmin(ctx, email, "correct-horse-1", first, "Admin"); err != nil {
			e.t.Fatal(err)
		}
	} else if err := e.ids.Signup(ctx, identity.SignupInput{Email: email, Password: "correct-horse-1", FirstName: first, LastName: "Test", Affiliation: "Uni"}); err != nil {
		e.t.Fatal(err)
	}
	pu, err := e.ids.UserByEmail(ctx, email)
	if err != nil {
		e.t.Fatal(err)
	}
	u := &auth.User{ID: pu.ID, Email: pu.Email, FirstName: pu.FirstName, LastName: pu.LastName, IsSiteAdmin: admin, EmailVerified: true}
	return auth.WithUser(ctx, u), u
}

type confFixture struct {
	slug         string
	track, topic uuid.UUID
	otherTopic   uuid.UUID // belongs to another conference
}

// newConf creates an open conference (deadline in a week, supplementary allowed) with one track and topic.
func (e *env) newConf(slug string) confFixture {
	e.t.Helper()
	req, err := e.confs.CreateRequest(e.chairCtx, conference.ConfRequestInput{Name: "International Conference on AI", Acronym: "ICAI 2027",
		SeriesName: "ICAI", OrganizerInstitution: "Uni", StartDate: date("2027-04-10"), EndDate: date("2027-04-12"), Description: "CFP"})
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.confs.Approve(e.adminCtx, req.Id, conference.ConfApproveInput{Slug: slug}); err != nil {
		e.t.Fatal(err)
	}
	tr, err := e.confs.CreateTrack(e.chairCtx, slug, conference.ConfTrackInput{Name: "Main"})
	if err != nil {
		e.t.Fatal(err)
	}
	tp, err := e.confs.CreateTopic(e.chairCtx, slug, "Machine learning")
	if err != nil {
		e.t.Fatal(err)
	}
	e.exec(`UPDATE conferences SET status = 'open', submission_deadline = now() + interval '7 days', allow_supplementary = true WHERE slug = $1`, slug)
	return confFixture{slug: slug, track: tr.Id, topic: tp.Id}
}

func (e *env) exec(sql string, args ...any) {
	e.t.Helper()
	if _, err := e.pool.Exec(context.Background(), sql, args...); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) lastEvent(eventType string) map[string]any {
	e.t.Helper()
	var raw []byte
	err := e.pool.QueryRow(context.Background(),
		`SELECT args->'payload' FROM river_job WHERE args->>'type' = $1 ORDER BY id DESC LIMIT 1`, eventType).Scan(&raw)
	if err != nil {
		e.t.Fatalf("no %s event: %v", eventType, err)
	}
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	return m
}

func (e *env) countEvents(eventType string) int {
	var n int
	_ = e.pool.QueryRow(context.Background(), `SELECT count(*) FROM river_job WHERE args->>'type' = $1`, eventType).Scan(&n)
	return n
}

func code(err error) string {
	var e *httpx.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func fields(err error) map[string]string {
	var e *httpx.Error
	if errors.As(err, &e) {
		return e.Fields
	}
	return nil
}

func date(s string) openapi_types.Date {
	t, _ := time.Parse("2006-01-02", s)
	return openapi_types.Date{Time: t}
}

var pdfBytes = []byte("%PDF-1.7\n% test paper\n%%EOF\n")

func pdf(name string) *submission.Upload {
	return &submission.Upload{Name: name, Size: int64(len(pdfBytes)), Body: bytes.NewReader(pdfBytes)}
}

func upload(name string, content []byte) *submission.Upload {
	return &submission.Upload{Name: name, Size: int64(len(content)), Body: bytes.NewReader(content)}
}

func emails(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}

func validInput(c confFixture) submission.SubInput {
	return submission.SubInput{
		Title:    "  Learning to Review Papers  ",
		Abstract: strings.Repeat("This paper studies automated reviewing. ", 3),
		Keywords: []string{" reviewing ", "AI", "ai", ""},
		TrackId:  &c.track,
		TopicIds: []uuid.UUID{c.topic},
		Authors: []submission.SubAuthorInput{
			{FirstName: "Ayse", LastName: "Kaya", Email: "Ayse@Example.org", Affiliation: "Uni A", Country: "TR", IsCorresponding: true, IsPresenter: true},
			{FirstName: "Bob", LastName: "Lee", Email: "bob@example.org", Affiliation: "Uni B"},
		},
	}
}

func TestCreateValidation(t *testing.T) {
	e := setup(t)
	c := e.newConf("icai-2027")
	ctx, _ := e.user("sub@example.org", "Sam", false)

	if _, err := e.svc.Create(context.Background(), c.slug, validInput(c), pdf("p.pdf")); code(err) != "unauthorized" {
		t.Fatalf("anonymous: %v", err)
	}

	other := e.newConf("other-2027")
	bad := validInput(c)
	bad.Title, bad.Abstract, bad.Keywords, bad.TrackId = "Shrt", "too short", []string{" ", ""}, nil
	bad.TopicIds = []uuid.UUID{other.topic}
	bad.Authors[0].IsCorresponding = false
	bad.Authors[1].Email = "AYSE@example.org"
	bad.Authors[1].Affiliation = " "
	_, err := e.svc.Create(ctx, c.slug, bad, upload("p.pdf", []byte("hello, not a pdf")))
	f := fields(err)
	for _, k := range []string{"title", "abstract", "keywords", "trackId", "topicIds", "authors", "authors.1.email", "authors.1.affiliation", "paper"} {
		if f[k] == "" {
			t.Fatalf("missing field error %q in %v (%v)", k, f, err)
		}
	}
	if len(f) != 9 {
		t.Fatalf("unexpected field errors: %v", f)
	}

	bad = validInput(c)
	bad.Authors = append(bad.Authors, submission.SubAuthorInput{FirstName: "X", LastName: "Y", Email: "not-an-email", Affiliation: "Z"})
	bad.TrackId = &other.track
	if f := fields(errOf(e.svc.Create(ctx, c.slug, bad, pdf("paper.PDF")))); f["authors.2.email"] == "" || f["trackId"] == "" || len(f) != 2 {
		t.Fatalf("author email / track: %v", f)
	}
	bad = validInput(c)
	bad.Authors = nil
	if f := fields(errOf(e.svc.Create(ctx, c.slug, bad, pdf("p.pdf")))); f["authors"] == "" {
		t.Fatalf("no authors: %v", f)
	}
	// PDF content with the wrong extension, missing paper
	if f := fields(errOf(e.svc.Create(ctx, c.slug, validInput(c), upload("paper.docx", pdfBytes)))); f["paper"] == "" || len(f) != 1 {
		t.Fatalf("docx: %v", f)
	}
	if f := fields(errOf(e.svc.Create(ctx, c.slug, validInput(c), nil))); f["paper"] == "" {
		t.Fatalf("missing paper: %v", f)
	}
	if n := e.countEvents("submission.created"); n != 0 {
		t.Fatalf("events after failures: %d", n)
	}

	// closed: deadline passed (also for chairs and site admins), draft hidden
	e.exec(`UPDATE conferences SET submission_deadline = now() - interval '1 minute' WHERE slug = $1`, c.slug)
	for _, cx := range []context.Context{ctx, e.chairCtx, e.adminCtx} {
		if _, err := e.svc.Create(cx, c.slug, validInput(c), pdf("p.pdf")); code(err) != "submissions_closed" {
			t.Fatalf("closed: %v", err)
		}
	}
	if _, err := e.svc.CreateLimit(ctx, c.slug); code(err) != "submissions_closed" {
		t.Fatalf("closed limit: %v", err)
	}
	e.exec(`UPDATE conferences SET status = 'draft', submission_deadline = NULL WHERE slug = $1`, c.slug)
	if _, err := e.svc.Create(ctx, c.slug, validInput(c), pdf("p.pdf")); code(err) != "not_found" {
		t.Fatalf("draft: %v", err)
	}
}

func errOf[T any](_ T, err error) error { return err }

func TestCreateSuccess(t *testing.T) {
	e := setup(t)
	c := e.newConf("icai-2027")
	ctx, sub := e.user("sub@example.org", "Sam", false)
	e.user("bob@example.org", "Bob", false) // co-author with an account

	if lim, err := e.svc.CreateLimit(ctx, c.slug); err != nil || lim != 21<<20 {
		t.Fatalf("limit %d %v", lim, err)
	}
	d1, err := e.svc.Create(ctx, c.slug, validInput(c), pdf("../My Paper.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	if d1.Number != 1 || d1.Title != "Learning to Review Papers" || d1.Status != submission.SubStatusSubmitted || d1.ConferenceAcronym != "ICAI 2027" {
		t.Fatalf("detail: %+v", d1)
	}
	if strings.Join(d1.Keywords, "|") != "reviewing|AI" || d1.Track == nil || d1.Track.Name != "Main" || len(d1.Topics) != 1 {
		t.Fatalf("keywords/track/topics: %+v", d1)
	}
	a := d1.Authors
	if len(a) != 2 || a[0].Email != "ayse@example.org" || a[0].Position != 0 || a[0].HasAccount || !a[1].HasAccount || a[1].Position != 1 {
		t.Fatalf("authors: %+v", a)
	}
	if len(d1.Files) != 1 || d1.Files[0].Version != 1 || d1.Files[0].Kind != submission.Paper || d1.Files[0].OriginalName != "My Paper.pdf" ||
		d1.Files[0].ContentType != "application/pdf" || d1.Files[0].SizeBytes != int64(len(pdfBytes)) {
		t.Fatalf("files: %+v", d1.Files)
	}
	p := d1.Permissions
	if !p.CanEdit || !p.CanUploadPaper || !p.CanUploadSupplementary || p.CanUploadCameraReady || !p.CanWithdraw || d1.ViewerIsChair {
		t.Fatalf("submitter permissions: %+v", p)
	}
	// stored file, hash, key layout
	var key, sum string
	_ = e.pool.QueryRow(context.Background(), `SELECT storage_key, sha256 FROM submission_files WHERE id = $1`, d1.Files[0].Id).Scan(&key, &sum)
	want := sha256.Sum256(pdfBytes)
	if sum != hex.EncodeToString(want[:]) || !strings.HasPrefix(key, "conferences/"+d1.ConferenceId.String()+"/submissions/"+d1.Id.String()+"/paper-v1-") || !strings.HasSuffix(key, ".pdf") {
		t.Fatalf("key %q sum %q", key, sum)
	}
	rc, err := e.store.Open(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(rc)
	rc.Close()
	if !bytes.Equal(got, pdfBytes) {
		t.Fatal("stored content differs")
	}

	ev := e.lastEvent("submission.created")
	if r := emails(ev["recipients"]); len(r) != 2 || r[0] != sub.Email || r[1] != "ayse@example.org" || ev["authorNames"] != "Ayse Kaya, Bob Lee" || ev["number"] != 1.0 {
		t.Fatalf("created event: %v", ev)
	}
	if ev := e.lastEvent("submission.paper_uploaded"); ev["kind"] != "paper" || ev["version"] != 1.0 || len(ev["recipients"].([]any)) != 0 {
		t.Fatalf("uploaded event: %v", ev)
	}

	// second submission gets the next number; the submitter as corresponding author is not duplicated
	in := validInput(c)
	in.Authors[1].Email, in.Authors[1].IsCorresponding = "SUB@example.org", true
	d2, err := e.svc.Create(ctx, c.slug, in, pdf("p.pdf"))
	if err != nil || d2.Number != 2 {
		t.Fatalf("second: %+v %v", d2.Number, err)
	}
	if r := emails(e.lastEvent("submission.created")["recipients"]); len(r) != 2 {
		t.Fatalf("dedupe recipients: %v", r)
	}
	// numbers are per conference
	c2 := e.newConf("other-2027")
	if d3, err := e.svc.Create(ctx, c2.slug, validInput(c2), pdf("p.pdf")); err != nil || d3.Number != 1 {
		t.Fatalf("other conference: %v %v", d3.Number, err)
	}
	if e.countEvents("submission.created") != 3 || e.countEvents("submission.paper_uploaded") != 3 {
		t.Fatal("event counts")
	}
	mine, err := e.svc.ListMine(ctx)
	if err != nil || len(mine) != 3 || !mine[0].HasPaper || mine[0].ConferenceSlug != "other-2027" {
		t.Fatalf("mine: %+v %v", mine, err)
	}
}

func TestAccess(t *testing.T) {
	e := setup(t)
	c := e.newConf("icai-2027")
	ctx, _ := e.user("sub@example.org", "Sam", false)
	d, err := e.svc.Create(ctx, c.slug, validInput(c), pdf("p.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	fileID := d.Files[0].Id

	// co-author signs up after the submission: access by email (case-insensitive)
	coCtx, _ := e.user("AYSE@example.org", "Ayse", false)
	got, err := e.svc.Get(coCtx, d.Id)
	if err != nil || !got.Permissions.CanEdit || !got.Authors[0].HasAccount {
		t.Fatalf("co-author: %+v %v", got.Permissions, err)
	}
	if mine, err := e.svc.ListMine(coCtx); err != nil || len(mine) != 1 || mine[0].AuthorNames != "Ayse Kaya, Bob Lee" || mine[0].TrackName == nil {
		t.Fatalf("co-author list: %+v %v", mine, err)
	}
	if dl, err := e.svc.Open(coCtx, d.Id, fileID); err != nil {
		t.Fatalf("co-author download: %v", err)
	} else {
		dl.Body.Close()
	}

	// strangers (including PC members) get 404 everywhere
	strangerCtx, _ := e.user("eve@example.org", "Eve", false)
	e.exec(`INSERT INTO conference_members (conference_id, user_id, role) SELECT id, (SELECT id FROM users WHERE email = 'eve@example.org'), 'pc' FROM conferences WHERE slug = $1`, c.slug)
	if _, err := e.svc.Get(strangerCtx, d.Id); code(err) != "not_found" {
		t.Fatalf("stranger get: %v", err)
	}
	if _, err := e.svc.Open(strangerCtx, d.Id, fileID); code(err) != "not_found" {
		t.Fatalf("stranger download: %v", err)
	}
	if _, err := e.svc.Update(strangerCtx, d.Id, validInput(c)); code(err) != "not_found" {
		t.Fatalf("stranger update: %v", err)
	}
	if _, err := e.svc.Withdraw(strangerCtx, d.Id); code(err) != "not_found" {
		t.Fatalf("stranger withdraw: %v", err)
	}
	if _, err := e.svc.Upload(strangerCtx, d.Id, "paper", pdf("p.pdf")); code(err) != "not_found" {
		t.Fatalf("stranger upload: %v", err)
	}
	if _, err := e.svc.Get(strangerCtx, uuid.New()); code(err) != "not_found" {
		t.Fatalf("unknown id: %v", err)
	}
	if _, err := e.svc.Get(context.Background(), d.Id); code(err) != "unauthorized" {
		t.Fatalf("anonymous: %v", err)
	}
	if _, err := e.svc.ChairList(strangerCtx, c.slug, nil); code(err) != "forbidden" {
		t.Fatalf("pc chair list: %v", err)
	}
	// a file of another submission is not reachable through this one
	d2, _ := e.svc.Create(strangerCtx, c.slug, validInputWith(c, "eve@example.org"), pdf("p.pdf"))
	if _, err := e.svc.Open(ctx, d.Id, d2.Files[0].Id); code(err) != "not_found" {
		t.Fatalf("cross-submission file: %v", err)
	}

	// chairs (and site admins) read everything but cannot act as authors
	for _, cx := range []context.Context{e.chairCtx, e.adminCtx} {
		list, err := e.svc.ChairList(cx, c.slug, nil)
		if err != nil || len(list) != 2 || list[0].Number != 1 || list[1].Number != 2 {
			t.Fatalf("chair list: %+v %v", list, err)
		}
		det, err := e.svc.Get(cx, d.Id)
		if err != nil || !det.ViewerIsChair || det.Permissions != (submission.SubPermissions{}) || len(det.Authors) != 2 {
			t.Fatalf("chair detail: %+v %v", det, err)
		}
		if _, err := e.svc.Update(cx, d.Id, validInput(c)); code(err) != "forbidden" {
			t.Fatalf("chair update: %v", err)
		}
		if _, err := e.svc.Withdraw(cx, d.Id); code(err) != "forbidden" {
			t.Fatalf("chair withdraw: %v", err)
		}
	}
	st := submission.SubStatusWithdrawn
	if list, err := e.svc.ChairList(e.chairCtx, c.slug, &st); err != nil || len(list) != 0 {
		t.Fatalf("status filter: %+v %v", list, err)
	}
	if s, err := e.svc.Settings(context.Background(), c.slug); err != nil || !s.IsOpen || len(s.Tracks) != 1 || s.MaxUploadMb != 20 || s.Acronym != "ICAI 2027" {
		t.Fatalf("settings: %+v %v", s, err)
	}
}

func (e *env) storedFiles() int {
	n := 0
	_ = filepath.WalkDir(e.store.Root, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return nil
	})
	return n
}

func validInputWith(c confFixture, email string) submission.SubInput {
	in := validInput(c)
	in.Authors = []submission.SubAuthorInput{{FirstName: "E", LastName: "V", Email: email, Affiliation: "X", IsCorresponding: true}}
	return in
}

func TestEditAndWithdraw(t *testing.T) {
	e := setup(t)
	c := e.newConf("icai-2027")
	ctx, _ := e.user("sub@example.org", "Sam", false)
	d, err := e.svc.Create(ctx, c.slug, validInput(c), pdf("p.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	coCtx, _ := e.user("bob@example.org", "Bob", false)

	in := validInput(c)
	in.Title = "A Better Title"
	in.Authors = []submission.SubAuthorInput{in.Authors[1], in.Authors[0]}
	in.Authors[0].IsCorresponding = true
	upd, err := e.svc.Update(coCtx, d.Id, in)
	if err != nil || upd.Title != "A Better Title" || upd.Authors[0].Email != "bob@example.org" || !upd.Authors[0].HasAccount {
		t.Fatalf("update: %+v %v", upd, err)
	}
	if ev := e.lastEvent("submission.updated"); len(emails(ev["recipients"])) != 3 || ev["title"] != "A Better Title" {
		t.Fatalf("updated event: %v", ev)
	}
	bad := in
	bad.Abstract = ""
	if f := fields(errOf(e.svc.Update(ctx, d.Id, bad))); f["abstract"] == "" {
		t.Fatalf("update validation: %v", f)
	}

	// after the deadline: no edits or paper uploads, but withdrawal still works
	e.exec(`UPDATE conferences SET submission_deadline = now() - interval '1 hour' WHERE slug = $1`, c.slug)
	if _, err := e.svc.Update(ctx, d.Id, in); code(err) != "submissions_closed" {
		t.Fatalf("edit after deadline: %v", err)
	}
	if _, err := e.svc.Upload(ctx, d.Id, "paper", pdf("p.pdf")); code(err) != "submissions_closed" {
		t.Fatalf("upload after deadline: %v", err)
	}
	got, _ := e.svc.Get(ctx, d.Id)
	if got.Permissions.CanEdit || got.Permissions.CanUploadPaper || !got.Permissions.CanWithdraw {
		t.Fatalf("permissions after deadline: %+v", got.Permissions)
	}
	w, err := e.svc.Withdraw(ctx, d.Id)
	if err != nil || w.Status != submission.SubStatusWithdrawn || w.Permissions.CanWithdraw {
		t.Fatalf("withdraw: %+v %v", w, err)
	}
	ev := e.lastEvent("submission.withdrawn")
	if r := emails(ev["chairEmails"]); len(r) != 1 || r[0] != "chair@example.org" || len(emails(ev["recipients"])) != 3 {
		t.Fatalf("withdrawn event: %v", ev)
	}
	if _, err := e.svc.Withdraw(ctx, d.Id); code(err) != "not_withdrawable" {
		t.Fatalf("second withdraw: %v", err)
	}
	e.exec(`UPDATE conferences SET submission_deadline = now() + interval '1 hour' WHERE slug = $1`, c.slug)
	if _, err := e.svc.Update(ctx, d.Id, in); code(err) != "not_editable" {
		t.Fatalf("edit withdrawn: %v", err)
	}
	// papers whose decision was notified cannot be withdrawn
	d2, _ := e.svc.Create(ctx, c.slug, validInput(c), pdf("p.pdf"))
	e.exec(`UPDATE submissions SET status = 'rejected', decision_note = 'Out of scope',
		decision_notified_at = now(), notified_status = 'rejected', notified_note = 'Out of scope' WHERE id = $1`, d2.Id)
	if _, err := e.svc.Withdraw(ctx, d2.Id); code(err) != "not_withdrawable" {
		t.Fatalf("withdraw decided: %v", err)
	}
	if got, _ := e.svc.Get(ctx, d2.Id); got.DecisionNote != "Out of scope" || got.Permissions != (submission.SubPermissions{}) {
		t.Fatalf("decided detail: %+v", got)
	}
}

func TestFileVersions(t *testing.T) {
	e := setup(t)
	c := e.newConf("icai-2027")
	ctx, _ := e.user("sub@example.org", "Sam", false)
	d, err := e.svc.Create(ctx, c.slug, validInput(c), pdf("p.pdf"))
	if err != nil {
		t.Fatal(err)
	}

	f2, err := e.svc.Upload(ctx, d.Id, "paper", pdf("revised.pdf"))
	if err != nil || f2.Version != 2 || f2.OriginalName != "revised.pdf" {
		t.Fatalf("paper v2: %+v %v", f2, err)
	}
	if ev := e.lastEvent("submission.paper_uploaded"); ev["version"] != 2.0 || len(ev["recipients"].([]any)) != 0 {
		t.Fatalf("v2 event: %v", ev)
	}
	got, _ := e.svc.Get(ctx, d.Id)
	if len(got.Files) != 2 || got.Files[0].Version != 2 || got.Files[1].Version != 1 {
		t.Fatalf("files newest first: %+v", got.Files)
	}
	if _, err := e.svc.Upload(ctx, d.Id, "paper", upload("x.pdf", []byte("PK\x03\x04zip"))); fields(err)["file"] == "" {
		t.Fatalf("zip as paper: %v", err)
	}
	zip, err := e.svc.Upload(ctx, d.Id, "supplementary", upload("data.zip", []byte("PK\x03\x04zipdata")))
	if err != nil || zip.Version != 1 || zip.ContentType != "application/zip" {
		t.Fatalf("supplementary: %+v %v", zip, err)
	}
	if _, err := e.svc.Upload(ctx, d.Id, "slides", pdf("p.pdf")); fields(err)["kind"] == "" {
		t.Fatalf("bad kind: %v", err)
	}
	e.exec(`UPDATE conferences SET allow_supplementary = false WHERE slug = $1`, c.slug)
	if _, err := e.svc.Upload(ctx, d.Id, "supplementary", pdf("s.pdf")); code(err) != "supplementary_not_allowed" {
		t.Fatalf("supplementary disabled: %v", err)
	}
	if _, err := e.svc.Upload(ctx, d.Id, "paper", &submission.Upload{Name: "big.pdf", Size: 21 << 20, Body: bytes.NewReader(pdfBytes)}); code(err) != "file_too_large" {
		t.Fatalf("too large: %v", err)
	}

	// the size reported by the client is understated: the stored file is removed when the transaction fails
	before := e.storedFiles()
	huge := append(append([]byte{}, pdfBytes...), make([]byte, 21<<20)...)
	if _, err := e.svc.Upload(ctx, d.Id, "paper", &submission.Upload{Name: "big.pdf", Size: 100, Body: bytes.NewReader(huge)}); code(err) != "file_too_large" {
		t.Fatalf("understated size: %v", err)
	}
	if after := e.storedFiles(); after != before {
		t.Fatalf("orphaned file left behind: %d -> %d", before, after)
	}

	// camera-ready: only accepted papers, only in the decisions/camera_ready phase before its deadline
	if _, err := e.svc.Upload(ctx, d.Id, "camera_ready", pdf("final.pdf")); code(err) != "not_accepted" {
		t.Fatalf("camera-ready while submitted: %v", err)
	}
	e.exec(`UPDATE submissions SET status = 'accepted', decision_notified_at = now(), notified_status = 'accepted' WHERE id = $1`, d.Id)
	if _, err := e.svc.Upload(ctx, d.Id, "camera_ready", pdf("final.pdf")); code(err) != "camera_ready_closed" {
		t.Fatalf("camera-ready during open phase: %v", err)
	}
	if _, err := e.svc.Upload(ctx, d.Id, "paper", pdf("p.pdf")); code(err) != "not_editable" {
		t.Fatalf("paper after acceptance: %v", err)
	}
	e.exec(`UPDATE conferences SET status = 'decisions', camera_ready_deadline = now() + interval '3 days' WHERE slug = $1`, c.slug)
	if got, _ := e.svc.Get(ctx, d.Id); !got.Permissions.CanUploadCameraReady || got.Permissions.CanEdit || got.Permissions.CanWithdraw {
		t.Fatalf("accepted permissions: %+v", got.Permissions)
	}
	cr, err := e.svc.Upload(ctx, d.Id, "camera_ready", pdf("final.pdf"))
	if err != nil || cr.Version != 1 || cr.Kind != submission.CameraReady {
		t.Fatalf("camera-ready: %+v %v", cr, err)
	}
	if ev := e.lastEvent("submission.paper_uploaded"); ev["kind"] != "camera_ready" || len(emails(ev["recipients"])) != 2 {
		t.Fatalf("camera-ready event: %v", ev)
	}
	if _, err := e.svc.Upload(e.chairCtx, d.Id, "camera_ready", pdf("final.pdf")); code(err) != "forbidden" {
		t.Fatalf("chair upload: %v", err)
	}
	e.exec(`UPDATE conferences SET camera_ready_deadline = now() - interval '1 minute' WHERE slug = $1`, c.slug)
	if _, err := e.svc.Upload(ctx, d.Id, "camera_ready", pdf("final.pdf")); code(err) != "camera_ready_closed" {
		t.Fatalf("camera-ready after deadline: %v", err)
	}
	var n int
	_ = e.pool.QueryRow(context.Background(), `SELECT count(*) FROM submission_files WHERE submission_id = $1`, d.Id).Scan(&n)
	if n != 4 {
		t.Fatalf("file rows: %d", n)
	}
}
