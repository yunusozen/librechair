// Package submission: paper submissions, authors, private file versions (paper, supplementary,
// camera-ready) and withdrawal. Conference data comes from confinfo.Directory, roles from
// authz.Resolver and people from the identity module; this module only touches its own tables.
package submission

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/librechair/librechair/internal/modules/identity"
	"github.com/librechair/librechair/internal/modules/submission/db"
	"github.com/librechair/librechair/internal/platform/auth"
	"github.com/librechair/librechair/internal/platform/authz"
	"github.com/librechair/librechair/internal/platform/confinfo"
	pdb "github.com/librechair/librechair/internal/platform/db"
	"github.com/librechair/librechair/internal/platform/events"
	"github.com/librechair/librechair/internal/platform/httpx"
	"github.com/librechair/librechair/internal/platform/storage"
)

const (
	statusSubmitted = "submitted"
	statusAccepted  = "accepted"

	kindPaper         = "paper"
	kindSupplementary = "supplementary"
	kindCameraReady   = "camera_ready"

	maxAuthors     = 20
	maxKeywords    = 10
	maxKeywordLen  = 100
	maxNameLen     = 200
	maxCountryLen  = 100
	uploadSlackMB  = 1
	bytesPerMB     = 1 << 20
	defaultMaxUpMB = 20
)

var (
	errClosed            = httpx.NewError(http.StatusConflict, "submissions_closed", "Submissions for this conference are closed.")
	errNotEditable       = httpx.NewError(http.StatusConflict, "not_editable", "This submission can no longer be changed.")
	errNotWithdrawable   = httpx.NewError(http.StatusConflict, "not_withdrawable", "Only submissions that are still under consideration can be withdrawn.")
	errNoSupplementary   = httpx.NewError(http.StatusConflict, "supplementary_not_allowed", "This conference does not accept supplementary material.")
	errNotAccepted       = httpx.NewError(http.StatusConflict, "not_accepted", "A camera-ready version can only be uploaded for accepted papers.")
	errCameraReadyClosed = httpx.NewError(http.StatusConflict, "camera_ready_closed", "Camera-ready uploads are not open for this conference.")
	errNotPresented      = httpx.NewError(http.StatusConflict, "not_presented", "A camera-ready version can only be uploaded after the paper has been presented at the conference.")
)

// cameraReadyNeedsPresented: TEMPORARY switch. With CAMERA_READY_REQUIRES_PRESENTED=true, accepted
// papers may only upload their camera-ready version once the chairs marked them as presented
// (for a conference that collects camera-ready versions after the event). Unset it to restore the rule.
func cameraReadyNeedsPresented() bool {
	return os.Getenv("CAMERA_READY_REQUIRES_PRESENTED") == "true"
}

// cameraReadyAllowed: the presentation requirement (when enabled) is met.
func cameraReadyAllowed(sub db.Submission) bool {
	return !cameraReadyNeedsPresented() || sub.Presented
}

// People is what this module needs from the identity module.
type People interface {
	UserByEmail(ctx context.Context, email string) (identity.PublicUser, error)
	UsersByIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.PublicUser, error)
}

type Service struct {
	pool      *pgxpool.Pool
	q         *db.Queries
	bus       *events.Bus
	confs     confinfo.Directory
	roles     authz.Resolver
	people    People
	store     storage.Storage
	conflicts ConflictChecker // optional (nil: only authorship counts)
	now       func() time.Time
}

func NewService(pool *pgxpool.Pool, bus *events.Bus, confs confinfo.Directory, roles authz.Resolver, people People, store storage.Storage) *Service {
	return &Service{pool: pool, q: db.New(pool), bus: bus, confs: confs, roles: roles, people: people, store: store, now: time.Now}
}

// SetClock overrides the time source (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// Upload is one uploaded file part.
type Upload struct {
	Name string    // original file name as sent by the browser
	Size int64     // bytes, as reported by the multipart parser
	Body io.Reader // file content
}

// ---------- access ----------

// viewer is the caller's relation to one submission.
type viewer struct {
	user     *auth.User
	isAuthor bool
	isChair  bool
}

type loaded struct {
	sub  db.Submission
	conf confinfo.Conference
	v    viewer
}

