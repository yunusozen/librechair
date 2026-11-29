// Package httpx holds JSON helpers, the API error format and common middleware.
package httpx

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
)

// Error is a typed application error rendered as {"error": {...}}.
type Error struct {
	Status  int               `json:"-"`
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func NewError(status int, code, msg string) *Error {
	return &Error{Status: status, Code: code, Message: msg}
}

var (
	ErrUnauthorized = NewError(http.StatusUnauthorized, "unauthorized", "Please sign in.")
	ErrForbidden    = NewError(http.StatusForbidden, "forbidden", "You do not have permission to do this.")
	ErrNotFound     = NewError(http.StatusNotFound, "not_found", "Not found.")
)

// Validation returns a 422 error carrying per-field messages.
func Validation(fields map[string]string) *Error {
	return &Error{Status: http.StatusUnprocessableEntity, Code: "validation_failed", Message: "Please correct the highlighted fields.", Fields: fields}
}

func BadRequest(msg string) *Error { return NewError(http.StatusBadRequest, "bad_request", msg) }

func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

func NoContent(w http.ResponseWriter) { w.WriteHeader(http.StatusNoContent) }

// WriteError renders any error; unknown errors become a logged 500 without leaking details.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	var e *Error
	if !errors.As(err, &e) {
		slog.ErrorContext(r.Context(), "internal error", "err", err, "path", r.URL.Path)
		e = NewError(http.StatusInternalServerError, "internal", "Something went wrong. Please try again.")
	}
	JSON(w, e.Status, map[string]*Error{"error": e})
}

const maxJSONBody = 1 << 20

// Decode reads a JSON body into dst, rejecting unknown fields and oversized bodies.
func Decode(r *http.Request, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, maxJSONBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return BadRequest("Invalid JSON body: " + err.Error())
	}
	return nil
}

// TrustProxy makes ClientIP honour X-Forwarded-For. Enable it only when the server is reachable
// exclusively through a reverse proxy that sets the header (TRUST_PROXY=true); otherwise clients could
// spoof their address and evade rate limits.
var TrustProxy bool

// ClientIP returns the client address. Behind a trusted proxy it uses the right-most X-Forwarded-For
// entry, which is the one appended by that proxy (entries further left are client-controlled).
func ClientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); TrustProxy && xff != "" {
		parts := strings.Split(xff, ",")
		if ip := strings.TrimSpace(parts[len(parts)-1]); ip != "" {
			return ip
		}
	}
	host := r.RemoteAddr
	if i := strings.LastIndex(host, ":"); i > 0 {
		host = host[:i]
	}
	return host
}
