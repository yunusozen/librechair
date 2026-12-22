package notification

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/librechair/librechair/internal/platform/auth"
	"github.com/librechair/librechair/internal/platform/confinfo"
	"github.com/librechair/librechair/internal/platform/events"
	"github.com/librechair/librechair/internal/platform/httpx"
	"github.com/librechair/librechair/internal/platform/mailer"
	"github.com/librechair/librechair/internal/platform/reviewinfo"
	"github.com/librechair/librechair/internal/platform/subinfo"
)

// Every catalog template has a built-in file, its default text round-trips through the editor and
// renders strictly with the documented placeholders (so placeholders cover every key it uses).
func TestCatalogDefaults(t *testing.T) {
	seen := map[string]bool{}
	for _, ti := range catalog {
		if seen[ti.Key] {
			t.Fatalf("duplicate %s", ti.Key)
		}
		seen[ti.Key] = true
		subject, body, err := defaultSource(ti.Key)
		if err != nil {
			t.Fatal(err)
		}
		data := ti.sampleData()
		gotS, gotB, err := renderOverride(subject, body, data)
		if err != nil {
			t.Fatalf("%s: default does not render with its placeholders: %v", ti.Key, err)
		}
		wantS, wantB, err := renderSystem(ti.Key, data)
		if err != nil || gotS != wantS || gotB != wantB {
			t.Fatalf("%s: editor text differs from the built-in rendering (%v)\n%q\n%q", ti.Key, err, gotB, wantB)
		}
		if strings.Contains(gotB, "<no value>") || ti.Name == "" || ti.Recipients == "" || ti.Description == "" {
			t.Fatalf("%s: incomplete", ti.Key)
		}
	}
	if len(catalog) != 15 {
		t.Fatalf("catalog has %d templates", len(catalog))
	}
}

func fieldErr(t *testing.T, err error, field string) string {
	t.Helper()
	var he *httpx.Error
	if !errors.As(err, &he) || he.Status != 422 || he.Fields[field] == "" {
		t.Fatalf("want 422 on %s, got %v", field, err)
	}
	return he.Fields[field]
}

