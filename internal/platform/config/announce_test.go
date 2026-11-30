package config

import "testing"

func TestAnnouncementMail(t *testing.T) {
	t.Setenv("MAIL_TRANSPORT", "cloudflare")
	t.Setenv("MAIL_FROM", "Main <a@x.org>")
	t.Setenv("CLOUDFLARE_ACCOUNT_ID", "acc")
	t.Setenv("CLOUDFLARE_EMAIL_TOKEN", "tok")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c.AnnouncementMail(); ok {
		t.Fatal("announcements should share the main mailer when ANNOUNCE_MAIL_TRANSPORT is unset")
	}

	t.Setenv("ANNOUNCE_MAIL_TRANSPORT", "smtp")
	t.Setenv("ANNOUNCE_SMTP_HOST", "email-smtp.eu-central-1.amazonaws.com")
	t.Setenv("ANNOUNCE_SMTP_USER", "u")
	c, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	a, ok := c.AnnouncementMail()
	if !ok || a.MailTransport != "smtp" || a.SMTPHost != "email-smtp.eu-central-1.amazonaws.com" || a.SMTPUser != "u" || a.MailFrom != "Main <a@x.org>" {
		t.Fatalf("unexpected announcement config: %+v", a)
	}
	if c.MailTransport != "cloudflare" || c.SMTPHost != "" {
		t.Fatal("main mail config must be unchanged")
	}

	t.Setenv("ANNOUNCE_SMTP_HOST", "")
	if _, err := Load(); err == nil {
		t.Fatal("expected error for smtp without host")
	}
}
