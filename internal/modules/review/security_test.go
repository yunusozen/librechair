package review_test

// Pre-pilot security audit (review module). Tests named TestSecurityFixed* pin bugs found by the audit and since fixed (formerly TestSecurityBug*, which demonstrated open bugs) and are
// expected to FAIL until the production code is fixed; TestSecurityOK* pin properties that hold.

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/librechair/librechair/internal/modules/submission"
	"github.com/librechair/librechair/internal/platform/auth"
)

// chairPaper makes the conference chair (Cem) an author of a new paper in w and lets a second chair
// (Bea, not conflicted) assign r1 to it. Returns the paper id and the second chair's context.
func (e *env) chairPaper(w world) (uuid.UUID, context.Context) {
	e.t.Helper()
	e.exec(`UPDATE conferences SET status = 'open' WHERE slug = $1`, w.c.slug)
	p := e.submit(e.chairCtx, w.c, "Paper Written By The Chair", author{"Cem", "chair@example.org", "Chair Univ"})
	e.exec(`UPDATE conferences SET status = 'review' WHERE slug = $1`, w.c.slug)
	beaCtx, bea := e.user("bea@example.org", "Bea", "Bea Univ", false)
	e.member(w.c.slug, bea.ID, "chair")
	e.clock = e.clock.Add(1e6)
	if _, err := e.svc.Assign(beaCtx, w.c.slug, p.Id, w.r1.ID, nil); err != nil {
		e.t.Fatal(err)
	}
	return p.Id, beaCtx
}

// BUG: a chair who is an author of a paper is denied the paper view, but the Assign endpoint is an
// oracle for who reviews it (409 already_assigned) and lets them pick reviewers for their own paper.
func TestSecurityFixedConflictedChairCanProbeAndPickReviewers(t *testing.T) {
	e := setup(t)
	w := e.world()
	p, _ := e.chairPaper(w)

	if _, err := e.svc.PaperReviews(e.chairCtx, w.c.slug, p); code(err) != "conflict" {
		t.Fatalf("precondition: conflicted chair paper view should be 403, got %v", err)
	}
	_, err := e.svc.Assign(e.chairCtx, w.c.slug, p, w.r1.ID, nil)
	if code(err) == "already_assigned" {
		t.Errorf("Assign reveals to the conflicted chair that r1 reviews their own paper (409 already_assigned)")
	}
	if _, err := e.svc.Assign(e.chairCtx, w.c.slug, p, w.r2.ID, nil); err == nil {
		t.Errorf("conflicted chair could assign a reviewer of their choice to their own paper")
	}
}

// BUG: the "reviewer declined" email goes to every chair, including a chair who authored the paper,
// and names the reviewer and their reason.
func TestSecurityFixedDeclineEmailReachesConflictedChair(t *testing.T) {
	e := setup(t)
	w := e.world()
	p, _ := e.chairPaper(w)
	var aid uuid.UUID
	if err := e.pool.QueryRow(context.Background(),
		`SELECT id FROM review_assignments WHERE submission_id = $1 AND reviewer_id = $2`, p, w.r1.ID).Scan(&aid); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Respond(w.r1Ctx, aid, false, "I know the authors"); err != nil {
		t.Fatal(err)
	}
	evs := e.events("review.assignment_declined")
	if len(evs) != 1 {
		t.Fatalf("events: %v", evs)
	}
	for _, m := range evs[0]["chairEmails"].([]any) {
		if m == "chair@example.org" {
			t.Errorf("decline notice (reviewer %q) is sent to the conflicted chair-author", evs[0]["reviewerName"])
		}
	}
}

