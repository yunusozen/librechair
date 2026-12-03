// Package conference: conference requests and approval, series, settings, tracks, topics,
// program committee, invitations and cloning. Its Service implements authz.Resolver.
package conference

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/librechair/librechair/internal/modules/conference/db"
	"github.com/librechair/librechair/internal/modules/identity"
	"github.com/librechair/librechair/internal/platform/auth"
	"github.com/librechair/librechair/internal/platform/authz"
	"github.com/librechair/librechair/internal/platform/config"
	pdb "github.com/librechair/librechair/internal/platform/db"
	"github.com/librechair/librechair/internal/platform/events"
	"github.com/librechair/librechair/internal/platform/httpx"
)

const (
	roleChair = "chair"
	rolePC    = "pc"

	statusDraft    = "draft"
	statusOpen     = "open"
	statusArchived = "archived"

	reqPending  = "pending"
	reqApproved = "approved"
	reqRejected = "rejected"

	invPending  = "pending"
	invAccepted = "accepted"
	invDeclined = "declined"
	invRevoked  = "revoked"

	maxInvitees = 200
)

var (
	errRequestDecided = httpx.NewError(http.StatusConflict, "request_already_decided", "This request has already been approved or rejected.")
	errSlugTaken      = httpx.NewError(http.StatusConflict, "slug_taken", "This URL name is already used by another conference.")
	errLastChair      = httpx.NewError(http.StatusConflict, "last_chair", "A conference needs at least one chair. Add another chair first.")
	errTopicExists    = httpx.NewError(http.StatusConflict, "topic_exists", "A topic with this name already exists.")
	errInvNotPending  = httpx.NewError(http.StatusConflict, "invitation_not_pending", "This invitation has already been answered or withdrawn.")
)

var slugRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// People is what this module needs from the identity module.
type People interface {
	UsersByIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.PublicUser, error)
	UserByEmail(ctx context.Context, email string) (identity.PublicUser, error)
	SiteAdminEmails(ctx context.Context) ([]string, error)
}

type Service struct {
	pool   *pgxpool.Pool
	q      *db.Queries
	bus    *events.Bus
	people People
	cfg    config.Config
	now    func() time.Time
}

var _ authz.Resolver = (*Service)(nil)

func NewService(pool *pgxpool.Pool, bus *events.Bus, people People, cfg config.Config) *Service {
	return &Service{pool: pool, q: db.New(pool), bus: bus, people: people, cfg: cfg, now: time.Now}
}

// ---------- resolver ----------

type confRow struct {
	c          db.Conference
	seriesName pgtype.Text
}

// resolve loads a conference by slug with the caller's roles, hiding drafts from outsiders.
func (s *Service) resolve(ctx context.Context, slug string) (confRow, authz.Roles, []string, error) {
	row, err := s.q.GetConferenceBySlug(ctx, slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return confRow{}, authz.Roles{}, nil, httpx.ErrNotFound
	}
	if err != nil {
		return confRow{}, authz.Roles{}, nil, err
	}
	cr := confRow{c: row.Conference, seriesName: row.SeriesName}
	roles := authz.Roles{ConferenceID: cr.c.ID}
	var member []string
	u := auth.UserFrom(ctx)
	if u != nil {
		member, err = s.q.GetUserRoles(ctx, db.GetUserRolesParams{ConferenceID: cr.c.ID, UserID: u.ID})
		if err != nil {
			return confRow{}, authz.Roles{}, nil, err
		}
		for _, r := range member {
			switch r {
			case roleChair:
				roles.IsChair, roles.IsPC = true, true
			case rolePC:
				roles.IsPC = true
			}
		}
		if u.IsSiteAdmin {
			roles.IsChair, roles.IsPC = true, true
		}
	}
	if cr.c.Status == statusDraft && !roles.IsPC {
		return confRow{}, authz.Roles{}, nil, httpx.ErrNotFound
	}
	return cr, roles, member, nil
}

// Resolve implements authz.Resolver.
func (s *Service) Resolve(ctx context.Context, slug string) (authz.Roles, error) {
	_, roles, _, err := s.resolve(ctx, slug)
	return roles, err
}

// requireChair is authz.RequireChair that also returns the conference row.
func (s *Service) requireChair(ctx context.Context, slug string) (*auth.User, confRow, error) {
	u, err := auth.Require(ctx)
	if err != nil {
		return nil, confRow{}, err
	}
	cr, roles, _, err := s.resolve(ctx, slug)
	if err != nil {
		return nil, confRow{}, err
	}
	if !roles.IsChair {
		return nil, confRow{}, httpx.ErrForbidden
	}
	return u, cr, nil
}

// ---------- conversions ----------

func pgDate(t *time.Time) pgtype.Date {
	if t == nil || t.IsZero() {
		return pgtype.Date{}
	}
	return pgtype.Date{Time: time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), Valid: true}
}

func apiDate(d pgtype.Date) *openapi_types.Date {
	if !d.Valid {
		return nil
	}
	return &openapi_types.Date{Time: d.Time}
}

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}

func (s *Service) isSubmissionOpen(c db.Conference) bool {
	return c.Status == statusOpen && (c.SubmissionDeadline == nil || !s.now().After(*c.SubmissionDeadline))
}

func (s *Service) summary(c db.Conference, seriesName pgtype.Text) ConfSummary {
	return ConfSummary{
		Id: c.ID, Slug: c.Slug, Name: c.Name, Acronym: c.Acronym, Status: ConfStatus(c.Status),
		Location: c.Location, Timezone: c.Timezone, StartDate: apiDate(c.StartDate), EndDate: apiDate(c.EndDate),
		SubmissionDeadline: c.SubmissionDeadline, SeriesName: textPtr(seriesName), IsSubmissionOpen: s.isSubmissionOpen(c),
	}
}

func toRoles(rs []string) []ConfRole {
	out := make([]ConfRole, 0, len(rs))
	for _, r := range rs {
		out = append(out, ConfRole(r))
	}
	return out
}

func toPerson(u identity.PublicUser) ConfPerson {
	return ConfPerson{Id: u.ID, Email: u.Email, FirstName: u.FirstName, LastName: u.LastName, Title: u.Title, Affiliation: u.Affiliation}
}

func toTrack(t db.Track) ConfTrack {
	return ConfTrack{Id: t.ID, Name: t.Name, Description: t.Description, Position: int(t.Position)}
}

func toTopic(t db.Topic) ConfTopic { return ConfTopic{Id: t.ID, Name: t.Name} }

func toInvitation(i db.Invitation) ConfInvitation {
	return ConfInvitation{Id: i.ID, Email: i.Email, Name: i.Name, Role: ConfRole(i.Role), Status: ConfInvitationStatus(i.Status),
		CreatedAt: i.CreatedAt, RespondedAt: i.RespondedAt}
}

