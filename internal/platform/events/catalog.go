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

// --- conference module ---

// ConferenceRequested: conference -> notification (email site admins + confirmation to requester).
type ConferenceRequested struct {
	RequestID     uuid.UUID `json:"requestId"`
	Name          string    `json:"name"`
	Acronym       string    `json:"acronym"`
	RequesterName string    `json:"requesterName"`
	RequesterMail string    `json:"requesterEmail"`
	AdminEmails   []string  `json:"adminEmails"` // ADMIN_NOTIFY_EMAILS, or all site admins when unset
}

func (ConferenceRequested) EventType() string { return "conference.requested" }

// ConferenceRequestDecided: conference -> notification (approved or rejected email to requester).
type ConferenceRequestDecided struct {
	RequestID      uuid.UUID `json:"requestId"`
	Approved       bool      `json:"approved"`
	Name           string    `json:"name"`
	Acronym        string    `json:"acronym"`
	ConferenceSlug string    `json:"conferenceSlug"` // when approved
	Note           string    `json:"note"`
	RequesterName  string    `json:"requesterName"`
	RequesterMail  string    `json:"requesterEmail"`
}

func (ConferenceRequestDecided) EventType() string { return "conference.request_decided" }

// CommitteeInvitationSent: conference -> notification (invitation email with the accept link).
type CommitteeInvitationSent struct {
	InvitationID   uuid.UUID `json:"invitationId"`
	ConferenceID   uuid.UUID `json:"conferenceId"`
	ConferenceName string    `json:"conferenceName"`
	Acronym        string    `json:"acronym"`
	Email          string    `json:"email"`
	Name           string    `json:"name"`
	Role           string    `json:"role"`
	InviterName    string    `json:"inviterName"`
	Message        string    `json:"message"`
	Token          string    `json:"token"`
}

func (CommitteeInvitationSent) EventType() string { return "conference.invitation_sent" }

// CommitteeInvitationAnswered: conference -> notification (tell chairs).
type CommitteeInvitationAnswered struct {
	InvitationID uuid.UUID `json:"invitationId"`
	ConferenceID uuid.UUID `json:"conferenceId"`
	Acronym      string    `json:"acronym"`
	Slug         string    `json:"slug"`
	Email        string    `json:"email"`
	Name         string    `json:"name"`
	Accepted     bool      `json:"accepted"`
	ChairEmails  []string  `json:"chairEmails"`
}

func (CommitteeInvitationAnswered) EventType() string { return "conference.invitation_answered" }

// ConferenceCloned: conference -> notification, document (copy templates when requested).
type ConferenceCloned struct {
	SourceID      uuid.UUID `json:"sourceId"`
	NewID         uuid.UUID `json:"newId"`
	CopyTemplates bool      `json:"copyTemplates"`
}

func (ConferenceCloned) EventType() string { return "conference.cloned" }
