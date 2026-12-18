package ai_test

import (
	"context"
	"strings"
	"testing"

	"github.com/librechair/librechair/internal/modules/ai"
)

func TestFormatCheckFlow(t *testing.T) {
	e := setup(t, available())
	p := e.submit("Final Version", pdf(2000))
	f := paperID(p)
	// the test treats the uploaded paper as a camera-ready file
	e.exec(`UPDATE submission_files SET kind = 'camera_ready' WHERE id = $1`, f)
	ctx := context.Background()

	// no rules yet: nothing is queued and chairs get a clear error
	if err := e.svc.OnPaperUploaded(ctx, p.Id, f, "camera_ready"); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM ai_format_checks`); n != 0 {
		t.Fatalf("queued without rules: %d", n)
	}
	if _, err := e.svc.CheckAllFormats(e.chairCtx, e.slug); code(err) != "no_rules" {
		t.Fatalf("check-all without rules: %v", err)
	}

	// only chairs may manage rules
	if _, err := e.svc.SetFormatRules(e.authorCtx, e.slug, "1. A4"); err == nil {
		t.Fatal("author could set rules")
	}
	r, err := e.svc.SetFormatRules(e.chairCtx, e.slug, "1. Pages: 4 to 6.")
	if err != nil || r.Rules != "1. Pages: 4 to 6." || r.HasTemplate {
		t.Fatalf("rules: %+v %v", r, err)
	}
	if _, err := e.svc.SetFormatTemplate(e.chairCtx, e.slug, "t.pdf", strings.NewReader("not a pdf")); err == nil {
		t.Fatal("non-PDF template accepted")
	}
	r, err = e.svc.SetFormatTemplate(e.chairCtx, e.slug, "model.pdf", strings.NewReader(string(pdf(500))))
	if err != nil || !r.HasTemplate || r.TemplateName != "model.pdf" || r.Rules == "" {
		t.Fatalf("template: %+v %v", r, err)
	}

	// upload event now queues a check; a duplicate does not queue a second job
	if err := e.svc.OnPaperUploaded(ctx, p.Id, f, "camera_ready"); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM river_job WHERE kind = 'ai_format_check'`); n != 1 {
		t.Fatalf("jobs: %d", n)
	}
	if err := e.svc.RunFormatCheck(ctx, p.Id, f, 1, 4); err != nil {
		t.Fatal(err)
	}
	c, err := e.svc.GetFormatCheck(e.chairCtx, e.slug, p.Id)
	if err != nil || c.Status != ai.Done || c.Verdict == nil || len(c.Checks) == 0 || c.Summary == nil {
		t.Fatalf("check: %+v %v", c, err)
	}
	o, err := e.svc.ListFormatChecks(e.chairCtx, e.slug)
	if err != nil || !o.HasRules || len(o.Items) != 1 || o.Items[0].Status != ai.Done {
		t.Fatalf("overview: %+v %v", o, err)
	}

	// check-all skips what is already checked; rerun queues again
	if n, err := e.svc.CheckAllFormats(e.chairCtx, e.slug); err != nil || n != 0 {
		t.Fatalf("check-all: %d %v", n, err)
	}
	if err := e.svc.RerunFormatCheck(e.chairCtx, e.slug, p.Id); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.DeleteFormatTemplate(e.chairCtx, e.slug); err != nil {
		t.Fatal(err)
	}
}
