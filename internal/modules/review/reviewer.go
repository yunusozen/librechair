package review

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/librechair/librechair/internal/modules/review/db"
	"github.com/librechair/librechair/internal/platform/auth"
	"github.com/librechair/librechair/internal/platform/authz"
	"github.com/librechair/librechair/internal/platform/confinfo"
	"github.com/librechair/librechair/internal/platform/events"
	"github.com/librechair/librechair/internal/platform/httpx"
	"github.com/librechair/librechair/internal/platform/subinfo"
)

const (
	minCommentsToAuthors = 50
	maxTextLen           = 20000
	maxCommentLen        = 10000
	maxReasonLen         = 1000
)

func runes(s string) int { return utf8.RuneCountInString(s) }

// ---------- bidding ----------

// reviewerConflict is how a conflict is shown to the reviewer concerned. Reasons written by chairs or
// derived from author data are not shown (they could reveal authors in double-blind conferences).
func reviewerConflict(ci conflictInfo) (editable bool, reason string) {
	switch ci.source {
	case srcAuthor:
		return false, "You are an author of this paper."
	case srcReviewer:
		return true, ci.reason
	case srcChair:
		return false, "Set by the chairs."
	default:
		return false, "Detected automatically."
	}
}

func (s *Service) BiddingList(ctx context.Context, slug string) ([]RevBidPaper, error) {
	ca, err := s.access(ctx, slug, false)
	if err != nil {
		return nil, err
	}
	d, err := s.loadConfData(ctx, ca.conf, false)
	if err != nil {
		return nil, err
	}
	if m, ok := ca.member(ca.user.ID); ok { // lazily detect my affiliation conflicts
		if err := s.ensureAutoConflicts(ctx, d, []confinfo.Member{m}); err != nil {
			return nil, err
		}
		if d, err = s.loadConfData(ctx, ca.conf, false); err != nil {
			return nil, err
		}
	}
	me := ca.user
	out := make([]RevBidPaper, 0, len(d.subs))
	for _, sub := range d.subs {
		p := revPaper(ca.conf, sub, false)
		bp := RevBidPaper{SubmissionId: p.SubmissionId, Number: p.Number, Title: p.Title, Abstract: p.Abstract, Keywords: p.Keywords,
			Track: p.Track, Topics: p.Topics, Status: p.Status, Authors: p.Authors}
		if pref, ok := d.bids[sub.ID][me.ID]; ok {
			v := RevPreference(pref)
			bp.MyBid = &v
		}
		if ci, ok := conflictOf(sub, me.ID, me.Email, d.conflicts[sub.ID]); ok {
			bp.Conflict = true
			editable, reason := reviewerConflict(ci)
			bp.ConflictEditable = editable
			bp.ConflictReason = &reason
		} else {
			bp.ConflictEditable = true
		}
		for _, a := range d.assignments[sub.ID] {
			if a.ReviewerID == me.ID && a.Status != stDeclined {
				bp.Assigned = true
			}
		}
		out = append(out, bp)
	}
	return out, nil
}

// activePaper loads a non-withdrawn submission of the conference.
func (s *Service) activePaper(ctx context.Context, c confinfo.Conference, id uuid.UUID) (subinfo.Submission, error) {
	sub, err := s.submissionIn(ctx, c, id)
	if err != nil {
		return sub, err
	}
	if sub.Status == subWithdrawn {
		return sub, errWithdrawn
	}
	return sub, nil
}

func (s *Service) storedConflicts(ctx context.Context, q *db.Queries, subID uuid.UUID) (map[uuid.UUID]db.Conflict, error) {
	cs, err := q.ListConflictsBySubmissions(ctx, []uuid.UUID{subID})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]db.Conflict, len(cs))
	for _, c := range cs {
		out[c.UserID] = c
	}
	return out, nil
}

func (s *Service) SetBid(ctx context.Context, slug string, subID uuid.UUID, pref *RevPreference) error {
	ca, err := s.access(ctx, slug, false)
	if err != nil {
		return err
	}
	sub, err := s.activePaper(ctx, ca.conf, subID)
	if err != nil {
		return err
	}
	if !ca.conf.BiddingOpen {
		return errBiddingClosed
	}
	if pref == nil {
		return s.q.DeleteBid(ctx, db.DeleteBidParams{SubmissionID: sub.ID, ReviewerID: ca.user.ID})
	}
	switch *pref {
	case Eager, Willing, Pinch, No:
	default:
		return httpx.Validation(map[string]string{"preference": "Unknown preference."})
	}
	stored, err := s.storedConflicts(ctx, s.q, sub.ID)
	if err != nil {
		return err
	}
	if _, ok := conflictOf(sub, ca.user.ID, ca.user.Email, stored); ok {
		return errMyConflict
	}
	return s.q.UpsertBid(ctx, db.UpsertBidParams{SubmissionID: sub.ID, ReviewerID: ca.user.ID, Preference: string(*pref)})
}

