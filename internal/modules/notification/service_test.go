package notification

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/librechair/librechair/internal/platform/config"
	"github.com/librechair/librechair/internal/platform/testutil"
)

func TestConferenceTemplatesRender(t *testing.T) {
	cases := map[string]map[string]any{
		"conference_request_admin":    {"Name": "Conf", "Acronym": "C", "RequesterName": "R", "RequesterEmail": "r@x", "Link": "L1"},
		"conference_request_received": {"Name": "R", "ConferenceName": "Conf", "Acronym": "C"},
		"conference_request_approved": {"Name": "R", "ConferenceName": "Conf", "Acronym": "C", "Note": "Welcome aboard", "Link": "L1"},
		"conference_request_rejected": {"Name": "R", "ConferenceName": "Conf", "Acronym": "C", "Note": "Out of scope"},
		"committee_invitation":        {"Name": "", "ConferenceName": "Conf", "Acronym": "C", "RoleText": roleText("pc"), "InviterName": "I", "Message": "", "Link": "L1"},
		"invitation_answered":         {"Acronym": "C", "InviteeName": "N", "Email": "n@x", "Accepted": true, "Link": "L"},
	}
	for name, data := range cases {
		data["SiteName"], data["SiteURL"] = "LibreChair", "http://x"
		subject, body, err := renderSystem(name, data)
		if err != nil || subject == "" || strings.Contains(body, "<no value>") {
			t.Fatalf("%s: %q %q %v", name, subject, body, err)
		}
		if l, ok := data["Link"]; ok && !strings.Contains(body, l.(string)) {
			t.Fatalf("%s: link missing", name)
		}
		if n, ok := data["Note"]; ok && !strings.Contains(body, n.(string)) {
			t.Fatalf("%s: note missing", name)
		}
	}
	_, body, _ := renderSystem("committee_invitation", map[string]any{"Name": "", "ConferenceName": "Conf", "Acronym": "C",
		"RoleText": roleText("chair"), "InviterName": "I", "Message": "", "Link": "L1", "SiteName": "S"})
	if !strings.Contains(body, "Chair") || !strings.Contains(body, "Dear colleague") || strings.Contains(body, "Personal message") {
		t.Fatalf("invitation body: %s", body)
	}
}

// Every file defines "subject"/"body"; each must render its own definitions.
func TestTemplatesAreIsolated(t *testing.T) {
	want := map[string]string{"verify_email": "Verify", "reset_password": "Reset", "password_changed": "was changed",
		"committee_invitation": "Invitation", "invitation_answered": "declined"}
	for name, w := range want {
		subject, _, err := renderSystem(name, map[string]any{"SiteName": "S", "Acronym": "C", "InviteeName": "N"})
		if err != nil || !strings.Contains(subject, w) {
			t.Fatalf("%s rendered subject %q (%v)", name, subject, err)
		}
	}
}

