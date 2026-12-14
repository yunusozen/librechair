package review

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/librechair/librechair/internal/modules/review/db"
	"github.com/librechair/librechair/internal/platform/auth"
	"github.com/librechair/librechair/internal/platform/confinfo"
	"github.com/librechair/librechair/internal/platform/events"
	"github.com/librechair/librechair/internal/platform/httpx"
	"github.com/librechair/librechair/internal/platform/subinfo"
)

// Chairs with a conflict of interest on a paper (author or stored conflict) do not see who reviews
// it nor the reviews: overview rows and assignment data are stripped, the paper view is 403.

func (ca confAccess) conflicted(d *confData, sub subinfo.Submission) bool {
	if ca.user.IsSiteAdmin {
		return false // site admins act as the final authority and see everything
	}
	_, ok := conflictOf(sub, ca.user.ID, ca.user.Email, d.conflicts[sub.ID])
	return ok
}

// requireUnconflicted refuses (403 conflict, as the paper view does) a chair conflicted with sub
// (author/submitter or stored conflict of any source). Checked before anything about the paper's
// reviewers is revealed or changed, so assignment endpoints are no oracle for who reviews it.
func (s *Service) requireUnconflicted(ctx context.Context, u *auth.User, sub subinfo.Submission) error {
	if u.IsSiteAdmin {
		return nil
	}
	stored, err := s.storedConflicts(ctx, s.q, sub.ID)
	if err != nil {
		return err
	}
	if _, ok := conflictOf(sub, u.ID, u.Email, stored); ok {
		return errChairConflict
	}
	return nil
}

func (s *Service) chip(d *confData, a db.ReviewAssignment, names map[uuid.UUID]string) RevReviewerChip {
	r := d.review(a)
	due := effectiveDue(a, d.conf)
	submitted := r != nil && r.Status == reviewSubmitted
	overdue := !submitted && a.Status != stDeclined && due != nil && s.now().After(*due)
	rc := int(a.ReminderCount)
	c := RevReviewerChip{AssignmentId: a.ID, ReviewerId: a.ReviewerID, Name: names[a.ReviewerID], Status: RevAssignmentStatus(a.Status),
		ReviewStatus: reviewState(r), DueAt: due, Overdue: &overdue, ReminderCount: &rc}
	if submitted {
		c.OverallScore, c.Confidence = intPtr(r.OverallScore), intPtr(r.Confidence)
	}
	return c
}

func (d *confData) reviewerIDs() []uuid.UUID {
	ids := []uuid.UUID{}
	for _, as := range d.assignments {
		for _, a := range as {
			ids = append(ids, a.ReviewerID)
		}
	}
	return ids
}

func (d *confData) submittedReviews(subID uuid.UUID) []db.Review {
	out := []db.Review{}
	for _, a := range d.assignments[subID] {
		if r := d.review(a); r != nil && a.Status != stDeclined && r.Status == reviewSubmitted {
			out = append(out, *r)
		}
	}
	return out
}

// conflictCount counts committee members conflicted with sub (author or stored).
func conflictCount(d *confData, sub subinfo.Submission, members []confinfo.Member) int {
	seen := map[uuid.UUID]bool{}
	for _, m := range members {
		if hardConflict(sub, m.UserID, m.Email) {
			seen[m.UserID] = true
		}
	}
	for uid := range d.conflicts[sub.ID] {
		seen[uid] = true
	}
	return len(seen)
}

