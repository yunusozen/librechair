package conference_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/librechair/librechair/internal/modules/conference"
	"github.com/librechair/librechair/internal/modules/identity"
	"github.com/librechair/librechair/internal/platform/auth"
	"github.com/librechair/librechair/internal/platform/config"
	"github.com/librechair/librechair/internal/platform/events"
	"github.com/librechair/librechair/internal/platform/httpx"
	"github.com/librechair/librechair/internal/platform/queue"
	"github.com/librechair/librechair/internal/platform/testutil"
)

type env struct {
	t    *testing.T
	pool *pgxpool.Pool
	svc  *conference.Service
	ids  *identity.Service
}

func setup(t *testing.T) *env {
	pool := testutil.DB(t)
	q := queue.New()
	bus := events.NewBus(q)
	// Subscribers must exist for Publish to enqueue anything.
	events.Subscribe(bus, "test", func(context.Context, events.UserRegistered) error { return nil })
	events.Subscribe(bus, "test", func(context.Context, events.ConferenceRequested) error { return nil })
	events.Subscribe(bus, "test", func(context.Context, events.ConferenceRequestDecided) error { return nil })
	events.Subscribe(bus, "test", func(context.Context, events.CommitteeInvitationSent) error { return nil })
	events.Subscribe(bus, "test", func(context.Context, events.CommitteeInvitationAnswered) error { return nil })
	events.Subscribe(bus, "test", func(context.Context, events.ConferenceCloned) error { return nil })
	if err := q.Build(pool, false, nil); err != nil {
		t.Fatal(err)
	}
	ids := identity.NewService(pool, bus, time.Hour)
	return &env{t: t, pool: pool, ids: ids, svc: conference.NewService(pool, bus, ids, config.Config{})}
}

func (e *env) lastEvent(eventType string) map[string]any {
	e.t.Helper()
	var raw []byte
	err := e.pool.QueryRow(context.Background(),
		`SELECT args->'payload' FROM river_job WHERE args->>'type' = $1 ORDER BY id DESC LIMIT 1`, eventType).Scan(&raw)
	if err != nil {
		e.t.Fatalf("no %s event: %v", eventType, err)
	}
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	return m
}

func (e *env) countEvents(eventType string) int {
	var n int
	_ = e.pool.QueryRow(context.Background(), `SELECT count(*) FROM river_job WHERE args->>'type' = $1`, eventType).Scan(&n)
	return n
}

// user creates an account and returns a context signed in as it.
func (e *env) user(email, first string, admin bool) (context.Context, *auth.User) {
	e.t.Helper()
	ctx := context.Background()
	if admin {
		if err := e.ids.CreateAdmin(ctx, email, "correct-horse-1", first, "Admin"); err != nil {
			e.t.Fatal(err)
		}
	} else if err := e.ids.Signup(ctx, identity.SignupInput{Email: email, Password: "correct-horse-1", FirstName: first, LastName: "Test", Affiliation: "Uni"}); err != nil {
		e.t.Fatal(err)
	}
	pu, err := e.ids.UserByEmail(ctx, email)
	if err != nil {
		e.t.Fatal(err)
	}
	u := &auth.User{ID: pu.ID, Email: pu.Email, FirstName: pu.FirstName, LastName: pu.LastName, IsSiteAdmin: admin, EmailVerified: true}
	return auth.WithUser(ctx, u), u
}