// load fetches a submission the caller may read (authors and chairs). Anyone else gets 404 so
// that the existence of a submission is not revealed.
func (s *Service) load(ctx context.Context, id uuid.UUID) (loaded, error) {
	u, err := auth.Require(ctx)
	if err != nil {
		return loaded{}, err
	}
	sub, err := s.q.GetSubmission(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return loaded{}, httpx.ErrNotFound
	}
	if err != nil {
		return loaded{}, err
	}
	return s.access(ctx, u, sub)
}

func (s *Service) access(ctx context.Context, u *auth.User, sub db.Submission) (loaded, error) {
	conf, err := s.confs.ByID(ctx, sub.ConferenceID)
	if err != nil {
		return loaded{}, err
	}
	v := viewer{user: u, isAuthor: sub.SubmitterID == u.ID}
	if !v.isAuthor {
		if v.isAuthor, err = s.q.IsListedAuthor(ctx, db.IsListedAuthorParams{SubmissionID: sub.ID, UserID: u.ID, Email: u.Email}); err != nil {
			return loaded{}, err
		}
	}
	roles, err := s.roles.Resolve(ctx, conf.Slug)
	switch {
	case errors.Is(err, httpx.ErrNotFound):
		// conference hidden from this user (draft): no conference role, author access still applies
	case err != nil:
		return loaded{}, err
	default:
		v.isChair = roles.IsChair
	}
	if !v.isAuthor && !v.isChair {
		return loaded{}, httpx.ErrNotFound
	}
	return loaded{sub: sub, conf: conf, v: v}, nil
}

// requireAuthor fails for readers who are not authors (chairs): 403, since they can see it.
func (l loaded) requireAuthor() error {
	if !l.v.isAuthor {
		return httpx.ErrForbidden
	}
	return nil
}

// chairView: the caller sees the chairs' view of this submission (recorded decision and note).
// A chair who is an author of the paper is treated as an author for it.
func (v viewer) chairView() bool { return v.isChair && !v.isAuthor }

// permissions are derived from the authors' view (the notified decision) only, so that a decision
// recorded but not yet notified (e.g. a desk reject while the call is open) cannot be inferred.
func (s *Service) permissions(l loaded) SubPermissions {
	now := s.now()
	editable := l.v.isAuthor && authorEditable(l.sub) && l.conf.SubmissionOpen(now)
	return SubPermissions{
		CanEdit:                      editable,
		CanUploadPaper:               editable,
		CanUploadSupplementary:       editable && l.conf.AllowSupplementary,
		CanUploadCameraReady:         l.v.isAuthor && notifiedAccepted(l.sub) && l.conf.CameraReadyOpen(now) && cameraReadyAllowed(l.sub),
		CameraReadyNeedsPresentation: cameraReadyNeedsPresented(),
		CanWithdraw:                  l.v.isAuthor && withdrawable(l.sub),
	}
}

// withdrawable: authors may withdraw until a decision was notified. A decision recorded but not yet
// notified does not block withdrawal, so refusing cannot reveal it.
func withdrawable(sub db.Submission) bool {
	return sub.Status != statusWithdrawn && !sub.NotifiedStatus.Valid
}

