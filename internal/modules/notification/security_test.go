package notification

// Pre-pilot security audit (notification module). Tests named TestSecurityFixed* pin bugs found by the audit and since fixed (formerly TestSecurityBug*, which demonstrated open bugs)
// and are expected to FAIL until the production code is fixed; TestSecurityOK* pin properties that hold.

import (
	"strings"
	"testing"
)

// BUG: chair-edited email templates (and bulk email bodies) have no output limit: {{range N}} over an
// integer turns a few bytes into gigabytes, so one preview/save/bulk request can exhaust memory.
func TestSecurityFixedEmailTemplateOutputUnbounded(t *testing.T) {
	w := newWorld(t)
	in := MailTemplateInput{Subject: "Hi", Body: "{{range 1000}}{{range 1000}}0123456789{{end}}{{end}}"}
	out, err := w.svc.PreviewTemplate(w.chair, w.conf.Slug, "review_assigned", in)
	if err == nil && len(out.Body) > maxBodyLen {
		t.Errorf("a %d-byte template rendered a %d-byte email (limit for the source is %d)", len(in.Body), len(out.Body), maxBodyLen)
	}
	if _, err := w.svc.SaveTemplate(w.chair, w.conf.Slug, "review_assigned", in); err == nil {
		t.Errorf("template with unbounded output was saved; it runs on every future email of this kind")
	}
}

// OK: templates cannot inject headers through the subject, and only the documented data is reachable.
func TestSecurityOKEmailTemplateSandbox(t *testing.T) {
	w := newWorld(t)
	out, err := w.svc.PreviewTemplate(w.chair, w.conf.Slug, "review_assigned",
		MailTemplateInput{Subject: "Hi\r\nBcc: victim@example.org {{.Acronym}}", Body: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(out.Subject, "\r\n") {
		t.Errorf("subject keeps line breaks: %q", out.Subject)
	}
	// no file/exec helpers exist in text/template; unknown keys and functions fail validation
	for _, body := range []string{`{{readFile "/etc/passwd"}}`, `{{.Secret}}`, `{{call .Name}}`} {
		if _, err := w.svc.PreviewTemplate(w.chair, w.conf.Slug, "review_assigned", MailTemplateInput{Subject: "s", Body: body}); err == nil {
			t.Errorf("template %q accepted", body)
		}
	}
	// other conferences' templates are not reachable through this conference's slug
	if _, err := w.svc.ListTemplates(w.chair, "other-conf"); err == nil {
		t.Errorf("other conference templates listed")
	}
}
