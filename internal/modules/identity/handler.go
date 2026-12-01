package identity

import (
	"net/http"

	"github.com/librechair/librechair/internal/modules/identity/db"
	"github.com/librechair/librechair/internal/platform/auth"
	"github.com/librechair/librechair/internal/platform/httpx"
)

const sessionCookie = "lc_session"

type handler struct {
	svc           *Service
	secureCookies bool
}

var _ ServerInterface = (*handler)(nil)

func toMe(u db.User) Me {
	return Me{Id: u.ID, Email: u.Email, FirstName: u.FirstName, LastName: u.LastName, Title: u.Title,
		Affiliation: u.Affiliation, Country: u.Country, Orcid: u.Orcid, IsSiteAdmin: u.IsSiteAdmin,
		EmailVerified: u.EmailVerifiedAt != nil, CreatedAt: u.CreatedAt}
}

func (h *handler) setSessionCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: h.secureCookies, SameSite: http.SameSiteLaxMode})
}

func (h *handler) Signup(w http.ResponseWriter, r *http.Request) {
	var in SignupRequest
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err := h.svc.Signup(r.Context(), SignupInput{Email: in.Email, Password: in.Password, FirstName: in.FirstName, LastName: in.LastName,
		Title: deref(in.Title), Affiliation: in.Affiliation, Country: deref(in.Country)})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func (h *handler) Login(w http.ResponseWriter, r *http.Request) {
	var in LoginRequest
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	token, u, err := h.svc.Login(r.Context(), in.Email, in.Password, r.UserAgent(), httpx.ClientIP(r))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.setSessionCookie(w, token, int(h.svc.sessionTTL.Seconds()))
	httpx.JSON(w, http.StatusOK, toMe(u))
}

func (h *handler) Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		_ = h.svc.Logout(r.Context(), c.Value)
	}
	h.setSessionCookie(w, "", -1)
	httpx.NoContent(w)
}

func (h *handler) GetMe(w http.ResponseWriter, r *http.Request) {
	cu, err := auth.Require(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	u, err := h.svc.GetUser(r.Context(), cu.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, toMe(u))
}

func (h *handler) UpdateProfile(w http.ResponseWriter, r *http.Request) {
	cu, err := auth.Require(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in ProfileUpdate
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	u, err := h.svc.UpdateProfile(r.Context(), cu.ID, ProfileInput{FirstName: in.FirstName, LastName: in.LastName, Title: in.Title,
		Affiliation: in.Affiliation, Country: in.Country, Orcid: in.Orcid})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, toMe(u))
}

func (h *handler) VerifyEmail(w http.ResponseWriter, r *http.Request) {
	var in TokenRequest
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := h.svc.VerifyEmail(r.Context(), in.Token); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (h *handler) ResendVerification(w http.ResponseWriter, r *http.Request) {
	var in EmailRequest
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := h.svc.ResendVerification(r.Context(), in.Email); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (h *handler) ForgotPassword(w http.ResponseWriter, r *http.Request) {
	var in EmailRequest
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := h.svc.ForgotPassword(r.Context(), in.Email); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (h *handler) ResetPassword(w http.ResponseWriter, r *http.Request) {
	var in ResetPasswordRequest
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := h.svc.ResetPassword(r.Context(), in.Token, in.Password); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (h *handler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	cu, err := auth.Require(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in ChangePasswordRequest
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	c, _ := r.Cookie(sessionCookie)
	if err := h.svc.ChangePassword(r.Context(), cu.ID, c.Value, in.CurrentPassword, in.NewPassword); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (h *handler) ListAdminUsers(w http.ResponseWriter, r *http.Request, params ListAdminUsersParams) {
	search, page := "", 1
	if params.Q != nil {
		search = *params.Q
	}
	if params.Page != nil {
		page = *params.Page
	}
	rows, more, err := h.svc.ListDirectory(r.Context(), search, page)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	users := make([]AdminUser, 0, len(rows))
	for _, u := range rows {
		users = append(users, AdminUser{Id: u.ID, Email: u.Email, FirstName: u.FirstName, LastName: u.LastName, Title: u.Title,
			Affiliation: u.Affiliation, Country: u.Country, IsSiteAdmin: u.IsSiteAdmin, IsActive: u.IsActive,
			EmailVerified: u.EmailVerifiedAt != nil, CreatedAt: u.CreatedAt, LastLoginAt: u.LastLoginAt})
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, AdminUserPage{Users: users, HasMore: more})
}