func TestCopyTemplates(t *testing.T) {
	pool := testutil.DB(t)
	ctx := context.Background()
	src, dst := uuid.New(), uuid.New()
	for _, id := range []uuid.UUID{src, dst} {
		if _, err := pool.Exec(ctx, `INSERT INTO conferences (id, name, acronym, slug) VALUES ($1, 'C', 'C', $2)`, id, id.String()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO email_templates (conference_id, key, subject, body) VALUES ($1, 'accept', 'S', 'B')`, src); err != nil {
		t.Fatal(err)
	}
	svc := NewService(pool, nil, nil, config.Config{})
	if err := svc.CopyTemplates(ctx, src, dst); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM email_templates WHERE conference_id = $1 AND subject = 'S'`, dst).Scan(&n)
	if n != 1 {
		t.Fatalf("copied %d templates", n)
	}
}

func TestSubmissionTemplatesRender(t *testing.T) {
	cases := map[string]map[string]any{
		"submission_received":        {"ConferenceName": "Conf", "Acronym": "C", "Number": 7, "Title": "T", "AuthorNames": "A B", "SubmitterName": "S", "Link": "L1"},
		"submission_updated":         {"Acronym": "C", "Number": 7, "Title": "T", "Link": "L1"},
		"submission_withdrawn":       {"Acronym": "C", "Number": 7, "Title": "T", "Link": "L1"},
		"submission_withdrawn_chair": {"Acronym": "C", "Number": 7, "Title": "T", "Link": "L1"},
		"camera_ready_received":      {"Acronym": "C", "Number": 7, "Title": "T", "Version": 2, "Link": "L1"},
	}
	for name, data := range cases {
		data["SiteName"], data["SiteURL"] = "LibreChair", "http://x"
		subject, body, err := renderSystem(name, data)
		if err != nil || !strings.Contains(subject, "#7") || strings.Contains(body, "<no value>") || !strings.Contains(body, "L1") {
			t.Fatalf("%s: %q %q %v", name, subject, body, err)
		}
	}
}

func TestConferenceTemplateOverride(t *testing.T) {
	pool := testutil.DB(t)
	ctx := context.Background()
	conf := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO conferences (id, name, acronym, slug) VALUES ($1, 'C', 'C', $2)`, conf, conf.String()); err != nil {
		t.Fatal(err)
	}
	svc := NewService(pool, nil, nil, config.Config{SiteName: "LibreChair"})
	data := func() map[string]any {
		return map[string]any{"Acronym": "ICAI", "Number": 3, "Title": "Deep Things", "Link": "L1", "SiteName": "S", "SiteURL": "U"}
	}
	id := uuid.NullUUID{UUID: conf, Valid: true}

	// no override: built-in
	subject, _, err := svc.render(ctx, "submission_updated", id, data())
	if err != nil || subject != "ICAI: submission #3 updated" {
		t.Fatalf("built-in: %q %v", subject, err)
	}
	// override with the same data keys
	if _, err := pool.Exec(ctx, `INSERT INTO email_templates (conference_id, key, subject, body) VALUES ($1, 'submission_updated', $2, $3)`,
		conf, "[{{.Acronym}}]\n paper {{.Number}}", "Custom: {{.Title}} {{.Link}}"); err != nil {
		t.Fatal(err)
	}
	subject, body, err := svc.render(ctx, "submission_updated", id, data())
	if err != nil || subject != "[ICAI] paper 3" || body != "Custom: Deep Things L1" {
		t.Fatalf("override: %q %q %v", subject, body, err)
	}
	// other conferences and non-conference emails keep the built-in template
	if subject, _, _ := svc.render(ctx, "submission_updated", uuid.NullUUID{}, data()); subject != "ICAI: submission #3 updated" {
		t.Fatalf("unscoped: %q", subject)
	}
	// broken overrides (parse error, unknown key) fall back to the built-in template
	for _, bad := range []string{"{{.Title", "{{.NoSuchKey}}"} {
		if _, err := pool.Exec(ctx, `UPDATE email_templates SET body = $2 WHERE conference_id = $1`, conf, bad); err != nil {
			t.Fatal(err)
		}
		subject, body, err := svc.render(ctx, "submission_updated", id, data())
		if err != nil || subject != "ICAI: submission #3 updated" || !strings.Contains(body, "were updated") {
			t.Fatalf("fallback for %q: %q %q %v", bad, subject, body, err)
		}
	}
}

func TestReviewTemplatesRender(t *testing.T) {
	due := time.Date(2027, 3, 12, 20, 59, 0, 0, time.UTC)
	cases := map[string]map[string]any{
		"review_assigned":       {"ReviewerName": "R", "ConferenceName": "Conf", "Acronym": "C", "Number": 7, "Title": "T", "DueDate": formatDue(&due, "Europe/Istanbul"), "Link": "L1"},
		"review_declined_chair": {"ReviewerName": "R", "Reason": "Too busy", "Acronym": "C", "Number": 7, "Title": "T", "Link": "L1"},
		"review_reminder":       {"ReviewerName": "R", "ConferenceName": "Conf", "Acronym": "C", "Number": 7, "Title": "T", "DueDate": "", "Overdue": true, "Link": "L1"},
	}
	for name, data := range cases {
		data["SiteName"], data["SiteURL"] = "LibreChair", "http://x"
		subject, body, err := renderSystem(name, data)
		if err != nil || !strings.Contains(subject, "#7") || strings.Contains(body, "<no value>") || !strings.Contains(body, "L1") {
			t.Fatalf("%s: %q %q %v", name, subject, body, err)
		}
	}
	_, body, _ := renderSystem("review_assigned", cases["review_assigned"])
	if !strings.Contains(body, "Friday, 12 March 2027, 23:59 (Europe/Istanbul)") || !strings.Contains(body, "accept or decline") {
		t.Fatalf("assigned body: %s", body)
	}
	subject, body, _ := renderSystem("review_reminder", cases["review_reminder"])
	if !strings.Contains(subject, "overdue") || !strings.Contains(body, "is overdue") {
		t.Fatalf("overdue reminder: %q %s", subject, body)
	}
	data := cases["review_reminder"]
	data["Overdue"], data["DueDate"] = false, "Friday"
	subject, body, _ = renderSystem("review_reminder", data)
	if !strings.Contains(subject, "due soon") || !strings.Contains(body, "is due Friday") {
		t.Fatalf("due soon reminder: %q %s", subject, body)
	}
	if _, body, _ := renderSystem("review_declined_chair", cases["review_declined_chair"]); !strings.Contains(body, "Too busy") {
		t.Fatalf("declined body: %s", body)
	}
	if formatDue(nil, "UTC") != "" || formatDue(&due, "Not/AZone") != "Friday, 12 March 2027, 20:59 (UTC)" {
		t.Fatal("formatDue")
	}
}
