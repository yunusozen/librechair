package identity_test

// Pre-pilot security audit (identity module). TestSecurityOK* pin properties that hold.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/librechair/librechair/internal/modules/identity"
	"github.com/librechair/librechair/internal/platform/auth"
	"github.com/librechair/librechair/internal/platform/events"
	"github.com/librechair/librechair/internal/platform/httpx"
	"github.com/librechair/librechair/internal/platform/queue"
	"github.com/librechair/librechair/internal/platform/testutil"
)

func TestSecurityOKTokensAndSessions(t *testing.T) {
	ctx := context.Background()
	svc, lastEvent := setup(t)
	in := identity.SignupInput{Email: "u@example.org", Password: "correct-horse-1", FirstName: "U", LastName: "V", Affiliation: "W"}
	if err := svc.Signup(ctx, in); err != nil {
		t.Fatal(err)
	}
	verify := lastEvent("identity.user_registered")["token"].(string)
	if err := svc.VerifyEmail(ctx, verify); err != nil {
		t.Fatal(err)
	}
	if err := svc.VerifyEmail(ctx, verify); code(err) != "invalid_token" {
		t.Errorf("verify token reusable: %v", err)
	}
	s1, _, err := svc.Login(ctx, "u@example.org", "correct-horse-1", "ua", "1.1.1.1")
	if err != nil {
		t.Fatal(err)
	}
	// an older reset link stops working when a new one is requested; a used link cannot be reused
	_ = svc.ForgotPassword(ctx, "u@example.org")
	old := lastEvent("identity.password_reset_requested")["token"].(string)
	_ = svc.ForgotPassword(ctx, "u@example.org")
	cur := lastEvent("identity.password_reset_requested")["token"].(string)
	if err := svc.ResetPassword(ctx, old, "brand-new-pass-1"); code(err) != "invalid_token" {
		t.Errorf("superseded reset token accepted: %v", err)
	}
	if err := svc.ResetPassword(ctx, verify, "brand-new-pass-1"); code(err) != "invalid_token" {
		t.Errorf("verify token accepted as reset token: %v", err)
	}
	if err := svc.ResetPassword(ctx, cur, "brand-new-pass-1"); err != nil {
		t.Fatal(err)
	}
	if err := svc.ResetPassword(ctx, cur, "another-pass-12"); code(err) != "invalid_token" {
		t.Errorf("reset token reusable: %v", err)
	}
	if _, err := svc.SessionUser(ctx, s1); err == nil {
		t.Errorf("session survived a password reset")
	}
	// logout invalidates the session server-side
	s2, _, err := svc.Login(ctx, "u@example.org", "brand-new-pass-1", "ua", "1.1.1.1")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Logout(ctx, s2); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SessionUser(ctx, s2); err == nil {
		t.Errorf("session valid after logout")
	}
	// unknown emails are indistinguishable for forgot/resend
	if err := svc.ForgotPassword(ctx, "nobody@example.org"); err != nil {
		t.Errorf("forgot reveals unknown email: %v", err)
	}
	if err := svc.ResendVerification(ctx, "nobody@example.org"); err != nil {
		t.Errorf("resend reveals unknown email: %v", err)
	}
}

// OK: credential endpoints are rate limited per client address, X-Forwarded-For is ignored unless
// TRUST_PROXY is set, and unsafe requests need the CSRF header.
func TestSecurityOKLoginRateLimitAndCSRF(t *testing.T) {
	pool := testutil.DB(t)
	q := queue.New()
	if err := q.Build(pool, false, nil); err != nil {
		t.Fatal(err)
	}
	svc := identity.NewService(pool, events.NewBus(q), time.Hour)
	m := identity.NewModule(svc, q, false)
	r := chi.NewRouter()
	r.Use(auth.CSRF(false))
	m.Routes(r)
	httpx.TrustProxy = false

	post := func(xff string, withCSRF bool) int {
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"email":"a@example.org","password":"wrong-password"}`))
		req.RemoteAddr = "10.0.0.1:1234"
		req.Header.Set("Content-Type", "application/json")
		if withCSRF {
			req.AddCookie(&http.Cookie{Name: auth.CSRFCookie, Value: "tok"})
			req.Header.Set(auth.CSRFHeader, "tok")
		}
		if xff != "" {
			req.Header.Set("X-Forwarded-For", xff)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code
	}
	if c := post("", false); c != http.StatusForbidden {
		t.Errorf("login without CSRF header: %d", c)
	}
	limited := false
	for i := 0; i < 15; i++ {
		if post("203.0.113."+string(rune('0'+i%10)), true) == http.StatusTooManyRequests {
			limited = true
		}
	}
	if !limited {
		t.Errorf("15 failed logins with rotating X-Forwarded-For were not rate limited")
	}
}
