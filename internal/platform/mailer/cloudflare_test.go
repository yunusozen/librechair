package mailer

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/librechair/librechair/internal/platform/config"
)

func TestCloudflareMailerRequest(t *testing.T) {
	var got cfRequest
	var auth, path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, path = r.Header.Get("Authorization"), r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"success":true,"errors":[],"result":{"delivered":["a@example.org"]}}`))
	}))
	defer srv.Close()

	m := newCloudflareMailer(config.Config{MailFrom: "LibreChair <no-reply@example.org>", CloudflareAccountID: "acc123", CloudflareEmailToken: "tok"})
	m.endpoint = srv.URL + "/accounts/acc123/email/sending/send"
	err := m.Send(context.Background(), Message{To: []string{"a@example.org"}, Subject: "Hi", Text: "Body",
		Attachments: []Attachment{{Filename: "x.pdf", ContentType: "application/pdf", Data: []byte("%PDF-1.4")}}})
	if err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer tok" || !strings.HasSuffix(path, "/accounts/acc123/email/sending/send") {
		t.Fatalf("auth=%q path=%q", auth, path)
	}
	if got.From.Address != "no-reply@example.org" || got.From.Name != "LibreChair" || got.To[0] != "a@example.org" || got.Text != "Body" {
		t.Fatalf("unexpected request %+v", got)
	}
	if len(got.Attachments) != 1 || got.Attachments[0].Disposition != "attachment" ||
		got.Attachments[0].Content != base64.StdEncoding.EncodeToString([]byte("%PDF-1.4")) {
		t.Fatalf("bad attachment %+v", got.Attachments)
	}
}

func TestCloudflareMailerErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"success":false,"errors":[{"code":10208,"message":"email.sending.error.forbidden"}],"result":null}`))
	}))
	defer srv.Close()
	m := newCloudflareMailer(config.Config{MailFrom: "no-reply@example.org", CloudflareAccountID: "a", CloudflareEmailToken: "t"})
	m.endpoint = srv.URL
	err := m.Send(context.Background(), Message{To: []string{"a@example.org"}, Subject: "s", Text: "b"})
	if err == nil || !strings.Contains(err.Error(), "10208") {
		t.Fatalf("expected API error, got %v", err)
	}
}

func TestCloudflareMailerHeadersAndBounce(t *testing.T) {
	var got cfRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"success":true,"errors":[],"result":{"permanent_bounces":["a@example.org"]}}`))
	}))
	defer srv.Close()
	m := newCloudflareMailer(config.Config{MailFrom: "no-reply@example.org", CloudflareAccountID: "a", CloudflareEmailToken: "t"})
	m.endpoint = srv.URL
	err := m.Send(context.Background(), Message{To: []string{"a@example.org"}, Subject: "s", Text: "b", ReplyTo: "info@example.org",
		Headers: map[string]string{"List-Unsubscribe": "<https://x/unsubscribe/t>", "List-Unsubscribe-Post": "List-Unsubscribe=One-Click"}})
	if got.Headers["List-Unsubscribe"] != "<https://x/unsubscribe/t>" || got.Headers["List-Unsubscribe-Post"] != "List-Unsubscribe=One-Click" {
		t.Fatalf("headers not sent: %+v", got.Headers)
	}
	if got.ReplyTo != "info@example.org" {
		t.Fatalf("reply_to not sent: %q", got.ReplyTo)
	}
	var u *UndeliverableError
	if !errors.As(err, &u) || len(u.Bounced) != 1 {
		t.Fatalf("expected UndeliverableError, got %v", err)
	}
}

func TestCloudflareMailerRateLimited(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"success":false,"errors":[{"code":10004,"message":"email.sending.error.throttled"}],"result":null}`))
	}))
	defer srv.Close()
	m := newCloudflareMailer(config.Config{MailFrom: "no-reply@example.org", CloudflareAccountID: "a", CloudflareEmailToken: "t"})
	m.endpoint = srv.URL
	var r *RateLimitedError
	if err := m.Send(context.Background(), Message{To: []string{"a@example.org"}, Subject: "s", Text: "b"}); !errors.As(err, &r) {
		t.Fatalf("expected RateLimitedError, got %v", err)
	}
}