func (s *Service) Overview(ctx context.Context, slug string) (RevOverview, error) {
	ca, err := s.access(ctx, slug, true)
	if err != nil {
		return RevOverview{}, err
	}
	d, err := s.loadConfData(ctx, ca.conf, false)
	if err != nil {
		return RevOverview{}, err
	}
	names, err := s.names(ctx, d.reviewerIDs(), ca.members)
	if err != nil {
		return RevOverview{}, err
	}
	out := RevOverview{Timezone: ca.conf.Timezone, ReviewDeadline: ca.conf.ReviewDeadline, ReviewersPerPaper: ca.conf.ReviewersPerPaper,
		Rows: []RevOverviewRow{}}
	for _, sub := range d.subs {
		row := RevOverviewRow{SubmissionId: sub.ID, Number: sub.Number, Title: sub.Title, Status: sub.Status, Reviewers: []RevReviewerChip{},
			TargetCount: ca.conf.ReviewersPerPaper, ConflictCount: conflictCount(d, sub, ca.members)}
		if ca.conflicted(d, sub) {
			// Own/conflicted paper: no reviewers, scores or review counts, the notified status only,
			// and no contribution to the totals (they would reveal the row by subtraction).
			row.Status = pcStatus(sub)
			out.Rows = append(out.Rows, row)
			continue
		}
		active := 0
		for _, a := range d.assignments[sub.ID] {
			c := s.chip(d, a, names)
			if a.Status != stDeclined {
				active++
				out.Totals.Assignments++
			}
			if *c.Overdue {
				out.Totals.Overdue++
			}
			row.Reviewers = append(row.Reviewers, c)
		}
		reviews := d.submittedReviews(sub.ID)
		row.SubmittedCount, row.AverageScore, row.WeightedScore, row.ScoreSpread = scoreSummary(reviews)
		out.Totals.SubmittedReviews += row.SubmittedCount
		if active >= ca.conf.ReviewersPerPaper {
			out.Totals.FullyAssigned++
		}
		out.Rows = append(out.Rows, row)
	}
	out.Totals.Papers = len(d.subs)
	return out, nil
}

