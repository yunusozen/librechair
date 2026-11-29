package notification

import (
	"context"
	"strings"
	"testing"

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