func code(err error) string {
	var e *httpx.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func date(s string) openapi_types.Date {
	t, _ := time.Parse("2006-01-02", s)
	return openapi_types.Date{Time: t}
}

func ptr[T any](v T) *T { return &v }

func requestInput() conference.ConfRequestInput {
	return conference.ConfRequestInput{Name: "International Conference on AI", Acronym: "ICAI", SeriesName: "ICAI",
		OrganizerInstitution: "Yalova University", Location: "Yalova", StartDate: date("2027-04-10"), EndDate: date("2027-04-12"),
		Description: "Call for papers", Committee: "Prof. X"}
}

// newConference creates and approves a request; the requester becomes chair.
func (e *env) newConference(adminCtx, chairCtx context.Context, slug string) conference.ConfSummary {
	e.t.Helper()
	req, err := e.svc.CreateRequest(chairCtx, requestInput())
	if err != nil {
		e.t.Fatal(err)
	}
	c, err := e.svc.Approve(adminCtx, req.Id, conference.ConfApproveInput{Slug: slug})
	if err != nil {
		e.t.Fatal(err)
	}
	return c
}

func TestRequestApprove(t *testing.T) {
	e := setup(t)
	adminCtx, _ := e.user("admin@example.org", "Ada", true)
	chairCtx, chair := e.user("chair@example.org", "Cem", false)

	if _, err := e.svc.CreateRequest(context.Background(), requestInput()); code(err) != "unauthorized" {
		t.Fatalf("anonymous request: %v", err)
	}
	bad := requestInput()
	bad.EndDate, bad.Name = date("2027-04-01"), " "
	if _, err := e.svc.CreateRequest(chairCtx, bad); code(err) != "validation_failed" {
		t.Fatalf("expected validation error, got %v", err)
	}
	req, err := e.svc.CreateRequest(chairCtx, requestInput())
	if err != nil {
		t.Fatal(err)
	}
	if req.Status != conference.ConfRequestStatusPending || req.RequestedBy.Email != chair.Email {
		t.Fatalf("unexpected request %+v", req)
	}
	ev := e.lastEvent("conference.requested")
	if admins := ev["adminEmails"].([]any); len(admins) != 1 || admins[0] != "admin@example.org" {
		t.Fatalf("admin emails: %v", ev["adminEmails"])
	}

	if _, err := e.svc.Approve(chairCtx, req.Id, conference.ConfApproveInput{Slug: "icai-2027"}); code(err) != "forbidden" {
		t.Fatalf("non-admin approve: %v", err)
	}
	for _, s := range []string{"IC", "ICAI-2027", "icai--2027", "-icai", "icai 2027"} {
		if _, err := e.svc.Approve(adminCtx, req.Id, conference.ConfApproveInput{Slug: s}); code(err) != "validation_failed" {
			t.Fatalf("slug %q accepted: %v", s, err)
		}
	}
	c, err := e.svc.Approve(adminCtx, req.Id, conference.ConfApproveInput{Slug: "icai-2027", NewSeriesName: ptr("ICAI Series"), Note: "Welcome"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Status != conference.Draft || c.SeriesName == nil || *c.SeriesName != "ICAI Series" || c.IsSubmissionOpen {
		t.Fatalf("unexpected conference %+v", c)
	}
	if ev := e.lastEvent("conference.request_decided"); ev["approved"] != true || ev["conferenceSlug"] != "icai-2027" || ev["note"] != "Welcome" {
		t.Fatalf("decided event: %v", ev)
	}
	mine, err := e.svc.ListMine(chairCtx)
	if err != nil || len(mine) != 1 || mine[0].Roles[0] != conference.Chair || mine[0].Conference.Slug != "icai-2027" {
		t.Fatalf("memberships: %+v %v", mine, err)
	}
	st, err := e.svc.GetSettings(chairCtx, "icai-2027")
	if err != nil || st.ContactEmail != chair.Email || st.OrganizerInstitution != "Yalova University" || st.StartDate.String() != "2027-04-10" {
		t.Fatalf("settings: %+v %v", st, err)
	}
	series, err := e.svc.AdminListSeries(adminCtx)
	if err != nil || len(series) != 1 || series[0].EditionCount != 1 || series[0].Slug != "icai-series" {
		t.Fatalf("series: %+v %v", series, err)
	}
	got, err := e.svc.AdminGetRequest(adminCtx, req.Id)
	if err != nil || got.Status != conference.ConfRequestStatusApproved || got.ConferenceSlug == nil || *got.ConferenceSlug != "icai-2027" || got.ReviewedAt == nil {
		t.Fatalf("request after approve: %+v %v", got, err)
	}

	if _, err := e.svc.Approve(adminCtx, req.Id, conference.ConfApproveInput{Slug: "icai-2027-b"}); code(err) != "request_already_decided" {
		t.Fatalf("double approve: %v", err)
	}
	if err := e.svc.Reject(adminCtx, req.Id, "no"); code(err) != "request_already_decided" {
		t.Fatalf("reject after approve: %v", err)
	}

	req2, _ := e.svc.CreateRequest(chairCtx, requestInput())
	if _, err := e.svc.Approve(adminCtx, req2.Id, conference.ConfApproveInput{Slug: "icai-2027"}); code(err) != "slug_taken" {
		t.Fatalf("expected slug_taken, got %v", err)
	}
	// attach to the existing series
	c2, err := e.svc.Approve(adminCtx, req2.Id, conference.ConfApproveInput{Slug: "icai-2028", SeriesId: st.SeriesId})
	if err != nil || c2.SeriesName == nil || *c2.SeriesName != "ICAI Series" {
		t.Fatalf("approve into series: %+v %v", c2, err)
	}
	req3, _ := e.svc.CreateRequest(chairCtx, requestInput())
	if err := e.svc.Reject(adminCtx, req3.Id, "  "); code(err) != "validation_failed" {
		t.Fatalf("empty reject note: %v", err)
	}
	if err := e.svc.Reject(adminCtx, req3.Id, "Out of scope"); err != nil {
		t.Fatal(err)
	}
	if ev := e.lastEvent("conference.request_decided"); ev["approved"] != false || ev["note"] != "Out of scope" {
		t.Fatalf("reject event: %v", ev)
	}
	pending, _ := e.svc.AdminListRequests(adminCtx, "pending")
	if len(pending) != 0 {
		t.Fatalf("expected no pending requests, got %d", len(pending))
	}
}

func TestResolverAndSettings(t *testing.T) {
	e := setup(t)
	adminCtx, _ := e.user("admin@example.org", "Ada", true)
	chairCtx, _ := e.user("chair@example.org", "Cem", false)
	otherCtx, _ := e.user("other@example.org", "Oya", false)
	c := e.newConference(adminCtx, chairCtx, "icai-2027")

	if _, err := e.svc.Resolve(context.Background(), "nope"); err != httpx.ErrNotFound {
		t.Fatalf("unknown slug: %v", err)
	}
	if _, err := e.svc.Resolve(context.Background(), c.Slug); err != httpx.ErrNotFound {
		t.Fatalf("anonymous sees draft: %v", err)
	}
	if _, err := e.svc.Resolve(otherCtx, c.Slug); err != httpx.ErrNotFound {
		t.Fatalf("outsider sees draft: %v", err)
	}
	if r, err := e.svc.Resolve(adminCtx, c.Slug); err != nil || !r.IsChair || !r.IsPC || r.ConferenceID != c.Id {
		t.Fatalf("site admin roles: %+v %v", r, err)
	}
	if r, err := e.svc.Resolve(chairCtx, c.Slug); err != nil || !r.IsChair || !r.IsPC {
		t.Fatalf("chair roles: %+v %v", r, err)
	}
	if _, err := e.svc.GetSettings(otherCtx, c.Slug); err != httpx.ErrNotFound {
		t.Fatalf("outsider settings: %v", err)
	}
	pub, err := e.svc.GetPublic(adminCtx, c.Slug)
	if err != nil || len(pub.MyRoles) != 1 || pub.MyRoles[0] != conference.Chair {
		t.Fatalf("admin myRoles: %+v %v", pub.MyRoles, err)
	}

	// a PC member (through an invitation) is PC but not chair
	pcCtx, _ := e.user("pc@example.org", "Pelin", false)
	if _, _, err := e.svc.Invite(chairCtx, c.Slug, conference.ConfInviteInput{Role: conference.Pc,
		Invitees: []struct {
			Email string `json:"email"`
			Name  string `json:"name"`
		}{{Email: "pc@example.org"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.AcceptInvitation(pcCtx, e.lastEvent("conference.invitation_sent")["token"].(string)); err != nil {
		t.Fatal(err)
	}
	if r, err := e.svc.Resolve(pcCtx, c.Slug); err != nil || r.IsChair || !r.IsPC {
		t.Fatalf("pc roles: %+v %v", r, err)
	}
	if _, err := e.svc.GetSettings(pcCtx, c.Slug); err != httpx.ErrForbidden {
		t.Fatalf("pc settings: %v", err)
	}

	st, err := e.svc.GetSettings(chairCtx, c.Slug)
	if err != nil {
		t.Fatal(err)
	}
	in := settingsInput(st)
	in.Timezone = "Mars/Olympus"
	in.ReviewersPerPaper = 0
	sub := time.Now().Add(48 * time.Hour)
	in.SubmissionDeadline, in.ReviewDeadline = &sub, ptr(sub.Add(-time.Hour))
	in.AiEnabled = true
	_, err = e.svc.UpdateSettings(chairCtx, c.Slug, in)
	var ve *httpx.Error
	if !errors.As(err, &ve) || ve.Fields["timezone"] == "" || ve.Fields["reviewersPerPaper"] == "" || ve.Fields["reviewDeadline"] == "" || ve.Fields["aiEnabled"] == "" {
		t.Fatalf("expected field errors, got %v", err)
	}
	in = settingsInput(st)
	in.Status = ptr(conference.Open)
	in.SubmissionDeadline = &sub
	in.Timezone = "America/New_York"
	upd, err := e.svc.UpdateSettings(chairCtx, c.Slug, in)
	if err != nil || upd.Status != conference.Open || upd.Timezone != "America/New_York" || upd.AiAvailable {
		t.Fatalf("update: %+v %v", upd, err)
	}
	pub, err = e.svc.GetPublic(context.Background(), c.Slug)
	if err != nil || !pub.Summary.IsSubmissionOpen || len(pub.MyRoles) != 0 {
		t.Fatalf("public after open: %+v %v", pub, err)
	}
	list, _ := e.svc.ListPublic(context.Background())
	if len(list) != 1 {
		t.Fatalf("public list: %d", len(list))
	}
	// A settings save that omits status (the settings form, possibly opened while still a draft)
	// must keep the current phase rather than revert it.
	stale := settingsInput(st)
	stale.SubmissionDeadline, stale.Timezone = &sub, "America/New_York"
	stale.Location = "Online"
	if upd, err := e.svc.UpdateSettings(chairCtx, c.Slug, stale); err != nil || upd.Status != conference.Open || upd.Location != "Online" {
		t.Fatalf("save without status reverted the phase: %+v %v", upd, err)
	}
	in.Status = nil
	past := time.Now().Add(-time.Hour)
	in.SubmissionDeadline = &past
	if upd, _ := e.svc.UpdateSettings(chairCtx, c.Slug, in); upd.Status != conference.Open {
		t.Fatal("update failed")
	}
	if pub, _ := e.svc.GetPublic(context.Background(), c.Slug); pub.Summary.IsSubmissionOpen {
		t.Fatal("submission should be closed after the deadline")
	}
	in.Status = ptr(conference.Archived)
	_, _ = e.svc.UpdateSettings(chairCtx, c.Slug, in)
	if list, _ := e.svc.ListPublic(context.Background()); len(list) != 0 {
		t.Fatal("archived conference listed publicly")
	}
}

func settingsInput(s conference.ConfSettings) conference.ConfSettingsInput {
	return conference.ConfSettingsInput{Name: s.Name, Acronym: s.Acronym, Description: s.Description, Website: s.Website,
		Location: s.Location, ContactEmail: s.ContactEmail, OrganizerInstitution: s.OrganizerInstitution, StartDate: s.StartDate,
		EndDate: s.EndDate, SubmissionDeadline: s.SubmissionDeadline, ReviewDeadline: s.ReviewDeadline, NotificationDate: s.NotificationDate,
		CameraReadyDeadline: s.CameraReadyDeadline, Timezone: s.Timezone,
		BlindReview: conference.ConfSettingsInputBlindReview(s.BlindReview), ReviewersPerPaper: s.ReviewersPerPaper,
		MaxUploadMb: s.MaxUploadMb, AllowSupplementary: s.AllowSupplementary, AuthorsSeeReviews: s.AuthorsSeeReviews,
		PcSeeOtherReviews: s.PcSeeOtherReviews, BiddingOpen: s.BiddingOpen, ReminderDaysBefore: s.ReminderDaysBefore,
		CertificateRecipients: conference.ConfSettingsInputCertificateRecipients(s.CertificateRecipients),
		AiEnabled:             s.AiEnabled, AiInstructions: s.AiInstructions}
}

type invitee = struct {
	Email string `json:"email"`
	Name  string `json:"name"`
}

func TestMembersAndTopics(t *testing.T) {
	e := setup(t)
	adminCtx, _ := e.user("admin@example.org", "Ada", true)
	chairCtx, chair := e.user("chair@example.org", "Cem", false)
	c := e.newConference(adminCtx, chairCtx, "icai-2027")
	other := e.newConference(adminCtx, chairCtx, "other-2027")

	if err := e.svc.RemoveMember(chairCtx, c.Slug, chair.ID); code(err) != "last_chair" {
		t.Fatalf("remove last chair: %v", err)
	}
	if _, err := e.svc.UpdateMember(chairCtx, c.Slug, chair.ID, conference.ConfMemberInput{Roles: []conference.ConfRole{conference.Pc}}); code(err) != "last_chair" {
		t.Fatalf("demote last chair: %v", err)
	}

	t1, err := e.svc.CreateTopic(chairCtx, c.Slug, "Machine Learning")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.CreateTopic(chairCtx, c.Slug, "Machine Learning"); code(err) != "topic_exists" {
		t.Fatalf("duplicate topic: %v", err)
	}
	foreign, _ := e.svc.CreateTopic(chairCtx, other.Slug, "Robotics")
	if err := e.svc.DeleteTopic(chairCtx, c.Slug, foreign.Id); err != httpx.ErrNotFound {
		t.Fatalf("delete foreign topic: %v", err)
	}
	tr, err := e.svc.CreateTrack(chairCtx, other.Slug, conference.ConfTrackInput{Name: "Main"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.UpdateTrack(chairCtx, c.Slug, tr.Id, conference.ConfTrackInput{Name: "X"}); err != httpx.ErrNotFound {
		t.Fatalf("update foreign track: %v", err)
	}
	if err := e.svc.DeleteTrack(chairCtx, c.Slug, tr.Id); err != httpx.ErrNotFound {
		t.Fatalf("delete foreign track: %v", err)
	}

	if _, err := e.svc.UpdateMember(chairCtx, c.Slug, chair.ID, conference.ConfMemberInput{Roles: []conference.ConfRole{conference.Chair},
		TopicIds: []uuid.UUID{foreign.Id}}); code(err) != "validation_failed" {
		t.Fatalf("foreign topic expertise: %v", err)
	}
	m, err := e.svc.UpdateMember(chairCtx, c.Slug, chair.ID, conference.ConfMemberInput{
		Roles: []conference.ConfRole{conference.Chair, conference.Pc}, MaxReviews: ptr(5), TopicIds: []uuid.UUID{t1.Id}})
	if err != nil || len(m.Roles) != 2 || m.MaxReviews == nil || *m.MaxReviews != 5 || len(m.TopicIds) != 1 {
		t.Fatalf("update member: %+v %v", m, err)
	}

	// second chair: now the first may step down
	secondCtx, second := e.user("second@example.org", "Selin", false)
	_, _, _ = e.svc.Invite(chairCtx, c.Slug, conference.ConfInviteInput{Role: conference.Chair, Invitees: []invitee{{Email: second.Email}}})
	if _, err := e.svc.AcceptInvitation(secondCtx, e.lastEvent("conference.invitation_sent")["token"].(string)); err != nil {
		t.Fatal(err)
	}
	m, err = e.svc.UpdateMember(chairCtx, c.Slug, chair.ID, conference.ConfMemberInput{Roles: []conference.ConfRole{conference.Pc}, TopicIds: []uuid.UUID{}})
	if err != nil || len(m.Roles) != 1 || m.Roles[0] != conference.Pc || m.MaxReviews != nil || len(m.TopicIds) != 0 {
		t.Fatalf("demote: %+v %v", m, err)
	}
	if err := e.svc.RemoveMember(secondCtx, c.Slug, second.ID); code(err) != "last_chair" {
		t.Fatalf("remove remaining chair: %v", err)
	}
	if err := e.svc.RemoveMember(secondCtx, c.Slug, chair.ID); err != nil {
		t.Fatal(err)
	}
	com, err := e.svc.Committee(secondCtx, c.Slug)
	if err != nil || len(com.Members) != 1 || com.Members[0].User.Id != second.ID || len(com.Invitations) != 1 {
		t.Fatalf("committee: %+v %v", com, err)
	}
}

func TestInvitations(t *testing.T) {
	e := setup(t)
	adminCtx, _ := e.user("admin@example.org", "Ada", true)
	chairCtx, chair := e.user("chair@example.org", "Cem", false)
	inviteeCtx, invitee1 := e.user("ilker@example.org", "Ilker", false)
	c := e.newConference(adminCtx, chairCtx, "icai-2027")

	if _, _, err := e.svc.Invite(chairCtx, c.Slug, conference.ConfInviteInput{Role: conference.Pc, Invitees: []invitee{{Email: "not-an-email"}}}); code(err) != "validation_failed" {
		t.Fatalf("invalid email: %v", err)
	}
	invited, skipped, err := e.svc.Invite(chairCtx, c.Slug, conference.ConfInviteInput{Role: conference.Pc, Message: "Join us",
		Invitees: []invitee{{Email: " Ilker@Example.org "}, {Email: chair.Email}, {Email: "new@example.org", Name: "New Person"}, {Email: "NEW@example.org"}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(invited) != 2 || len(skipped) != 2 || skipped[0].Email != chair.Email || skipped[1].Email != "new@example.org" {
		t.Fatalf("invited %+v skipped %+v", invited, skipped)
	}
	if invited[0].Email != "ilker@example.org" || invited[0].Name != "Ilker Test" {
		t.Fatalf("normalised invitee: %+v", invited[0])
	}
	if e.countEvents("conference.invitation_sent") != 2 {
		t.Fatal("expected one event per invitation")
	}
	_, skipped, _ = e.svc.Invite(chairCtx, c.Slug, conference.ConfInviteInput{Role: conference.Pc, Invitees: []invitee{{Email: "new@example.org"}}})
	if len(skipped) != 1 || skipped[0].Reason == "" {
		t.Fatalf("pending invitee not skipped: %+v", skipped)
	}

	var ilkerToken string
	rows, _ := e.pool.Query(context.Background(), `SELECT args->'payload'->>'email', args->'payload'->>'token' FROM river_job WHERE args->>'type' = 'conference.invitation_sent'`)
	for rows.Next() {
		var em, tok string
		_ = rows.Scan(&em, &tok)
		if em == "ilker@example.org" {
			ilkerToken = tok
		}
	}
	rows.Close()

	// stored hash only
	var stored int
	_ = e.pool.QueryRow(context.Background(), `SELECT count(*) FROM invitations WHERE token_hash = convert_to($1, 'UTF8')`, ilkerToken).Scan(&stored)
	if stored != 0 {
		t.Fatal("plain token stored")
	}

	pub, err := e.svc.GetInvitation(context.Background(), ilkerToken)
	if err != nil || pub.Status != conference.ConfInvitationPublicStatusPending || pub.InvitedBy != "Cem Test" || pub.Conference.Slug != c.Slug || *pub.Message != "Join us" {
		t.Fatalf("public invitation: %+v %v", pub, err)
	}
	if _, err := e.svc.AcceptInvitation(context.Background(), ilkerToken); code(err) != "unauthorized" {
		t.Fatalf("anonymous accept: %v", err)
	}

	// resend invalidates the old token
	if err := e.svc.ResendInvitation(chairCtx, c.Slug, invited[0].Id); err != nil {
		t.Fatal(err)
	}
	newToken := e.lastEvent("conference.invitation_sent")["token"].(string)
	if _, err := e.svc.GetInvitation(context.Background(), ilkerToken); err != httpx.ErrNotFound {
		t.Fatalf("old token still valid: %v", err)
	}
	if _, err := e.svc.AcceptInvitation(inviteeCtx, ilkerToken); err != httpx.ErrNotFound {
		t.Fatalf("accept with old token: %v", err)
	}

	sum, err := e.svc.AcceptInvitation(inviteeCtx, newToken)
	if err != nil || sum.Slug != c.Slug {
		t.Fatalf("accept: %+v %v", sum, err)
	}
	if r, _ := e.svc.Resolve(inviteeCtx, c.Slug); !r.IsPC || r.IsChair {
		t.Fatalf("roles after accept: %+v", r)
	}
	ev := e.lastEvent("conference.invitation_answered")
	if ev["accepted"] != true || ev["chairEmails"].([]any)[0] != chair.Email || ev["name"] != invitee1.FullName() {
		t.Fatalf("answered event: %v", ev)
	}
	if _, err := e.svc.AcceptInvitation(inviteeCtx, newToken); code(err) != "invitation_not_pending" {
		t.Fatalf("accept twice: %v", err)
	}
	if err := e.svc.ResendInvitation(chairCtx, c.Slug, invited[0].Id); code(err) != "invitation_not_pending" {
		t.Fatalf("resend accepted: %v", err)
	}

	// decline (no sign-in) and revoke
	var newTok string
	_ = e.pool.QueryRow(context.Background(), `SELECT args->'payload'->>'token' FROM river_job WHERE args->>'type' = 'conference.invitation_sent' AND args->'payload'->>'email' = 'new@example.org'`).Scan(&newTok)
	if err := e.svc.DeclineInvitation(context.Background(), newTok); err != nil {
		t.Fatal(err)
	}
	if ev := e.lastEvent("conference.invitation_answered"); ev["accepted"] != false || ev["email"] != "new@example.org" {
		t.Fatalf("decline event: %v", ev)
	}
	if err := e.svc.DeclineInvitation(context.Background(), newTok); code(err) != "invitation_not_pending" {
		t.Fatalf("decline twice: %v", err)
	}
	invited, _, _ = e.svc.Invite(chairCtx, c.Slug, conference.ConfInviteInput{Role: conference.Pc, Invitees: []invitee{{Email: "third@example.org"}}})
	if err := e.svc.RevokeInvitation(chairCtx, c.Slug, invited[0].Id); err != nil {
		t.Fatal(err)
	}
	thirdTok := e.lastEvent("conference.invitation_sent")["token"].(string)
	if pub, _ := e.svc.GetInvitation(context.Background(), thirdTok); pub.Status != conference.ConfInvitationPublicStatusRevoked {
		t.Fatalf("revoked status: %v", pub.Status)
	}
	if _, err := e.svc.AcceptInvitation(inviteeCtx, thirdTok); code(err) != "invitation_not_pending" {
		t.Fatalf("accept revoked: %v", err)
	}
	com, _ := e.svc.Committee(chairCtx, c.Slug)
	if len(com.Members) != 2 || len(com.Invitations) != 3 {
		t.Fatalf("committee: %d members, %d invitations", len(com.Members), len(com.Invitations))
	}
}

func TestClone(t *testing.T) {
	e := setup(t)
	adminCtx, admin := e.user("admin@example.org", "Ada", true)
	chairCtx, chair := e.user("chair@example.org", "Cem", false)
	pcCtx, pc := e.user("pc@example.org", "Pelin", false)
	c := e.newConference(adminCtx, chairCtx, "icai-2027-apr")

	st, _ := e.svc.GetSettings(chairCtx, c.Slug)
	in := settingsInput(st)
	in.Timezone = "Europe/Istanbul"
	sub := time.Date(2027, 1, 15, 23, 59, 0, 0, mustLoc("Europe/Istanbul"))
	in.SubmissionDeadline, in.ReviewDeadline = &sub, ptr(sub.AddDate(0, 1, 0))
	in.NotificationDate = ptr(date("2027-03-01"))
	in.ReviewersPerPaper = 4
	if _, err := e.svc.UpdateSettings(chairCtx, c.Slug, in); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.CreateTrack(chairCtx, c.Slug, conference.ConfTrackInput{Name: "Main", Position: 1}); err != nil {
		t.Fatal(err)
	}
	topic, _ := e.svc.CreateTopic(chairCtx, c.Slug, "NLP")
	_, _, _ = e.svc.Invite(chairCtx, c.Slug, conference.ConfInviteInput{Role: conference.Pc, Invitees: []invitee{{Email: pc.Email}}})
	if _, err := e.svc.AcceptInvitation(pcCtx, e.lastEvent("conference.invitation_sent")["token"].(string)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.UpdateMember(chairCtx, c.Slug, pc.ID, conference.ConfMemberInput{Roles: []conference.ConfRole{conference.Pc}, MaxReviews: ptr(3), TopicIds: []uuid.UUID{topic.Id}}); err != nil {
		t.Fatal(err)
	}

	if _, err := e.svc.Clone(pcCtx, c.Slug, conference.ConfCloneInput{}); err != httpx.ErrForbidden {
		t.Fatalf("pc clone: %v", err)
	}
	base := conference.ConfCloneInput{Name: "ICAI May", Acronym: "ICAI-M", Slug: "icai-2027-apr", StartDate: date("2027-05-10"), EndDate: date("2027-05-12")}
	if _, err := e.svc.Clone(chairCtx, c.Slug, base); code(err) != "slug_taken" {
		t.Fatalf("slug taken: %v", err)
	}
	base.Slug = "Bad Slug"
	if _, err := e.svc.Clone(chairCtx, c.Slug, base); code(err) != "validation_failed" {
		t.Fatalf("bad slug: %v", err)
	}

	// site admin clones without committee: chairs copied, admin added as chair, PC not copied
	base.Slug = "icai-2027-may"
	may, err := e.svc.Clone(adminCtx, c.Slug, base)
	if err != nil {
		t.Fatal(err)
	}
	if may.Status != conference.Draft || may.SeriesName == nil || *may.SeriesName != "International Conference on AI" {
		t.Fatalf("clone summary: %+v", may)
	}
	srcSettings, _ := e.svc.GetSettings(chairCtx, c.Slug)
	if srcSettings.SeriesId == nil {
		t.Fatal("source should be attached to the new series")
	}
	ms, err := e.svc.GetSettings(chairCtx, may.Slug)
	if err != nil {
		t.Fatal(err)
	}
	// start moved 2027-04-10 -> 2027-05-10: 30 days
	wantSub := sub.AddDate(0, 0, 30)
	if ms.SubmissionDeadline == nil || !ms.SubmissionDeadline.Equal(wantSub) || ms.SubmissionDeadline.In(mustLoc("Europe/Istanbul")).Hour() != 23 {
		t.Fatalf("submission deadline %v, want %v", ms.SubmissionDeadline, wantSub)
	}
	if ms.NotificationDate.String() != "2027-03-31" || ms.EndDate.String() != "2027-05-12" || ms.ReviewersPerPaper != 4 || *ms.SeriesId != *srcSettings.SeriesId {
		t.Fatalf("clone settings: %+v", ms)
	}
	if len(ms.Tracks) != 1 || ms.Tracks[0].Name != "Main" || len(ms.Topics) != 1 || ms.Topics[0].Id == topic.Id {
		t.Fatalf("tracks/topics: %+v %+v", ms.Tracks, ms.Topics)
	}
	com, _ := e.svc.Committee(chairCtx, may.Slug)
	ids := map[uuid.UUID]bool{}
	for _, m := range com.Members {
		ids[m.User.Id] = true
	}
	if len(com.Members) != 2 || !ids[chair.ID] || !ids[admin.ID] {
		t.Fatalf("committee without copy: %+v", com.Members)
	}
	if ev := e.lastEvent("conference.cloned"); ev["copyTemplates"] != false || ev["newId"] != may.Id.String() {
		t.Fatalf("cloned event: %v", ev)
	}

	// chair clones with committee: PC copied with limits and remapped expertise
	base.Slug, base.CopyCommittee, base.CopyTemplates = "icai-2027-jun", true, true
	jun, err := e.svc.Clone(chairCtx, c.Slug, base)
	if err != nil {
		t.Fatal(err)
	}
	com, _ = e.svc.Committee(chairCtx, jun.Slug)
	js, _ := e.svc.GetSettings(chairCtx, jun.Slug)
	var pcMember *conference.ConfMember
	for i := range com.Members {
		if com.Members[i].User.Id == pc.ID {
			pcMember = &com.Members[i]
		}
	}
	if len(com.Members) != 2 || pcMember == nil || pcMember.MaxReviews == nil || *pcMember.MaxReviews != 3 ||
		len(pcMember.TopicIds) != 1 || pcMember.TopicIds[0] != js.Topics[0].Id {
		t.Fatalf("committee with copy: %+v", com.Members)
	}
	if e.lastEvent("conference.cloned")["copyTemplates"] != true {
		t.Fatal("copyTemplates flag lost")
	}
	series, _ := e.svc.AdminListSeries(adminCtx)
	if len(series) != 1 || series[0].EditionCount != 3 {
		t.Fatalf("series: %+v", series)
	}
}

func mustLoc(name string) *time.Location {
	l, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return l
}
