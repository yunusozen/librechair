package submission_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"testing"

	"github.com/google/uuid"

	"github.com/librechair/librechair/internal/modules/submission"
)

type decisionFixture struct {
	c        confFixture
	authCtx  context.Context
	coCtx    context.Context
	a, b, wd submission.SubDetail
}

func (e *env) decisionFixture() decisionFixture {
	e.t.Helper()
	c := e.newConf("icai-2027")
	authCtx, _ := e.user("sub@example.org", "Sam", false)
	coCtx, _ := e.user("bob@example.org", "Bob", false) // non-corresponding co-author
	mk := func() submission.SubDetail {
		d, err := e.svc.Create(authCtx, c.slug, validInput(c), pdf("p.pdf"))
		if err != nil {
			e.t.Fatal(err)
		}
		return d
	}
	f := decisionFixture{c: c, authCtx: authCtx, coCtx: coCtx, a: mk(), b: mk(), wd: mk()}
	if _, err := e.svc.Withdraw(authCtx, f.wd.Id); err != nil {
		e.t.Fatal(err)
	}
	e.exec(`UPDATE conferences SET status = 'decisions', camera_ready_deadline = now() + interval '3 days' WHERE slug = $1`, c.slug)
	return f
}

func dec(id uuid.UUID, d, note string) submission.DecisionInput {
	return submission.DecisionInput{SubmissionID: id, Decision: d, Note: note}
}

func TestDecisionsSetAndClear(t *testing.T) {
	e := setup(t)
	f := e.decisionFixture()

	// only chairs
	if _, err := e.svc.ListDecisions(f.authCtx, f.c.slug); code(err) != "forbidden" {
		t.Fatalf("author list: %v", err)
	}
	if _, err := e.svc.SetDecisions(f.authCtx, f.c.slug, []submission.DecisionInput{dec(f.a.Id, "accepted", "")}); code(err) != "forbidden" {
		t.Fatalf("author set: %v", err)
	}
	rows, err := e.svc.ListDecisions(e.chairCtx, f.c.slug)
	if err != nil || len(rows) != 2 || rows[0].Status != submission.SubStatusSubmitted || rows[0].PresenterNames != "Ayse Kaya" || rows[0].AuthorNames != "Ayse Kaya, Bob Lee" {
		t.Fatalf("list (withdrawn excluded): %+v %v", rows, err)
	}

	rows, err = e.svc.SetDecisions(e.chairCtx, f.c.slug, []submission.DecisionInput{dec(f.a.Id, "accepted", "  Well done  "), dec(f.b.Id, "rejected", "Out of scope")})
	if err != nil || len(rows) != 2 || rows[0].Status != submission.SubStatusAccepted || rows[0].DecisionNote != "Well done" || rows[0].DecidedAt == nil ||
		rows[1].Status != submission.SubStatusRejected || rows[0].NotifiedAt != nil || rows[0].ChangedSinceNotified {
		t.Fatalf("set: %+v %v", rows, err)
	}
	first := *rows[0].DecidedAt
	// unchanged decision keeps decided_at
	rows, _ = e.svc.SetDecisions(e.chairCtx, f.c.slug, []submission.DecisionInput{dec(f.a.Id, "accepted", "Well done")})
	if !rows[0].DecidedAt.Equal(first) {
		t.Fatalf("decided_at changed: %v -> %v", first, rows[0].DecidedAt)
	}
	// clear
	rows, err = e.svc.SetDecisions(e.chairCtx, f.c.slug, []submission.DecisionInput{dec(f.b.Id, "submitted", "")})
	if err != nil || rows[0].Status != submission.SubStatusSubmitted || rows[0].DecidedAt != nil {
		t.Fatalf("clear: %+v %v", rows, err)
	}

	// withdrawn: 409, nothing applied
	_, err = e.svc.SetDecisions(e.chairCtx, f.c.slug, []submission.DecisionInput{dec(f.b.Id, "accepted", ""), dec(f.wd.Id, "accepted", "")})
	if code(err) != "withdrawn" {
		t.Fatalf("withdrawn: %v", err)
	}
	if got, _ := e.svc.Get(e.chairCtx, f.b.Id); got.Status != submission.SubStatusSubmitted {
		t.Fatalf("partial apply: %s", got.Status)
	}
	// validation, duplicates, foreign ids
	if _, err := e.svc.SetDecisions(e.chairCtx, f.c.slug, []submission.DecisionInput{dec(f.a.Id, "maybe", "")}); fields(err)["items.0.decision"] == "" {
		t.Fatalf("bad decision: %v", err)
	}
	if _, err := e.svc.SetDecisions(e.chairCtx, f.c.slug, []submission.DecisionInput{dec(f.a.Id, "accepted", ""), dec(f.a.Id, "rejected", "")}); code(err) != "bad_request" {
		t.Fatalf("duplicate: %v", err)
	}
	if _, err := e.svc.SetDecisions(e.chairCtx, f.c.slug, []submission.DecisionInput{dec(uuid.New(), "accepted", "")}); code(err) != "not_found" {
		t.Fatalf("unknown id: %v", err)
	}
	// draft conference
	e.exec(`UPDATE conferences SET status = 'draft' WHERE slug = $1`, f.c.slug)
	if _, err := e.svc.SetDecisions(e.chairCtx, f.c.slug, []submission.DecisionInput{dec(f.a.Id, "accepted", "")}); code(err) != "conference_draft" {
		t.Fatalf("draft: %v", err)
	}
}

