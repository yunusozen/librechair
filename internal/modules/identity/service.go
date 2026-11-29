// Package identity: accounts, sessions, email verification and password management.
package identity

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/librechair/librechair/internal/modules/identity/db"
	"github.com/librechair/librechair/internal/platform/auth"
	pdb "github.com/librechair/librechair/internal/platform/db"
	"github.com/librechair/librechair/internal/platform/events"
	"github.com/librechair/librechair/internal/platform/httpx"
)

const (
	verifyTokenTTL = 72 * time.Hour
	resetTokenTTL  = 2 * time.Hour
	purposeVerify  = "verify_email"
	purposeReset   = "reset_password"
)

var (
	errInvalidCredentials = httpx.NewError(http.StatusUnauthorized, "invalid_credentials", "Email or password is incorrect.")
	errNotVerified        = httpx.NewError(http.StatusForbidden, "email_not_verified", "Please verify your email address first. Check your inbox for the verification link.")
	errInvalidToken       = httpx.NewError(http.StatusBadRequest, "invalid_token", "This link is invalid or has expired. Please request a new one.")
	errEmailTaken         = httpx.NewError(http.StatusConflict, "email_taken", "An account with this email already exists. Try signing in or resetting your password.")
)

// dummyHash keeps login timing similar for unknown emails.
var dummyHash, _ = auth.HashPassword("dummy-password-for-timing")

type Service struct {
	pool       *pgxpool.Pool
	q          *db.Queries
	bus        *events.Bus
	sessionTTL time.Duration
}

func NewService(pool *pgxpool.Pool, bus *events.Bus, sessionTTL time.Duration) *Service {
	return &Service{pool: pool, q: db.New(pool), bus: bus, sessionTTL: sessionTTL}
}

type SignupInput struct {
	Email, Password, FirstName, LastName, Title, Affiliation, Country string
}

func normalizeEmail(e string) string { return strings.ToLower(strings.TrimSpace(e)) }

func (s *Service) Signup(ctx context.Context, in SignupInput) error {
	in.Email = normalizeEmail(in.Email)
	fields := map[string]string{}
	if _, err := mail.ParseAddress(in.Email); err != nil || !strings.Contains(in.Email, "@") {
		fields["email"] = "Enter a valid email address."
	}
	if err := auth.ValidatePassword(in.Password); err != nil {
		fields["password"] = "Use at least 10 characters."
	}
	for k, v := range map[string]string{"firstName": in.FirstName, "lastName": in.LastName, "affiliation": in.Affiliation} {
		if strings.TrimSpace(v) == "" {
			fields[k] = "This field is required."
		}
	}
	if len(fields) > 0 {
		return httpx.Validation(fields)
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		return err
	}
	return pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		u, err := q.CreateUser(ctx, db.CreateUserParams{
			Email: in.Email, PasswordHash: hash,
			FirstName: strings.TrimSpace(in.FirstName), LastName: strings.TrimSpace(in.LastName),
			Title: strings.TrimSpace(in.Title), Affiliation: strings.TrimSpace(in.Affiliation), Country: strings.TrimSpace(in.Country),
		})
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return errEmailTaken
		}
		if err != nil {
			return err
		}
		token, err := s.newToken(ctx, q, u.ID, purposeVerify, verifyTokenTTL)
		if err != nil {
			return err
		}
		return s.bus.Publish(ctx, tx, events.UserRegistered{UserID: u.ID, Email: u.Email, Name: u.FirstName + " " + u.LastName, Token: token})
	})
}

func (s *Service) newToken(ctx context.Context, q *db.Queries, userID uuid.UUID, purpose string, ttl time.Duration) (string, error) {
	if err := q.InvalidateUserTokens(ctx, db.InvalidateUserTokensParams{UserID: userID, Purpose: purpose}); err != nil {
		return "", err
	}
	token, hash := auth.NewToken()
	err := q.CreateUserToken(ctx, db.CreateUserTokenParams{TokenHash: hash, UserID: userID, Purpose: purpose, ExpiresAt: time.Now().Add(ttl)})
	return token, err
}

// Login verifies credentials and creates a session. Returns the opaque session token.
func (s *Service) Login(ctx context.Context, email, password, userAgent, ip string) (string, db.User, error) {
	u, err := s.q.GetUserByEmail(ctx, normalizeEmail(email))
	if errors.Is(err, pgx.ErrNoRows) {
		auth.CheckPassword(password, dummyHash)
		return "", db.User{}, errInvalidCredentials
	}
	if err != nil {
		return "", db.User{}, err
	}
	if !auth.CheckPassword(password, u.PasswordHash) || !u.IsActive {
		return "", db.User{}, errInvalidCredentials
	}
	if u.EmailVerifiedAt == nil {
		return "", db.User{}, errNotVerified
	}
	token, hash := auth.NewToken()
	if len(userAgent) > 300 {
		userAgent = userAgent[:300]
	}
	if err := s.q.CreateSession(ctx, db.CreateSessionParams{ID: hash, UserID: u.ID, UserAgent: userAgent, Ip: ip, ExpiresAt: time.Now().Add(s.sessionTTL)}); err != nil {
		return "", db.User{}, err
	}
	_ = s.q.TouchLogin(ctx, u.ID)
	return token, u, nil
}