// isChairOf reports whether the caller chairs the conference slug (false when it is hidden from them).
func (s *Service) isChairOf(ctx context.Context, slug string) (bool, error) {
	roles, err := s.roles.Resolve(ctx, slug)
	if errors.Is(err, httpx.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return roles.IsChair, nil
}

// ---------- settings ----------

func (s *Service) Settings(ctx context.Context, slug string) (SubSettings, error) {
	if _, err := s.roles.Resolve(ctx, slug); err != nil { // hides drafts from outsiders
		return SubSettings{}, err
	}
	c, err := s.confs.BySlug(ctx, slug)
	if err != nil {
		return SubSettings{}, err
	}
	return SubSettings{
		ConferenceId: c.ID, Slug: c.Slug, Name: c.Name, Acronym: c.Acronym, Status: c.Status, Timezone: c.Timezone,
		SubmissionDeadline: c.SubmissionDeadline, IsOpen: c.SubmissionOpen(s.now()), BlindReview: SubSettingsBlindReview(c.BlindReview),
		MaxUploadMb: maxUploadMB(c), AllowSupplementary: c.AllowSupplementary, Tracks: named(c.Tracks), Topics: named(c.Topics),
	}, nil
}

func named(items []confinfo.Item) []SubNamed {
	out := make([]SubNamed, 0, len(items))
	for _, it := range items {
		out = append(out, SubNamed{Id: it.ID, Name: it.Name})
	}
	return out
}

func maxUploadMB(c confinfo.Conference) int {
	if c.MaxUploadMB <= 0 {
		return defaultMaxUpMB
	}
	return c.MaxUploadMB
}

// maxBodyBytes is the request body limit for uploads to c: the file limit plus slack for the other parts.
func maxBodyBytes(c confinfo.Conference) int64 {
	return int64(maxUploadMB(c)+uploadSlackMB) * bytesPerMB
}

// ---------- create ----------

// openConference resolves slug for a signed-in user and checks that submissions are open.
func (s *Service) openConference(ctx context.Context, slug string) (*auth.User, confinfo.Conference, error) {
	u, err := auth.Require(ctx)
	if err != nil {
		return nil, confinfo.Conference{}, err
	}
	if _, err := s.roles.Resolve(ctx, slug); err != nil {
		return nil, confinfo.Conference{}, err
	}
	c, err := s.confs.BySlug(ctx, slug)
	if err != nil {
		return nil, confinfo.Conference{}, err
	}
	if !c.SubmissionOpen(s.now()) { // applies to chairs too
		return nil, confinfo.Conference{}, errClosed
	}
	return u, c, nil
}

// CreateLimit checks that the caller may submit to slug and returns the request body limit,
// so the handler can reject oversized bodies before reading them.
func (s *Service) CreateLimit(ctx context.Context, slug string) (int64, error) {
	_, c, err := s.openConference(ctx, slug)
	if err != nil {
		return 0, err
	}
	return maxBodyBytes(c), nil
}

type authorRow struct {
	in     SubAuthorInput
	userID uuid.NullUUID
}

func (s *Service) Create(ctx context.Context, slug string, in SubInput, paper *Upload) (SubDetail, error) {
	u, c, err := s.openConference(ctx, slug)
	if err != nil {
		return SubDetail{}, err
	}
	clean, fields := validateInput(in, c)
	var file checkedFile
	if paper == nil {
		fields["paper"] = "Please attach your paper as a PDF file."
	} else if file, err = checkFile(paper, kindPaper, c, "paper"); err != nil {
		var ve *httpx.Error
		if !errors.As(err, &ve) || ve.Fields == nil {
			return SubDetail{}, err
		}
		for k, v := range ve.Fields {
			fields[k] = v
		}
	}
	if len(fields) > 0 {
		return SubDetail{}, httpx.Validation(fields)
	}
	authors, err := s.linkAuthors(ctx, clean.Authors)
	if err != nil {
		return SubDetail{}, err
	}

	id := uuid.New()
	var stored *storedFile
	err = pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.LockConferenceNumbering(ctx, c.ID); err != nil {
			return err
		}
		number, err := q.NextSubmissionNumber(ctx, c.ID)
		if err != nil {
			return err
		}
		sub, err := q.CreateSubmission(ctx, db.CreateSubmissionParams{
			ID: id, ConferenceID: c.ID, TrackID: nullID(clean.TrackId), Number: number,
			Title: clean.Title, Abstract: clean.Abstract, Keywords: clean.Keywords, SubmitterID: u.ID,
		})
		if err != nil {
			return err
		}
		if err := writeAuthorsAndTopics(ctx, q, id, authors, clean.TopicIds); err != nil {
			return err
		}
		f, err := s.storeFile(ctx, q, sub, kindPaper, file, u.ID, &stored)
		if err != nil {
			return err
		}
		recipients := recipientsOf(u.Email, authors)
		if err := s.bus.Publish(ctx, tx, events.SubmissionCreated{
			SubmissionID: id, ConferenceID: c.ID, ConferenceName: c.Name, Acronym: c.Acronym, Number: int(number),
			Title: sub.Title, AuthorNames: authorNamesIn(authors), SubmitterName: u.FullName(), Recipients: recipients,
		}); err != nil {
			return err
		}
		return s.bus.Publish(ctx, tx, events.PaperUploaded{
			SubmissionID: id, ConferenceID: c.ID, FileID: f.ID, Kind: kindPaper, Version: int(f.Version),
			Acronym: c.Acronym, Number: int(number), Title: sub.Title, Recipients: []string{},
		})
	})
	if err != nil {
		s.discard(stored)
		return SubDetail{}, err
	}
	return s.Get(ctx, id)
}