// removeAssignmentFor deletes userID's assignment for subID because of a new conflict
// (409 review_submitted when their review was already submitted).
func removeAssignmentFor(ctx context.Context, q *db.Queries, subID, userID uuid.UUID) error {
	a, err := q.GetAssignmentByPair(ctx, db.GetAssignmentByPairParams{SubmissionID: subID, ReviewerID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	r, err := q.GetReview(ctx, a.ID)
	switch {
	case err == nil && r.Status == reviewSubmitted:
		return errReviewSubmitted
	case err != nil && !errors.Is(err, pgx.ErrNoRows):
		return err
	}
	return q.DeleteAssignment(ctx, a.ID)
}

func (s *Service) DeclareConflict(ctx context.Context, slug string, subID uuid.UUID, conflict bool, reason string) error {
	ca, err := s.access(ctx, slug, false)
	if err != nil {
		return err
	}
	sub, err := s.activePaper(ctx, ca.conf, subID)
	if err != nil {
		return err
	}
	reason = strings.TrimSpace(reason)
	if runes(reason) > maxReasonLen {
		return httpx.Validation(map[string]string{"reason": "The reason can be at most 1000 characters."})
	}
	me := ca.user
	if hardConflict(sub, me.ID, me.Email) {
		if conflict {
			return nil
		}
		return errNotEditable
	}
	return pgxTx(ctx, s, func(q *db.Queries) error {
		cur, err := q.GetConflict(ctx, db.GetConflictParams{SubmissionID: sub.ID, UserID: me.ID})
		exists := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if !conflict {
			switch {
			case !exists:
				return nil
			case cur.Source != srcReviewer:
				return errNotEditable
			}
			_, err := q.DeleteConflict(ctx, db.DeleteConflictParams{SubmissionID: sub.ID, UserID: me.ID})
			return err
		}
		if exists && cur.Source != srcReviewer {
			return nil // already conflicted by the chairs or automatically
		}
		if err := removeAssignmentFor(ctx, q, sub.ID, me.ID); err != nil {
			return err
		}
		if err := q.DeleteBid(ctx, db.DeleteBidParams{SubmissionID: sub.ID, ReviewerID: me.ID}); err != nil {
			return err
		}
		return q.SetConflict(ctx, db.SetConflictParams{SubmissionID: sub.ID, UserID: me.ID, Source: srcReviewer, Reason: reason})
	})
}

// ---------- my assignment ----------

type myAssignment struct {
	user  *auth.User
	roles authz.Roles
	a     db.ReviewAssignment
	sub   subinfo.Submission
	conf  confinfo.Conference
}

// mine loads an assignment of the caller. Anyone else, withdrawn papers, conflicted reviewers and
// reviewers who lost the PC role get 404.
func (s *Service) mine(ctx context.Context, id uuid.UUID) (myAssignment, error) {
	u, err := auth.Require(ctx)
	if err != nil {
		return myAssignment{}, err
	}
	a, err := s.q.GetAssignment(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && a.ReviewerID != u.ID) {
		return myAssignment{}, httpx.ErrNotFound
	}
	if err != nil {
		return myAssignment{}, err
	}
	sub, err := s.subs.ByID(ctx, a.SubmissionID)
	if err != nil {
		return myAssignment{}, err
	}
	if sub.Status == subWithdrawn {
		return myAssignment{}, httpx.ErrNotFound
	}
	conf, err := s.confs.ByID(ctx, sub.ConferenceID)
	if err != nil {
		return myAssignment{}, err
	}
	roles, err := s.roles.Resolve(ctx, conf.Slug)
	if err != nil {
		return myAssignment{}, err
	}
	if !roles.IsPC {
		return myAssignment{}, httpx.ErrNotFound
	}
	stored, err := s.storedConflicts(ctx, s.q, sub.ID)
	if err != nil {
		return myAssignment{}, err
	}
	if _, ok := conflictOf(sub, u.ID, u.Email, stored); ok {
		return myAssignment{}, httpx.ErrNotFound
	}
	return myAssignment{user: u, roles: roles, a: a, sub: sub, conf: conf}, nil
}

func reviewOpen(c confinfo.Conference) bool { return c.Status == "open" || c.Status == "review" }

func (m myAssignment) canEdit() bool {
	return reviewOpen(m.conf) && m.a.Status != stDeclined && m.sub.Status != subWithdrawn
}

// reviewFiles: the latest paper and the latest supplementary file.
func reviewFiles(sub subinfo.Submission) []subinfo.File {
	out := []subinfo.File{}
	seen := map[string]bool{}
	for _, f := range sub.Files { // newest first within each kind
		if (f.Kind == "paper" || f.Kind == "supplementary") && !seen[f.Kind] {
			seen[f.Kind] = true
			out = append(out, f)
		}
	}
	return out
}

func (s *Service) Workspace(ctx context.Context, id uuid.UUID) (RevWorkspace, error) {
	m, err := s.mine(ctx, id)
	if err != nil {
		return RevWorkspace{}, err
	}
	d, err := s.paperData(ctx, s.q, m.conf, m.sub)
	if err != nil {
		return RevWorkspace{}, err
	}
	mine := d.review(m.a)
	out := RevWorkspace{
		Assignment: assignmentSummary(m.conf, m.sub, m.a, mine), ConferenceSlug: m.conf.Slug, ConferenceAcronym: m.conf.Acronym,
		ConferenceName: m.conf.Name, Timezone: m.conf.Timezone, BlindReview: RevWorkspaceBlindReview(m.conf.BlindReview),
		Paper: revPaper(m.conf, m.sub, false), Files: []RevFile{}, CanEdit: m.canEdit(), OtherReviews: []RevOtherReview{},
	}
	if mine != nil {
		r := toReview(*mine)
		out.Review = &r
	}
	if m.a.Status != stDeclined {
		for _, f := range reviewFiles(m.sub) {
			out.Files = append(out.Files, RevFile{Id: f.ID, Kind: RevFileKind(f.Kind), Version: f.Version, SizeBytes: f.SizeBytes, UploadedAt: f.UploadedAt})
		}
	}
	if m.a.Status != stDeclined {
		if out.AiAnalysis, err = s.aiAssist(ctx, m.conf, m.sub.ID); err != nil {
			return RevWorkspace{}, err
		}
	}
	submitted := mine != nil && mine.Status == reviewSubmitted && m.a.Status != stDeclined
	out.CanDiscuss = submitted
	if submitted && m.conf.PCSeeOtherReviews {
		as := d.assignments[m.sub.ID]
		labels := reviewerLabels(as)
		for _, a := range as {
			if a.ID == m.a.ID || a.Status == stDeclined || !d.submitted(a) {
				continue
			}
			out.OtherReviews = append(out.OtherReviews, RevOtherReview{ReviewerLabel: labels[a.ReviewerID], Review: toReview(*d.review(a))})
		}
	}
	return out, nil
}

// aiAssist is the reviewer's view of the AI analysis: summary, key points and draft, never the
// chair-only warnings. Nil when the conference does not use AI or there is no analysis.
func (s *Service) aiAssist(ctx context.Context, c confinfo.Conference, subID uuid.UUID) (*RevAiAssist, error) {
	if s.ai == nil || !c.AIEnabled {
		return nil, nil
	}
	a, err := s.ai.ForSubmission(ctx, subID)
	if err != nil || a == nil {
		return nil, err
	}
	out := &RevAiAssist{Status: RevAiAssistStatus(a.Status), KeyPoints: []string{}}
	if a.Model != "" {
		out.Model = &a.Model
	}
	if a.Status == "done" {
		out.GeneratedAt = a.CompletedAt
		r := a.Result
		out.Summary = &r.Summary
		if r.KeyPoints != nil {
			out.KeyPoints = r.KeyPoints
		}
		d := r.Draft
		out.Draft = &RevAiDraft{Summary: d.Summary, Strengths: d.Strengths, Weaknesses: d.Weaknesses, CommentsToAuthors: d.CommentsToAuthors,
			ConfidentialComments: d.ConfidentialComments, OverallScore: d.OverallScore, Confidence: d.Confidence, Originality: d.Originality,
			TechnicalQuality: d.TechnicalQuality, Clarity: d.Clarity, Relevance: d.Relevance}
		if t := r.Tr; t.Summary != "" {
			tr := &RevAiTranslation{Summary: t.Summary, KeyPoints: t.KeyPoints}
			if tr.KeyPoints == nil {
				tr.KeyPoints = []string{}
			}
			tr.Draft.Summary, tr.Draft.Strengths, tr.Draft.Weaknesses = t.Draft.Summary, t.Draft.Strengths, t.Draft.Weaknesses
			tr.Draft.CommentsToAuthors, tr.Draft.ConfidentialComments = t.Draft.CommentsToAuthors, t.Draft.ConfidentialComments
			out.Translation = tr
		}
	}
	return out, nil
}

// ReviewDownload is a paper file with a neutral name.
type ReviewDownload struct {
	Filename    string
	ContentType string
	Size        int64
	Body        io.ReadCloser
}

// neutralName builds e.g. ICAI2027_paper_12.pdf: no original names, nothing about the authors.
func neutralName(acronym, kind, contentType string, number int) string {
	acr := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, acronym)
	if acr == "" {
		acr = "paper"
	}
	ext := "bin"
	switch contentType {
	case "application/pdf":
		ext = "pdf"
	case "application/zip":
		ext = "zip"
	}
	return acr + "_" + kind + "_" + itoa(number) + "." + ext
}

func (s *Service) Download(ctx context.Context, id, fileID uuid.UUID) (ReviewDownload, error) {
	m, err := s.mine(ctx, id)
	if err != nil {
		return ReviewDownload{}, err
	}
	if m.a.Status == stDeclined {
		return ReviewDownload{}, httpx.ErrNotFound
	}
	allowed := false
	for _, f := range reviewFiles(m.sub) {
		allowed = allowed || f.ID == fileID
	}
	if !allowed {
		return ReviewDownload{}, httpx.ErrNotFound
	}
	f, body, err := s.subs.OpenFile(ctx, m.sub.ID, fileID)
	if err != nil {
		return ReviewDownload{}, err
	}
	return ReviewDownload{Filename: neutralName(m.conf.Acronym, f.Kind, f.ContentType, m.sub.Number), ContentType: f.ContentType,
		Size: f.SizeBytes, Body: body}, nil
}

// ---------- respond ----------

func (s *Service) Respond(ctx context.Context, id uuid.UUID, accept bool, reason string) (RevAssignmentSummary, error) {
	m, err := s.mine(ctx, id)
	if err != nil {
		return RevAssignmentSummary{}, err
	}
	if m.a.Status != stPending {
		return RevAssignmentSummary{}, errNotPending
	}
	reason = strings.TrimSpace(reason)
	if !accept {
		switch {
		case reason == "":
			return RevAssignmentSummary{}, httpx.Validation(map[string]string{"reason": "Please tell the chairs why you decline."})
		case runes(reason) > maxReasonLen:
			return RevAssignmentSummary{}, httpx.Validation(map[string]string{"reason": "The reason can be at most 1000 characters."})
		}
	}
	var chairs []string
	if !accept {
		if chairs, err = s.unconflictedChairEmails(ctx, m.conf, m.sub); err != nil {
			return RevAssignmentSummary{}, err
		}
	}
	var updated db.ReviewAssignment
	err = inTx(ctx, s, func(tx pgx.Tx, q *db.Queries) error {
		cur, err := q.GetAssignmentForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if cur.Status != stPending {
			return errNotPending
		}
		status, why := stAccepted, ""
		if !accept {
			status, why = stDeclined, reason
		}
		if updated, err = q.SetAssignmentStatus(ctx, db.SetAssignmentStatusParams{ID: id, Status: status, DeclineReason: why}); err != nil {
			return err
		}
		if accept {
			return nil
		}
		return s.bus.Publish(ctx, tx, events.ReviewAssignmentDeclined{
			AssignmentID: id, SubmissionID: m.sub.ID, ConferenceID: m.conf.ID, Slug: m.conf.Slug, Acronym: m.conf.Acronym, Number: m.sub.Number,
			Title: m.sub.Title, ReviewerName: strings.TrimSpace(m.user.FullName()), Reason: reason, ChairEmails: nonNil(chairs),
		})
	})
	if err != nil {
		return RevAssignmentSummary{}, err
	}
	r, err := s.optReview(ctx, id)
	if err != nil {
		return RevAssignmentSummary{}, err
	}
	return assignmentSummary(m.conf, m.sub, updated, r), nil
}

// unconflictedChairEmails returns the chairs' emails without those conflicted with sub (authors,
// submitter, stored conflicts): paper-specific notices (who declined, why) must not reach them.
func (s *Service) unconflictedChairEmails(ctx context.Context, c confinfo.Conference, sub subinfo.Submission) ([]string, error) {
	chairs, err := s.confs.ChairEmails(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	members, err := s.confs.CommitteeMembers(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	stored, err := s.storedConflicts(ctx, s.q, sub.ID)
	if err != nil {
		return nil, err
	}
	excluded := map[string]bool{}
	for _, a := range sub.Authors {
		excluded[norm(a.Email)] = true
	}
	for _, m := range members {
		if _, ok := conflictOf(sub, m.UserID, m.Email, stored); ok {
			excluded[norm(m.Email)] = true
		}
	}
	out := []string{}
	for _, e := range chairs {
		if !excluded[norm(e)] {
			out = append(out, e)
		}
	}
	return out, nil
}

func (s *Service) optReview(ctx context.Context, assignmentID uuid.UUID) (*db.Review, error) {
	r, err := s.q.GetReview(ctx, assignmentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// ---------- save review ----------

func validateReview(in RevReviewInput, submit bool) map[string]string {
	fields := map[string]string{}
	rng := func(key string, v *int, lo, hi int) {
		if v != nil && (*v < lo || *v > hi) {
			fields[key] = "Choose a value between " + itoa(lo) + " and " + itoa(hi) + "."
		}
	}
	rng("overallScore", in.OverallScore, -3, 3)
	rng("confidence", in.Confidence, 1, 5)
	rng("originality", in.Originality, 1, 5)
	rng("technicalQuality", in.TechnicalQuality, 1, 5)
	rng("clarity", in.Clarity, 1, 5)
	rng("relevance", in.Relevance, 1, 5)
	for k, v := range map[string]string{"summary": in.Summary, "strengths": in.Strengths, "weaknesses": in.Weaknesses,
		"commentsToAuthors": in.CommentsToAuthors, "confidentialComments": in.ConfidentialComments} {
		if runes(v) > maxTextLen {
			fields[k] = "This is too long (at most 20000 characters)."
		}
	}
	if submit {
		if in.OverallScore == nil {
			fields["overallScore"] = "Please give an overall score."
		}
		if in.Confidence == nil {
			fields["confidence"] = "Please state your confidence."
		}
		if _, bad := fields["commentsToAuthors"]; !bad && runes(strings.TrimSpace(in.CommentsToAuthors)) < minCommentsToAuthors {
			fields["commentsToAuthors"] = "Please write at least 50 characters of comments for the authors."
		}
	}
	return fields
}

func (s *Service) SaveReview(ctx context.Context, id uuid.UUID, in RevReviewInput) (RevReview, error) {
	m, err := s.mine(ctx, id)
	if err != nil {
		return RevReview{}, err
	}
	if !m.canEdit() {
		return RevReview{}, errReviewClosed
	}
	existing, err := s.optReview(ctx, id)
	if err != nil {
		return RevReview{}, err
	}
	// A submitted review stays submitted: later saves are validated like a submission.
	submit := in.Submit || (existing != nil && existing.Status == reviewSubmitted)
	if fields := validateReview(in, submit); len(fields) > 0 {
		return RevReview{}, httpx.Validation(fields)
	}
	now := s.now()
	var saved db.Review
	err = inTx(ctx, s, func(tx pgx.Tx, q *db.Queries) error {
		cur, err := q.GetAssignmentForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if cur.Status == stDeclined {
			return errReviewClosed
		}
		prev, err := q.GetReview(ctx, id)
		firstSubmit := submit && (errors.Is(err, pgx.ErrNoRows) || (err == nil && prev.Status != reviewSubmitted))
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		status := reviewDraft
		var submittedAt *time.Time
		if submit {
			status, submittedAt = reviewSubmitted, &now
		}
		saved, err = q.UpsertReview(ctx, db.UpsertReviewParams{
			AssignmentID: id, OverallScore: int2(in.OverallScore), Confidence: int2(in.Confidence), Originality: int2(in.Originality),
			TechnicalQuality: int2(in.TechnicalQuality), Clarity: int2(in.Clarity), Relevance: int2(in.Relevance),
			Summary: in.Summary, Strengths: in.Strengths, Weaknesses: in.Weaknesses, CommentsToAuthors: in.CommentsToAuthors,
			ConfidentialComments: in.ConfidentialComments, AiDraftUsed: in.AiDraftUsed, Status: status, SubmittedAt: submittedAt, Now: now,
		})
		if err != nil {
			return err
		}
		next := cur.Status
		switch {
		case submit:
			next = stCompleted
		case cur.Status == stPending:
			next = stAccepted
		}
		if next != cur.Status {
			if _, err := q.SetAssignmentStatus(ctx, db.SetAssignmentStatusParams{ID: id, Status: next, DeclineReason: ""}); err != nil {
				return err
			}
		}
		if !firstSubmit {
			return nil
		}
		return s.bus.Publish(ctx, tx, events.ReviewSubmitted{AssignmentID: id, SubmissionID: m.sub.ID, ConferenceID: m.conf.ID, ReviewerID: m.user.ID})
	})
	if err != nil {
		return RevReview{}, err
	}
	return toReview(saved), nil
}