// OK: ids of another conference are rejected on every chair/PC review endpoint (404).
func TestSecurityOKCrossConferenceIDs(t *testing.T) {
	e := setup(t)
	w := e.world()
	ref := e.assign(w, w.p1.Id, w.r1.ID)
	if _, err := e.svc.SaveReview(w.r1Ctx, ref.Id, validReview(true)); err != nil {
		t.Fatal(err)
	}
	// a second conference with its own chair
	otherChairCtx, other := e.user("x@example.org", "Xena", "X Univ", false)
	e.newConf("other-2027")
	e.member("other-2027", other.ID, "chair")
	e.member("other-2027", other.ID, "pc")
	slug := "other-2027"

	checks := map[string]error{}
	_, checks["paper reviews"] = e.svc.PaperReviews(otherChairCtx, slug, w.p1.Id)
	_, checks["assign"] = e.svc.Assign(otherChairCtx, slug, w.p1.Id, other.ID, nil)
	checks["set conflict"] = e.svc.SetConflict(otherChairCtx, slug, w.p1.Id, other.ID, true, "")
	_, checks["discussion"] = e.svc.ListDiscussion(otherChairCtx, slug, w.p1.Id)
	_, checks["post comment"] = e.svc.PostComment(otherChairCtx, slug, w.p1.Id, "hi")
	checks["bid"] = e.svc.SetBid(otherChairCtx, slug, w.p1.Id, nil)
	checks["declare conflict"] = e.svc.DeclareConflict(otherChairCtx, slug, w.p1.Id, true, "")
	checks["unassign"] = e.svc.Unassign(otherChairCtx, ref.Id, true)
	checks["update assignment"] = e.svc.UpdateAssignment(otherChairCtx, ref.Id, nil)
	checks["remind"] = e.svc.Remind(otherChairCtx, ref.Id)
	_, checks["workspace"] = e.svc.Workspace(otherChairCtx, ref.Id)
	_, checks["reviews for authors"] = e.svc.ReviewsForAuthors(otherChairCtx, w.p1.Id)
	for name, err := range checks {
		if code(err) != "not_found" {
			t.Errorf("%s with another conference's id: want not_found, got %v", name, err)
		}
	}
	if n := e.count(`SELECT count(*) FROM review_assignments WHERE id = $1`, ref.Id); n != 1 {
		t.Fatal("assignment was deleted cross-conference")
	}
}

// OK: a conflicted chair gets no reviews, reviewers or discussion of their own paper.
func TestSecurityOKConflictedChairReviewViews(t *testing.T) {
	e := setup(t)
	w := e.world()
	p, _ := e.chairPaper(w)
	var aid uuid.UUID
	_ = e.pool.QueryRow(context.Background(), `SELECT id FROM review_assignments WHERE submission_id = $1`, p).Scan(&aid)
	if _, err := e.svc.SaveReview(w.r1Ctx, aid, validReview(true)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.ListDiscussion(e.chairCtx, w.c.slug, p); code(err) != "conflict" {
		t.Errorf("discussion: %v", err)
	}
	ov, err := e.svc.Overview(e.chairCtx, w.c.slug)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range ov.Rows {
		if r.SubmissionId == p && (len(r.Reviewers) != 0 || r.AverageScore != nil) {
			t.Errorf("overview row of own paper not stripped: %+v", r)
		}
	}
	ad, err := e.svc.AssignmentData(e.chairCtx, w.c.slug)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range ad.Assignments {
		if a.SubmissionId == p {
			t.Errorf("assignment data shows assignment on own paper: %+v", a)
		}
	}
	// as author: no reviews before notification
	if rs, err := e.svc.ReviewsForAuthors(e.chairCtx, p); err != nil || len(rs) != 0 {
		t.Errorf("reviews for chair-author before notification: %+v %v", rs, err)
	}
}

// BUG: a PC member who authored a paper sees its recorded, un-notified decision in the bidding list
// (RevBidPaper.status is the chairs' decision), while their author view still says "submitted".
func TestSecurityFixedPCAuthorSeesOwnDecisionInBiddingList(t *testing.T) {
	e := setup(t)
	w := e.world()
	e.exec(`UPDATE conferences SET status = 'open' WHERE slug = $1`, w.c.slug)
	own := e.submit(w.r1Ctx, w.c, "Paper Written By A PC Member", author{"Rita", "r1@example.org", "Uni One"})
	e.exec(`UPDATE conferences SET status = 'decisions' WHERE slug = $1`, w.c.slug)
	if _, err := e.subs.SetDecisions(e.chairCtx, w.c.slug, []submission.DecisionInput{{SubmissionID: own.Id, Decision: "rejected"}}); err != nil {
		t.Fatal(err)
	}
	if d, _ := e.subs.Get(w.r1Ctx, own.Id); d.Status != submission.SubStatusSubmitted {
		t.Fatalf("precondition: author view %s", d.Status)
	}
	list, err := e.svc.BiddingList(w.r1Ctx, w.c.slug)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		if p.SubmissionId == own.Id && p.Status != "submitted" {
			t.Errorf("bidding list shows the PC member their own un-notified decision: %q", p.Status)
		}
	}
}