func nullUUID(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: true} }

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func validEmail(e string) bool {
	a, err := mail.ParseAddress(e)
	return err == nil && a.Address == e && strings.Contains(e, "@")
}

func normalizeEmail(e string) string { return strings.ToLower(strings.TrimSpace(e)) }

func validateSlug(slug string) string {
	switch {
	case len(slug) < 3 || len(slug) > 60:
		return "Use 3 to 60 characters."
	case !slugRe.MatchString(slug):
		return "Use lowercase letters, digits and single dashes, e.g. icai-2027."
	}
	return ""
}

// slugify derives a URL name from free text (ASCII letters and digits only).
func slugify(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		default:
			if b.Len() > 0 && !dash {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 50 {
		out = strings.Trim(out[:50], "-")
	}
	switch {
	case out == "":
		out = "series"
	case len(out) < 3:
		out = "series-" + out
	}
	return out
}

func (s *Service) uniqueSeriesSlug(ctx context.Context, q *db.Queries, name string) (string, error) {
	base := slugify(name)
	slug := base
	for i := 2; ; i++ {
		exists, err := q.SeriesSlugExists(ctx, slug)
		if err != nil {
			return "", err
		}
		if !exists {
			return slug, nil
		}
		slug = base + "-" + strconv.Itoa(i)
	}
}

// ---------- public ----------

func (s *Service) ListPublic(ctx context.Context) ([]ConfSummary, error) {
	rows, err := s.q.ListPublicConferences(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ConfSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, s.summary(r.Conference, r.SeriesName))
	}
	return out, nil
}

func (s *Service) GetPublic(ctx context.Context, slug string) (ConfPublic, error) {
	cr, roles, member, err := s.resolve(ctx, slug)
	if err != nil {
		return ConfPublic{}, err
	}
	tracks, topics, err := s.tracksAndTopics(ctx, cr.c.ID)
	if err != nil {
		return ConfPublic{}, err
	}
	myRoles := toRoles(member)
	if roles.IsChair && !contains(member, roleChair) { // site admin acts as chair
		myRoles = append([]ConfRole{Chair}, myRoles...)
	}
	return ConfPublic{
		Summary: s.summary(cr.c, cr.seriesName), Description: cr.c.Description, Website: cr.c.Website,
		ContactEmail: cr.c.ContactEmail, OrganizerInstitution: cr.c.OrganizerInstitution,
		NotificationDate: apiDate(cr.c.NotificationDate), CameraReadyDeadline: cr.c.CameraReadyDeadline,
		BlindReview: ConfPublicBlindReview(cr.c.BlindReview), Tracks: tracks, Topics: topics, MyRoles: myRoles,
	}, nil
}

func (s *Service) tracksAndTopics(ctx context.Context, confID uuid.UUID) ([]ConfTrack, []ConfTopic, error) {
	tr, err := s.q.ListTracks(ctx, confID)
	if err != nil {
		return nil, nil, err
	}
	tp, err := s.q.ListTopics(ctx, confID)
	if err != nil {
		return nil, nil, err
	}
	tracks := make([]ConfTrack, 0, len(tr))
	for _, t := range tr {
		tracks = append(tracks, toTrack(t))
	}
	topics := make([]ConfTopic, 0, len(tp))
	for _, t := range tp {
		topics = append(topics, toTopic(t))
	}
	return tracks, topics, nil
}

func (s *Service) ListMine(ctx context.Context) ([]ConfMembership, error) {
	u, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListUserConferences(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	out := make([]ConfMembership, 0, len(rows))
	for _, r := range rows {
		out = append(out, ConfMembership{Conference: s.summary(r.Conference, r.SeriesName), Roles: toRoles(r.Roles)})
	}
	return out, nil
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// ---------- conference requests ----------

func (s *Service) CreateRequest(ctx context.Context, in ConfRequestInput) (ConfRequest, error) {
	u, err := auth.Require(ctx)
	if err != nil {
		return ConfRequest{}, err
	}
	trim := strings.TrimSpace
	in.Name, in.Acronym, in.SeriesName, in.OrganizerInstitution = trim(in.Name), trim(in.Acronym), trim(in.SeriesName), trim(in.OrganizerInstitution)
	in.Website, in.Location, in.Description, in.Committee = trim(in.Website), trim(in.Location), trim(in.Description), trim(in.Committee)
	fields := map[string]string{}
	for k, v := range map[string]string{"name": in.Name, "acronym": in.Acronym, "organizerInstitution": in.OrganizerInstitution, "description": in.Description} {
		if v == "" {
			fields[k] = "This field is required."
		}
	}
	if in.StartDate.IsZero() {
		fields["startDate"] = "This field is required."
	}
	if in.EndDate.IsZero() {
		fields["endDate"] = "This field is required."
	} else if !in.StartDate.IsZero() && in.EndDate.Before(in.StartDate.Time) {
		fields["endDate"] = "The end date must be on or after the start date."
	}
	if in.ExpectedSubmissions != nil && *in.ExpectedSubmissions < 0 {
		fields["expectedSubmissions"] = "Enter zero or a positive number."
	}
	if len(fields) > 0 {
		return ConfRequest{}, httpx.Validation(fields)
	}
	admins := s.cfg.AdminNotifyMail
	if len(admins) == 0 {
		if admins, err = s.people.SiteAdminEmails(ctx); err != nil {
			return ConfRequest{}, err
		}
	}
	var expected pgtype.Int4
	if in.ExpectedSubmissions != nil {
		expected = pgtype.Int4{Int32: int32(*in.ExpectedSubmissions), Valid: true}
	}
	var created db.ConferenceRequest
	err = pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		created, err = s.q.WithTx(tx).CreateConferenceRequest(ctx, db.CreateConferenceRequestParams{
			RequestedBy: u.ID, Name: in.Name, Acronym: in.Acronym, SeriesName: in.SeriesName,
			OrganizerInstitution: in.OrganizerInstitution, Website: in.Website, Location: in.Location,
			StartDate: pgDate(&in.StartDate.Time), EndDate: pgDate(&in.EndDate.Time), ExpectedSubmissions: expected,
			Description: in.Description, Committee: in.Committee,
		})
		if err != nil {
			return err
		}
		return s.bus.Publish(ctx, tx, events.ConferenceRequested{RequestID: created.ID, Name: created.Name, Acronym: created.Acronym,
			RequesterName: u.FullName(), RequesterMail: u.Email, AdminEmails: admins})
	})
	if err != nil {
		return ConfRequest{}, err
	}
	return s.toRequest(ctx, created, pgtype.Text{})
}

