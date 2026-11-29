package mailer

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"time"

	"github.com/librechair/librechair/internal/platform/config"
)

// cloudflareMailer sends through the Cloudflare Email Sending REST API (HTTPS). Useful where outbound
// SMTP ports are blocked, as on many cloud providers (e.g. Hetzner blocks 25 and 465 by default).
// Docs: https://developers.cloudflare.com/email-service/api/send-emails/rest-api/
type cloudflareMailer struct {
	endpoint string
	token    string
	from     cfAddress
	client   *http.Client
}

type cfAddress struct {
	Address string `json:"address"`
	Name    string `json:"name,omitempty"`
}

type cfAttachment struct {
	Content     string `json:"content"`
	Filename    string `json:"filename"`
	Type        string `json:"type"`
	Disposition string `json:"disposition"`
}

type cfRequest struct {
	From        cfAddress         `json:"from"`
	To          []string          `json:"to"`
	Cc          []string          `json:"cc,omitempty"`
	ReplyTo     string            `json:"reply_to,omitempty"`
	Subject     string            `json:"subject"`
	Text        string            `json:"text"`
	Attachments []cfAttachment    `json:"attachments,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
}

type cfResponse struct {
	Success bool `json:"success"`
	Errors  []struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"errors"`
	Result *struct {
		PermanentBounces     []string `json:"permanent_bounces"`
		SuppressedRecipients []string `json:"suppressed_recipients"`
	} `json:"result"`
}

const cloudflareAPI = "https://api.cloudflare.com/client/v4"

func newCloudflareMailer(cfg config.Config) *cloudflareMailer {
	from := cfAddress{Address: cfg.MailFrom}
	if a, err := mail.ParseAddress(cfg.MailFrom); err == nil {
		from = cfAddress{Address: a.Address, Name: a.Name}
	}
	return &cloudflareMailer{
		endpoint: fmt.Sprintf("%s/accounts/%s/email/sending/send", cloudflareAPI, cfg.CloudflareAccountID),
		token:    cfg.CloudflareEmailToken,
		from:     from,
		client:   &http.Client{Timeout: 60 * time.Second},
	}
}

func (c *cloudflareMailer) Send(ctx context.Context, m Message) error {
	req := cfRequest{From: c.from, To: m.To, Cc: m.Cc, ReplyTo: m.ReplyTo, Subject: m.Subject, Text: m.Text, Headers: m.Headers}
	for _, a := range m.Attachments {
		req.Attachments = append(req.Attachments, cfAttachment{
			Content: base64.StdEncoding.EncodeToString(a.Data), Filename: a.Filename,
			Type: a.ContentType, Disposition: "attachment",
		})
	}
	body, err := json.Marshal(req)
	if err != nil {
		return err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.token)
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(httpReq)
	if err != nil {
		return fmt.Errorf("cloudflare email: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var out cfResponse
	_ = json.Unmarshal(raw, &out)
	if resp.StatusCode/100 != 2 || !out.Success {
		msg := fmt.Sprintf("HTTP %d", resp.StatusCode)
		if len(out.Errors) > 0 {
			msg = fmt.Sprintf("HTTP %d, code %d: %s", resp.StatusCode, out.Errors[0].Code, out.Errors[0].Message)
		}
		if resp.StatusCode == http.StatusTooManyRequests {
			return fmt.Errorf("cloudflare email: %w", &RateLimitedError{Detail: msg})
		}
		return fmt.Errorf("cloudflare email rejected: %s", msg)
	}
	if out.Result != nil && len(out.Result.PermanentBounces)+len(out.Result.SuppressedRecipients) > 0 &&
		len(out.Result.PermanentBounces)+len(out.Result.SuppressedRecipients) >= len(m.To)+len(m.Cc) {
		// Every recipient bounced or is suppressed: retrying will not help, but record it as a failure.
		return fmt.Errorf("cloudflare email: %w", &UndeliverableError{Bounced: out.Result.PermanentBounces, Suppressed: out.Result.SuppressedRecipients})
	}
	return nil
}
