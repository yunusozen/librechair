package notification

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/librechair/librechair/internal/modules/identity"
	"github.com/librechair/librechair/internal/platform/auth"
	"github.com/librechair/librechair/internal/platform/authz"
	"github.com/librechair/librechair/internal/platform/config"
	"github.com/librechair/librechair/internal/platform/confinfo"
	"github.com/librechair/librechair/internal/platform/events"
	"github.com/librechair/librechair/internal/platform/httpx"
	"github.com/librechair/librechair/internal/platform/mailer"
	"github.com/librechair/librechair/internal/platform/queue"
	"github.com/librechair/librechair/internal/platform/reviewinfo"
	"github.com/librechair/librechair/internal/platform/subinfo"
	"github.com/librechair/librechair/internal/platform/testutil"
)

// world is an in-memory conference whose rows also exist in the database (for foreign keys).
type world struct {
	t       *testing.T
	pool    *pgxpool.Pool
	svc     *Service
	conf    confinfo.Conference
	subs    []subinfo.Submission
	users   map[uuid.UUID]identity.PublicUser
	members []confinfo.Member
	pending []uuid.UUID
	reviews map[uuid.UUID][]reviewinfo.AuthorReview
	// conflicts: submissions each user is conflicted with (reviewinfo.ConflictedSubmissionIDs)
	conflicts map[uuid.UUID][]uuid.UUID
	chair     context.Context
	mail      *captureMailer
}

type captureMailer struct{ sent []mailer.Message }

func (m *captureMailer) Send(_ context.Context, msg mailer.Message) error {
	m.sent = append(m.sent, msg)
	return nil
}

func newWorld(t *testing.T) *world {
	pool := testutil.DB(t)
	w := &world{t: t, pool: pool, users: map[uuid.UUID]identity.PublicUser{}, reviews: map[uuid.UUID][]reviewinfo.AuthorReview{},
		conflicts: map[uuid.UUID][]uuid.UUID{}, mail: &captureMailer{}}
	cr := time.Date(2027, 5, 3, 20, 59, 0, 0, time.UTC)
	w.conf = confinfo.Conference{ID: uuid.New(), Slug: "icai-2027", Name: "International Conference on AI", Acronym: "ICAI 2027",
		Timezone: "Europe/Istanbul", AuthorsSeeReviews: true, CameraReadyDeadline: &cr}
	w.exec(`INSERT INTO conferences (id, name, acronym, slug) VALUES ($1, $2, $3, $4)`, w.conf.ID, w.conf.Name, w.conf.Acronym, w.conf.Slug)
	q := queue.New()
	bus := events.NewBus(q)
	w.svc = NewService(pool, q, w.mail, config.Config{SiteName: "LibreChair", SiteURL: "http://site"})
	NewModule(w.svc, q, bus)
	if err := q.Build(pool, false, nil); err != nil {
		t.Fatal(err)
	}
	w.svc.SetDeps(Deps{Conferences: confDir{w}, Resolver: resolver{w}, Submissions: subDir{w}, People: people{w}})
	w.svc.SetReviews(reviewFake{w})
	chair := w.user("chair@example.org", "Cem", "Chair")
	w.members = append(w.members, confinfo.Member{UserID: chair.ID, FirstName: "Cem", LastName: "Chair", Email: chair.Email, IsChair: true, IsPC: true})
	w.chair = auth.WithUser(context.Background(), &auth.User{ID: chair.ID, Email: chair.Email, EmailVerified: true})
	return w
}