func (s *Service) toRequest(ctx context.Context, r db.ConferenceRequest, slug pgtype.Text) (ConfRequest, error) {
	out, err := s.toRequests(ctx, []db.ConferenceRequest{r}, []pgtype.Text{slug})
	if err != nil {
		return ConfRequest{}, err
	}
	return out[0], nil
}

func (s *Service) toRequests(ctx context.Context, rs []db.ConferenceRequest, slugs []pgtype.Text) ([]ConfRequest, error) {
	ids := make([]uuid.UUID, 0, len(rs))
	for _, r := range rs {
		ids = append(ids, r.RequestedBy)
	}
	people, err := s.people.UsersByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]ConfRequest, 0, len(rs))
	for i, r := range rs {
		var expected *int
		if r.ExpectedSubmissions.Valid {
			v := int(r.ExpectedSubmissions.Int32)
			expected = &v
		}
		p := people[r.RequestedBy]
		p.ID = r.RequestedBy
		out = append(out, ConfRequest{
			Id: r.ID, Name: r.Name, Acronym: r.Acronym, SeriesName: r.SeriesName, OrganizerInstitution: r.OrganizerInstitution,
			Website: r.Website, Location: r.Location, StartDate: *apiDate(r.StartDate), EndDate: *apiDate(r.EndDate),
			ExpectedSubmissions: expected, Description: r.Description, Committee: r.Committee,
			Status: ConfRequestStatus(r.Status), AdminNote: r.AdminNote, RequestedBy: toPerson(p), CreatedAt: r.CreatedAt,
			ReviewedAt: r.ReviewedAt, ConferenceSlug: textPtr(slugs[i]),
		})
	}
	return out, nil
}

func (s *Service) ListMyRequests(ctx context.Context) ([]ConfRequest, error) {
	u, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListConferenceRequestsByUser(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	rs, slugs := make([]db.ConferenceRequest, len(rows)), make([]pgtype.Text, len(rows))
	for i, r := range rows {
		rs[i], slugs[i] = r.ConferenceRequest, r.ConferenceSlug
	}
	return s.toRequests(ctx, rs, slugs)
}

func (s *Service) AdminListRequests(ctx context.Context, status string) ([]ConfRequest, error) {
	if _, err := auth.RequireSiteAdmin(ctx); err != nil {
		return nil, err
	}
	rows, err := s.q.ListConferenceRequests(ctx, pgtype.Text{String: status, Valid: status != ""})
	if err != nil {
		return nil, err
	}
	rs, slugs := make([]db.ConferenceRequest, len(rows)), make([]pgtype.Text, len(rows))
	for i, r := range rows {
		rs[i], slugs[i] = r.ConferenceRequest, r.ConferenceSlug
	}
	return s.toRequests(ctx, rs, slugs)
}

func (s *Service) AdminGetRequest(ctx context.Context, id uuid.UUID) (ConfRequest, error) {
	if _, err := auth.RequireSiteAdmin(ctx); err != nil {
		return ConfRequest{}, err
	}
	row, err := s.q.GetConferenceRequest(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ConfRequest{}, httpx.ErrNotFound
	}
	if err != nil {
		return ConfRequest{}, err
	}
	return s.toRequest(ctx, row.ConferenceRequest, row.ConferenceSlug)
}

func (s *Service) AdminListSeries(ctx context.Context) ([]ConfSeries, error) {
	if _, err := auth.RequireSiteAdmin(ctx); err != nil {
		return nil, err
	}
	rows, err := s.q.ListSeries(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ConfSeries, 0, len(rows))
	for _, r := range rows {
		out = append(out, ConfSeries{Id: r.ID, Name: r.Name, Slug: r.Slug, EditionCount: int(r.EditionCount)})
	}
	return out, nil
}

// Approve creates the conference as a draft, makes the requester its chair and notifies them.
func (s *Service) Approve(ctx context.Context, id uuid.UUID, in ConfApproveInput) (ConfSummary, error) {
	admin, err := auth.RequireSiteAdmin(ctx)
	if err != nil {
		return ConfSummary{}, err
	}
	in.Slug = strings.TrimSpace(in.Slug)
	in.Note = strings.TrimSpace(in.Note)
	if msg := validateSlug(in.Slug); msg != "" {
		return ConfSummary{}, httpx.Validation(map[string]string{"slug": msg})
	}
	var out ConfSummary
	err = pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		req, err := q.LockConferenceRequest(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.ErrNotFound
		}
		if err != nil {
			return err
		}
		if req.Status != reqPending {
			return errRequestDecided
		}
		if taken, err := q.ConferenceSlugExists(ctx, in.Slug); err != nil {
			return err
		} else if taken {
			return errSlugTaken
		}
		var seriesID uuid.NullUUID
		var seriesName pgtype.Text
		switch {
		case in.SeriesId != nil:
			sr, err := q.GetSeries(ctx, *in.SeriesId)
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.Validation(map[string]string{"seriesId": "This series does not exist."})
			}
			if err != nil {
				return err
			}
			seriesID, seriesName = nullUUID(sr.ID), pgtype.Text{String: sr.Name, Valid: true}
		case in.NewSeriesName != nil && strings.TrimSpace(*in.NewSeriesName) != "":
			name := strings.TrimSpace(*in.NewSeriesName)
			slug, err := s.uniqueSeriesSlug(ctx, q, name)
			if err != nil {
				return err
			}
			sr, err := q.CreateSeries(ctx, db.CreateSeriesParams{Name: name, Slug: slug, CreatedBy: nullUUID(admin.ID)})
			if err != nil {
				return err
			}
			seriesID, seriesName = nullUUID(sr.ID), pgtype.Text{String: sr.Name, Valid: true}
		}
		people, err := s.people.UsersByIDs(ctx, []uuid.UUID{req.RequestedBy})
		if err != nil {
			return err
		}
		requester := people[req.RequestedBy]
		c, err := q.CreateConference(ctx, db.CreateConferenceParams{
			SeriesID: seriesID, Name: req.Name, Acronym: req.Acronym, Slug: in.Slug, Description: req.Description,
			Website: req.Website, Location: req.Location, ContactEmail: requester.Email,
			OrganizerInstitution: req.OrganizerInstitution, StartDate: req.StartDate, EndDate: req.EndDate,
			CreatedBy: nullUUID(admin.ID),
		})
		if isUniqueViolation(err) {
			return errSlugTaken
		}
		if err != nil {
			return err
		}
		if err := q.AddMember(ctx, db.AddMemberParams{ConferenceID: c.ID, UserID: req.RequestedBy, Role: roleChair}); err != nil {
			return err
		}
		if err := q.DecideConferenceRequest(ctx, db.DecideConferenceRequestParams{ID: req.ID, Status: reqApproved, AdminNote: in.Note,
			ReviewedBy: nullUUID(admin.ID), ConferenceID: nullUUID(c.ID)}); err != nil {
			return err
		}
		out = s.summary(c, seriesName)
		return s.bus.Publish(ctx, tx, events.ConferenceRequestDecided{RequestID: req.ID, Approved: true, Name: req.Name,
			Acronym: req.Acronym, ConferenceSlug: c.Slug, Note: in.Note, RequesterName: requester.FullName(), RequesterMail: requester.Email})
	})
	return out, err
}

