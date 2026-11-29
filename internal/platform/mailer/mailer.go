// Package mailer delivers already-rendered messages via SMTP or the Cloudflare Email Sending API,
// or logs them in development.
package mailer

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/wneessen/go-mail"

	"github.com/librechair/librechair/internal/platform/config"
)

type Attachment struct {
	Filename    string
	ContentType string
	Data        []byte
}

type Message struct {
	To          []string
	Cc          []string
	Subject     string
	Text        string
	Attachments []Attachment
}

type Mailer interface {
	Send(ctx context.Context, m Message) error
}

func New(cfg config.Config) Mailer {
	if cfg.MailLogOnly {
		return logMailer{}
	}
	if cfg.MailTransport == "cloudflare" {
		return newCloudflareMailer(cfg)
	}
	return &smtpMailer{cfg: cfg}
}

type logMailer struct{}

func (logMailer) Send(_ context.Context, m Message) error {
	slog.Info("EMAIL (log only, not sent)", "to", m.To, "subject", m.Subject, "attachments", len(m.Attachments))
	fmt.Printf("\n----- EMAIL -----\nTo: %v\nSubject: %s\n\n%s\n-----------------\n", m.To, m.Subject, m.Text)
	return nil
}

type smtpMailer struct{ cfg config.Config }

func (s *smtpMailer) Send(ctx context.Context, m Message) error {
	msg := mail.NewMsg()
	if err := msg.From(s.cfg.MailFrom); err != nil {
		return err
	}
	if err := msg.To(m.To...); err != nil {
		return err
	}
	if len(m.Cc) > 0 {
		if err := msg.Cc(m.Cc...); err != nil {
			return err
		}
	}
	msg.Subject(m.Subject)
	msg.SetBodyString(mail.TypeTextPlain, m.Text)
	for _, a := range m.Attachments {
		if err := msg.AttachReader(a.Filename, bytesReader(a.Data), mail.WithFileContentType(mail.ContentType(a.ContentType))); err != nil {
			return err
		}
	}
	opts := []mail.Option{mail.WithPort(s.cfg.SMTPPort)}
	if s.cfg.SMTPUser != "" {
		opts = append(opts, mail.WithSMTPAuth(mail.SMTPAuthAutoDiscover), mail.WithUsername(s.cfg.SMTPUser), mail.WithPassword(s.cfg.SMTPPassword))
	}
	switch s.cfg.SMTPTLS {
	case "tls":
		opts = append(opts, mail.WithSSLPort(false))
	case "none":
		opts = append(opts, mail.WithTLSPolicy(mail.NoTLS))
	default:
		opts = append(opts, mail.WithTLSPolicy(mail.TLSMandatory))
	}
	client, err := mail.NewClient(s.cfg.SMTPHost, opts...)
	if err != nil {
		return err
	}
	return client.DialAndSendWithContext(ctx, msg)
}