func (s *Service) AssignmentData(ctx context.Context, slug string) (RevAssignmentData, error) {
	ca, err := s.access(ctx, slug, true)
	if err != nil {
		return RevAssignmentData{}, err
	}
	d, err := s.loadConfData(ctx, ca.conf, false)
	if err != nil {
		return RevAssignmentData{}, err
	}
	if err := s.ensureAutoConflicts(ctx, d, ca.members); err != nil {
		return RevAssignmentData{}, err
	}
	if d, err = s.loadConfData(ctx, ca.conf, false); err != nil {
		return RevAssignmentData{}, err
	}
	load := d.load()
	out := RevAssignmentData{ReviewersPerPaper: ca.conf.ReviewersPerPaper, Topics: []RevNamed{}, Reviewers: []RevReviewerInfo{}}
	out.Papers = make([]struct {
		AuthorNames  string      `json:"authorNames"`
		Number       int         `json:"number"`
		SubmissionId uuid.UUID   `json:"submissionId"`
		Title        string      `json:"title"`
		TopicIds     []uuid.UUID `json:"topicIds"`
		TrackName    *string     `json:"trackName"`
	}, 0)
	out.Bids = make([]struct {
		Preference   RevPreference `json:"preference"`
		ReviewerId   uuid.UUID     `json:"reviewerId"`
		SubmissionId uuid.UUID     `json:"submissionId"`
	}, 0)
	out.Conflicts = make([]struct {
		Reason       string                           `json:"reason"`
		Source       RevAssignmentDataConflictsSource `json:"source"`
		SubmissionId uuid.UUID                        `json:"submissionId"`
		UserId       uuid.UUID                        `json:"userId"`
	}, 0)
	out.Assignments = []RevAssignmentRef{}
	for _, t := range ca.conf.Topics {
		out.Topics = append(out.Topics, RevNamed{Id: t.ID, Name: t.Name})
	}
	for _, m := range ca.members {
		if !m.IsPC {
			continue
		}
		out.Reviewers = append(out.Reviewers, RevReviewerInfo{UserId: m.UserID, Name: strings.TrimSpace(m.FullName()), Affiliation: m.Affiliation,
			IsChair: m.IsChair, Load: load[m.UserID], MaxReviews: m.MaxReviews, TopicIds: m.TopicIDs})
	}
	for _, sub := range d.subs {
		out.Papers = append(out.Papers, struct {
			AuthorNames  string      `json:"authorNames"`
			Number       int         `json:"number"`
			SubmissionId uuid.UUID   `json:"submissionId"`
			Title        string      `json:"title"`
			TopicIds     []uuid.UUID `json:"topicIds"`
			TrackName    *string     `json:"trackName"`
		}{AuthorNames: authorNames(sub), Number: sub.Number, SubmissionId: sub.ID, Title: sub.Title, TopicIds: sub.TopicIDs, TrackName: trackName(ca.conf, sub)})
		for _, m := range ca.members {
			if hardConflict(sub, m.UserID, m.Email) {
				out.Conflicts = append(out.Conflicts, struct {
					Reason       string                           `json:"reason"`
					Source       RevAssignmentDataConflictsSource `json:"source"`
					SubmissionId uuid.UUID                        `json:"submissionId"`
					UserId       uuid.UUID                        `json:"userId"`
				}{Reason: "Author of the paper", Source: Author, SubmissionId: sub.ID, UserId: m.UserID})
			}
		}
		for _, c := range d.conflicts[sub.ID] {
			if m, ok := ca.member(c.UserID); ok && hardConflict(sub, m.UserID, m.Email) {
				continue // already listed as author
			}
			out.Conflicts = append(out.Conflicts, struct {
				Reason       string                           `json:"reason"`
				Source       RevAssignmentDataConflictsSource `json:"source"`
				SubmissionId uuid.UUID                        `json:"submissionId"`
				UserId       uuid.UUID                        `json:"userId"`
			}{Reason: c.Reason, Source: RevAssignmentDataConflictsSource(c.Source), SubmissionId: sub.ID, UserId: c.UserID})
		}
		if ca.conflicted(d, sub) {
			// Own/conflicted paper: only the assignments this chair made themself, with the invitation
			// status alone (no review progress), so they can see whom they invited.
			for _, a := range d.assignments[sub.ID] {
				if !a.AssignedBy.Valid || a.AssignedBy.UUID != ca.user.ID {
					continue
				}
				st := a.Status
				if st == stCompleted {
					st = stAccepted
				}
				out.Assignments = append(out.Assignments, RevAssignmentRef{Id: a.ID, SubmissionId: sub.ID, ReviewerId: a.ReviewerID,
					Status: RevAssignmentStatus(st), ReviewStatus: RevReviewStateNone})
			}
			continue
		}
		for uid, pref := range d.bids[sub.ID] {
			out.Bids = append(out.Bids, struct {
				Preference   RevPreference `json:"preference"`
				ReviewerId   uuid.UUID     `json:"reviewerId"`
				SubmissionId uuid.UUID     `json:"submissionId"`
			}{Preference: RevPreference(pref), ReviewerId: uid, SubmissionId: sub.ID})
		}
		for _, a := range d.assignments[sub.ID] {
			out.Assignments = append(out.Assignments, RevAssignmentRef{Id: a.ID, SubmissionId: sub.ID, ReviewerId: a.ReviewerID,
				Status: RevAssignmentStatus(a.Status), ReviewStatus: reviewState(d.review(a))})
		}
	}
	return out, nil
}

// publishAssigned emits ReviewerAssigned for a new assignment.
func (s *Service) publishAssigned(ctx context.Context, tx pgx.Tx, c confinfo.Conference, sub subinfo.Submission, a db.ReviewAssignment, m confinfo.Member) error {
	return s.bus.Publish(ctx, tx, events.ReviewerAssigned{
		AssignmentID: a.ID, ConferenceID: c.ID, ConferenceName: c.Name, Acronym: c.Acronym, Timezone: c.Timezone,
		Number: sub.Number, Title: sub.Title, ReviewerEmail: m.Email, ReviewerName: strings.TrimSpace(m.FullName()), DueAt: utc(effectiveDue(a, c)),
	})
}