func (s *Service) Reject(ctx context.Context, id uuid.UUID, note string) error {
	admin, err := auth.RequireSiteAdmin(ctx)
	if err != nil {
		return err
	}
	note = strings.TrimSpace(note)
	if note == "" {
		return httpx.Validation(map[string]string{"note": "Please give a reason; it is sent to the requester."})
	}
	return pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		req, err := q.LockConferenceRequest(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.ErrNotFound
		}
		if err != nil {
			return err
		}
		if req.Status != reqPending {
			return errRequestDecided
		}
		if err := q.DecideConferenceRequest(ctx, db.DecideConferenceRequestParams{ID: req.ID, Status: reqRejected, AdminNote: note,
			ReviewedBy: nullUUID(admin.ID)}); err != nil {
			return err
		}
		people, err := s.people.UsersByIDs(ctx, []uuid.UUID{req.RequestedBy})
		if err != nil {
			return err
		}
		requester := people[req.RequestedBy]
		return s.bus.Publish(ctx, tx, events.ConferenceRequestDecided{RequestID: req.ID, Approved: false, Name: req.Name,
			Acronym: req.Acronym, Note: note, RequesterName: requester.FullName(), RequesterMail: requester.Email})
	})
}

// ---------- settings ----------

func (s *Service) GetSettings(ctx context.Context, slug string) (ConfSettings, error) {
	_, cr, err := s.requireChair(ctx, slug)
	if err != nil {
		return ConfSettings{}, err
	}
	return s.settings(ctx, cr.c.ID)
}

func (s *Service) settings(ctx context.Context, id uuid.UUID) (ConfSettings, error) {
	row, err := s.q.GetConferenceByID(ctx, id)
	if err != nil {
		return ConfSettings{}, err
	}
	c := row.Conference
	tracks, topics, err := s.tracksAndTopics(ctx, c.ID)
	if err != nil {
		return ConfSettings{}, err
	}
	var seriesID *uuid.UUID
	if c.SeriesID.Valid {
		seriesID = &c.SeriesID.UUID
	}
	return ConfSettings{
		Id: c.ID, Slug: c.Slug, SeriesId: seriesID, SeriesName: textPtr(row.SeriesName), AiAvailable: s.cfg.AIAvailable(),
		Tracks: tracks, Topics: topics, CreatedAt: c.CreatedAt,
		Name: c.Name, Acronym: c.Acronym, Description: c.Description, Website: c.Website, Location: c.Location,
		ContactEmail: c.ContactEmail, OrganizerInstitution: c.OrganizerInstitution,
		StartDate: apiDate(c.StartDate), EndDate: apiDate(c.EndDate), SubmissionDeadline: c.SubmissionDeadline,
		ReviewDeadline: c.ReviewDeadline, NotificationDate: apiDate(c.NotificationDate), CameraReadyDeadline: c.CameraReadyDeadline,
		Timezone: c.Timezone, Status: ConfStatus(c.Status), BlindReview: ConfSettingsBlindReview(c.BlindReview),
		ReviewersPerPaper: int(c.ReviewersPerPaper), MaxUploadMb: int(c.MaxUploadMb), AllowSupplementary: c.AllowSupplementary,
		AuthorsSeeReviews: c.AuthorsSeeReviews, PcSeeOtherReviews: c.PcSeeOtherReviews, BiddingOpen: c.BiddingOpen,
		ReminderDaysBefore: int(c.ReminderDaysBefore), CertificateRecipients: ConfSettingsCertificateRecipients(c.CertificateRecipients),
		AiEnabled: c.AiEnabled, AiInstructions: c.AiInstructions,
	}, nil
}

func (s *Service) UpdateSettings(ctx context.Context, slug string, in ConfSettingsInput) (ConfSettings, error) {
	_, cr, err := s.requireChair(ctx, slug)
	if err != nil {
		return ConfSettings{}, err
	}
	trim := strings.TrimSpace
	in.Name, in.Acronym, in.Website, in.Location = trim(in.Name), trim(in.Acronym), trim(in.Website), trim(in.Location)
	in.ContactEmail, in.OrganizerInstitution, in.Timezone = normalizeEmail(in.ContactEmail), trim(in.OrganizerInstitution), trim(in.Timezone)
	fields := map[string]string{}
	if in.Name == "" {
		fields["name"] = "This field is required."
	}
	if in.Acronym == "" {
		fields["acronym"] = "This field is required."
	}
	if in.ContactEmail != "" && !validEmail(in.ContactEmail) {
		fields["contactEmail"] = "Enter a valid email address."
	}
	if in.StartDate != nil && in.EndDate != nil && in.EndDate.Before(in.StartDate.Time) {
		fields["endDate"] = "The end date must be on or after the start date."
	}
	if in.SubmissionDeadline != nil && in.ReviewDeadline != nil && !in.ReviewDeadline.After(*in.SubmissionDeadline) {
		fields["reviewDeadline"] = "The review deadline must be after the submission deadline."
	}
	if _, err := time.LoadLocation(in.Timezone); err != nil || in.Timezone == "" || in.Timezone == "Local" {
		fields["timezone"] = "Choose a valid time zone, e.g. Europe/Istanbul."
	}
	// Status is optional: the settings form omits it so that a stale form cannot revert the phase.
	status := cr.c.Status
	if in.Status != nil {
		if !in.Status.Valid() {
			fields["status"] = "Choose a valid status."
		}
		status = string(*in.Status)
	}
	if !ConfSettingsBlindReview(in.BlindReview).Valid() {
		fields["blindReview"] = "Choose single or double."
	}
	if !ConfSettingsCertificateRecipients(in.CertificateRecipients).Valid() {
		fields["certificateRecipients"] = "Choose presenters or all."
	}
	if in.ReviewersPerPaper < 1 || in.ReviewersPerPaper > 10 {
		fields["reviewersPerPaper"] = "Enter a number from 1 to 10."
	}
	if in.MaxUploadMb < 1 || in.MaxUploadMb > 100 {
		fields["maxUploadMb"] = "Enter a number from 1 to 100."
	}
	if in.ReminderDaysBefore < 0 || in.ReminderDaysBefore > 30 {
		fields["reminderDaysBefore"] = "Enter a number from 0 to 30."
	}
	if in.AiEnabled && !s.cfg.AIAvailable() {
		fields["aiEnabled"] = "AI assistance is not configured on this server."
	}
	if len(fields) > 0 {
		return ConfSettings{}, httpx.Validation(fields)
	}
	var startDate, endDate, notifDate *time.Time
	if in.StartDate != nil {
		startDate = &in.StartDate.Time
	}
	if in.EndDate != nil {
		endDate = &in.EndDate.Time
	}
	if in.NotificationDate != nil {
		notifDate = &in.NotificationDate.Time
	}
	err = s.q.UpdateConferenceSettings(ctx, db.UpdateConferenceSettingsParams{
		ID: cr.c.ID, Name: in.Name, Acronym: in.Acronym, Description: in.Description, Website: in.Website, Location: in.Location,
		ContactEmail: in.ContactEmail, OrganizerInstitution: in.OrganizerInstitution, StartDate: pgDate(startDate), EndDate: pgDate(endDate),
		SubmissionDeadline: in.SubmissionDeadline, ReviewDeadline: in.ReviewDeadline, NotificationDate: pgDate(notifDate),
		CameraReadyDeadline: in.CameraReadyDeadline, Timezone: in.Timezone, Status: status, BlindReview: string(in.BlindReview),
		ReviewersPerPaper: int16(in.ReviewersPerPaper), MaxUploadMb: int16(in.MaxUploadMb), AllowSupplementary: in.AllowSupplementary,
		AuthorsSeeReviews: in.AuthorsSeeReviews, PcSeeOtherReviews: in.PcSeeOtherReviews, BiddingOpen: in.BiddingOpen,
		ReminderDaysBefore: int16(in.ReminderDaysBefore), CertificateRecipients: string(in.CertificateRecipients),
		AiEnabled: in.AiEnabled, AiInstructions: in.AiInstructions,
	})
	if err != nil {
		return ConfSettings{}, err
	}
	return s.settings(ctx, cr.c.ID)
}