func (w *world) exec(sql string, args ...any) {
	w.t.Helper()
	if _, err := w.pool.Exec(context.Background(), sql, args...); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) count(sql string, args ...any) int {
	w.t.Helper()
	var n int
	if err := w.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

func (w *world) user(email, first, last string) identity.PublicUser {
	u := identity.PublicUser{ID: uuid.New(), Email: email, FirstName: first, LastName: last}
	w.exec(`INSERT INTO users (id, email, password_hash, first_name, last_name) VALUES ($1, $2, 'x', $3, $4)`, u.ID, email, first, last)
	w.users[u.ID] = u
	return u
}

func author(first, last, email string, corresponding, presenter bool) subinfo.Author {
	return subinfo.Author{ID: uuid.New(), FirstName: first, LastName: last, Email: email, IsCorresponding: corresponding, IsPresenter: presenter}
}

func (w *world) sub(status string, submitter uuid.UUID, authors ...subinfo.Author) subinfo.Submission {
	s := subinfo.Submission{ID: uuid.New(), ConferenceID: w.conf.ID, Number: len(w.subs) + 1, Title: "Paper " + status,
		Status: status, SubmitterID: submitter, Authors: authors}
	if status == "accepted" || status == "rejected" {
		s.NotifiedStatus = status // decided papers of the fixture are notified (bulk audiences use NotifiedStatus)
	}
	w.exec(`INSERT INTO submissions (id, conference_id, number, title, abstract, submitter_id, status) VALUES ($1, $2, $3, $4, '', $5, $6)`,
		s.ID, s.ConferenceID, s.Number, s.Title, submitter, status)
	w.subs = append(w.subs, s)
	return s
}

type confDir struct{ w *world }

func (d confDir) BySlug(_ context.Context, slug string) (confinfo.Conference, error) {
	if slug != d.w.conf.Slug {
		return confinfo.Conference{}, httpx.ErrNotFound
	}
	return d.w.conf, nil
}
func (d confDir) ByID(_ context.Context, id uuid.UUID) (confinfo.Conference, error) {
	if id != d.w.conf.ID {
		return confinfo.Conference{}, httpx.ErrNotFound
	}
	return d.w.conf, nil
}
func (d confDir) ChairEmails(context.Context, uuid.UUID) ([]string, error) { return nil, nil }
func (d confDir) CommitteeMembers(context.Context, uuid.UUID) ([]confinfo.Member, error) {
	return d.w.members, nil
}

type resolver struct{ w *world }

func (r resolver) Resolve(ctx context.Context, slug string) (authz.Roles, error) {
	if slug != r.w.conf.Slug {
		return authz.Roles{}, httpx.ErrNotFound
	}
	u := auth.UserFrom(ctx)
	for _, m := range r.w.members {
		if u != nil && m.UserID == u.ID {
			return authz.Roles{ConferenceID: r.w.conf.ID, IsChair: m.IsChair, IsPC: m.IsPC || m.IsChair}, nil
		}
	}
	return authz.Roles{ConferenceID: r.w.conf.ID}, nil
}

type subDir struct{ w *world }

func (d subDir) ByConference(context.Context, uuid.UUID) ([]subinfo.Submission, error) {
	return d.w.subs, nil
}
func (d subDir) ByID(_ context.Context, id uuid.UUID) (subinfo.Submission, error) {
	for _, s := range d.w.subs {
		if s.ID == id {
			return s, nil
		}
	}
	return subinfo.Submission{}, httpx.ErrNotFound
}
func (d subDir) OpenFile(context.Context, uuid.UUID, uuid.UUID) (subinfo.File, io.ReadCloser, error) {
	return subinfo.File{}, nil, httpx.ErrNotFound
}

type people struct{ w *world }

func (p people) UsersByIDs(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.PublicUser, error) {
	out := map[uuid.UUID]identity.PublicUser{}
	for _, id := range ids {
		if u, ok := p.w.users[id]; ok {
			out[id] = u
		}
	}
	return out, nil
}

type reviewFake struct{ w *world }

func (r reviewFake) ForAuthors(_ context.Context, id uuid.UUID) ([]reviewinfo.AuthorReview, error) {
	return r.w.reviews[id], nil
}
func (r reviewFake) PendingReviewerIDs(context.Context, uuid.UUID) ([]uuid.UUID, error) {
	return r.w.pending, nil
}
func (r reviewFake) ConflictedSubmissionIDs(_ context.Context, _ uuid.UUID, userID uuid.UUID) ([]uuid.UUID, error) {
	return r.w.conflicts[userID], nil
}
