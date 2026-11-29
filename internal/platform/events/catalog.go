package events

import "github.com/google/uuid"

// Event catalog: the contract between modules. Add new events here (lead-architect owns this file).

// UserRegistered: identity -> notification (verification email).
type UserRegistered struct {
	UserID uuid.UUID `json:"userId"`
	Email  string    `json:"email"`
	Name   string    `json:"name"`
	Token  string    `json:"token"` // email verification token (plain, delivered only by email)
}

func (UserRegistered) EventType() string { return "identity.user_registered" }

// VerificationRequested: identity -> notification (resend verification).
type VerificationRequested UserRegistered

func (VerificationRequested) EventType() string { return "identity.verification_requested" }

// PasswordResetRequested: identity -> notification.
type PasswordResetRequested struct {
	UserID uuid.UUID `json:"userId"`
	Email  string    `json:"email"`
	Name   string    `json:"name"`
	Token  string    `json:"token"`
}

func (PasswordResetRequested) EventType() string { return "identity.password_reset_requested" }

// PasswordChanged: identity -> notification (security notice).
type PasswordChanged struct {
	UserID uuid.UUID `json:"userId"`
	Email  string    `json:"email"`
	Name   string    `json:"name"`
}

func (PasswordChanged) EventType() string { return "identity.password_changed" }