// ---------- tracks & topics ----------

func validateTrack(in ConfTrackInput) error {
	if strings.TrimSpace(in.Name) == "" {
		return httpx.Validation(map[string]string{"name": "This field is required."})
	}
	return nil
}

func (s *Service) CreateTrack(ctx context.Context, slug string, in ConfTrackInput) (ConfTrack, error) {
	_, cr, err := s.requireChair(ctx, slug)
	if err != nil {
		return ConfTrack{}, err
	}
	if err := validateTrack(in); err != nil {
		return ConfTrack{}, err
	}
	t, err := s.q.CreateTrack(ctx, db.CreateTrackParams{ConferenceID: cr.c.ID, Name: strings.TrimSpace(in.Name),
		Description: strings.TrimSpace(in.Description), Position: int32(in.Position)})
	if err != nil {
		return ConfTrack{}, err
	}
	return toTrack(t), nil
}

func (s *Service) UpdateTrack(ctx context.Context, slug string, id uuid.UUID, in ConfTrackInput) (ConfTrack, error) {
	_, cr, err := s.requireChair(ctx, slug)
	if err != nil {
		return ConfTrack{}, err
	}
	if err := validateTrack(in); err != nil {
		return ConfTrack{}, err
	}
	t, err := s.q.UpdateTrack(ctx, db.UpdateTrackParams{ID: id, ConferenceID: cr.c.ID, Name: strings.TrimSpace(in.Name),
		Description: strings.TrimSpace(in.Description), Position: int32(in.Position)})
	if errors.Is(err, pgx.ErrNoRows) {
		return ConfTrack{}, httpx.ErrNotFound
	}
	if err != nil {
		return ConfTrack{}, err
	}
	return toTrack(t), nil
}

func (s *Service) DeleteTrack(ctx context.Context, slug string, id uuid.UUID) error {
	_, cr, err := s.requireChair(ctx, slug)
	if err != nil {
		return err
	}
	n, err := s.q.DeleteTrack(ctx, db.DeleteTrackParams{ID: id, ConferenceID: cr.c.ID})
	if err == nil && n == 0 {
		return httpx.ErrNotFound
	}
	return err
}

