package mailer

import (
	"context"
	"encoding/base64"
	"encoding/json"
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