func TestDecisionChairAuthor(t *testing.T) {
	e := setup(t)
	c := e.newConf("icai-2027")
	in := validInputWith(c, "chair@example.org")
	d, err := e.svc.Create(e.chairCtx, c.slug, in, pdf("p.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.SetDecisions(e.chairCtx, c.slug, []submission.DecisionInput{dec(d.Id, "accepted", "")}); code(err) != "conflict" {
		t.Fatalf("own paper: %v", err)
	}
}

func TestNotifyAndMasking(t *testing.T) {
	e := setup(t)
	f := e.decisionFixture()
	if _, err := e.svc.SetDecisions(e.chairCtx, f.c.slug, []submission.DecisionInput{dec(f.a.Id, "accepted", "Congrats")}); err != nil {
		t.Fatal(err)
	}

	// before notification: authors see "submitted", no note; chairs see the decision
	for _, ctx := range []context.Context{f.authCtx, f.coCtx} {
		got, err := e.svc.Get(ctx, f.a.Id)
		if err != nil || got.Status != submission.SubStatusSubmitted || got.DecisionNote != "" || got.DecisionNotifiedAt != nil ||
			got.Permissions.CanUploadCameraReady || !got.Permissions.CanWithdraw {
			t.Fatalf("author before notify: %+v %v", got, err)
		}
		mine, _ := e.svc.ListMine(ctx)
		for _, m := range mine {
			if m.Id == f.a.Id && m.Status != submission.SubStatusSubmitted {
				t.Fatalf("author list before notify: %s", m.Status)
			}
		}
	}
	if _, err := e.svc.Upload(f.authCtx, f.a.Id, "camera_ready", pdf("final.pdf")); code(err) != "not_accepted" {
		t.Fatalf("camera-ready before notify: %v", err)
	}
	if got, _ := e.svc.Get(e.chairCtx, f.a.Id); got.Status != submission.SubStatusAccepted || got.DecisionNote != "Congrats" {
		t.Fatalf("chair view: %+v", got)
	}
	if list, _ := e.svc.ChairList(e.chairCtx, f.c.slug, nil); list[0].Status != submission.SubStatusAccepted {
		t.Fatalf("chair list: %+v", list[0])
	}

	// notify: a notified, b (undecided) and the withdrawn paper skipped
	n, skipped, err := e.svc.NotifyDecisions(e.chairCtx, f.c.slug, []uuid.UUID{f.a.Id, f.b.Id, f.wd.Id})
	if err != nil || n != 1 || skipped != 2 {
		t.Fatalf("notify: %d %d %v", n, skipped, err)
	}
	if e.countEvents("submission.decision_notified") != 1 {
		t.Fatal("expected one decision event")
	}
	ev := e.lastEvent("submission.decision_notified")
	if r := emails(ev["recipients"]); len(r) != 2 || r[0] != "sub@example.org" || r[1] != "ayse@example.org" ||
		ev["decision"] != "accepted" || ev["note"] != "Congrats" || ev["authorNames"] != "Ayse Kaya, Bob Lee" ||
		ev["slug"] != f.c.slug || ev["acronym"] != "ICAI 2027" || ev["submissionId"] != f.a.Id.String() {
		t.Fatalf("event: %v", ev)
	}
	if _, _, err := e.svc.NotifyDecisions(f.authCtx, f.c.slug, []uuid.UUID{f.a.Id}); code(err) != "forbidden" {
		t.Fatalf("author notify: %v", err)
	}

	// after notification: authors see it and may upload the camera-ready version, not withdraw
	got, err := e.svc.Get(f.coCtx, f.a.Id)
	if err != nil || got.Status != submission.SubStatusAccepted || got.DecisionNote != "Congrats" || got.DecisionNotifiedAt == nil ||
		!got.Permissions.CanUploadCameraReady || got.Permissions.CanWithdraw {
		t.Fatalf("author after notify: %+v %v", got, err)
	}
	if _, err := e.svc.Withdraw(f.authCtx, f.a.Id); code(err) != "not_withdrawable" {
		t.Fatalf("withdraw after notify: %v", err)
	}
	if _, err := e.svc.Upload(f.authCtx, f.a.Id, "camera_ready", pdf("final.pdf")); err != nil {
		t.Fatalf("camera-ready after notify: %v", err)
	}

	// changed since notified: authors keep seeing the notified decision until re-notified
	rows, _ := e.svc.SetDecisions(e.chairCtx, f.c.slug, []submission.DecisionInput{dec(f.a.Id, "rejected", "Sorry")})
	if !rows[0].ChangedSinceNotified || rows[0].NotifiedAt == nil || !rows[0].HasCameraReady {
		t.Fatalf("changed row: %+v", rows[0])
	}
	// (camera-ready permission follows the notified decision only, so it must not flip either)
	got, _ = e.svc.Get(f.authCtx, f.a.Id)
	if got.Status != submission.SubStatusAccepted || got.DecisionNote != "Congrats" || !got.Permissions.CanUploadCameraReady {
		t.Fatalf("author after change: %+v", got)
	}
	// a note-only change also counts
	rows, _ = e.svc.SetDecisions(e.chairCtx, f.c.slug, []submission.DecisionInput{dec(f.a.Id, "accepted", "Congrats!")})
	if !rows[0].ChangedSinceNotified {
		t.Fatalf("note change: %+v", rows[0])
	}
	rows, _ = e.svc.SetDecisions(e.chairCtx, f.c.slug, []submission.DecisionInput{dec(f.a.Id, "rejected", "Sorry")})
	// re-notify
	if n, _, err := e.svc.NotifyDecisions(e.chairCtx, f.c.slug, []uuid.UUID{f.a.Id}); err != nil || n != 1 {
		t.Fatalf("re-notify: %d %v", n, err)
	}
	if ev := e.lastEvent("submission.decision_notified"); ev["decision"] != "rejected" || ev["note"] != "Sorry" {
		t.Fatalf("re-notify event: %v", ev)
	}
	rows, _ = e.svc.ListDecisions(e.chairCtx, f.c.slug)
	if rows[0].ChangedSinceNotified || rows[0].Status != submission.SubStatusRejected {
		t.Fatalf("after re-notify: %+v", rows[0])
	}
	if got, _ := e.svc.Get(f.authCtx, f.a.Id); got.Status != submission.SubStatusRejected || got.DecisionNote != "Sorry" {
		t.Fatalf("author after re-notify: %+v", got)
	}
	_ = rows
}

func TestWithdrawBeforeNotification(t *testing.T) {
	e := setup(t)
	f := e.decisionFixture()
	if _, err := e.svc.SetDecisions(e.chairCtx, f.c.slug, []submission.DecisionInput{dec(f.a.Id, "rejected", "")}); err != nil {
		t.Fatal(err)
	}
	// refusing would reveal the unnotified decision, so withdrawal is still possible
	if w, err := e.svc.Withdraw(f.authCtx, f.a.Id); err != nil || w.Status != submission.SubStatusWithdrawn {
		t.Fatalf("withdraw: %+v %v", w, err)
	}
	if n, skipped, err := e.svc.NotifyDecisions(e.chairCtx, f.c.slug, []uuid.UUID{f.a.Id}); err != nil || n != 0 || skipped != 1 {
		t.Fatalf("notify withdrawn: %d %d %v", n, skipped, err)
	}
}

func TestMarkPresented(t *testing.T) {
	e := setup(t)
	f := e.decisionFixture()
	if _, err := e.svc.SetDecisions(e.chairCtx, f.c.slug, []submission.DecisionInput{dec(f.a.Id, "accepted", ""), dec(f.b.Id, "rejected", "")}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.MarkPresented(f.authCtx, f.c.slug, []uuid.UUID{f.a.Id}, true); code(err) != "forbidden" {
		t.Fatalf("author: %v", err)
	}
	if _, err := e.svc.MarkPresented(e.chairCtx, f.c.slug, []uuid.UUID{f.a.Id, f.b.Id}, true); code(err) != "not_accepted" {
		t.Fatalf("rejected: %v", err)
	}
	if _, err := e.svc.MarkPresented(e.chairCtx, f.c.slug, []uuid.UUID{f.wd.Id}, true); code(err) != "not_accepted" {
		t.Fatalf("withdrawn: %v", err)
	}
	n, err := e.svc.MarkPresented(e.chairCtx, f.c.slug, []uuid.UUID{f.a.Id}, true)
	rows, _ := e.svc.ListDecisions(e.chairCtx, f.c.slug)
	if err != nil || n != 1 || !rows[0].Presented || rows[0].PresentedAt == nil || rows[1].Presented {
		t.Fatalf("presented: %d %v %+v", n, err, rows)
	}
	// authors see presented only once the acceptance was notified
	if got, _ := e.svc.Get(f.authCtx, f.a.Id); got.Presented == nil || *got.Presented {
		t.Fatalf("author presented before notify: %+v", got.Presented)
	}
	if _, _, err := e.svc.NotifyDecisions(e.chairCtx, f.c.slug, []uuid.UUID{f.a.Id}); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.svc.Get(f.authCtx, f.a.Id); got.Presented == nil || !*got.Presented {
		t.Fatalf("author presented after notify: %+v", got.Presented)
	}
	if n, err := e.svc.MarkPresented(e.chairCtx, f.c.slug, []uuid.UUID{f.a.Id}, false); err != nil || n != 1 {
		t.Fatalf("unmark: %d %v", n, err)
	}
	rows, _ = e.svc.ListDecisions(e.chairCtx, f.c.slug)
	if rows[0].Presented || rows[0].PresentedAt != nil {
		t.Fatalf("unmarked: %+v", rows[0])
	}
}

func TestHandlerDecisions(t *testing.T) {
	e := setup(t)
	f := e.decisionFixture()
	h := e.router()
	j := func(v any) *bytes.Buffer { b, _ := json.Marshal(v); return bytes.NewBuffer(b) }
	base := "/api/conferences/" + f.c.slug

	rec := do(h, e.chairCtx, http.MethodPut, base+"/decisions", j(map[string]any{"items": []map[string]any{
		{"submissionId": f.a.Id, "decision": "accepted", "note": "Nice"}}}), "application/json")
	var rows []submission.SubDecisionRow
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &rows) != nil || len(rows) != 1 || rows[0].Status != submission.SubStatusAccepted {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}
	rec = do(h, e.chairCtx, http.MethodPut, base+"/decisions", j(map[string]any{"items": []map[string]any{
		{"submissionId": f.wd.Id, "decision": "accepted", "note": ""}}}), "application/json")
	if rec.Code != http.StatusConflict || errorCode(t, rec) != "withdrawn" {
		t.Fatalf("put withdrawn: %d %s", rec.Code, rec.Body)
	}
	rec = do(h, e.chairCtx, http.MethodPut, base+"/decisions", j(map[string]any{"items": []any{}}), "application/json")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("put empty: %d %s", rec.Code, rec.Body)
	}
	rec = do(h, e.chairCtx, http.MethodPost, base+"/decisions/notify", j(map[string]any{"submissionIds": []uuid.UUID{f.a.Id, f.b.Id}}), "application/json")
	if rec.Code != http.StatusOK || rec.Body.String() != `{"notified":1,"skipped":1}`+"\n" {
		t.Fatalf("notify: %d %q", rec.Code, rec.Body)
	}
	rec = do(h, e.chairCtx, http.MethodPost, base+"/presented", j(map[string]any{"submissionIds": []uuid.UUID{f.b.Id}, "presented": true}), "application/json")
	if rec.Code != http.StatusConflict || errorCode(t, rec) != "not_accepted" {
		t.Fatalf("presented rejected: %d %s", rec.Code, rec.Body)
	}
	rec = do(h, e.chairCtx, http.MethodPost, base+"/presented", j(map[string]any{"submissionIds": []uuid.UUID{f.a.Id}, "presented": true}), "application/json")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"updated":1`) {
		t.Fatalf("presented: %d %s", rec.Code, rec.Body)
	}
	rec = do(h, f.authCtx, http.MethodGet, base+"/decisions", nil, "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("author list: %d %s", rec.Code, rec.Body)
	}
}

func TestCameraReadyRequiresPresented(t *testing.T) {
	t.Setenv("CAMERA_READY_REQUIRES_PRESENTED", "true")
	e := setup(t)
	f := e.decisionFixture()
	if _, err := e.svc.SetDecisions(e.chairCtx, f.c.slug, []submission.DecisionInput{dec(f.a.Id, "accepted", "")}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.NotifyDecisions(e.chairCtx, f.c.slug, []uuid.UUID{f.a.Id}); err != nil {
		t.Fatal(err)
	}
	// not presented (no-show or not yet marked): no camera-ready stage
	got, err := e.svc.Get(f.authCtx, f.a.Id)
	if err != nil || got.Permissions.CanUploadCameraReady || !got.Permissions.CameraReadyNeedsPresentation {
		t.Fatalf("before presented: %+v %v", got.Permissions, err)
	}
	if _, err := e.svc.Upload(f.authCtx, f.a.Id, "camera_ready", pdf("final.pdf")); code(err) != "not_presented" {
		t.Fatalf("upload before presented: %v", err)
	}
	// marked as presented: the stage opens
	if _, err := e.svc.MarkPresented(e.chairCtx, f.c.slug, []uuid.UUID{f.a.Id}, true); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.svc.Get(f.authCtx, f.a.Id); !got.Permissions.CanUploadCameraReady {
		t.Fatalf("after presented: %+v", got.Permissions)
	}
	if _, err := e.svc.Upload(f.authCtx, f.a.Id, "camera_ready", pdf("final.pdf")); err != nil {
		t.Fatalf("upload after presented: %v", err)
	}
}

func TestChairListProgress(t *testing.T) {
	e := setup(t)
	f := e.decisionFixture()
	if _, err := e.svc.SetDecisions(e.chairCtx, f.c.slug, []submission.DecisionInput{dec(f.a.Id, "accepted", ""), dec(f.b.Id, "rejected", "")}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.NotifyDecisions(e.chairCtx, f.c.slug, []uuid.UUID{f.a.Id}); err != nil {
		t.Fatal(err)
	}
	find := func(list []submission.SubSummary, id uuid.UUID) submission.SubSummary {
		for _, s := range list {
			if s.Id == id {
				return s
			}
		}
		t.Fatalf("paper %s not listed", id)
		return submission.SubSummary{}
	}
	list, err := e.svc.ChairList(e.chairCtx, f.c.slug, nil)
	if err != nil {
		t.Fatal(err)
	}
	a := find(list, f.a.Id)
	if a.Presented == nil || *a.Presented || a.HasCameraReady == nil || *a.HasCameraReady {
		t.Fatalf("accepted, before presented: %+v", a)
	}
	if b := find(list, f.b.Id); b.Presented != nil || b.HasCameraReady != nil {
		t.Fatalf("rejected paper must not carry progress: %+v", b)
	}
	if _, err := e.svc.MarkPresented(e.chairCtx, f.c.slug, []uuid.UUID{f.a.Id}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Upload(f.authCtx, f.a.Id, "camera_ready", pdf("final.pdf")); err != nil {
		t.Fatal(err)
	}
	list, _ = e.svc.ChairList(e.chairCtx, f.c.slug, nil)
	if a = find(list, f.a.Id); !*a.Presented || !*a.HasCameraReady {
		t.Fatalf("after presented and upload: %+v", a)
	}
	// authors never get these flags on their own list
	mine, err := e.svc.ListMine(f.authCtx)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range mine {
		if m.Presented != nil || m.HasCameraReady != nil {
			t.Fatalf("author list leaks progress: %+v", m)
		}
	}
}
