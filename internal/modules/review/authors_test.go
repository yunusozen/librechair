package review_test

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/librechair/librechair/internal/modules/review"
	"github.com/librechair/librechair/internal/modules/submission"
)

func TestReviewsForAuthors(t *testing.T) {
	e := setup(t)
	w := e.world()
	ref1 := e.assign(w, w.p1.Id, w.r1.ID)
	ref2 := e.assign(w, w.p1.Id, w.r2.ID)
	ref3 := e.assign(w, w.p1.Id, w.r3.ID)
	if _, err := e.svc.SaveReview(w.r1Ctx, ref1.Id, validReview(true)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.SaveReview(w.r2Ctx, ref2.Id, review.RevReviewInput{Summary: "draft only"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Respond(w.r3Ctx, ref3.Id, false, "Too busy this month"); err != nil {
		t.Fatal(err)
	}

	get := func(ctx context.Context) ([]review.RevAuthorReview, error) {
		return e.svc.ReviewsForAuthors(ctx, w.p1.Id)
	}

	// strangers, PC members (even assigned reviewers) and anonymous callers: 404 / 401
	for name, ctx := range map[string]context.Context{"outsider": w.outsiderCtx, "reviewer": w.r1Ctx} {
		if _, err := get(ctx); code(err) != "not_found" {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := get(context.Background()); code(err) != "unauthorized" {
		t.Fatalf("anonymous: %v", err)
	}
	if _, err := e.svc.ReviewsForAuthors(w.authorCtx, uuid.New()); code(err) != "not_found" {
		t.Fatalf("unknown paper: %v", err)
	}

	// chairs always; only submitted reviews; label consistent with the module
	rs, err := get(e.chairCtx)
	if err != nil || len(rs) != 1 || rs[0].ReviewerLabel != "Reviewer 1" || *rs[0].OverallScore != 2 || rs[0].Summary != "Sum" {
		t.Fatalf("chair: %+v %v", rs, err)
	}
	if _, err := e.svc.SaveReview(w.r2Ctx, ref2.Id, validReview(true)); err != nil {
		t.Fatal(err)
	}
	rs, _ = get(e.chairCtx)
	if len(rs) != 2 || rs[1].ReviewerLabel != "Reviewer 2" {
		t.Fatalf("chair after second review: %+v", rs)
	}
	raw, _ := json.Marshal(rs)
	for _, leak := range []string{"secret", "Rita", "Raj", "r1@example.org", "confidential", "reviewerId"} {
		if strings.Contains(string(raw), leak) {
			t.Fatalf("leaked %q: %s", leak, raw)
		}
	}

	// authors: empty until the decision is notified
	if rs, err := get(w.authorCtx); err != nil || len(rs) != 0 || rs == nil {
		t.Fatalf("author before decision: %+v %v", rs, err)
	}
	if _, err := e.subs.SetDecisions(e.chairCtx, w.c.slug, []submission.DecisionInput{{SubmissionID: w.p1.Id, Decision: "accepted"}}); err != nil {
		t.Fatal(err)
	}
	if rs, _ := get(w.authorCtx); len(rs) != 0 {
		t.Fatalf("author before notification: %+v", rs)
	}
	if _, _, err := e.subs.NotifyDecisions(e.chairCtx, w.c.slug, []uuid.UUID{w.p1.Id}); err != nil {
		t.Fatal(err)
	}
	if rs, err := get(w.authorCtx); err != nil || len(rs) != 2 || rs[0].ReviewerLabel != "Reviewer 1" || rs[0].CommentsToAuthors == "" {
		t.Fatalf("author after notification: %+v %v", rs, err)
	}
	// setting off: authors get nothing, chairs still do
	e.exec(`UPDATE conferences SET authors_see_reviews = false WHERE slug = $1`, w.c.slug)
	if rs, _ := get(w.authorCtx); len(rs) != 0 {
		t.Fatalf("author with setting off: %+v", rs)
	}
	if rs, _ := get(e.chairCtx); len(rs) != 2 {
		t.Fatalf("chair with setting off: %+v", rs)
	}
	// a chair with a conflict of interest on the paper does not see the reviews
	chair, _ := e.ids.UserByEmail(context.Background(), "chair@example.org")
	e.exec(`INSERT INTO conflicts (submission_id, user_id, source, reason) VALUES ($1, $2, 'chair', 'Former student')`, w.p1.Id, chair.ID)
	if _, err := get(e.chairCtx); code(err) != "conflict" {
		t.Fatalf("conflicted chair: %v", err)
	}
}

func TestReviewInfoReader(t *testing.T) {
	e := setup(t)
	w := e.world()
	ref1 := e.assign(w, w.p1.Id, w.r1.ID)
	ref2 := e.assign(w, w.p1.Id, w.r2.ID)
	ref3 := e.assign(w, w.p1.Id, w.r3.ID)
	e.assign(w, w.p2.Id, w.r3.ID) // pending on another paper
	if _, err := e.svc.SaveReview(w.r1Ctx, ref1.Id, validReview(true)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.SaveReview(w.r2Ctx, ref2.Id, review.RevReviewInput{Summary: "draft"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Respond(w.r3Ctx, ref3.Id, false, "Too busy this month"); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background() // no caller: no authorization applied
	rs, err := e.svc.ForAuthors(ctx, w.p1.Id)
	if err != nil || len(rs) != 1 || rs[0].ReviewerLabel != "Reviewer 1" || rs[0].CommentsToAuthors == "" || *rs[0].Confidence != 4 {
		t.Fatalf("ForAuthors: %+v %v", rs, err)
	}
	conf, err := e.confs.BySlug(ctx, w.c.slug)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := e.svc.PendingReviewerIDs(ctx, conf.ID)
	want := []string{w.r2.ID.String(), w.r3.ID.String()}
	sort.Strings(want)
	if err != nil || len(ids) != 2 || ids[0].String() != want[0] || ids[1].String() != want[1] {
		t.Fatalf("pending: %v %v (want %v)", ids, err, want)
	}
	// withdrawn papers do not count; former PC members neither
	if _, err := e.subs.Withdraw(w.authorCtx, w.p2.Id); err != nil {
		t.Fatal(err)
	}
	if ids, _ := e.svc.PendingReviewerIDs(ctx, conf.ID); len(ids) != 1 || ids[0] != w.r2.ID {
		t.Fatalf("pending after withdrawal: %v", ids)
	}
	e.exec(`DELETE FROM conference_members WHERE user_id = $1`, w.r2.ID)
	if ids, _ := e.svc.PendingReviewerIDs(ctx, conf.ID); len(ids) != 0 {
		t.Fatalf("pending after leaving the PC: %v", ids)
	}
}