func TestTemplateEditor(t *testing.T) {
	w := newWorld(t)
	ctx := w.chair
	list, err := w.svc.ListTemplates(ctx, w.conf.Slug)
	if err != nil || len(list) != len(catalog) || list[0].Overridden || list[0].Subject != list[0].DefaultSubject {
		t.Fatalf("list: %v %+v", err, list)
	}
	var accepted MailTemplate
	for _, m := range list {
		if m.Key == "decision_accepted" {
			accepted = m
		}
	}
	names := map[string]bool{}
	for _, p := range accepted.Placeholders {
		names[p.Name] = true
	}
	for _, n := range []string{"{{.Reviews}}", "{{.Note}}", "{{.CameraReadyDeadline}}", "{{.SiteName}}"} {
		if !names[n] {
			t.Fatalf("missing placeholder %s", n)
		}
	}

	// validation: parse error, missing key (typo), empty
	msg := fieldErr(t, mustErr(w.svc.SaveTemplate(ctx, w.conf.Slug, "submission_updated", MailTemplateInput{Subject: "{{.Acronym", Body: "x"})), "subject")
	if !strings.Contains(msg, "unclosed action") && !strings.Contains(msg, "unexpected") {
		t.Fatalf("parse message %q", msg)
	}
	msg = fieldErr(t, mustErr(w.svc.SaveTemplate(ctx, w.conf.Slug, "submission_updated", MailTemplateInput{Subject: "S", Body: "{{.Titel}}"})), "body")
	if !strings.Contains(msg, "Titel") {
		t.Fatalf("missing key message %q", msg)
	}
	fieldErr(t, mustErr(w.svc.SaveTemplate(ctx, w.conf.Slug, "submission_updated", MailTemplateInput{Subject: " ", Body: "B"})), "subject")
	if _, err := w.svc.SaveTemplate(ctx, w.conf.Slug, "nope", MailTemplateInput{Subject: "S", Body: "B"}); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unknown key: %v", err)
	}

	// preview renders unsaved text with samples
	r, err := w.svc.PreviewTemplate(ctx, w.conf.Slug, "submission_updated", MailTemplateInput{Subject: "[{{.Acronym}}]\n#{{.Number}}", Body: "T={{.Title}}"})
	if err != nil || r.Subject != "[ICAI 2027] #42" || !strings.Contains(r.Body, "Graph Neural") {
		t.Fatalf("preview %+v %v", r, err)
	}
	if w.count(`SELECT count(*) FROM email_templates`) != 0 {
		t.Fatal("preview saved")
	}

	saved, err := w.svc.SaveTemplate(ctx, w.conf.Slug, "submission_updated", MailTemplateInput{Subject: "Upd {{.Number}}", Body: "Body {{.Link}}"})
	if err != nil || !saved.Overridden || saved.Subject != "Upd {{.Number}}" || saved.UpdatedAt == nil || saved.DefaultSubject == saved.Subject {
		t.Fatalf("save %+v %v", saved, err)
	}
	// the override is used for real emails
	subject, _, _ := w.svc.render(context.Background(), "submission_updated", uuid.NullUUID{UUID: w.conf.ID, Valid: true},
		map[string]any{"Acronym": "A", "Number": 9, "Title": "T", "Link": "L", "SiteName": "S", "SiteURL": "U"})
	if subject != "Upd 9" {
		t.Fatalf("override not used: %q", subject)
	}
	if err := w.svc.ResetTemplate(ctx, w.conf.Slug, "submission_updated"); err != nil || w.count(`SELECT count(*) FROM email_templates`) != 0 {
		t.Fatalf("reset: %v", err)
	}

	// non-chairs are refused
	pc := w.user("pc@example.org", "P", "C")
	w.members = append(w.members, confinfo.Member{UserID: pc.ID, Email: pc.Email, IsPC: true})
	pcCtx := auth.WithUser(context.Background(), &auth.User{ID: pc.ID, Email: pc.Email})
	if _, err := w.svc.ListTemplates(pcCtx, w.conf.Slug); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("pc: %v", err)
	}
}

func mustErr[T any](_ T, err error) error { return err }

func (w *world) lastEmail(key string) (to []string, subject, body string) {
	w.t.Helper()
	err := w.pool.QueryRow(context.Background(),
		`SELECT to_addresses, subject, body_text FROM outgoing_emails WHERE template_key = $1 ORDER BY created_at DESC LIMIT 1`, key).Scan(&to, &subject, &body)
	if err != nil {
		w.t.Fatalf("no %s email: %v", key, err)
	}
	return to, subject, body
}