func (s *Service) CreateTopic(ctx context.Context, slug, name string) (ConfTopic, error) {
	_, cr, err := s.requireChair(ctx, slug)
	if err != nil {
		return ConfTopic{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return ConfTopic{}, httpx.Validation(map[string]string{"name": "This field is required."})
	}
	t, err := s.q.CreateTopic(ctx, db.CreateTopicParams{ConferenceID: cr.c.ID, Name: name})
	if isUniqueViolation(err) {
		return ConfTopic{}, errTopicExists
	}
	if err != nil {
		return ConfTopic{}, err
	}
	return toTopic(t), nil
}

func (s *Service) DeleteTopic(ctx context.Context, slug string, id uuid.UUID) error {
	_, cr, err := s.requireChair(ctx, slug)
	if err != nil {
		return err
	}
	n, err := s.q.DeleteTopic(ctx, db.DeleteTopicParams{ID: id, ConferenceID: cr.c.ID})
	if err == nil && n == 0 {
		return httpx.ErrNotFound
	}
	return err
}

// ---------- committee ----------

func (s *Service) Committee(ctx context.Context, slug string) (ConfCommittee, error) {
	_, cr, err := s.requireChair(ctx, slug)
	if err != nil {
		return ConfCommittee{}, err
	}
	members, err := s.members(ctx, s.q, cr.c.ID, nil)
	if err != nil {
		return ConfCommittee{}, err
	}
	invs, err := s.q.ListInvitations(ctx, cr.c.ID)
	if err != nil {
		return ConfCommittee{}, err
	}
	out := ConfCommittee{Members: members, Invitations: make([]ConfInvitation, 0, len(invs))}
	for _, i := range invs {
		out.Invitations = append(out.Invitations, toInvitation(i))
	}
	return out, nil
}

// members builds committee entries; only is an optional filter on one user.
func (s *Service) members(ctx context.Context, q *db.Queries, confID uuid.UUID, only *uuid.UUID) ([]ConfMember, error) {
	rows, err := q.ListMembers(ctx, confID)
	if err != nil {
		return nil, err
	}
	topicRows, err := q.ListMemberTopics(ctx, confID)
	if err != nil {
		return nil, err
	}
	topics := map[uuid.UUID][]uuid.UUID{}
	for _, t := range topicRows {
		topics[t.UserID] = append(topics[t.UserID], t.TopicID)
	}
	var order []uuid.UUID
	byUser := map[uuid.UUID]*ConfMember{}
	for _, r := range rows {
		if only != nil && r.UserID != *only {
			continue
		}
		m, ok := byUser[r.UserID]
		if !ok {
			m = &ConfMember{Roles: []ConfRole{}, TopicIds: topics[r.UserID], AddedAt: r.AddedAt}
			if m.TopicIds == nil {
				m.TopicIds = []uuid.UUID{}
			}
			byUser[r.UserID] = m
			order = append(order, r.UserID)
		}
		m.Roles = append(m.Roles, ConfRole(r.Role))
		if r.AddedAt.Before(m.AddedAt) {
			m.AddedAt = r.AddedAt
		}
		if r.MaxReviews.Valid && m.MaxReviews == nil {
			v := int(r.MaxReviews.Int16)
			m.MaxReviews = &v
		}
	}
	people, err := s.people.UsersByIDs(ctx, order)
	if err != nil {
		return nil, err
	}
	out := make([]ConfMember, 0, len(order))
	for _, id := range order {
		p := people[id]
		p.ID = id
		m := byUser[id]
		m.User = toPerson(p)
		out = append(out, *m)
	}
	return out, nil
}

func (s *Service) UpdateMember(ctx context.Context, slug string, userID uuid.UUID, in ConfMemberInput) (ConfMember, error) {
	_, cr, err := s.requireChair(ctx, slug)
	if err != nil {
		return ConfMember{}, err
	}
	fields := map[string]string{}
	want := map[string]bool{}
	for _, r := range in.Roles {
		if !r.Valid() {
			fields["roles"] = "Choose chair and/or pc."
		}
		want[string(r)] = true
	}
	if len(want) == 0 {
		fields["roles"] = "Choose at least one role."
	}
	if in.MaxReviews != nil && (*in.MaxReviews < 0 || *in.MaxReviews > 1000) {
		fields["maxReviews"] = "Enter a number from 0 to 1000."
	}
	topicIDs := dedupeIDs(in.TopicIds)
	if len(fields) > 0 {
		return ConfMember{}, httpx.Validation(fields)
	}
	var out ConfMember
	err = pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.LockConference(ctx, cr.c.ID); err != nil {
			return err
		}
		current, err := q.GetUserRoles(ctx, db.GetUserRolesParams{ConferenceID: cr.c.ID, UserID: userID})
		if err != nil {
			return err
		}
		if len(current) == 0 {
			return httpx.ErrNotFound
		}
		if n, err := q.CountConferenceTopics(ctx, db.CountConferenceTopicsParams{ConferenceID: cr.c.ID, Ids: topicIDs}); err != nil {
			return err
		} else if int(n) != len(topicIDs) {
			return httpx.Validation(map[string]string{"topicIds": "Some topics do not belong to this conference."})
		}
		if contains(current, roleChair) && !want[roleChair] {
			if n, err := q.CountChairs(ctx, cr.c.ID); err != nil {
				return err
			} else if n <= 1 {
				return errLastChair
			}
		}
		var maxReviews pgtype.Int2
		if in.MaxReviews != nil {
			maxReviews = pgtype.Int2{Int16: int16(*in.MaxReviews), Valid: true}
		}
		for _, r := range current {
			if !want[r] {
				if err := q.DeleteMemberRole(ctx, db.DeleteMemberRoleParams{ConferenceID: cr.c.ID, UserID: userID, Role: r}); err != nil {
					return err
				}
			}
		}
		for r := range want {
			if err := q.AddMember(ctx, db.AddMemberParams{ConferenceID: cr.c.ID, UserID: userID, Role: r, MaxReviews: maxReviews}); err != nil {
				return err
			}
		}
		if err := q.SetMemberMaxReviews(ctx, db.SetMemberMaxReviewsParams{ConferenceID: cr.c.ID, UserID: userID, MaxReviews: maxReviews}); err != nil {
			return err
		}
		if err := q.DeleteMemberTopics(ctx, db.DeleteMemberTopicsParams{ConferenceID: cr.c.ID, UserID: userID}); err != nil {
			return err
		}
		if len(topicIDs) > 0 {
			if err := q.AddMemberTopics(ctx, db.AddMemberTopicsParams{ConferenceID: cr.c.ID, UserID: userID, TopicIds: topicIDs}); err != nil {
				return err
			}
		}
		ms, err := s.members(ctx, q, cr.c.ID, &userID)
		if err != nil {
			return err
		}
		out = ms[0]
		return nil
	})
	return out, err
}

func dedupeIDs(ids []uuid.UUID) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func (s *Service) RemoveMember(ctx context.Context, slug string, userID uuid.UUID) error {
	_, cr, err := s.requireChair(ctx, slug)
	if err != nil {
		return err
	}
	return pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.LockConference(ctx, cr.c.ID); err != nil {
			return err
		}
		current, err := q.GetUserRoles(ctx, db.GetUserRolesParams{ConferenceID: cr.c.ID, UserID: userID})
		if err != nil {
			return err
		}
		if len(current) == 0 {
			return httpx.ErrNotFound
		}
		if contains(current, roleChair) {
			if n, err := q.CountChairs(ctx, cr.c.ID); err != nil {
				return err
			} else if n <= 1 {
				return errLastChair
			}
		}
		if _, err := q.DeleteMember(ctx, db.DeleteMemberParams{ConferenceID: cr.c.ID, UserID: userID}); err != nil {
			return err
		}
		return q.DeleteMemberTopics(ctx, db.DeleteMemberTopicsParams{ConferenceID: cr.c.ID, UserID: userID})
	})
}

// ---------- invitations ----------

type InviteSkip struct{ Email, Reason string }