// linkAuthors sets user_id for authors whose email belongs to an account.
func (s *Service) linkAuthors(ctx context.Context, in []SubAuthorInput) ([]authorRow, error) {
	out := make([]authorRow, 0, len(in))
	for _, a := range in {
		r := authorRow{in: a}
		pu, err := s.people.UserByEmail(ctx, a.Email)
		switch {
		case err == nil:
			r.userID = uuid.NullUUID{UUID: pu.ID, Valid: true}
		case !errors.Is(err, httpx.ErrNotFound):
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

func writeAuthorsAndTopics(ctx context.Context, q *db.Queries, subID uuid.UUID, authors []authorRow, topics []uuid.UUID) error {
	if err := q.DeleteAuthors(ctx, subID); err != nil {
		return err
	}
	for i, a := range authors {
		if err := q.CreateAuthor(ctx, db.CreateAuthorParams{
			SubmissionID: subID, UserID: a.userID, FirstName: a.in.FirstName, LastName: a.in.LastName, Email: a.in.Email,
			Affiliation: a.in.Affiliation, Country: a.in.Country, IsCorresponding: a.in.IsCorresponding,
			IsPresenter: a.in.IsPresenter, Position: int16(i),
		}); err != nil {
			return err
		}
	}
	if err := q.DeleteSubmissionTopics(ctx, subID); err != nil {
		return err
	}
	for _, t := range topics {
		if err := q.AddSubmissionTopic(ctx, db.AddSubmissionTopicParams{SubmissionID: subID, TopicID: t}); err != nil {
			return err
		}
	}
	return nil
}

// ---------- validation ----------

func validEmail(e string) bool {
	a, err := mail.ParseAddress(e)
	return err == nil && a.Address == e && strings.Contains(e, "@")
}

func runes(s string) int { return utf8.RuneCountInString(s) }

// validateInput trims and normalizes in and returns per-field errors (keys as in the API docs).
func validateInput(in SubInput, c confinfo.Conference) (SubInput, map[string]string) {
	fields := map[string]string{}
	out := SubInput{Title: strings.TrimSpace(in.Title), Abstract: strings.TrimSpace(in.Abstract), TrackId: in.TrackId}

	switch n := runes(out.Title); {
	case n == 0:
		fields["title"] = "Please enter a title."
	case n < 5 || n > 300:
		fields["title"] = "The title must be between 5 and 300 characters."
	}
	switch n := runes(out.Abstract); {
	case n == 0:
		fields["abstract"] = "Please enter an abstract."
	case n < 50 || n > 5000:
		fields["abstract"] = "The abstract must be between 50 and 5000 characters."
	}

	seen := map[string]bool{}
	out.Keywords = []string{}
	for _, k := range in.Keywords {
		k = strings.Join(strings.Fields(k), " ")
		if k == "" || seen[strings.ToLower(k)] {
			continue
		}
		seen[strings.ToLower(k)] = true
		out.Keywords = append(out.Keywords, k)
		if runes(k) > maxKeywordLen {
			fields["keywords"] = "Each keyword can be at most 100 characters."
		}
	}
	if _, bad := fields["keywords"]; !bad && (len(out.Keywords) < 1 || len(out.Keywords) > maxKeywords) {
		fields["keywords"] = "Enter between 1 and 10 keywords."
	}

	switch {
	case len(c.Tracks) > 0 && in.TrackId == nil:
		fields["trackId"] = "Please choose a track."
	case in.TrackId != nil && !c.HasTrack(*in.TrackId):
		fields["trackId"] = "This track does not belong to the conference."
	}

	out.TopicIds = []uuid.UUID{}
	seenTopic := map[uuid.UUID]bool{}
	for _, t := range in.TopicIds {
		if !c.HasTopic(t) {
			fields["topicIds"] = "One of the selected topics does not belong to the conference."
			continue
		}
		if !seenTopic[t] {
			seenTopic[t] = true
			out.TopicIds = append(out.TopicIds, t)
		}
	}

	out.Authors, fields = validateAuthors(in.Authors, fields)
	return out, fields
}

func validateAuthors(in []SubAuthorInput, fields map[string]string) ([]SubAuthorInput, map[string]string) {
	if len(in) < 1 || len(in) > maxAuthors {
		fields["authors"] = "List between 1 and 20 authors."
		if len(in) > maxAuthors {
			return nil, fields
		}
	}
	trim := strings.TrimSpace
	out := make([]SubAuthorInput, 0, len(in))
	emails := map[string]int{}
	corresponding := false
	for i, a := range in {
		key := func(f string) string { return "authors." + strconv.Itoa(i) + "." + f }
		a.FirstName, a.LastName, a.Affiliation, a.Country = trim(a.FirstName), trim(a.LastName), trim(a.Affiliation), trim(a.Country)
		a.Email = strings.ToLower(trim(a.Email))
		for f, v := range map[string]string{"firstName": a.FirstName, "lastName": a.LastName, "affiliation": a.Affiliation} {
			switch {
			case v == "":
				fields[key(f)] = "This field is required."
			case runes(v) > maxNameLen:
				fields[key(f)] = "This is too long (at most 200 characters)."
			}
		}
		if runes(a.Country) > maxCountryLen {
			fields[key("country")] = "This is too long (at most 100 characters)."
		}
		switch prev, dup := emails[a.Email]; {
		case a.Email == "":
			fields[key("email")] = "This field is required."
		case !validEmail(a.Email):
			fields[key("email")] = "Enter a valid email address."
		case dup:
			fields[key("email")] = "This email is already used by author " + strconv.Itoa(prev+1) + "."
		default:
			emails[a.Email] = i
		}
		corresponding = corresponding || a.IsCorresponding
		out = append(out, a)
	}
	if len(in) > 0 && !corresponding {
		fields["authors"] = "Mark at least one author as corresponding author."
	}
	return out, fields
}

// ---------- read ----------

func (s *Service) Get(ctx context.Context, id uuid.UUID) (SubDetail, error) {
	l, err := s.load(ctx, id)
	if err != nil {
		return SubDetail{}, err
	}
	return s.detail(ctx, l)
}

func (s *Service) detail(ctx context.Context, l loaded) (SubDetail, error) {
	sub, c := l.sub, l.conf
	authors, err := s.q.ListAuthors(ctx, []uuid.UUID{sub.ID})
	if err != nil {
		return SubDetail{}, err
	}
	topicIDs, err := s.q.ListSubmissionTopicIDs(ctx, sub.ID)
	if err != nil {
		return SubDetail{}, err
	}
	files, err := s.q.ListFiles(ctx, sub.ID)
	if err != nil {
		return SubDetail{}, err
	}
	out := SubDetail{
		Id: sub.ID, ConferenceId: c.ID, ConferenceSlug: c.Slug, ConferenceAcronym: c.Acronym, ConferenceName: c.Name,
		Timezone: c.Timezone, SubmissionDeadline: c.SubmissionDeadline, CameraReadyDeadline: c.CameraReadyDeadline,
		Number: int(sub.Number), Title: sub.Title, Abstract: sub.Abstract, Keywords: nonNil(sub.Keywords),
		Topics: []SubNamed{}, Authors: make([]SubAuthor, 0, len(authors)),
		Files: make([]SubFile, 0, len(files)), Permissions: s.permissions(l), ViewerIsChair: l.v.isChair, ViewerIsAuthor: l.v.isAuthor,
		MaxUploadMb: c.MaxUploadMB, AllowSupplementary: c.AllowSupplementary, BlindReview: SubDetailBlindReview(c.BlindReview),
		CreatedAt: sub.CreatedAt, UpdatedAt: sub.UpdatedAt,
	}
	// Authors (including a chair who is an author of this paper) see the decision only once
	// notified (and the notified one if it changed since).
	chairView := l.v.chairView()
	if chairView {
		// a chair with a stored conflict of interest also gets the authors' view of the decision
		stored, err := s.storedConflicts(ctx, c, l.v.user)
		if err != nil {
			return SubDetail{}, err
		}
		chairView = !stored[sub.ID]
	}
	status, note := shown(sub, chairView)
	out.Status, out.DecisionNote = SubStatus(status), note
	presented := sub.Presented && (chairView || notifiedAccepted(sub))
	out.Presented = &presented
	if chairView || sub.NotifiedStatus.Valid {
		out.DecisionNotifiedAt = sub.DecisionNotifiedAt
	}
	if sub.TrackID.Valid {
		for _, t := range c.Tracks {
			if t.ID == sub.TrackID.UUID {
				out.Track = &SubNamed{Id: t.ID, Name: t.Name}
			}
		}
	}
	for _, t := range c.Topics { // conference order
		for _, id := range topicIDs {
			if id == t.ID {
				out.Topics = append(out.Topics, SubNamed{Id: t.ID, Name: t.Name})
			}
		}
	}
	for _, a := range authors {
		has := a.UserID.Valid
		if !has {
			_, err := s.people.UserByEmail(ctx, a.Email)
			switch {
			case err == nil:
				has = true
			case !errors.Is(err, httpx.ErrNotFound):
				return SubDetail{}, err
			}
		}
		out.Authors = append(out.Authors, SubAuthor{
			Id: a.ID, Position: int(a.Position), HasAccount: has, FirstName: a.FirstName, LastName: a.LastName,
			Email: a.Email, Affiliation: a.Affiliation, Country: a.Country, IsCorresponding: a.IsCorresponding, IsPresenter: a.IsPresenter,
		})
	}
	for _, f := range files {
		out.Files = append(out.Files, toFile(f))
	}
	return out, nil
}

func toFile(f db.SubmissionFile) SubFile {
	return SubFile{Id: f.ID, Kind: SubFileKind(f.Kind), OriginalName: f.OriginalName, ContentType: f.ContentType,
		SizeBytes: f.SizeBytes, Version: int(f.Version), UploadedAt: f.UploadedAt}
}

func (s *Service) ListMine(ctx context.Context) ([]SubSummary, error) {
	u, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	subs, err := s.q.ListMySubmissions(ctx, db.ListMySubmissionsParams{UserID: u.ID, Email: u.Email})
	if err != nil {
		return nil, err
	}
	return s.summaries(ctx, u, subs, nil, false, nil)
}

func (s *Service) ChairList(ctx context.Context, slug string, status *SubStatus) ([]SubSummary, error) {
	u, _, err := authz.RequireChair(ctx, s.roles, slug)
	if err != nil {
		return nil, err
	}
	c, err := s.confs.BySlug(ctx, slug)
	if err != nil {
		return nil, err
	}
	var st pgtype.Text
	if status != nil {
		if !status.Valid() {
			return nil, httpx.BadRequest("Unknown status filter.")
		}
		st = pgtype.Text{String: string(*status), Valid: true}
	}
	subs, err := s.q.ListConferenceSubmissions(ctx, db.ListConferenceSubmissionsParams{ConferenceID: c.ID, Status: st})
	if err != nil {
		return nil, err
	}
	stored, err := s.storedConflicts(ctx, c, u)
	if err != nil {
		return nil, err
	}
	return s.summaries(ctx, u, subs, map[uuid.UUID]confinfo.Conference{c.ID: c}, true, stored)
}

// summaries converts subs for u; with chair the caller chairs every conference involved, otherwise the
// chair role is resolved per conference. Authors (including chairs on their own papers) see the
// notified decision only, as do chairs on papers listed in conflicted (stored conflicts).
func (s *Service) summaries(ctx context.Context, u *auth.User, subs []db.Submission, confs map[uuid.UUID]confinfo.Conference, chair bool,
	conflicted map[uuid.UUID]bool) ([]SubSummary, error) {
	out := make([]SubSummary, 0, len(subs))
	if len(subs) == 0 {
		return out, nil
	}
	if confs == nil {
		confs = map[uuid.UUID]confinfo.Conference{}
	}
	ids := make([]uuid.UUID, 0, len(subs))
	for _, sub := range subs {
		ids = append(ids, sub.ID)
	}
	authors, err := s.q.ListAuthors(ctx, ids)
	if err != nil {
		return nil, err
	}
	names := map[uuid.UUID][]string{}
	for _, a := range authors {
		names[a.SubmissionID] = append(names[a.SubmissionID], fullName(a.FirstName, a.LastName))
	}
	withPaper, err := s.q.SubmissionsWithPaper(ctx, ids)
	if err != nil {
		return nil, err
	}
	hasPaper := map[uuid.UUID]bool{}
	for _, id := range withPaper {
		hasPaper[id] = true
	}
	withCR, err := s.q.SubmissionsWithCameraReady(ctx, ids)
	if err != nil {
		return nil, err
	}
	hasCR := map[uuid.UUID]bool{}
	for _, id := range withCR {
		hasCR[id] = true
	}
	chairOf := map[uuid.UUID]bool{}
	for _, sub := range subs {
		c, ok := confs[sub.ConferenceID]
		if !ok {
			if c, err = s.confs.ByID(ctx, sub.ConferenceID); err != nil {
				return nil, err
			}
			confs[sub.ConferenceID] = c
		}
		isChair, ok := chairOf[c.ID]
		if !ok {
			if isChair = chair; !isChair {
				if isChair, err = s.isChairOf(ctx, c.Slug); err != nil {
					return nil, err
				}
			}
			chairOf[c.ID] = isChair
		}
		chairSees := isChair && !conflicted[sub.ID] && !isAuthorOf(u, sub, authors)
		status, _ := shown(sub, chairSees)
		sum := SubSummary{
			Id: sub.ID, ConferenceSlug: c.Slug, ConferenceAcronym: c.Acronym, Number: int(sub.Number), Title: sub.Title,
			AuthorNames: strings.Join(names[sub.ID], ", "), Status: SubStatus(status), HasPaper: hasPaper[sub.ID],
			CreatedAt: sub.CreatedAt, UpdatedAt: sub.UpdatedAt,
		}
		if chairSees && sub.Status == statusAccepted {
			presented, cr := sub.Presented, hasCR[sub.ID]
			sum.Presented, sum.HasCameraReady = &presented, &cr
		}
		if sub.TrackID.Valid {
			for _, t := range c.Tracks {
				if t.ID == sub.TrackID.UUID {
					sum.TrackName = &t.Name
				}
			}
		}
		out = append(out, sum)
	}
	return out, nil
}

// ---------- update / withdraw ----------

func (s *Service) Update(ctx context.Context, id uuid.UUID, in SubInput) (SubDetail, error) {
	l, err := s.load(ctx, id)
	if err != nil {
		return SubDetail{}, err
	}
	if err := l.requireAuthor(); err != nil {
		return SubDetail{}, err
	}
	if err := s.checkEditable(l); err != nil {
		return SubDetail{}, err
	}
	clean, fields := validateInput(in, l.conf)
	if len(fields) > 0 {
		return SubDetail{}, httpx.Validation(fields)
	}
	authors, err := s.linkAuthors(ctx, clean.Authors)
	if err != nil {
		return SubDetail{}, err
	}
	err = pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		cur, err := q.GetSubmissionForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if !authorEditable(cur) {
			return errNotEditable
		}
		sub, err := q.UpdateSubmission(ctx, db.UpdateSubmissionParams{
			ID: id, Title: clean.Title, Abstract: clean.Abstract, Keywords: clean.Keywords, TrackID: nullID(clean.TrackId),
		})
		if err != nil {
			return err
		}
		if err := writeAuthorsAndTopics(ctx, q, id, authors, clean.TopicIds); err != nil {
			return err
		}
		recipients, err := s.recipients(ctx, sub.SubmitterID, authors)
		if err != nil {
			return err
		}
		return s.bus.Publish(ctx, tx, events.SubmissionUpdated{
			SubmissionID: id, ConferenceID: l.conf.ID, Acronym: l.conf.Acronym, Number: int(sub.Number), Title: sub.Title, Recipients: recipients,
		})
	})
	if err != nil {
		return SubDetail{}, err
	}
	return s.Get(ctx, id)
}

// authorEditable: from the authors' perspective the paper is still under consideration (not
// withdrawn, no decision notified). A decision recorded but not notified does not block changes,
// so refusing cannot reveal it; the recorded decision stays as it is.
func authorEditable(sub db.Submission) bool {
	status, _ := authorView(sub)
	return status == statusSubmitted
}

// checkEditable: metadata and paper/supplementary changes need the paper under consideration (as the
// authors see it) and an open call.
func (s *Service) checkEditable(l loaded) error {
	if !authorEditable(l.sub) {
		return errNotEditable
	}
	if !l.conf.SubmissionOpen(s.now()) {
		return errClosed
	}
	return nil
}

func (s *Service) Withdraw(ctx context.Context, id uuid.UUID) (SubDetail, error) {
	l, err := s.load(ctx, id)
	if err != nil {
		return SubDetail{}, err
	}
	if err := l.requireAuthor(); err != nil {
		return SubDetail{}, err
	}
	if !withdrawable(l.sub) {
		return SubDetail{}, errNotWithdrawable
	}
	chairs, err := s.confs.ChairEmails(ctx, l.conf.ID)
	if err != nil {
		return SubDetail{}, err
	}
	err = pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		sub, err := q.WithdrawSubmission(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotWithdrawable
		}
		if err != nil {
			return err
		}
		recipients, err := s.storedRecipients(ctx, q, sub)
		if err != nil {
			return err
		}
		return s.bus.Publish(ctx, tx, events.SubmissionWithdrawn{
			SubmissionID: id, ConferenceID: l.conf.ID, Acronym: l.conf.Acronym, Number: int(sub.Number), Title: sub.Title,
			Recipients: recipients, ChairEmails: nonNil(chairs),
		})
	})
	if err != nil {
		return SubDetail{}, err
	}
	return s.Get(ctx, id)
}

