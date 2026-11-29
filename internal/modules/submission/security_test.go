package submission_test

// Pre-pilot security audit (submission module). Tests named TestSecurityFixed* pin bugs found by the audit and since fixed (formerly TestSecurityBug*, which demonstrated open bugs) and
// are expected to FAIL until the production code is fixed; TestSecurityOK* pin properties that hold.

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/librechair/librechair/internal/modules/submission"
)

// BUG: a decision recorded while the call is still open (desk reject) is visible to the authors
// before notification: permissions flip to false and edits fail with 409 not_editable.
func TestSecurityFixedDeskRejectVisibleBeforeNotification(t *testing.T) {
	e := setup(t)
	c := e.newConf("icai-2027")
	authCtx, _ := e.user("sub@example.org", "Sam", false)
	d, err := e.svc.Create(authCtx, c.slug, validInput(c), pdf("p.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	before := d.Permissions
	if _, err := e.svc.SetDecisions(e.chairCtx, c.slug, []submission.DecisionInput{dec(d.Id, "rejected", "out of scope")}); err != nil {
		t.Fatal(err)
	}
	after, err := e.svc.Get(authCtx, d.Id)
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != submission.SubStatusSubmitted {
		t.Fatalf("status leaked directly: %s", after.Status)
	}
	if after.Permissions != before {
		t.Errorf("permissions reveal the unnotified decision: before %+v after %+v", before, after.Permissions)
	}
	if _, err := e.svc.Update(authCtx, d.Id, validInput(c)); code(err) == "not_editable" {
		t.Errorf("editing reveals the unnotified decision: %v", err)
	}
	if _, err := e.svc.Upload(authCtx, d.Id, "paper", pdf("v2.pdf")); code(err) == "not_editable" {
		t.Errorf("uploading a new version reveals the unnotified decision: %v", err)
	}
}

// BUG: after an accepted paper was notified, silently changing the decision is visible to the authors
// through the presented flag and camera-ready permission before the new decision is notified.
func TestSecurityFixedChangedDecisionVisibleBeforeRenotification(t *testing.T) {
	e := setup(t)
	f := e.decisionFixture()
	if _, err := e.svc.SetDecisions(e.chairCtx, f.c.slug, []submission.DecisionInput{dec(f.a.Id, "accepted", "")}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.NotifyDecisions(e.chairCtx, f.c.slug, []uuid.UUID{f.a.Id}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.MarkPresented(e.chairCtx, f.c.slug, []uuid.UUID{f.a.Id}, true); err != nil {
		t.Fatal(err)
	}
	before, _ := e.svc.Get(f.authCtx, f.a.Id)
	if !before.Permissions.CanUploadCameraReady || !*before.Presented {
		t.Fatalf("precondition: %+v presented=%v", before.Permissions, *before.Presented)
	}
	if _, err := e.svc.SetDecisions(e.chairCtx, f.c.slug, []submission.DecisionInput{dec(f.a.Id, "rejected", "changed")}); err != nil {
		t.Fatal(err)
	}
	after, _ := e.svc.Get(f.authCtx, f.a.Id)
	if after.Status != submission.SubStatusAccepted {
		t.Fatalf("status: %s", after.Status)
	}
	if after.Permissions.CanUploadCameraReady != before.Permissions.CanUploadCameraReady || *after.Presented != *before.Presented {
		t.Errorf("un-notified decision change visible: canUploadCameraReady %v->%v presented %v->%v",
			before.Permissions.CanUploadCameraReady, after.Permissions.CanUploadCameraReady, *before.Presented, *after.Presented)
	}
}

// BUG: a chair who is an author of a paper sees its recorded (un-notified) decision and internal
// decision note on their own submission (and in the chair lists).
func TestSecurityFixedChairAuthorSeesOwnUnnotifiedDecision(t *testing.T) {
	e := setup(t)
	c := e.newConf("icai-2027")
	in := validInput(c)
	in.Authors[0].Email = "chair@example.org"
	d, err := e.svc.Create(e.chairCtx, c.slug, in, pdf("p.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	co, co2 := e.user("co@example.org", "Coco", false)
	e.exec(`INSERT INTO conference_members (conference_id, user_id, role) SELECT id, $2, 'chair' FROM conferences WHERE slug = $1`, c.slug, co2.ID)
	e.exec(`UPDATE conferences SET status = 'decisions' WHERE slug = $1`, c.slug)
	if _, err := e.svc.SetDecisions(co, c.slug, []submission.DecisionInput{dec(d.Id, "rejected", "internal: weak reviews")}); err != nil {
		t.Fatal(err)
	}
	got, err := e.svc.Get(e.chairCtx, d.Id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != submission.SubStatusSubmitted || got.DecisionNote != "" {
		t.Errorf("chair-author sees un-notified decision of own paper: %s %q", got.Status, got.DecisionNote)
	}
	rows, _ := e.svc.ListDecisions(e.chairCtx, c.slug)
	for _, r := range rows {
		if r.SubmissionId == d.Id && r.Status != submission.SubStatusSubmitted {
			t.Errorf("chair-author sees own decision in the decisions list: %s %q", r.Status, r.DecisionNote)
		}
	}
}

// OK: only authors and chairs of the paper's conference can read, change or download a submission.
func TestSecurityOKSubmissionAccessMatrix(t *testing.T) {
	e := setup(t)
	c := e.newConf("icai-2027")
	authCtx, _ := e.user("sub@example.org", "Sam", false)
	d, err := e.svc.Create(authCtx, c.slug, validInput(c), pdf("p.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	fileID := d.Files[0].Id
	pcCtx, pc := e.user("pc@example.org", "Pat", false)
	e.exec(`INSERT INTO conference_members (conference_id, user_id, role) SELECT id, $2, 'pc' FROM conferences WHERE slug = $1`, c.slug, pc.ID)
	outCtx, _ := e.user("out@example.org", "Otto", false)
	// chair of another conference
	otherCtx, other := e.user("other@example.org", "Olga", false)
	e.newConf("other-2027")
	e.exec(`INSERT INTO conference_members (conference_id, user_id, role) SELECT id, $2, 'chair' FROM conferences WHERE slug = $1`, "other-2027", other.ID)

	h := e.router()
	for name, ctx := range map[string]context.Context{"pc": pcCtx, "outsider": outCtx, "other chair": otherCtx} {
		if _, err := e.svc.Get(ctx, d.Id); code(err) != "not_found" {
			t.Errorf("%s get: %v", name, err)
		}
		if _, err := e.svc.Open(ctx, d.Id, fileID); code(err) != "not_found" {
			t.Errorf("%s download: %v", name, err)
		}
		if _, err := e.svc.Update(ctx, d.Id, validInput(c)); code(err) != "not_found" {
			t.Errorf("%s update: %v", name, err)
		}
		if _, err := e.svc.Withdraw(ctx, d.Id); code(err) != "not_found" {
			t.Errorf("%s withdraw: %v", name, err)
		}
		if _, err := e.svc.Upload(ctx, d.Id, "paper", pdf("x.pdf")); code(err) != "not_found" {
			t.Errorf("%s upload: %v", name, err)
		}
		if rec := do(h, ctx, http.MethodGet, "/api/submissions/"+d.Id.String()+"/files/"+fileID.String(), nil, ""); rec.Code != http.StatusNotFound {
			t.Errorf("%s HTTP download: %d", name, rec.Code)
		}
	}
	// a file id of another submission cannot be fetched through a readable submission
	d2, err := e.svc.Create(outCtx, c.slug, validInput(c), pdf("q.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Open(authCtx, d.Id, d2.Files[0].Id); code(err) != "not_found" {
		t.Errorf("cross-submission file id: %v", err)
	}
	// chairs read but do not act as authors
	if _, err := e.svc.Upload(e.chairCtx, d.Id, "paper", pdf("x.pdf")); code(err) != "forbidden" {
		t.Errorf("chair upload: %v", err)
	}
}

// OK: browser file names never reach storage keys or response headers.
func TestSecurityOKFileNamesAndHeaders(t *testing.T) {
	e := setup(t)
	c := e.newConf("icai-2027")
	e.exec(`UPDATE conferences SET acronym = $2 WHERE slug = $1`, c.slug, "EVIL\"\r\nSet-Cookie: x=1; \"2027")
	authCtx, _ := e.user("sub@example.org", "Sam", false)
	d, err := e.svc.Create(authCtx, c.slug, validInput(c), pdf("../../../etc/passwd\r\n.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	f := d.Files[0]
	if strings.ContainsAny(f.OriginalName, "/\\\r\n") {
		t.Errorf("original name not sanitised: %q", f.OriginalName)
	}
	var key string
	_ = e.pool.QueryRow(t.Context(), `SELECT storage_key FROM submission_files WHERE id = $1`, f.Id).Scan(&key)
	if strings.Contains(key, "..") || strings.Contains(key, "passwd") {
		t.Errorf("storage key derived from file name: %q", key)
	}
	rec := do(e.router(), authCtx, http.MethodGet, "/api/submissions/"+d.Id.String()+"/files/"+f.Id.String(), nil, "")
	cd := rec.Header().Get("Content-Disposition")
	if rec.Code != http.StatusOK || strings.ContainsAny(cd, "\r\n") || strings.Count(cd, `"`) != 2 || rec.Header().Get("Set-Cookie") != "" {
		t.Errorf("unsafe Content-Disposition: %d %q", rec.Code, cd)
	}
	// non-PDF content with a .pdf name and HTML disguised as PDF are refused
	for name, body := range map[string][]byte{"a.pdf": []byte("<html><script>alert(1)</script>"), "a.html": pdfBytes} {
		if _, err := e.svc.Upload(authCtx, d.Id, "paper", upload(name, body)); fields(err)["file"] == "" {
			t.Errorf("upload %s accepted: %v", name, err)
		}
	}
}