func (s *Service) Logout(ctx context.Context, token string) error {
	return s.q.DeleteSession(ctx, auth.HashToken(token))
}

// SessionUser resolves a session token to a user, extending the session (sliding expiry).
func (s *Service) SessionUser(ctx context.Context, token string) (*auth.User, error) {
	hash := auth.HashToken(token)
	row, err := s.q.GetSessionUser(ctx, hash)
	if err != nil {
		return nil, err
	}
	if time.Since(row.SessionLastSeen) > time.Hour {
		_ = s.q.TouchSession(ctx, db.TouchSessionParams{ID: hash, ExpiresAt: time.Now().Add(s.sessionTTL)})
	}
	return &auth.User{ID: row.ID, Email: row.Email, FirstName: row.FirstName, LastName: row.LastName,
		IsSiteAdmin: row.IsSiteAdmin, EmailVerified: row.EmailVerifiedAt != nil}, nil
}

func (s *Service) GetUser(ctx context.Context, id uuid.UUID) (db.User, error) {
	u, err := s.q.GetUserByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return u, httpx.ErrNotFound
	}
	return u, err
}

func (s *Service) VerifyEmail(ctx context.Context, token string) error {
	userID, err := s.q.ConsumeUserToken(ctx, db.ConsumeUserTokenParams{TokenHash: auth.HashToken(token), Purpose: purposeVerify})
	if errors.Is(err, pgx.ErrNoRows) {
		return errInvalidToken
	}
	if err != nil {
		return err
	}
	return s.q.MarkEmailVerified(ctx, userID)
}

// ResendVerification never reveals whether the account exists.
func (s *Service) ResendVerification(ctx context.Context, email string) error {
	u, err := s.q.GetUserByEmail(ctx, normalizeEmail(email))
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && u.EmailVerifiedAt != nil) {
		return nil
	}
	if err != nil {
		return err
	}
	return pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		token, err := s.newToken(ctx, s.q.WithTx(tx), u.ID, purposeVerify, verifyTokenTTL)
		if err != nil {
			return err
		}
		return s.bus.Publish(ctx, tx, events.VerificationRequested{UserID: u.ID, Email: u.Email, Name: u.FirstName + " " + u.LastName, Token: token})
	})
}

// ForgotPassword never reveals whether the account exists.
func (s *Service) ForgotPassword(ctx context.Context, email string) error {
	u, err := s.q.GetUserByEmail(ctx, normalizeEmail(email))
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !u.IsActive) {
		return nil
	}
	if err != nil {
		return err
	}
	return pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		token, err := s.newToken(ctx, s.q.WithTx(tx), u.ID, purposeReset, resetTokenTTL)
		if err != nil {
			return err
		}
		return s.bus.Publish(ctx, tx, events.PasswordResetRequested{UserID: u.ID, Email: u.Email, Name: u.FirstName + " " + u.LastName, Token: token})
	})
}

// ResetPassword sets a new password from an emailed token and signs out every session.
// Following the emailed link also proves ownership of the address, so it is marked verified.
func (s *Service) ResetPassword(ctx context.Context, token, password string) error {
	if err := auth.ValidatePassword(password); err != nil {
		return httpx.Validation(map[string]string{"password": "Use at least 10 characters."})
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	return pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		userID, err := q.ConsumeUserToken(ctx, db.ConsumeUserTokenParams{TokenHash: auth.HashToken(token), Purpose: purposeReset})
		if errors.Is(err, pgx.ErrNoRows) {
			return errInvalidToken
		}
		if err != nil {
			return err
		}
		if err := q.SetPassword(ctx, db.SetPasswordParams{ID: userID, PasswordHash: hash}); err != nil {
			return err
		}
		if err := q.MarkEmailVerified(ctx, userID); err != nil {
			return err
		}
		if err := q.DeleteUserSessionsExcept(ctx, db.DeleteUserSessionsExceptParams{UserID: userID, ID: []byte{}}); err != nil {
			return err
		}
		u, err := q.GetUserByID(ctx, userID)
		if err != nil {
			return err
		}
		return s.bus.Publish(ctx, tx, events.PasswordChanged{UserID: u.ID, Email: u.Email, Name: u.FirstName + " " + u.LastName})
	})
}

