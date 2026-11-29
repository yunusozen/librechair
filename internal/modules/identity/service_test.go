package identity_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/librechair/librechair/internal/modules/identity"
	"github.com/librechair/librechair/internal/platform/events"
	"github.com/librechair/librechair/internal/platform/httpx"
	"github.com/librechair/librechair/internal/platform/queue"
	"github.com/librechair/librechair/internal/platform/testutil"
)

// captured collects published events by reading queued delivery jobs.
func setup(t *testing.T) (*identity.Service, func(eventType string) map[string]any) {
	pool := testutil.DB(t)
	q := queue.New()
	bus := events.NewBus(q)
	// Subscribers must exist for Publish to enqueue anything.
	events.Subscribe(bus, "test", func(context.Context, events.UserRegistered) error { return nil })
	events.Subscribe(bus, "test", func(context.Context, events.PasswordResetRequested) error { return nil })
	events.Subscribe(bus, "test", func(context.Context, events.PasswordChanged) error { return nil })
	if err := q.Build(pool, false, nil); err != nil {
		t.Fatal(err)
	}
	svc := identity.NewService(pool, bus, time.Hour)
	last := func(eventType string) map[string]any {
		var raw []byte
		err := pool.QueryRow(context.Background(),
			`SELECT args->'payload' FROM river_job WHERE args->>'type' = $1 ORDER BY id DESC LIMIT 1`, eventType).Scan(&raw)
		if err != nil {
			t.Fatalf("no %s event: %v", eventType, err)
		}
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		return m
	}
	return svc, last
}

func code(err error) string {
	var e *httpx.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func TestSignupVerifyLoginReset(t *testing.T) {
	ctx := context.Background()
	svc, lastEvent := setup(t)

	if err := svc.Signup(ctx, identity.SignupInput{Email: "bad", Password: "short"}); code(err) != "validation_failed" {
		t.Fatalf("expected validation error, got %v", err)
	}
	in := identity.SignupInput{Email: " Ayse@Example.EDU ", Password: "correct-horse-1", FirstName: "Ayşe", LastName: "Yılmaz", Affiliation: "Yalova University"}
	if err := svc.Signup(ctx, in); err != nil {
		t.Fatal(err)
	}
	if err := svc.Signup(ctx, in); code(err) != "email_taken" {
		t.Fatalf("expected email_taken, got %v", err)
	}
	if _, _, err := svc.Login(ctx, "ayse@example.edu", "correct-horse-1", "", ""); code(err) != "email_not_verified" {
		t.Fatalf("expected email_not_verified, got %v", err)
	}

	token := lastEvent("identity.user_registered")["token"].(string)
	if err := svc.VerifyEmail(ctx, token); err != nil {
		t.Fatal(err)
	}
	if err := svc.VerifyEmail(ctx, token); code(err) != "invalid_token" {
		t.Fatalf("token must be single-use, got %v", err)
	}

	if _, _, err := svc.Login(ctx, "ayse@example.edu", "wrong-password", "", ""); code(err) != "invalid_credentials" {
		t.Fatalf("expected invalid_credentials, got %v", err)
	}
	if _, _, err := svc.Login(ctx, "nobody@example.edu", "whatever-123", "", ""); code(err) != "invalid_credentials" {
		t.Fatalf("expected invalid_credentials for unknown user, got %v", err)
	}
	sess, u, err := svc.Login(ctx, "AYSE@example.edu", "correct-horse-1", "test", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if cu, err := svc.SessionUser(ctx, sess); err != nil || cu.ID != u.ID {
		t.Fatalf("session lookup failed: %v", err)
	}

	// Unknown email: silent success, no event.
	if err := svc.ForgotPassword(ctx, "nobody@example.edu"); err != nil {
		t.Fatal(err)
	}
	if err := svc.ForgotPassword(ctx, "ayse@example.edu"); err != nil {
		t.Fatal(err)
	}
	reset := lastEvent("identity.password_reset_requested")["token"].(string)
	if err := svc.ResetPassword(ctx, reset, "short"); code(err) != "validation_failed" {
		t.Fatalf("expected validation_failed, got %v", err)
	}
	if err := svc.ResetPassword(ctx, reset, "brand-new-pass-2"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SessionUser(ctx, sess); err == nil {
		t.Fatal("reset must sign out existing sessions")
	}
	if _, _, err := svc.Login(ctx, "ayse@example.edu", "brand-new-pass-2", "", ""); err != nil {
		t.Fatalf("login with new password: %v", err)
	}
}

func TestChangePasswordKeepsCurrentSession(t *testing.T) {
	ctx := context.Background()
	svc, lastEvent := setup(t)
	_ = svc.Signup(ctx, identity.SignupInput{Email: "a@b.edu", Password: "first-pass-123", FirstName: "A", LastName: "B", Affiliation: "X"})
	_ = svc.VerifyEmail(ctx, lastEvent("identity.user_registered")["token"].(string))
	s1, u, _ := svc.Login(ctx, "a@b.edu", "first-pass-123", "", "")
	s2, _, _ := svc.Login(ctx, "a@b.edu", "first-pass-123", "", "")

	if err := svc.ChangePassword(ctx, u.ID, s1, "wrong", "second-pass-123"); code(err) != "validation_failed" {
		t.Fatalf("expected wrong current password error, got %v", err)
	}
	if err := svc.ChangePassword(ctx, u.ID, s1, "first-pass-123", "second-pass-123"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SessionUser(ctx, s1); err != nil {
		t.Fatal("current session must survive password change")
	}
	if _, err := svc.SessionUser(ctx, s2); err == nil {
		t.Fatal("other sessions must be signed out")
	}
}