func TestDecisionEmails(t *testing.T) {
	w := newWorld(t)
	sub := w.user("sub@example.org", "Sam", "Submitter")
	s := w.sub("accepted", sub.ID, author("Ada", "Lovelace", "ada@example.org", true, true))
	two, one := 2, -1
	w.reviews[s.ID] = []reviewinfo.AuthorReview{
		{ReviewerLabel: "Reviewer 1", OverallScore: &two, Summary: "Ranks papers.", CommentsToAuthors: "Nice work."},
		{ReviewerLabel: "Reviewer 2", OverallScore: &one, Weaknesses: "Small evaluation.", CommentsToAuthors: "Add baselines."},
	}
	e := events.DecisionNotified{SubmissionID: s.ID, ConferenceID: w.conf.ID, Slug: w.conf.Slug, ConferenceName: w.conf.Name,
		Acronym: w.conf.Acronym, Number: s.Number, Title: "Deep Things", AuthorNames: "Ada Lovelace", Decision: "accepted",
		Note: "Please shorten section 3.", Recipients: []string{"sub@example.org", "ada@example.org"}}
	if err := w.svc.sendDecision(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	to, subject, body := w.lastEmail("decision_accepted")
	for _, want := range []string{"Please shorten section 3.", "Reviewer 1", "Overall evaluation: +2 (accept)", "Summary:\nRanks papers.",
		"Comments to the authors:\nNice work.", "Overall evaluation: -1 (weak reject)", "Weaknesses:\nSmall evaluation.",
		"letter of acceptance (PDF) will be sent", "Monday, 3 May 2027, 23:59 (Europe/Istanbul)", "http://site/submissions/" + s.ID.String(), "Deep Things"} {
		if !strings.Contains(body, want) {
			t.Fatalf("accepted body lacks %q:\n%s", want, body)
		}
	}
	if subject != "ICAI 2027: paper #1 accepted" || len(to) != 2 || strings.Contains(body, "Strengths:") {
		t.Fatalf("%q %v\n%s", subject, to, body)
	}

	// rejected, authors may not see reviews, no note
	w.conf.AuthorsSeeReviews = false
	e.Decision, e.Note = "rejected", ""
	if err := w.svc.sendDecision(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	_, subject, body = w.lastEmail("decision_rejected")
	if !strings.Contains(subject, "decision on paper #1") || strings.Contains(body, "Reviewer 1") || strings.Contains(body, "Message from") ||
		!strings.Contains(body, "not accepted") || strings.Contains(body, "camera-ready") {
		t.Fatalf("rejected: %q\n%s", subject, body)
	}
}

func TestBulkAudiences(t *testing.T) {
	w := newWorld(t)
	sam := w.user("sam@example.org", "Sam", "Submitter")
	other := w.user("other@example.org", "Olga", "Other")
	w.sub("accepted", sam.ID, author("Sam", "Submitter", "SAM@example.org", true, false), author("Ada", "L", "ada@example.org", false, true))
	w.subs[len(w.subs)-1].Presented = true                                        // the accepted paper above was presented
	w.sub("accepted", sam.ID, author("Nia", "N", "nia@example.org", false, true)) // accepted, not presented
	w.sub("accepted", sam.ID, author("Dee", "D", "dee@example.org", false, true)) // presented, camera-ready uploaded
	w.subs[len(w.subs)-1].Presented = true
	w.subs[len(w.subs)-1].Files = []subinfo.File{{ID: uuid.New(), Kind: "camera_ready", Version: 1}}
	w.sub("rejected", other.ID, author("Bob", "B", "bob@example.org", true, false))
	w.sub("submitted", sam.ID, author("Cy", "C", "cy@example.org", true, true))
	w.sub("withdrawn", other.ID, author("Wil", "W", "wil@example.org", true, true))
	rev := w.user("rev@example.org", "Rae", "Reviewer")
	idle := w.user("idle@example.org", "Ida", "Idle")
	w.members = append(w.members, confinfo.Member{UserID: rev.ID, FirstName: "Rae", LastName: "Reviewer", Email: rev.Email, IsPC: true},
		confinfo.Member{UserID: idle.ID, FirstName: "Ida", Email: idle.Email, IsPC: true})
	w.pending = []uuid.UUID{rev.ID}

	cases := map[MailAudience][]string{
		AllAuthors:         {"sam@example.org", "ada@example.org", "nia@example.org", "dee@example.org", "other@example.org", "bob@example.org", "cy@example.org"},
		AcceptedAuthors:    {"sam@example.org", "ada@example.org", "nia@example.org", "dee@example.org"},
		RejectedAuthors:    {"other@example.org", "bob@example.org"},
		UndecidedAuthors:   {"sam@example.org", "cy@example.org"},
		Presenters:         {"ada@example.org", "nia@example.org", "dee@example.org"},
		PresentedAuthors:   {"sam@example.org", "ada@example.org", "dee@example.org"},
		CameraReadyMissing: {"sam@example.org", "ada@example.org"},
		PcMembers:          {"chair@example.org", "rev@example.org", "idle@example.org"},
		PendingReviewers:   {"rev@example.org"},
	}
	in := SendBulkEmailJSONBody{Subject: "News from {{.Acronym}}", Body: "Dear {{.Name}}, see {{.ConferenceURL}}", DryRun: true}
	for a, want := range cases {
		in.Audience = a
		res, err := w.svc.SendBulk(w.chair, w.conf.Slug, in)
		if err != nil {
			t.Fatal(a, err)
		}
		got := append([]string{}, res.Sample...)
		for i := range got {
			got[i] = strings.ToLower(got[i])
		}
		sort.Strings(got)
		sort.Strings(want)
		if res.Recipients != len(want) || strings.Join(got, ",") != strings.Join(want, ",") || res.Sent {
			t.Fatalf("%s: %d %v want %v", a, res.Recipients, got, want)
		}
	}
	if w.count(`SELECT count(*) FROM outgoing_emails`) != 0 {
		t.Fatal("dry run sent")
	}
	// the country filter folds spellings and leaves out everyone else, the submitter included
	w.subs[0].Authors[0].Country, w.subs[0].Authors[1].Country = "TÜRKİYE", "India"
	w.subs[2].Authors[0].Country = "Turkey"
	tr := "Türkiye"
	in.Audience, in.Country = PresentedAuthors, &tr
	if res, err := w.svc.SendBulk(w.chair, w.conf.Slug, in); err != nil || res.Recipients != 2 {
		t.Fatalf("country: %+v %v", res, err)
	}
	in.Audience = PcMembers
	fieldErr(t, mustErr(w.svc.SendBulk(w.chair, w.conf.Slug, in)), "country")
	in.Country = nil
	// validation
	in.Body = "{{.Nme}}"
	fieldErr(t, mustErr(w.svc.SendBulk(w.chair, w.conf.Slug, in)), "body")
	in.Body, in.Subject = "x", ""
	fieldErr(t, mustErr(w.svc.SendBulk(w.chair, w.conf.Slug, in)), "subject")

	// real send: one email per recipient, personalised
	in = SendBulkEmailJSONBody{Audience: AcceptedAuthors, Subject: "News from {{.Acronym}}", Body: "Dear {{.Name}}, see {{.ConferenceURL}}"}
	res, err := w.svc.SendBulk(w.chair, w.conf.Slug, in)
	if err != nil || !res.Sent || res.Recipients != 4 {
		t.Fatalf("%+v %v", res, err)
	}
	if n := w.count(`SELECT count(*) FROM outgoing_emails WHERE template_key = 'bulk' AND cardinality(to_addresses) = 1`); n != 4 {
		t.Fatalf("%d bulk emails", n)
	}
	if w.count(`SELECT count(*) FROM outgoing_emails WHERE body_text = 'Dear Ada L, see http://site/conferences/icai-2027' AND subject = 'News from ICAI 2027'`) != 1 {
		t.Fatal("personalisation")
	}
}

func TestEmailLog(t *testing.T) {
	w := newWorld(t)
	conf := uuid.NullUUID{UUID: w.conf.ID, Valid: true}
	ctx := context.Background()
	for i, e := range []Email{
		{ConferenceID: conf, TemplateKey: "bulk", To: []string{"a@example.org"}, Subject: "Hello 100%", Body: "b1"},
		{ConferenceID: conf, TemplateKey: "bulk", To: []string{"b@example.org"}, Subject: "Hello", Body: "b2", DocumentIDs: []uuid.UUID{uuid.New(), uuid.New()}},
		{ConferenceID: conf, TemplateKey: "decision_accepted", To: []string{"c@example.org"}, Subject: "Accepted", Body: "b3"},
		{TemplateKey: "verify_email", To: []string{"x@example.org"}, Subject: "Not conference", Body: "b4"},
	} {
		if err := w.svc.EnqueueNow(ctx, e); err != nil {
			t.Fatal(i, err)
		}
	}
	w.exec(`UPDATE outgoing_emails SET status = 'failed', error = 'smtp down' WHERE subject = 'Accepted'`)
	str := func(s string) *string { return &s }
	list := func(p ListConferenceEmailsParams) MailLogPage {
		t.Helper()
		page, err := w.svc.ListEmails(w.chair, w.conf.Slug, p)
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	if p := list(ListConferenceEmailsParams{}); p.Total != 3 || len(p.Items) != 3 {
		t.Fatalf("all: %+v", p)
	}
	if p := list(ListConferenceEmailsParams{TemplateKey: str("bulk")}); p.Total != 2 {
		t.Fatalf("key: %+v", p)
	}
	failed := ListConferenceEmailsParamsStatusFailed
	if p := list(ListConferenceEmailsParams{Status: &failed}); p.Total != 1 || p.Items[0].Error != "smtp down" {
		t.Fatalf("status: %+v", p)
	}
	if p := list(ListConferenceEmailsParams{Search: str("B@EXAMPLE")}); p.Total != 1 || p.Items[0].To[0] != "b@example.org" {
		t.Fatalf("search recipient: %+v", p)
	}
	if p := list(ListConferenceEmailsParams{Search: str("100%")}); p.Total != 1 {
		t.Fatalf("search literal %%: %+v", p)
	}
	one := 1
	if p := list(ListConferenceEmailsParams{Limit: &one, Offset: &one}); p.Total != 3 || len(p.Items) != 1 {
		t.Fatalf("paging: %+v", p)
	}
	var id uuid.UUID
	_ = w.pool.QueryRow(ctx, `SELECT id FROM outgoing_emails WHERE body_text = 'b2'`).Scan(&id)
	d, err := w.svc.GetEmail(w.chair, w.conf.Slug, id)
	if err != nil || d.Body != "b2" || d.AttachmentCount != 2 || len(d.Cc) != 0 {
		t.Fatalf("detail %+v %v", d, err)
	}
	_ = w.pool.QueryRow(ctx, `SELECT id FROM outgoing_emails WHERE body_text = 'b4'`).Scan(&id)
	if _, err := w.svc.GetEmail(w.chair, w.conf.Slug, id); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("other conference email: %v", err)
	}
}

type fakeAttachments struct{ asked []uuid.UUID }

func (f *fakeAttachments) Attachments(_ context.Context, ids []uuid.UUID) ([]mailer.Attachment, error) {
	f.asked = ids
	return []mailer.Attachment{{Filename: "ICAI-acceptance-letter-1.pdf", ContentType: "application/pdf", Data: []byte("%PDF")}}, nil
}

func TestDeliveryAttachments(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	doc := uuid.New()
	if err := w.svc.EnqueueNow(ctx, Email{TemplateKey: "certificate", To: []string{"a@example.org"}, Subject: "S", Body: "B", DocumentIDs: []uuid.UUID{doc}}); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	_ = w.pool.QueryRow(ctx, `SELECT id FROM outgoing_emails`).Scan(&id)
	job := &river.Job[deliverArgs]{JobRow: &rivertype.JobRow{Attempt: 1, MaxAttempts: 8}, Args: deliverArgs{EmailID: id}}
	worker := &deliverWorker{svc: w.svc}
	if err := worker.Work(ctx, job); err == nil {
		t.Fatal("attachments without a source must fail (and retry)")
	}
	src := &fakeAttachments{}
	w.svc.SetAttachments(src)
	if err := worker.Work(ctx, job); err != nil {
		t.Fatal(err)
	}
	if len(w.mail.sent) != 1 || len(w.mail.sent[0].Attachments) != 1 || w.mail.sent[0].Attachments[0].Filename != "ICAI-acceptance-letter-1.pdf" ||
		len(src.asked) != 1 || src.asked[0] != doc {
		t.Fatalf("sent %+v asked %v", w.mail.sent, src.asked)
	}
	if w.count(`SELECT count(*) FROM outgoing_emails WHERE status = 'sent'`) != 1 {
		t.Fatal("not marked sent")
	}
}

// Security fixes: conflicted chairs do not see emails about their papers (reviewer names), invitation
// tokens are redacted in the log, and bulk decision audiences follow the notified decision.
func TestEmailLogConflictsTokensAndNotifiedAudiences(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	sam := w.user("sam@example.org", "Sam", "Submitter")
	paper := w.sub("submitted", sam.ID, author("Sam", "Submitter", "sam@example.org", true, true))
	other := w.sub("submitted", sam.ID, author("Ola", "O", "ola@example.org", true, true))
	if got, err := w.svc.submissionByNumber(ctx, w.conf.ID, paper.Number); err != nil || got.UUID != paper.ID {
		t.Fatalf("submissionByNumber: %v %v", got, err)
	}
	if got, _ := w.svc.submissionByNumber(ctx, w.conf.ID, 999); got.Valid {
		t.Fatal("unknown number resolved")
	}
	conf := uuid.NullUUID{UUID: w.conf.ID, Valid: true}
	for _, e := range []Email{
		{ConferenceID: conf, SubmissionID: uuid.NullUUID{UUID: paper.ID, Valid: true}, TemplateKey: "review_assigned", To: []string{"rev@example.org"}, Subject: "Review #1", Body: "r1"},
		{ConferenceID: conf, SubmissionID: uuid.NullUUID{UUID: other.ID, Valid: true}, TemplateKey: "review_assigned", To: []string{"rev@example.org"}, Subject: "Review #2", Body: "r2"},
		{ConferenceID: conf, TemplateKey: "committee_invitation", To: []string{"pc@example.org"}, Subject: "Invitation",
			Body: "Accept here:\nhttp://site/invitations/abc-SECRET_token.1\n"},
	} {
		if err := w.svc.EnqueueNow(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	chairID := auth.UserFrom(w.chair).ID
	w.conflicts[chairID] = []uuid.UUID{paper.ID}
	page, err := w.svc.ListEmails(w.chair, w.conf.Slug, ListConferenceEmailsParams{})
	if err != nil || page.Total != 2 || len(page.Items) != 2 {
		t.Fatalf("conflicted list: %+v %v", page, err)
	}
	for _, it := range page.Items {
		if it.Subject == "Review #1" {
			t.Fatal("email about a conflicted paper listed")
		}
	}
	var id uuid.UUID
	_ = w.pool.QueryRow(ctx, `SELECT id FROM outgoing_emails WHERE body_text = 'r1'`).Scan(&id)
	if _, err := w.svc.GetEmail(w.chair, w.conf.Slug, id); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("conflicted detail: %v", err)
	}
	delete(w.conflicts, chairID)
	if d, err := w.svc.GetEmail(w.chair, w.conf.Slug, id); err != nil || d.Body != "r1" {
		t.Fatalf("unconflicted detail: %+v %v", d, err)
	}
	_ = w.pool.QueryRow(ctx, `SELECT id FROM outgoing_emails WHERE template_key = 'committee_invitation'`).Scan(&id)
	d, err := w.svc.GetEmail(w.chair, w.conf.Slug, id)
	if err != nil || strings.Contains(d.Body, "SECRET") || !strings.Contains(d.Body, "http://site/invitations/…\n") {
		t.Fatalf("invitation token not redacted: %q %v", d.Body, err)
	}

	// recorded but not notified: still undecided for bulk email
	recorded := w.sub("accepted", sam.ID, author("Rec", "R", "rec@example.org", true, true))
	w.subs[len(w.subs)-1].NotifiedStatus = ""
	_ = recorded
	for a, want := range map[MailAudience]int{AcceptedAuthors: 0, Presenters: 0, UndecidedAuthors: 3} {
		res, err := w.svc.SendBulk(w.chair, w.conf.Slug, SendBulkEmailJSONBody{Audience: a, Subject: "s", Body: "b", DryRun: true})
		if err != nil || res.Recipients != want {
			t.Fatalf("%s: %+v %v (want %d)", a, res, err, want)
		}
	}
}