func (s *Service) Invite(ctx context.Context, slug string, in ConfInviteInput) ([]ConfInvitation, []InviteSkip, error) {
	u, cr, err := s.requireChair(ctx, slug)
	if err != nil {
		return nil, nil, err
	}
	fields := map[string]string{}
	if !in.Role.Valid() {
		fields["role"] = "Choose chair or pc."
	}
	switch {
	case len(in.Invitees) == 0:
		fields["invitees"] = "Add at least one email address."
	case len(in.Invitees) > maxInvitees:
		fields["invitees"] = "Invite at most 200 people at a time."
	}
	type invitee struct{ email, name string }
	var list []invitee
	var invalid []string
	for _, i := range in.Invitees {
		e := normalizeEmail(i.Email)
		if !validEmail(e) {
			invalid = append(invalid, strings.TrimSpace(i.Email))
			continue
		}
		list = append(list, invitee{e, strings.TrimSpace(i.Name)})
	}
	if len(invalid) > 0 {
		fields["invitees"] = "Invalid email address: " + strings.Join(invalid, ", ")
	}
	if len(fields) > 0 {
		return nil, nil, httpx.Validation(fields)
	}
	emails := make([]string, 0, len(list))
	for _, i := range list {
		emails = append(emails, i.email)
	}
	pending, err := s.q.PendingInvitationEmails(ctx, db.PendingInvitationEmailsParams{ConferenceID: cr.c.ID, Emails: emails})
	if err != nil {
		return nil, nil, err
	}
	pendingSet := map[string]bool{}
	for _, e := range pending {
		pendingSet[e] = true
	}

	invited := []ConfInvitation{}
	skipped := []InviteSkip{}
	seen := map[string]bool{}
	err = pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		for _, i := range list {
			if seen[i.email] {
				skipped = append(skipped, InviteSkip{i.email, "Listed more than once."})
				continue
			}
			seen[i.email] = true
			if pendingSet[i.email] {
				skipped = append(skipped, InviteSkip{i.email, "Already invited; the invitation is still pending."})
				continue
			}
			name := i.name
			if user, err := s.people.UserByEmail(ctx, i.email); err == nil {
				roles, err := q.GetUserRoles(ctx, db.GetUserRolesParams{ConferenceID: cr.c.ID, UserID: user.ID})
				if err != nil {
					return err
				}
				if len(roles) > 0 {
					skipped = append(skipped, InviteSkip{i.email, "Already a committee member."})
					continue
				}
				if name == "" {
					name = user.FullName()
				}
			} else if !errors.Is(err, httpx.ErrNotFound) {
				return err
			}
			token, hash := auth.NewToken()
			inv, err := q.CreateInvitation(ctx, db.CreateInvitationParams{ConferenceID: cr.c.ID, Email: i.email, Name: name,
				Role: string(in.Role), Message: strings.TrimSpace(in.Message), TokenHash: hash, InvitedBy: nullUUID(u.ID)})
			if err != nil {
				return err
			}
			invited = append(invited, toInvitation(inv))
			if err := s.publishInvitation(ctx, tx, cr.c, inv, u.FullName(), token); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return invited, skipped, nil
}

func (s *Service) publishInvitation(ctx context.Context, tx pgx.Tx, c db.Conference, inv db.Invitation, inviter, token string) error {
	return s.bus.Publish(ctx, tx, events.CommitteeInvitationSent{InvitationID: inv.ID, ConferenceID: c.ID, ConferenceName: c.Name,
		Acronym: c.Acronym, Email: inv.Email, Name: inv.Name, Role: inv.Role, InviterName: inviter, Message: inv.Message, Token: token})
}

// ResendInvitation issues a new link for a pending invitation; the old link stops working.
func (s *Service) ResendInvitation(ctx context.Context, slug string, id uuid.UUID) error {
	u, cr, err := s.requireChair(ctx, slug)
	if err != nil {
		return err
	}
	return pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		inv, err := q.LockInvitation(ctx, db.LockInvitationParams{ID: id, ConferenceID: cr.c.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.ErrNotFound
		}
		if err != nil {
			return err
		}
		if inv.Status != invPending {
			return errInvNotPending
		}
		token, hash := auth.NewToken()
		if err := q.SetInvitationToken(ctx, db.SetInvitationTokenParams{ID: inv.ID, TokenHash: hash}); err != nil {
			return err
		}
		return s.publishInvitation(ctx, tx, cr.c, inv, u.FullName(), token)
	})
}

func (s *Service) RevokeInvitation(ctx context.Context, slug string, id uuid.UUID) error {
	_, cr, err := s.requireChair(ctx, slug)
	if err != nil {
		return err
	}
	return pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		inv, err := q.LockInvitation(ctx, db.LockInvitationParams{ID: id, ConferenceID: cr.c.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.ErrNotFound
		}
		if err != nil {
			return err
		}
		if inv.Status != invPending {
			return errInvNotPending
		}
		return q.SetInvitationStatus(ctx, db.SetInvitationStatusParams{ID: inv.ID, Status: invRevoked})
	})
}

// GetInvitation is public: the token itself is the credential.
func (s *Service) GetInvitation(ctx context.Context, token string) (ConfInvitationPublic, error) {
	inv, err := s.q.GetInvitationByToken(ctx, auth.HashToken(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return ConfInvitationPublic{}, httpx.ErrNotFound
	}
	if err != nil {
		return ConfInvitationPublic{}, err
	}
	row, err := s.q.GetConferenceByID(ctx, inv.ConferenceID)
	if err != nil {
		return ConfInvitationPublic{}, err
	}
	invitedBy := ""
	if inv.InvitedBy.Valid {
		people, err := s.people.UsersByIDs(ctx, []uuid.UUID{inv.InvitedBy.UUID})
		if err != nil {
			return ConfInvitationPublic{}, err
		}
		invitedBy = people[inv.InvitedBy.UUID].FullName()
	}
	msg := inv.Message
	return ConfInvitationPublic{Conference: s.summary(row.Conference, row.SeriesName), Role: ConfRole(inv.Role), Email: inv.Email,
		Name: inv.Name, InvitedBy: invitedBy, Message: &msg, Status: ConfInvitationPublicStatus(inv.Status)}, nil
}

// AcceptInvitation adds the signed-in user to the committee with the invited role.
func (s *Service) AcceptInvitation(ctx context.Context, token string) (ConfSummary, error) {
	u, err := auth.Require(ctx)
	if err != nil {
		return ConfSummary{}, err
	}
	var out ConfSummary
	err = s.answer(ctx, token, true, func(q *db.Queries, inv db.Invitation, c db.Conference, seriesName pgtype.Text) error {
		if err := q.AddMember(ctx, db.AddMemberParams{ConferenceID: inv.ConferenceID, UserID: u.ID, Role: inv.Role}); err != nil {
			return err
		}
		out = s.summary(c, seriesName)
		return nil
	})
	return out, err
}

func (s *Service) DeclineInvitation(ctx context.Context, token string) error {
	return s.answer(ctx, token, false, nil)
}

func (s *Service) answer(ctx context.Context, token string, accept bool,
	apply func(q *db.Queries, inv db.Invitation, c db.Conference, seriesName pgtype.Text) error) error {
	return pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		inv, err := q.LockInvitationByToken(ctx, auth.HashToken(token))
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.ErrNotFound
		}
		if err != nil {
			return err
		}
		if inv.Status != invPending {
			return errInvNotPending
		}
		row, err := q.GetConferenceByID(ctx, inv.ConferenceID)
		if err != nil {
			return err
		}
		if apply != nil {
			if err := apply(q, inv, row.Conference, row.SeriesName); err != nil {
				return err
			}
		}
		status := invDeclined
		if accept {
			status = invAccepted
		}
		if err := q.SetInvitationStatus(ctx, db.SetInvitationStatusParams{ID: inv.ID, Status: status}); err != nil {
			return err
		}
		chairEmails, err := s.chairEmails(ctx, q, inv.ConferenceID)
		if err != nil {
			return err
		}
		name := inv.Name
		if u := auth.UserFrom(ctx); accept && u != nil {
			name = u.FullName()
		}
		return s.bus.Publish(ctx, tx, events.CommitteeInvitationAnswered{InvitationID: inv.ID, ConferenceID: inv.ConferenceID,
			Acronym: row.Conference.Acronym, Slug: row.Conference.Slug, Email: inv.Email, Name: name, Accepted: accept, ChairEmails: chairEmails})
	})
}