// ChangePassword requires the current password and signs out all other sessions.
func (s *Service) ChangePassword(ctx context.Context, userID uuid.UUID, sessionToken, current, next string) error {
	u, err := s.q.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}
	if !auth.CheckPassword(current, u.PasswordHash) {
		return httpx.Validation(map[string]string{"currentPassword": "Current password is incorrect."})
	}
	if err := auth.ValidatePassword(next); err != nil {
		return httpx.Validation(map[string]string{"newPassword": "Use at least 10 characters."})
	}
	hash, err := auth.HashPassword(next)
	if err != nil {
		return err
	}
	return pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.SetPassword(ctx, db.SetPasswordParams{ID: userID, PasswordHash: hash}); err != nil {
			return err
		}
		if err := q.DeleteUserSessionsExcept(ctx, db.DeleteUserSessionsExceptParams{UserID: userID, ID: auth.HashToken(sessionToken)}); err != nil {
			return err
		}
		return s.bus.Publish(ctx, tx, events.PasswordChanged{UserID: u.ID, Email: u.Email, Name: u.FirstName + " " + u.LastName})
	})
}

type ProfileInput struct {
	FirstName, LastName, Title, Affiliation, Country, Orcid string
}

func (s *Service) UpdateProfile(ctx context.Context, userID uuid.UUID, in ProfileInput) (db.User, error) {
	fields := map[string]string{}
	if strings.TrimSpace(in.FirstName) == "" {
		fields["firstName"] = "This field is required."
	}
	if strings.TrimSpace(in.LastName) == "" {
		fields["lastName"] = "This field is required."
	}
	if in.Orcid != "" && !orcidOK(in.Orcid) {
		fields["orcid"] = "Use the format 0000-0000-0000-0000."
	}
	if len(fields) > 0 {
		return db.User{}, httpx.Validation(fields)
	}
	return s.q.UpdateProfile(ctx, db.UpdateProfileParams{ID: userID,
		FirstName: strings.TrimSpace(in.FirstName), LastName: strings.TrimSpace(in.LastName), Title: strings.TrimSpace(in.Title),
		Affiliation: strings.TrimSpace(in.Affiliation), Country: strings.TrimSpace(in.Country), Orcid: strings.TrimSpace(in.Orcid)})
}

func orcidOK(s string) bool {
	if len(s) != 19 {
		return false
	}
	for i, c := range s {
		if i == 4 || i == 9 || i == 14 {
			if c != '-' {
				return false
			}
		} else if !(c >= '0' && c <= '9') && !(i == 18 && c == 'X') {
			return false
		}
	}
	return true
}

// CreateAdmin creates (or promotes) a verified site administrator. Used by the CLI.
func (s *Service) CreateAdmin(ctx context.Context, email, password, first, last string) error {
	email = normalizeEmail(email)
	u, err := s.q.GetUserByEmail(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		if err := auth.ValidatePassword(password); err != nil {
			return err
		}
		hash, err := auth.HashPassword(password)
		if err != nil {
			return err
		}
		u, err = s.q.CreateUser(ctx, db.CreateUserParams{Email: email, PasswordHash: hash, FirstName: first, LastName: last})
		if err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	return s.q.SetSiteAdmin(ctx, db.SetSiteAdminParams{ID: u.ID, IsSiteAdmin: true})
}

// --- read API for other modules ---

// PublicUser is the profile subset other modules may see (no credentials or flags).
type PublicUser struct {
	ID          uuid.UUID
	Email       string
	FirstName   string
	LastName    string
	Title       string
	Affiliation string
}

func (u PublicUser) FullName() string { return strings.TrimSpace(u.FirstName + " " + u.LastName) }

func toPublic(u db.User) PublicUser {
	return PublicUser{ID: u.ID, Email: u.Email, FirstName: u.FirstName, LastName: u.LastName, Title: u.Title, Affiliation: u.Affiliation}
}

// UsersByIDs returns the users found among ids, keyed by id (unknown ids are absent).
func (s *Service) UsersByIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]PublicUser, error) {
	out := make(map[uuid.UUID]PublicUser, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.q.GetUsersByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, u := range rows {
		out[u.ID] = toPublic(u)
	}
	return out, nil
}

// UserByEmail finds an active account by (case-insensitive) email; httpx.ErrNotFound if none.
func (s *Service) UserByEmail(ctx context.Context, email string) (PublicUser, error) {
	u, err := s.q.GetUserByEmail(ctx, normalizeEmail(email))
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !u.IsActive) {
		return PublicUser{}, httpx.ErrNotFound
	}
	if err != nil {
		return PublicUser{}, err
	}
	return toPublic(u), nil
}

// SiteAdminEmails lists the addresses of all active site administrators.
func (s *Service) SiteAdminEmails(ctx context.Context) ([]string, error) {
	return s.q.ListSiteAdminEmails(ctx)
}
