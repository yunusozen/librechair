// Package mailer delivers already-rendered messages via SMTP or the Cloudflare Email Sending API,
// or logs them in development.
package mailer

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	netmail "net/mail"
	"strings"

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
	ReplyTo     string // optional single address
	Subject     string
	Text        string
	Attachments []Attachment
	// Headers are extra headers such as List-Unsubscribe (allow-listed by the Cloudflare API).
	Headers map[string]string
}

// UndeliverableError reports that the provider accepted the request but every recipient
// permanently bounced or is on its suppression list; retrying will not help.
type UndeliverableError struct {
	Bounced, Suppressed []string
}

// RateLimitedError reports that the provider refused the message because of a rate limit or
// quota; it can be retried later.
type RateLimitedError struct{ Detail string }

func (e *RateLimitedError) Error() string { return "rate limited: " + e.Detail }

func (e *UndeliverableError) Error() string {
	return fmt.Sprintf("not delivered (bounced: %v, suppressed: %v)", e.Bounced, e.Suppressed)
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

// NewAnnouncer returns the mailer for announcements: a separate one when ANNOUNCE_MAIL_TRANSPORT
// is set, otherwise main (so both share one provider and quota).
func NewAnnouncer(cfg config.Config, main Mailer) Mailer {
	if acfg, ok := cfg.AnnouncementMail(); ok {
		return New(acfg)
	}
	return main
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
	// go-mail would build the Message-ID from os.Hostname(), which in a container is a bare id
	// such as "3f2a9c1b"; spam filters score a non-FQDN Message-ID. Use the sender's domain.
	msg.SetMessageIDWithValue(messageID(s.cfg.MailFrom))
	if err := msg.To(m.To...); err != nil {
		return err
	}
	if len(m.Cc) > 0 {
		if err := msg.Cc(m.Cc...); err != nil {
			return err
		}
	}
	if m.ReplyTo != "" {
		if err := msg.ReplyTo(m.ReplyTo); err != nil {
			return err
		}
	}
	msg.Subject(m.Subject)
	for k, v := range m.Headers {
		msg.SetGenHeader(mail.Header(k), v)
	}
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
	return smtpError(client.DialAndSendWithContext(ctx, msg))
}

// smtpError maps provider throttling (e.g. Amazon SES "454 Throttling failure: Maximum sending
// rate exceeded" or "Daily message quota exceeded") to RateLimitedError so it can be requeued.
func smtpError(err error) error {
	if err == nil {
		return nil
	}
	var se *mail.SendError
	if errors.As(err, &se) && (se.ErrorCode() == 421 || se.ErrorCode() == 454) {
		lower := strings.ToLower(err.Error())
		if strings.Contains(lower, "throttl") || strings.Contains(lower, "rate") || strings.Contains(lower, "quota") {
			return &RateLimitedError{Detail: err.Error()}
		}
	}
	return err
}

// messageID returns "<random>@<domain of from>" for use as a Message-ID value.
func messageID(from string) string {
	domain := "localhost.localdomain"
	if a, err := netmail.ParseAddress(from); err == nil {
		if i := strings.LastIndex(a.Address, "@"); i >= 0 && i < len(a.Address)-1 {
			domain = a.Address[i+1:]
		}
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b) + "@" + domain
}
