// Package auth holds request-scoped identity, password hashing, tokens and CSRF protection.
// Session storage itself lives in the identity module.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/http"

	"github.com/google/uuid"

	"github.com/librechair/librechair/internal/platform/httpx"
)

// User is the authenticated principal attached to a request.
type User struct {
	ID            uuid.UUID
	Email         string
	FirstName     string
	LastName      string
	IsSiteAdmin   bool
	EmailVerified bool
}

func (u User) FullName() string { return u.FirstName + " " + u.LastName }

type ctxKey struct{}

func WithUser(ctx context.Context, u *User) context.Context {
	return context.WithValue(ctx, ctxKey{}, u)
}

// UserFrom returns the signed-in user or nil.
func UserFrom(ctx context.Context) *User {
	u, _ := ctx.Value(ctxKey{}).(*User)
	return u
}

// Require returns the signed-in user or an unauthorized error.
func Require(ctx context.Context) (*User, error) {
	if u := UserFrom(ctx); u != nil {
		return u, nil
	}
	return nil, httpx.ErrUnauthorized
}

// RequireSiteAdmin returns the user if they are a site administrator.
func RequireSiteAdmin(ctx context.Context) (*User, error) {
	u, err := Require(ctx)
	if err != nil {
		return nil, err
	}
	if !u.IsSiteAdmin {
		return nil, httpx.ErrForbidden
	}
	return u, nil
}

// NewToken returns a random URL-safe token and its SHA-256 hash (store only the hash).
func NewToken() (token string, hash []byte) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, HashToken(token)
}

func HashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

const (
	CSRFCookie = "lc_csrf"
	CSRFHeader = "X-CSRF-Token"
)

// CSRF implements the double-submit-cookie pattern: a JS-readable random cookie must be echoed
// in a header on every unsafe request. Combined with SameSite cookies this blocks cross-site forms.
func CSRF(secure bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := r.Cookie(CSRFCookie)
			if err != nil || c.Value == "" {
				tok, _ := NewToken()
				http.SetCookie(w, &http.Cookie{Name: CSRFCookie, Value: tok, Path: "/", Secure: secure, SameSite: http.SameSiteLaxMode})
				c = &http.Cookie{Value: tok}
				if !isSafe(r.Method) {
					httpx.WriteError(w, r, httpx.NewError(http.StatusForbidden, "csrf_failed", "Security token missing. Please reload the page."))
					return
				}
			}
			if !isSafe(r.Method) {
				h := r.Header.Get(CSRFHeader)
				if h == "" || subtle.ConstantTimeCompare([]byte(h), []byte(c.Value)) != 1 {
					httpx.WriteError(w, r, httpx.NewError(http.StatusForbidden, "csrf_failed", "Security token mismatch. Please reload the page."))
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func isSafe(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}
