package conference

import (
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/librechair/librechair/internal/platform/httpx"
)

type handler struct {
	svc *Service
}

var _ ServerInterface = (*handler)(nil)

// reply writes v with status, or the error.
func reply(w http.ResponseWriter, r *http.Request, status int, v any, err error) {
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, status, v)
}

func noContent(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.NoContent(w)
}

// ---------- public ----------

func (h *handler) ListPublicConferences(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.ListPublic(r.Context())
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) GetConference(w http.ResponseWriter, r *http.Request, slug Slug) {
	out, err := h.svc.GetPublic(r.Context(), slug)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) ListMyConferences(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.ListMine(r.Context())
	reply(w, r, http.StatusOK, out, err)
}

// ---------- requests ----------

func (h *handler) CreateConferenceRequest(w http.ResponseWriter, r *http.Request) {
	var in ConfRequestInput
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.svc.CreateRequest(r.Context(), in)
	reply(w, r, http.StatusCreated, out, err)
}

func (h *handler) ListMyConferenceRequests(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.ListMyRequests(r.Context())
	reply(w, r, http.StatusOK, out, err)
}

// ---------- admin ----------

func (h *handler) AdminListConferenceRequests(w http.ResponseWriter, r *http.Request, params AdminListConferenceRequestsParams) {
	status := ""
	if params.Status != nil {
		if !params.Status.Valid() {
			httpx.WriteError(w, r, httpx.BadRequest("Unknown status filter."))
			return
		}
		status = string(*params.Status)
	}
	out, err := h.svc.AdminListRequests(r.Context(), status)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) AdminGetConferenceRequest(w http.ResponseWriter, r *http.Request, requestId RequestId) {
	out, err := h.svc.AdminGetRequest(r.Context(), requestId)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) AdminApproveConferenceRequest(w http.ResponseWriter, r *http.Request, requestId RequestId) {
	var in ConfApproveInput
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.svc.Approve(r.Context(), requestId, in)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) AdminRejectConferenceRequest(w http.ResponseWriter, r *http.Request, requestId RequestId) {
	var in AdminRejectConferenceRequestJSONBody
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	noContent(w, r, h.svc.Reject(r.Context(), requestId, in.Note))
}

func (h *handler) AdminListSeries(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.AdminListSeries(r.Context())
	reply(w, r, http.StatusOK, out, err)
}

// ---------- chair ----------

func (h *handler) GetConferenceSettings(w http.ResponseWriter, r *http.Request, slug Slug) {
	out, err := h.svc.GetSettings(r.Context(), slug)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) UpdateConferenceSettings(w http.ResponseWriter, r *http.Request, slug Slug) {
	var in ConfSettingsInput
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.svc.UpdateSettings(r.Context(), slug, in)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) CreateTrack(w http.ResponseWriter, r *http.Request, slug Slug) {
	var in ConfTrackInput
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.svc.CreateTrack(r.Context(), slug, in)
	reply(w, r, http.StatusCreated, out, err)
}

func (h *handler) UpdateTrack(w http.ResponseWriter, r *http.Request, slug Slug, trackId openapi_types.UUID) {
	var in ConfTrackInput
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.svc.UpdateTrack(r.Context(), slug, trackId, in)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) DeleteTrack(w http.ResponseWriter, r *http.Request, slug Slug, trackId openapi_types.UUID) {
	noContent(w, r, h.svc.DeleteTrack(r.Context(), slug, trackId))
}

func (h *handler) CreateTopic(w http.ResponseWriter, r *http.Request, slug Slug) {
	var in CreateTopicJSONBody
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.svc.CreateTopic(r.Context(), slug, in.Name)
	reply(w, r, http.StatusCreated, out, err)
}

func (h *handler) DeleteTopic(w http.ResponseWriter, r *http.Request, slug Slug, topicId openapi_types.UUID) {
	noContent(w, r, h.svc.DeleteTopic(r.Context(), slug, topicId))
}

func (h *handler) ListMembers(w http.ResponseWriter, r *http.Request, slug Slug) {
	out, err := h.svc.Committee(r.Context(), slug)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) UpdateMember(w http.ResponseWriter, r *http.Request, slug Slug, userId openapi_types.UUID) {
	var in ConfMemberInput
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.svc.UpdateMember(r.Context(), slug, userId, in)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) RemoveMember(w http.ResponseWriter, r *http.Request, slug Slug, userId openapi_types.UUID) {
	noContent(w, r, h.svc.RemoveMember(r.Context(), slug, userId))
}

type skippedJSON struct {
	Email  string `json:"email"`
	Reason string `json:"reason"`
}

type inviteResultJSON struct {
	Invited []ConfInvitation `json:"invited"`
	Skipped []skippedJSON    `json:"skipped"`
}

func (h *handler) CreateInvitations(w http.ResponseWriter, r *http.Request, slug Slug) {
	var in ConfInviteInput
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	invited, skipped, err := h.svc.Invite(r.Context(), slug, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := inviteResultJSON{Invited: invited, Skipped: make([]skippedJSON, 0, len(skipped))}
	for _, s := range skipped {
		out.Skipped = append(out.Skipped, skippedJSON{Email: s.Email, Reason: s.Reason})
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *handler) ResendInvitation(w http.ResponseWriter, r *http.Request, slug Slug, invitationId InvitationId) {
	noContent(w, r, h.svc.ResendInvitation(r.Context(), slug, invitationId))
}

func (h *handler) RevokeInvitation(w http.ResponseWriter, r *http.Request, slug Slug, invitationId InvitationId) {
	noContent(w, r, h.svc.RevokeInvitation(r.Context(), slug, invitationId))
}

func (h *handler) CloneConference(w http.ResponseWriter, r *http.Request, slug Slug) {
	var in ConfCloneInput
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.svc.Clone(r.Context(), slug, in)
	reply(w, r, http.StatusCreated, out, err)
}

// ---------- invitee ----------

func (h *handler) GetInvitation(w http.ResponseWriter, r *http.Request, token Token) {
	out, err := h.svc.GetInvitation(r.Context(), token)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) AcceptInvitation(w http.ResponseWriter, r *http.Request, token Token) {
	out, err := h.svc.AcceptInvitation(r.Context(), token)
	reply(w, r, http.StatusOK, out, err)
}

func (h *handler) DeclineInvitation(w http.ResponseWriter, r *http.Request, token Token) {
	noContent(w, r, h.svc.DeclineInvitation(r.Context(), token))
}