func (s *Service) chairEmails(ctx context.Context, q *db.Queries, confID uuid.UUID) ([]string, error) {
	ids, err := q.ListChairIDs(ctx, confID)
	if err != nil {
		return nil, err
	}
	people, err := s.people.UsersByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if p, ok := people[id]; ok {
			out = append(out, p.Email)
		}
	}
	return out, nil
}

// ---------- cloning ----------

// shiftTime moves t by days calendar days, keeping the wall-clock time in loc.
func shiftTime(t *time.Time, days int, loc *time.Location) *time.Time {
	if t == nil {
		return nil
	}
	v := t.In(loc).AddDate(0, 0, days)
	return &v
}

func shiftDate(d pgtype.Date, days int) pgtype.Date {
	if !d.Valid {
		return d
	}
	return pgtype.Date{Time: d.Time.AddDate(0, 0, days), Valid: true}
}

// Clone creates the next edition of a conference (draft, same series, dates shifted).
func (s *Service) Clone(ctx context.Context, slug string, in ConfCloneInput) (ConfSummary, error) {
	u, cr, err := s.requireChair(ctx, slug)
	if err != nil {
		return ConfSummary{}, err
	}
	in.Slug, in.Name, in.Acronym = strings.TrimSpace(in.Slug), strings.TrimSpace(in.Name), strings.TrimSpace(in.Acronym)
	fields := map[string]string{}
	if msg := validateSlug(in.Slug); msg != "" {
		fields["slug"] = msg
	}
	if in.Name == "" {
		fields["name"] = "This field is required."
	}
	if in.Acronym == "" {
		fields["acronym"] = "This field is required."
	}
	if in.StartDate.IsZero() {
		fields["startDate"] = "This field is required."
	}
	if in.EndDate.IsZero() {
		fields["endDate"] = "This field is required."
	} else if in.EndDate.Before(in.StartDate.Time) {
		fields["endDate"] = "The end date must be on or after the start date."
	}
	if len(fields) > 0 {
		return ConfSummary{}, httpx.Validation(fields)
	}
	src := cr.c
	days := 0
	if src.StartDate.Valid {
		days = int(in.StartDate.Sub(src.StartDate.Time).Hours() / 24)
	}
	loc, err := time.LoadLocation(src.Timezone)
	if err != nil {
		loc = time.UTC
	}
	var out ConfSummary
	err = pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if taken, err := q.ConferenceSlugExists(ctx, in.Slug); err != nil {
			return err
		} else if taken {
			return errSlugTaken
		}
		if err := q.LockConference(ctx, src.ID); err != nil {
			return err
		}
		seriesID, seriesName := src.SeriesID, cr.seriesName
		if !seriesID.Valid {
			sslug, err := s.uniqueSeriesSlug(ctx, q, src.Name)
			if err != nil {
				return err
			}
			sr, err := q.CreateSeries(ctx, db.CreateSeriesParams{Name: src.Name, Slug: sslug, CreatedBy: nullUUID(u.ID)})
			if err != nil {
				return err
			}
			seriesID, seriesName = nullUUID(sr.ID), pgtype.Text{String: sr.Name, Valid: true}
			if err := q.SetConferenceSeries(ctx, db.SetConferenceSeriesParams{ID: src.ID, SeriesID: seriesID}); err != nil {
				return err
			}
		}
		settings := src.Settings
		if settings == nil {
			settings = []byte("{}")
		}
		c, err := q.InsertClonedConference(ctx, db.InsertClonedConferenceParams{
			SeriesID: seriesID, Name: in.Name, Acronym: in.Acronym, Slug: in.Slug, Description: src.Description,
			Website: src.Website, Location: src.Location, ContactEmail: src.ContactEmail, OrganizerInstitution: src.OrganizerInstitution,
			StartDate: pgDate(&in.StartDate.Time), EndDate: pgDate(&in.EndDate.Time),
			SubmissionDeadline: shiftTime(src.SubmissionDeadline, days, loc), ReviewDeadline: shiftTime(src.ReviewDeadline, days, loc),
			NotificationDate: shiftDate(src.NotificationDate, days), CameraReadyDeadline: shiftTime(src.CameraReadyDeadline, days, loc),
			Timezone: src.Timezone, BlindReview: src.BlindReview, ReviewersPerPaper: src.ReviewersPerPaper, MaxUploadMb: src.MaxUploadMb,
			AllowSupplementary: src.AllowSupplementary, AuthorsSeeReviews: src.AuthorsSeeReviews, PcSeeOtherReviews: src.PcSeeOtherReviews,
			ReminderDaysBefore: src.ReminderDaysBefore, CertificateRecipients: src.CertificateRecipients, AiEnabled: src.AiEnabled,
			AiInstructions: src.AiInstructions, Settings: settings, ClonedFrom: nullUUID(src.ID), CreatedBy: nullUUID(u.ID),
		})
		if isUniqueViolation(err) {
			return errSlugTaken
		}
		if err != nil {
			return err
		}
		if err := q.CopyTracks(ctx, db.CopyTracksParams{NewConferenceID: c.ID, SourceConferenceID: src.ID}); err != nil {
			return err
		}
		if err := q.CopyTopics(ctx, db.CopyTopicsParams{NewConferenceID: c.ID, SourceConferenceID: src.ID}); err != nil {
			return err
		}
		roles := []string{roleChair}
		if in.CopyCommittee {
			roles = append(roles, rolePC)
		}
		if err := q.CopyMembers(ctx, db.CopyMembersParams{NewConferenceID: c.ID, SourceConferenceID: src.ID, Roles: roles}); err != nil {
			return err
		}
		if err := q.AddMember(ctx, db.AddMemberParams{ConferenceID: c.ID, UserID: u.ID, Role: roleChair}); err != nil {
			return err
		}
		if in.CopyCommittee {
			if err := q.CopyMemberTopics(ctx, db.CopyMemberTopicsParams{NewConferenceID: c.ID, SourceConferenceID: src.ID}); err != nil {
				return err
			}
		}
		out = s.summary(c, seriesName)
		return s.bus.Publish(ctx, tx, events.ConferenceCloned{SourceID: src.ID, NewID: c.ID, CopyTemplates: in.CopyTemplates})
	})
	return out, err
}