func isUniqueViolation(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

func (s *Service) Assign(ctx context.Context, slug string, subID, reviewerID uuid.UUID, dueAt *time.Time) (RevAssignmentRef, error) {
	ca, err := s.access(ctx, slug, true)
	if err != nil {
		return RevAssignmentRef{}, err
	}
	sub, err := s.submissionIn(ctx, ca.conf, subID)
	if err != nil {
		return RevAssignmentRef{}, err
	}
	// A chair who is an author of (or conflicted with) the paper may still assign reviewers: only
	// reading the reviewers and reviews stays hidden from them (see conflicted / PaperReviews).
	if sub.Status == subWithdrawn {
		return RevAssignmentRef{}, errWithdrawn
	}
	m, ok := ca.member(reviewerID)
	if !ok || !m.IsPC {
		return RevAssignmentRef{}, httpx.Validation(map[string]string{"reviewerId": "This person is not a reviewer (PC member) of the conference."})
	}
	var a db.ReviewAssignment
	err = inTx(ctx, s, func(tx pgx.Tx, q *db.Queries) error {
		if err := s.syncAutoConflicts(ctx, q, sub, []confinfo.Member{m}, false); err != nil {
			return err
		}
		stored, err := s.storedConflicts(ctx, q, sub.ID)
		if err != nil {
			return err
		}
		if _, ok := conflictOf(sub, m.UserID, m.Email, stored); ok {
			return errConflict
		}
		// A reviewer who declined earlier is invited again by reactivating the same assignment
		// (the pair is unique), which notifies them like a new one.
		if prev, perr := q.GetAssignmentByPair(ctx, db.GetAssignmentByPairParams{SubmissionID: sub.ID, ReviewerID: m.UserID}); perr == nil {
			if prev.Status != stDeclined {
				return errAlreadyAssigned
			}
			if a, err = q.SetAssignmentStatus(ctx, db.SetAssignmentStatusParams{ID: prev.ID, Status: stPending}); err != nil {
				return err
			}
			return s.publishAssigned(ctx, tx, ca.conf, sub, a, m)
		} else if !errors.Is(perr, pgx.ErrNoRows) {
			return perr
		}
		a, err = q.CreateAssignment(ctx, db.CreateAssignmentParams{SubmissionID: sub.ID, ReviewerID: m.UserID,
			AssignedBy: uuid.NullUUID{UUID: ca.user.ID, Valid: true}, DueAt: dueAt, AssignedAt: s.now()})
		if isUniqueViolation(err) {
			return errAlreadyAssigned
		}
		if err != nil {
			return err
		}
		return s.publishAssigned(ctx, tx, ca.conf, sub, a, m)
	})
	if errors.Is(err, errConflict) {
		// the automatic conflict found above must persist even though the assignment failed
		if serr := pgxTx(ctx, s, func(q *db.Queries) error { return s.syncAutoConflicts(ctx, q, sub, []confinfo.Member{m}, false) }); serr != nil {
			return RevAssignmentRef{}, serr
		}
	}
	if err != nil {
		return RevAssignmentRef{}, err
	}
	return RevAssignmentRef{Id: a.ID, SubmissionId: sub.ID, ReviewerId: m.UserID, Status: RevAssignmentStatus(a.Status), ReviewStatus: RevReviewStateNone}, nil
}

func (s *Service) AutoAssign(ctx context.Context, slug string, dryRun bool, perPaper *int) (RevAutoAssignResult, error) {
	ca, err := s.access(ctx, slug, true)
	if err != nil {
		return RevAutoAssignResult{}, err
	}
	target := ca.conf.ReviewersPerPaper
	if perPaper != nil {
		if *perPaper < 1 || *perPaper > 10 {
			return RevAutoAssignResult{}, httpx.Validation(map[string]string{"reviewersPerPaper": "Choose between 1 and 10 reviewers per paper."})
		}
		target = *perPaper
	}
	d, err := s.loadConfData(ctx, ca.conf, false)
	if err != nil {
		return RevAutoAssignResult{}, err
	}
	if err := s.ensureAutoConflicts(ctx, d, ca.members); err != nil {
		return RevAutoAssignResult{}, err
	}
	if d, err = s.loadConfData(ctx, ca.conf, false); err != nil {
		return RevAutoAssignResult{}, err
	}
	in := buildAutoInput(d, ca.members, target)
	proposals, unfilled := autoAssign(in)
	// Papers the caller is conflicted with are assigned like all others (the caller cannot choose
	// anyone for them), but their proposals and unfilled rows are left out of the response.
	hidden := map[uuid.UUID]bool{}
	for _, sub := range d.subs {
		if ca.conflicted(d, sub) {
			hidden[sub.ID] = true
		}
	}

	out := RevAutoAssignResult{Created: !dryRun}
	out.Proposals = make([]struct {
		Number       int       `json:"number"`
		Reason       string    `json:"reason"`
		ReviewerId   uuid.UUID `json:"reviewerId"`
		ReviewerName string    `json:"reviewerName"`
		SubmissionId uuid.UUID `json:"submissionId"`
		Title        string    `json:"title"`
	}, 0, len(proposals))
	out.Unfilled = make([]struct {
		Missing      int       `json:"missing"`
		Number       int       `json:"number"`
		SubmissionId uuid.UUID `json:"submissionId"`
	}, 0, len(unfilled))
	for _, p := range proposals {
		pp, r := in.Papers[p.Paper], in.Reviewers[p.Reviewer]
		if hidden[pp.ID] {
			continue
		}
		out.Proposals = append(out.Proposals, struct {
			Number       int       `json:"number"`
			Reason       string    `json:"reason"`
			ReviewerId   uuid.UUID `json:"reviewerId"`
			ReviewerName string    `json:"reviewerName"`
			SubmissionId uuid.UUID `json:"submissionId"`
			Title        string    `json:"title"`
		}{Number: pp.Number, Reason: p.Reason, ReviewerId: r.ID, ReviewerName: r.Name, SubmissionId: pp.ID, Title: pp.Title})
	}
	for _, u := range unfilled {
		pp := in.Papers[u.Paper]
		if hidden[pp.ID] {
			continue
		}
		out.Unfilled = append(out.Unfilled, struct {
			Missing      int       `json:"missing"`
			Number       int       `json:"number"`
			SubmissionId uuid.UUID `json:"submissionId"`
		}{Missing: u.Missing, Number: pp.Number, SubmissionId: pp.ID})
	}
	if dryRun || len(proposals) == 0 {
		return out, nil
	}
	err = inTx(ctx, s, func(tx pgx.Tx, q *db.Queries) error {
		now := s.now()
		for i, p := range proposals {
			sub := d.subByID[in.Papers[p.Paper].ID]
			m, _ := ca.member(in.Reviewers[p.Reviewer].ID)
			a, err := q.CreateAssignment(ctx, db.CreateAssignmentParams{SubmissionID: sub.ID, ReviewerID: m.UserID,
				// distinct timestamps keep "Reviewer N" labels in creation order
				AssignedBy: uuid.NullUUID{UUID: ca.user.ID, Valid: true}, AssignedAt: now.Add(time.Duration(i) * time.Microsecond)})
			if isUniqueViolation(err) {
				return httpx.NewError(409, "assignments_changed", "Assignments changed while computing the proposal. Please try again.")
			}
			if err != nil {
				return err
			}
			if err := s.publishAssigned(ctx, tx, ca.conf, sub, a, m); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return RevAutoAssignResult{}, err
	}
	return out, nil
}

func buildAutoInput(d *confData, members []confinfo.Member, target int) aaInput {
	load := d.load()
	in := aaInput{Bids: map[aaPair]string{}, Conflicts: map[aaPair]bool{}}
	for _, m := range members {
		if m.IsPC {
			in.Reviewers = append(in.Reviewers, aaReviewer{ID: m.UserID, Name: strings.TrimSpace(m.FullName()), TopicIDs: m.TopicIDs, Max: m.MaxReviews, Load: load[m.UserID]})
		}
	}
	for _, sub := range d.subs {
		p := aaPaper{ID: sub.ID, Number: sub.Number, Title: sub.Title, TopicIDs: sub.TopicIDs, Assigned: map[uuid.UUID]bool{}}
		active := 0
		for _, a := range d.assignments[sub.ID] {
			p.Assigned[a.ReviewerID] = true
			if a.Status != stDeclined {
				active++
			}
		}
		p.Need = target - active
		in.Papers = append(in.Papers, p)
		for uid, pref := range d.bids[sub.ID] {
			in.Bids[aaPair{sub.ID, uid}] = pref
		}
		for _, m := range members {
			if _, ok := conflictOf(sub, m.UserID, m.Email, d.conflicts[sub.ID]); ok {
				in.Conflicts[aaPair{sub.ID, m.UserID}] = true
			}
		}
	}
	return in
}

func (s *Service) SetConflict(ctx context.Context, slug string, subID, userID uuid.UUID, conflict bool, reason string) error {
	ca, err := s.access(ctx, slug, true)
	if err != nil {
		return err
	}
	sub, err := s.submissionIn(ctx, ca.conf, subID)
	if err != nil {
		return err
	}
	if err := s.requireUnconflicted(ctx, ca.user, sub); err != nil {
		return err // also stops a chair from lifting their own stored conflict
	}
	m, ok := ca.member(userID)
	if !ok {
		return httpx.Validation(map[string]string{"userId": "This person is not a member of the program committee."})
	}
	reason = strings.TrimSpace(reason)
	if runes(reason) > maxReasonLen {
		return httpx.Validation(map[string]string{"reason": "The reason can be at most 1000 characters."})
	}
	if hardConflict(sub, m.UserID, m.Email) {
		if conflict {
			return nil
		}
		return errAuthorConflict
	}
	return pgxTx(ctx, s, func(q *db.Queries) error {
		if !conflict {
			if _, err := q.DeleteConflict(ctx, db.DeleteConflictParams{SubmissionID: sub.ID, UserID: m.UserID}); err != nil {
				return err
			}
			return q.DismissConflict(ctx, db.DismissConflictParams{SubmissionID: sub.ID, UserID: m.UserID, DismissedBy: uuid.NullUUID{UUID: ca.user.ID, Valid: true}})
		}
		if err := removeAssignmentFor(ctx, q, sub.ID, m.UserID); err != nil {
			return err
		}
		return q.SetConflict(ctx, db.SetConflictParams{SubmissionID: sub.ID, UserID: m.UserID, Source: srcChair, Reason: reason})
	})
}

func (s *Service) PaperReviews(ctx context.Context, slug string, subID uuid.UUID) (RevChairPaper, error) {
	ca, err := s.access(ctx, slug, true)
	if err != nil {
		return RevChairPaper{}, err
	}
	sub, err := s.submissionIn(ctx, ca.conf, subID)
	if err != nil {
		return RevChairPaper{}, err
	}
	d, err := s.paperData(ctx, s.q, ca.conf, sub)
	if err != nil {
		return RevChairPaper{}, err
	}
	if ca.conflicted(d, sub) {
		return RevChairPaper{}, errChairConflict
	}
	ids := d.reviewerIDs()
	for uid := range d.conflicts[sub.ID] {
		ids = append(ids, uid)
	}
	names, err := s.names(ctx, ids, ca.members)
	if err != nil {
		return RevChairPaper{}, err
	}
	out := RevChairPaper{Paper: revPaper(ca.conf, sub, true), AuthorNames: authorNames(sub), Timezone: ca.conf.Timezone}
	out.Assignments = make([]struct {
		Chip          RevReviewerChip `json:"chip"`
		DeclineReason *string         `json:"declineReason"`
		Review        *RevReview      `json:"review"`
	}, 0)
	out.Conflicts = make([]struct {
		Name   string    `json:"name"`
		Reason string    `json:"reason"`
		Source string    `json:"source"`
		UserId uuid.UUID `json:"userId"`
	}, 0)
	for _, a := range d.assignments[sub.ID] {
		item := struct {
			Chip          RevReviewerChip `json:"chip"`
			DeclineReason *string         `json:"declineReason"`
			Review        *RevReview      `json:"review"`
		}{Chip: s.chip(d, a, names)}
		if a.Status == stDeclined {
			r := a.DeclineReason
			item.DeclineReason = &r
		}
		if r := d.review(a); r != nil {
			rv := toReview(*r)
			item.Review = &rv
		}
		out.Assignments = append(out.Assignments, item)
	}
	for _, m := range ca.members {
		if hardConflict(sub, m.UserID, m.Email) {
			out.Conflicts = append(out.Conflicts, struct {
				Name   string    `json:"name"`
				Reason string    `json:"reason"`
				Source string    `json:"source"`
				UserId uuid.UUID `json:"userId"`
			}{Name: strings.TrimSpace(m.FullName()), Reason: "Author of the paper", Source: srcAuthor, UserId: m.UserID})
		}
	}
	for _, c := range d.conflicts[sub.ID] {
		if m, ok := ca.member(c.UserID); ok && hardConflict(sub, m.UserID, m.Email) {
			continue
		}
		out.Conflicts = append(out.Conflicts, struct {
			Name   string    `json:"name"`
			Reason string    `json:"reason"`
			Source string    `json:"source"`
			UserId uuid.UUID `json:"userId"`
		}{Name: names[c.UserID], Reason: c.Reason, Source: c.Source, UserId: c.UserID})
	}
	out.Summary.SubmittedCount, out.Summary.AverageScore, out.Summary.WeightedScore, out.Summary.ScoreSpread = scoreSummary(d.submittedReviews(sub.ID))
	return out, nil
}

// ---------- one assignment ----------

type chairAssignment struct {
	user *auth.User
	a    db.ReviewAssignment
	sub  subinfo.Submission
	conf confinfo.Conference
}

// chairAssignment loads an assignment for a chair of its conference (404 for everyone else).
func (s *Service) chairAssignment(ctx context.Context, id uuid.UUID) (chairAssignment, error) {
	u, err := auth.Require(ctx)
	if err != nil {
		return chairAssignment{}, err
	}
	a, err := s.q.GetAssignment(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return chairAssignment{}, httpx.ErrNotFound
	}
	if err != nil {
		return chairAssignment{}, err
	}
	sub, err := s.subs.ByID(ctx, a.SubmissionID)
	if err != nil {
		return chairAssignment{}, err
	}
	conf, err := s.confs.ByID(ctx, sub.ConferenceID)
	if err != nil {
		return chairAssignment{}, err
	}
	roles, err := s.roles.Resolve(ctx, conf.Slug)
	if err != nil {
		return chairAssignment{}, err
	}
	if !roles.IsChair {
		return chairAssignment{}, httpx.ErrNotFound
	}
	if err := s.requireUnconflicted(ctx, u, sub); err != nil {
		return chairAssignment{}, err
	}
	return chairAssignment{user: u, a: a, sub: sub, conf: conf}, nil
}

func (s *Service) Unassign(ctx context.Context, id uuid.UUID, force bool) error {
	ch, err := s.chairAssignment(ctx, id)
	if err != nil {
		return err
	}
	return pgxTx(ctx, s, func(q *db.Queries) error {
		r, err := q.GetReview(ctx, ch.a.ID)
		switch {
		case err == nil && r.Status == reviewSubmitted && !force:
			return errReviewSubmitted
		case err != nil && !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		return q.DeleteAssignment(ctx, ch.a.ID) // the review is deleted by cascade
	})
}

func (s *Service) UpdateAssignment(ctx context.Context, id uuid.UUID, dueAt *time.Time) error {
	ch, err := s.chairAssignment(ctx, id)
	if err != nil {
		return err
	}
	return s.q.SetAssignmentDue(ctx, db.SetAssignmentDueParams{ID: ch.a.ID, DueAt: dueAt})
}

func (s *Service) Remind(ctx context.Context, id uuid.UUID) error {
	ch, err := s.chairAssignment(ctx, id)
	if err != nil {
		return err
	}
	switch {
	case ch.sub.Status == subWithdrawn:
		return errWithdrawn
	case ch.a.Status == stDeclined:
		return errDeclined
	}
	r, err := s.optReview(ctx, ch.a.ID)
	if err != nil {
		return err
	}
	if r != nil && r.Status == reviewSubmitted {
		return errReviewSubmitted
	}
	due := effectiveDue(ch.a, ch.conf)
	now := s.now()
	return s.sendReminder(ctx, ch.conf, ch.sub, ch.a, due != nil && now.After(*due), false, false, now)
}

// trackName returns the paper's track name, or nil when it has none.
func trackName(c confinfo.Conference, sub subinfo.Submission) *string {
	if !sub.TrackID.Valid {
		return nil
	}
	for _, t := range c.Tracks {
		if t.ID == sub.TrackID.UUID {
			return &t.Name
		}
	}
	return nil
}