// ---------- recipients ----------

func fullName(first, last string) string { return strings.TrimSpace(first + " " + last) }

func authorNamesIn(authors []authorRow) string {
	names := make([]string, 0, len(authors))
	for _, a := range authors {
		names = append(names, fullName(a.in.FirstName, a.in.LastName))
	}
	return strings.Join(names, ", ")
}

// recipientsOf returns the submitter and the corresponding authors, de-duplicated case-insensitively.
func recipientsOf(submitter string, authors []authorRow) []string {
	emails := []string{submitter}
	for _, a := range authors {
		if a.in.IsCorresponding {
			emails = append(emails, a.in.Email)
		}
	}
	return dedupe(emails)
}

func dedupe(emails []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, e := range emails {
		k := strings.ToLower(strings.TrimSpace(e))
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, e)
	}
	return out
}

func (s *Service) submitterEmail(ctx context.Context, id uuid.UUID) (string, error) {
	users, err := s.people.UsersByIDs(ctx, []uuid.UUID{id})
	if err != nil {
		return "", err
	}
	return users[id].Email, nil // empty if the account is gone; dedupe drops it
}

func (s *Service) recipients(ctx context.Context, submitterID uuid.UUID, authors []authorRow) ([]string, error) {
	email, err := s.submitterEmail(ctx, submitterID)
	if err != nil {
		return nil, err
	}
	return recipientsOf(email, authors), nil
}

// storedRecipients computes recipients from the authors currently stored for sub.
func (s *Service) storedRecipients(ctx context.Context, q *db.Queries, sub db.Submission) ([]string, error) {
	rows, err := q.ListAuthors(ctx, []uuid.UUID{sub.ID})
	if err != nil {
		return nil, err
	}
	authors := make([]authorRow, 0, len(rows))
	for _, a := range rows {
		authors = append(authors, authorRow{in: SubAuthorInput{Email: a.Email, IsCorresponding: a.IsCorresponding}})
	}
	return s.recipients(ctx, sub.SubmitterID, authors)
}

// ---------- helpers ----------

func nullID(id *uuid.UUID) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: *id, Valid: true}
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
