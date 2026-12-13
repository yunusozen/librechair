// Package review: bidding, conflicts of interest, reviewer assignment (manual and automatic),
// reviews, PC discussion and reminders. Conferences come from confinfo.Directory, submissions from
// subinfo.Directory and roles from authz.Resolver; this module only touches its own tables
// (bids, conflicts, conflict_dismissals, review_assignments, reviews, discussion_comments).
package review

import (
	"context"
	"errors"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/librechair/librechair/internal/modules/identity"
	"github.com/librechair/librechair/internal/modules/review/db"
	"github.com/librechair/librechair/internal/platform/aiinfo"
	"github.com/librechair/librechair/internal/platform/auth"
	"github.com/librechair/librechair/internal/platform/authz"
	"github.com/librechair/librechair/internal/platform/confinfo"
	"github.com/librechair/librechair/internal/platform/events"
	"github.com/librechair/librechair/internal/platform/httpx"
	"github.com/librechair/librechair/internal/platform/subinfo"
)

const (
	subWithdrawn = "withdrawn"

	stPending   = "pending"
	stAccepted  = "accepted"
	stDeclined  = "declined"
	stCompleted = "completed"

	reviewDraft     = "draft"
	reviewSubmitted = "submitted"

	srcAuthor   = "author"
	srcReviewer = "reviewer"
	srcChair    = "chair"
	srcAuto     = "auto"

	blindDouble = "double"
)

var (
	errBiddingClosed   = httpx.NewError(http.StatusConflict, "bidding_closed", "Bidding is closed for this conference.")
	errConflict        = httpx.NewError(http.StatusConflict, "conflict", "This reviewer has a conflict of interest with the paper.")
	errMyConflict      = httpx.NewError(http.StatusConflict, "conflict", "You have a conflict of interest with this paper.")
	errAlreadyAssigned = httpx.NewError(http.StatusConflict, "already_assigned", "This reviewer is already assigned to the paper.")
	errReviewSubmitted = httpx.NewError(http.StatusConflict, "review_submitted", "The review for this paper has already been submitted.")
	errNotPending      = httpx.NewError(http.StatusConflict, "not_pending", "This assignment has already been answered.")
	errReviewClosed    = httpx.NewError(http.StatusConflict, "review_closed", "Reviews can no longer be changed.")
	errWithdrawn       = httpx.NewError(http.StatusConflict, "paper_withdrawn", "This paper has been withdrawn.")
	errNotEditable     = httpx.NewError(http.StatusConflict, "conflict_not_editable", "This conflict was set by the chairs or detected automatically and cannot be changed here.")
	errAuthorConflict  = httpx.NewError(http.StatusConflict, "author_conflict", "This person is an author of the paper; the conflict cannot be removed.")
	errDeclined        = httpx.NewError(http.StatusConflict, "assignment_declined", "The reviewer declined this assignment.")
	errChairConflict   = httpx.NewError(http.StatusForbidden, "conflict", "You have a conflict of interest with this paper.")
)

// People is what this module needs from the identity module.
type People interface {
	UsersByIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.PublicUser, error)
}

type Service struct {
	pool   *pgxpool.Pool
	q      *db.Queries
	bus    *events.Bus
	confs  confinfo.Directory
	subs   subinfo.Directory
	roles  authz.Resolver
	people People
	ai     aiinfo.Reader // optional (nil: no AI module wired)
	now    func() time.Time
}

func NewService(pool *pgxpool.Pool, bus *events.Bus, confs confinfo.Directory, subs subinfo.Directory, roles authz.Resolver, people People) *Service {
	return &Service{pool: pool, q: db.New(pool), bus: bus, confs: confs, subs: subs, roles: roles, people: people, now: time.Now}
}

// SetAIReader lets the workspace show AI analyses (summary and draft review).
func (s *Service) SetAIReader(r aiinfo.Reader) { s.ai = r }

// SetClock overrides the time source (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// ---------- access ----------

// confAccess is the caller's view of one conference.
type confAccess struct {
	user    *auth.User
	roles   authz.Roles
	conf    confinfo.Conference
	members []confinfo.Member
}

func (c confAccess) member(id uuid.UUID) (confinfo.Member, bool) {
	for _, m := range c.members {
		if m.UserID == id {
			return m, true
		}
	}
	return confinfo.Member{}, false
}