// OK (added with the fixes): a chair conflicted with a paper (author or stored conflict) can neither
// manage its assignments nor its conflicts, sees no review counts or auto-assignment rows for it, and
// cannot decide it; ConflictedSubmissionIDs reports both kinds of conflict.
func TestSecurityOKConflictedChairAssignmentEndpoints(t *testing.T) {
	e := setup(t)
	w := e.world()
	p, beaCtx := e.chairPaper(w)
	var aid uuid.UUID
	if err := e.pool.QueryRow(context.Background(), `SELECT id FROM review_assignments WHERE submission_id = $1`, p).Scan(&aid); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.SaveReview(w.r1Ctx, aid, validReview(true)); err != nil {
		t.Fatal(err)
	}
	checks := map[string]error{
		"unassign":          e.svc.Unassign(e.chairCtx, aid, true),
		"update assignment": e.svc.UpdateAssignment(e.chairCtx, aid, nil),
		"remind":            e.svc.Remind(e.chairCtx, aid),
		"set conflict":      e.svc.SetConflict(e.chairCtx, w.c.slug, p, w.r2.ID, true, ""),
	}
	for name, err := range checks {
		if code(err) != "conflict" {
			t.Errorf("%s by conflicted chair: want 403 conflict, got %v", name, err)
		}
	}
	ov, err := e.svc.Overview(e.chairCtx, w.c.slug)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range ov.Rows {
		if r.SubmissionId == p && (r.SubmittedCount != 0 || r.Status != "submitted") {
			t.Errorf("overview row of own paper reveals review progress: %+v", r)
		}
	}
	if ov.Totals.SubmittedReviews != 0 {
		t.Errorf("totals reveal own paper's reviews: %+v", ov.Totals)
	}
	res, err := e.svc.AutoAssign(e.chairCtx, w.c.slug, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, pr := range res.Proposals {
		if pr.SubmissionId == p {
			t.Errorf("auto-assign proposal for own paper shown: %+v", pr)
		}
	}
	for _, u := range res.Unfilled {
		if u.SubmissionId == p {
			t.Errorf("auto-assign unfilled row for own paper shown: %+v", u)
		}
	}

	// stored conflict: Cem marks Bea (chair) as conflicted with paper 1
	bea := auth.UserFrom(beaCtx)
	if err := e.svc.SetConflict(e.chairCtx, w.c.slug, w.p1.Id, bea.ID, true, "same lab"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Assign(beaCtx, w.c.slug, w.p1.Id, w.r3.ID, nil); code(err) != "conflict" {
		t.Errorf("assign by chair with stored conflict: %v", err)
	}
	if err := e.svc.SetConflict(beaCtx, w.c.slug, w.p1.Id, bea.ID, false, ""); code(err) != "conflict" {
		t.Errorf("chair lifts own stored conflict: %v", err)
	}
	ids, err := e.svc.ConflictedSubmissionIDs(context.Background(), w.p1.ConferenceId, bea.ID)
	if err != nil || len(ids) != 1 || ids[0] != w.p1.Id {
		t.Errorf("stored conflicts of Bea: %v %v", ids, err)
	}
	cem := auth.UserFrom(e.chairCtx)
	if ids, err := e.svc.ConflictedSubmissionIDs(context.Background(), w.p1.ConferenceId, cem.ID); err != nil || len(ids) != 1 || ids[0] != p {
		t.Errorf("hard conflicts of Cem: %v %v", ids, err)
	}
	e.subs.SetConflictChecker(e.svc)
	e.exec(`UPDATE conferences SET status = 'decisions' WHERE slug = $1`, w.c.slug)
	if _, err := e.subs.SetDecisions(beaCtx, w.c.slug, []submission.DecisionInput{{SubmissionID: w.p1.Id, Decision: "accepted"}}); code(err) != "conflict" {
		t.Errorf("decision by chair with stored conflict: %v", err)
	}
	if _, err := e.subs.SetDecisions(e.chairCtx, w.c.slug, []submission.DecisionInput{{SubmissionID: w.p1.Id, Decision: "accepted"}}); err != nil {
		t.Fatal(err)
	}
	rows, err := e.subs.ListDecisions(beaCtx, w.c.slug)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.SubmissionId == w.p1.Id && r.Status != submission.SubStatusSubmitted {
			t.Errorf("chair with stored conflict sees the un-notified decision: %s", r.Status)
		}
	}
	if _, _, err := e.subs.NotifyDecisions(beaCtx, w.c.slug, []uuid.UUID{w.p1.Id}); code(err) != "conflict" {
		t.Errorf("notify by chair with stored conflict: %v", err)
	}
}