func (s *Service) access(ctx context.Context, slug string, chair bool) (confAccess, error) {
	var (
		u     *auth.User
		roles authz.Roles
		err   error
	)
	if chair {
		u, roles, err = authz.RequireChair(ctx, s.roles, slug)
	} else {
		u, roles, err = authz.RequirePC(ctx, s.roles, slug)
	}
	if err != nil {
		return confAccess{}, err
	}
	conf, err := s.confs.BySlug(ctx, slug)
	if err != nil {
		return confAccess{}, err
	}
	members, err := s.confs.CommitteeMembers(ctx, conf.ID)
	if err != nil {
		return confAccess{}, err
	}
	return confAccess{user: u, roles: roles, conf: conf, members: members}, nil
}

// submissionIn loads a submission and checks that it belongs to conf (404 otherwise).
func (s *Service) submissionIn(ctx context.Context, conf confinfo.Conference, id uuid.UUID) (subinfo.Submission, error) {
	sub, err := s.subs.ByID(ctx, id)
	if err != nil {
		return subinfo.Submission{}, err
	}
	if sub.ConferenceID != conf.ID {
		return subinfo.Submission{}, httpx.ErrNotFound
	}
	return sub, nil
}

// ---------- conflicts (pure) ----------

func norm(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// hardConflict: the user submitted the paper or is listed as an author (by account or email).
func hardConflict(sub subinfo.Submission, userID uuid.UUID, email string) bool {
	if sub.SubmitterID == userID {
		return true
	}
	e := norm(email)
	for _, a := range sub.Authors {
		if a.UserID.Valid && a.UserID.UUID == userID {
			return true
		}
		if e != "" && norm(a.Email) == e {
			return true
		}
	}
	return false
}

// affiliationMatch reports whether affiliation (non-empty) equals an author's affiliation.
//
// TEMPORARY: setting IGNORE_AFFILIATION_CONFLICTS=true disables the check (used for one conference
// where the whole committee shares an affiliation). Unset it to restore the rule.
func affiliationMatch(sub subinfo.Submission, affiliation string) bool {
	if os.Getenv("IGNORE_AFFILIATION_CONFLICTS") == "true" {
		return false
	}
	aff := norm(affiliation)
	if aff == "" {
		return false
	}
	for _, a := range sub.Authors {
		if norm(a.Affiliation) == aff {
			return true
		}
	}
	return false
}

// conflictInfo describes why a user is conflicted with a paper.
type conflictInfo struct {
	source string
	reason string
}

// conflictOf combines the computed author conflict with the stored one.
func conflictOf(sub subinfo.Submission, userID uuid.UUID, email string, stored map[uuid.UUID]db.Conflict) (conflictInfo, bool) {
	if hardConflict(sub, userID, email) {
		return conflictInfo{source: srcAuthor, reason: "Author of the paper"}, true
	}
	if c, ok := stored[userID]; ok {
		return conflictInfo{source: c.Source, reason: c.Reason}, true
	}
	return conflictInfo{}, false
}

// ---------- conference data ----------

// confData is everything this module stores for the submissions of one conference.
type confData struct {
	conf        confinfo.Conference
	subs        []subinfo.Submission // ordered by number; withdrawn excluded unless requested
	subByID     map[uuid.UUID]subinfo.Submission
	assignments map[uuid.UUID][]db.ReviewAssignment // by submission, creation order
	reviews     map[uuid.UUID]db.Review             // by assignment
	conflicts   map[uuid.UUID]map[uuid.UUID]db.Conflict
	bids        map[uuid.UUID]map[uuid.UUID]string
}

func (s *Service) loadConfData(ctx context.Context, conf confinfo.Conference, withWithdrawn bool) (*confData, error) {
	all, err := s.subs.ByConference(ctx, conf.ID)
	if err != nil {
		return nil, err
	}
	d := &confData{conf: conf, subByID: map[uuid.UUID]subinfo.Submission{}, assignments: map[uuid.UUID][]db.ReviewAssignment{},
		reviews: map[uuid.UUID]db.Review{}, conflicts: map[uuid.UUID]map[uuid.UUID]db.Conflict{}, bids: map[uuid.UUID]map[uuid.UUID]string{}}
	ids := []uuid.UUID{}
	for _, sub := range all {
		if sub.Status == subWithdrawn && !withWithdrawn {
			continue
		}
		d.subs = append(d.subs, sub)
		d.subByID[sub.ID] = sub
		ids = append(ids, sub.ID)
	}
	if err := s.fillPaperData(ctx, s.q, d, ids); err != nil {
		return nil, err
	}
	return d, nil
}

func (s *Service) fillPaperData(ctx context.Context, q *db.Queries, d *confData, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	as, err := q.ListAssignmentsBySubmissions(ctx, ids)
	if err != nil {
		return err
	}
	aIDs := make([]uuid.UUID, 0, len(as))
	for _, a := range as {
		d.assignments[a.SubmissionID] = append(d.assignments[a.SubmissionID], a)
		aIDs = append(aIDs, a.ID)
	}
	if len(aIDs) > 0 {
		rs, err := q.ListReviewsByAssignments(ctx, aIDs)
		if err != nil {
			return err
		}
		for _, r := range rs {
			d.reviews[r.AssignmentID] = r
		}
	}
	cs, err := q.ListConflictsBySubmissions(ctx, ids)
	if err != nil {
		return err
	}
	for _, c := range cs {
		if d.conflicts[c.SubmissionID] == nil {
			d.conflicts[c.SubmissionID] = map[uuid.UUID]db.Conflict{}
		}
		d.conflicts[c.SubmissionID][c.UserID] = c
	}
	bs, err := q.ListBidsBySubmissions(ctx, ids)
	if err != nil {
		return err
	}
	for _, b := range bs {
		if d.bids[b.SubmissionID] == nil {
			d.bids[b.SubmissionID] = map[uuid.UUID]string{}
		}
		d.bids[b.SubmissionID][b.ReviewerID] = b.Preference
	}
	return nil
}

// paperData loads the stored review data of a single submission.
func (s *Service) paperData(ctx context.Context, q *db.Queries, conf confinfo.Conference, sub subinfo.Submission) (*confData, error) {
	d := &confData{conf: conf, subs: []subinfo.Submission{sub}, subByID: map[uuid.UUID]subinfo.Submission{sub.ID: sub},
		assignments: map[uuid.UUID][]db.ReviewAssignment{}, reviews: map[uuid.UUID]db.Review{},
		conflicts: map[uuid.UUID]map[uuid.UUID]db.Conflict{}, bids: map[uuid.UUID]map[uuid.UUID]string{}}
	return d, s.fillPaperData(ctx, q, d, []uuid.UUID{sub.ID})
}

func (d *confData) review(a db.ReviewAssignment) *db.Review {
	if r, ok := d.reviews[a.ID]; ok {
		return &r
	}
	return nil
}

func (d *confData) submitted(a db.ReviewAssignment) bool {
	r := d.review(a)
	return r != nil && r.Status == reviewSubmitted
}

// load counts non-declined assignments per reviewer over the loaded submissions.
func (d *confData) load() map[uuid.UUID]int {
	out := map[uuid.UUID]int{}
	for _, as := range d.assignments {
		for _, a := range as {
			if a.Status != stDeclined {
				out[a.ReviewerID]++
			}
		}
	}
	return out
}

// reviewerLabels numbers the reviewers of one paper by assignment creation order ("Reviewer 1"...).
func reviewerLabels(as []db.ReviewAssignment) map[uuid.UUID]string {
	out := make(map[uuid.UUID]string, len(as))
	for i, a := range as {
		out[a.ReviewerID] = "Reviewer " + itoa(i+1)
	}
	return out
}

// ---------- automatic conflicts ----------

// syncAutoConflicts stores same-affiliation conflicts between sub's authors and committee members
// (respecting chair dismissals) and removes unsubmitted assignments of users who became conflicted.
// With prune, automatic conflicts that no longer apply are removed (the authors changed).
func (s *Service) syncAutoConflicts(ctx context.Context, q *db.Queries, sub subinfo.Submission, members []confinfo.Member, prune bool) error {
	keep := []uuid.UUID{}
	newly := map[uuid.UUID]bool{}
	for _, m := range members {
		if hardConflict(sub, m.UserID, m.Email) {
			newly[m.UserID] = true
			continue
		}
		if !affiliationMatch(sub, m.Affiliation) {
			continue
		}
		keep = append(keep, m.UserID)
		n, err := q.AddAutoConflict(ctx, db.AddAutoConflictParams{SubmissionID: sub.ID, UserID: m.UserID,
			Reason: "Same affiliation as an author (" + strings.TrimSpace(m.Affiliation) + ")"})
		if err != nil {
			return err
		}
		if n > 0 {
			newly[m.UserID] = true
		}
	}
	if prune {
		if _, err := q.DeleteAutoConflictsExcept(ctx, db.DeleteAutoConflictsExceptParams{SubmissionID: sub.ID, Keep: keep}); err != nil {
			return err
		}
	}
	if len(newly) == 0 {
		return nil
	}
	as, err := q.ListAssignmentsBySubmissions(ctx, []uuid.UUID{sub.ID})
	if err != nil {
		return err
	}
	for _, a := range as {
		if !newly[a.ReviewerID] {
			continue
		}
		r, err := q.GetReview(ctx, a.ID)
		switch {
		case err == nil && r.Status == reviewSubmitted:
			continue // a submitted review is kept; the chairs decide
		case err != nil && !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		if err := q.DeleteAssignment(ctx, a.ID); err != nil {
			return err
		}
	}
	return nil
}

// ensureAutoConflicts runs syncAutoConflicts for every active submission of d (new PC members).
func (s *Service) ensureAutoConflicts(ctx context.Context, d *confData, members []confinfo.Member) error {
	for _, sub := range d.subs {
		if sub.Status == subWithdrawn {
			continue
		}
		if err := s.syncAutoConflicts(ctx, s.q, sub, members, false); err != nil {
			return err
		}
	}
	return nil
}

// SyncSubmissionConflicts handles SubmissionCreated / SubmissionUpdated events.
func (s *Service) SyncSubmissionConflicts(ctx context.Context, submissionID uuid.UUID) error {
	sub, err := s.subs.ByID(ctx, submissionID)
	if errors.Is(err, httpx.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if sub.Status == subWithdrawn {
		return nil
	}
	members, err := s.confs.CommitteeMembers(ctx, sub.ConferenceID)
	if err != nil {
		return err
	}
	return pgxTx(ctx, s, func(q *db.Queries) error { return s.syncAutoConflicts(ctx, q, sub, members, true) })
}

// ---------- names ----------

// names resolves display names for ids: committee members first, then the identity module.
func (s *Service) names(ctx context.Context, ids []uuid.UUID, members []confinfo.Member) (map[uuid.UUID]string, error) {
	out := map[uuid.UUID]string{}
	for _, m := range members {
		out[m.UserID] = strings.TrimSpace(m.FullName())
	}
	missing := []uuid.UUID{}
	for _, id := range ids {
		if _, ok := out[id]; !ok {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		users, err := s.people.UsersByIDs(ctx, missing)
		if err != nil {
			return nil, err
		}
		for id, u := range users {
			out[id] = u.FullName()
		}
	}
	for _, id := range ids {
		if out[id] == "" {
			out[id] = "Former member"
		}
	}
	return out, nil
}

// ---------- conversions ----------

func effectiveDue(a db.ReviewAssignment, c confinfo.Conference) *time.Time {
	if a.DueAt != nil {
		return a.DueAt
	}
	return c.ReviewDeadline
}

func reviewState(r *db.Review) RevReviewState {
	switch {
	case r == nil:
		return RevReviewStateNone
	case r.Status == reviewSubmitted:
		return RevReviewStateSubmitted
	default:
		return RevReviewStateDraft
	}
}

func assignmentSummary(c confinfo.Conference, sub subinfo.Submission, a db.ReviewAssignment, r *db.Review) RevAssignmentSummary {
	tz := c.Timezone
	return RevAssignmentSummary{
		Id: a.ID, ConferenceSlug: c.Slug, ConferenceAcronym: c.Acronym, Timezone: &tz, SubmissionId: sub.ID,
		Number: sub.Number, Title: sub.Title, Status: RevAssignmentStatus(a.Status), ReviewStatus: reviewState(r),
		DueAt: effectiveDue(a, c), AssignedAt: a.AssignedAt,
	}
}

// pcStatus is the paper status shown to PC members and to chairs conflicted with the paper: the
// decision as notified to the authors ("submitted" until then), never the recorded one, so a PC
// member who authored the paper cannot learn an un-notified decision.
func pcStatus(sub subinfo.Submission) string {
	switch {
	case sub.Status == subWithdrawn:
		return subWithdrawn
	case sub.NotifiedStatus != "":
		return sub.NotifiedStatus
	}
	return "submitted"
}

// revPaper is the paper as shown in review screens. chairView (non-conflicted chairs) includes the
// authors and the recorded status; otherwise (reviewers) authors are omitted for double-blind
// conferences and the status is the notified one (pcStatus). Author emails are never included.
func revPaper(c confinfo.Conference, sub subinfo.Submission, chairView bool) RevPaper {
	status := pcStatus(sub)
	if chairView {
		status = sub.Status
	}
	p := RevPaper{SubmissionId: sub.ID, Number: sub.Number, Title: sub.Title, Abstract: sub.Abstract,
		Keywords: nonNil(sub.Keywords), Topics: []RevNamed{}, Status: status}
	if sub.TrackID.Valid {
		for _, t := range c.Tracks {
			if t.ID == sub.TrackID.UUID {
				p.Track = &RevNamed{Id: t.ID, Name: t.Name}
			}
		}
	}
	for _, t := range c.Topics {
		for _, id := range sub.TopicIDs {
			if id == t.ID {
				p.Topics = append(p.Topics, RevNamed{Id: t.ID, Name: t.Name})
			}
		}
	}
	if chairView || c.BlindReview != blindDouble {
		authors := make([]RevAuthor, 0, len(sub.Authors))
		for _, a := range sub.Authors {
			authors = append(authors, RevAuthor{Name: strings.TrimSpace(a.FullName()), Affiliation: a.Affiliation, Country: a.Country})
		}
		p.Authors = &authors
	}
	return p
}

func authorNames(sub subinfo.Submission) string {
	names := make([]string, 0, len(sub.Authors))
	for _, a := range sub.Authors {
		names = append(names, strings.TrimSpace(a.FullName()))
	}
	return strings.Join(names, ", ")
}

func toReview(r db.Review) RevReview {
	return RevReview{
		OverallScore: intPtr(r.OverallScore), Confidence: intPtr(r.Confidence), Originality: intPtr(r.Originality),
		TechnicalQuality: intPtr(r.TechnicalQuality), Clarity: intPtr(r.Clarity), Relevance: intPtr(r.Relevance),
		Summary: r.Summary, Strengths: r.Strengths, Weaknesses: r.Weaknesses, CommentsToAuthors: r.CommentsToAuthors,
		ConfidentialComments: r.ConfidentialComments, AiDraftUsed: r.AiDraftUsed, Status: RevReviewStatus(r.Status),
		SubmittedAt: r.SubmittedAt, UpdatedAt: r.UpdatedAt,
	}
}

// scoreSummary computes average, confidence-weighted average and spread of submitted reviews.
func scoreSummary(reviews []db.Review) (n int, avg, weighted, spread *float32) {
	var sum, wsum, wtot float64
	minS, maxS := 100, -100
	for _, r := range reviews {
		if r.Status != reviewSubmitted || !r.OverallScore.Valid {
			continue
		}
		n++
		v := int(r.OverallScore.Int16)
		sum += float64(v)
		if r.Confidence.Valid {
			wsum += float64(v) * float64(r.Confidence.Int16)
			wtot += float64(r.Confidence.Int16)
		}
		minS, maxS = min(minS, v), max(maxS, v)
	}
	if n == 0 {
		return 0, nil, nil, nil
	}
	f := func(x float64) *float32 { v := float32(x); return &v }
	avg = f(sum / float64(n))
	if wtot > 0 {
		weighted = f(wsum / wtot)
	}
	spread = f(float64(maxS - minS))
	return n, avg, weighted, spread
}

// ---------- my assignments ----------

func (s *Service) ListMine(ctx context.Context) ([]RevAssignmentSummary, error) {
	u, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	as, err := s.q.ListAssignmentsByReviewer(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	return s.summaries(ctx, as, nil)
}

// summaries converts assignments of the caller, hiding withdrawn papers and conferences where the
// caller no longer has the PC role. only, when set, restricts to one conference.
func (s *Service) summaries(ctx context.Context, as []db.ReviewAssignment, only *uuid.UUID) ([]RevAssignmentSummary, error) {
	out := []RevAssignmentSummary{}
	if len(as) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, 0, len(as))
	for _, a := range as {
		ids = append(ids, a.ID)
	}
	rs, err := s.q.ListReviewsByAssignments(ctx, ids)
	if err != nil {
		return nil, err
	}
	reviews := map[uuid.UUID]db.Review{}
	for _, r := range rs {
		reviews[r.AssignmentID] = r
	}
	subs := map[uuid.UUID]*subinfo.Submission{}
	confs := map[uuid.UUID]*confinfo.Conference{}
	for _, a := range as {
		sp, ok := subs[a.SubmissionID]
		if !ok {
			sub, err := s.subs.ByID(ctx, a.SubmissionID)
			switch {
			case errors.Is(err, httpx.ErrNotFound):
			case err != nil:
				return nil, err
			default:
				sp = &sub
			}
			subs[a.SubmissionID] = sp
		}
		if sp == nil || sp.Status == subWithdrawn || (only != nil && sp.ConferenceID != *only) {
			continue
		}
		cp, ok := confs[sp.ConferenceID]
		if !ok {
			c, err := s.confs.ByID(ctx, sp.ConferenceID)
			if err != nil {
				return nil, err
			}
			roles, err := s.roles.Resolve(ctx, c.Slug)
			switch {
			case errors.Is(err, httpx.ErrNotFound):
			case err != nil:
				return nil, err
			case roles.IsPC:
				cp = &c
			}
			confs[sp.ConferenceID] = cp
		}
		if cp == nil {
			continue
		}
		var r *db.Review
		if rv, ok := reviews[a.ID]; ok {
			r = &rv
		}
		out = append(out, assignmentSummary(*cp, *sp, a, r))
	}
	sortUrgent(out)
	return out, nil
}

// sortUrgent: open work first (earliest due date first, none last), then completed, then declined.
func sortUrgent(out []RevAssignmentSummary) {
	rank := func(a RevAssignmentSummary) int {
		switch {
		case a.Status == RevAssignmentStatusDeclined:
			return 2
		case a.ReviewStatus == RevReviewStateSubmitted:
			return 1
		}
		return 0
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if rank(a) != rank(b) {
			return rank(a) < rank(b)
		}
		switch {
		case a.DueAt != nil && b.DueAt != nil && !a.DueAt.Equal(*b.DueAt):
			return a.DueAt.Before(*b.DueAt)
		case (a.DueAt == nil) != (b.DueAt == nil):
			return a.DueAt != nil
		}
		return a.AssignedAt.Before(b.AssignedAt)
	})
}

func (s *Service) Home(ctx context.Context, slug string) (RevHome, error) {
	ca, err := s.access(ctx, slug, false)
	if err != nil {
		return RevHome{}, err
	}
	c := ca.conf
	as, err := s.q.ListAssignmentsByReviewer(ctx, ca.user.ID)
	if err != nil {
		return RevHome{}, err
	}
	mine, err := s.summaries(ctx, as, &c.ID)
	if err != nil {
		return RevHome{}, err
	}
	out := RevHome{ConferenceId: c.ID, Slug: c.Slug, Acronym: c.Acronym, Name: c.Name, Status: c.Status, Timezone: c.Timezone,
		ReviewDeadline: c.ReviewDeadline, BlindReview: RevHomeBlindReview(c.BlindReview), BiddingOpen: c.BiddingOpen,
		IsChair: ca.roles.IsChair, Assignments: mine}
	for _, a := range mine {
		if a.Status != RevAssignmentStatusDeclined {
			out.Stats.Assigned++
		}
		if a.ReviewStatus == RevReviewStateSubmitted {
			out.Stats.Submitted++
		}
		if a.Status == RevAssignmentStatusPending {
			out.Stats.Pending++
		}
	}
	return out, nil
}

// ---------- helpers ----------

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
