package submission

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/librechair/librechair/internal/modules/submission/db"
	"github.com/librechair/librechair/internal/platform/auth"
	"github.com/librechair/librechair/internal/platform/authz"
	"github.com/librechair/librechair/internal/platform/confinfo"
	pdb "github.com/librechair/librechair/internal/platform/db"
	"github.com/librechair/librechair/internal/platform/events"
	"github.com/librechair/librechair/internal/platform/httpx"
)

// Decisions are recorded by chairs (SetDecisions) and revealed to the authors only when the chairs
// notify them (NotifyDecisions). The decision as notified is kept in notified_status/notified_note;
// authors always see that one, so changing a decision after notification stays hidden until the
// chairs notify again.

const (
	statusRejected  = "rejected"
	statusWithdrawn = "withdrawn"
	confDraft       = "draft"
	maxNoteLen      = 5000
)

var errConfDraft = httpx.NewError(http.StatusConflict, "conference_draft", "Decisions cannot be recorded while the conference is a draft.")

func errWithdrawnPaper(n int32) *httpx.Error {
	return httpx.NewError(http.StatusConflict, "withdrawn", "Paper #"+strconv.Itoa(int(n))+" has been withdrawn.")
}

func errOwnPaper(n int32) *httpx.Error {
	return httpx.NewError(http.StatusForbidden, "conflict", "You are an author of paper #"+strconv.Itoa(int(n))+"; another chair must decide it.")
}

func errConflictedPaper(n int32) *httpx.Error {
	return httpx.NewError(http.StatusForbidden, "conflict", "You have a conflict of interest with paper #"+strconv.Itoa(int(n))+"; another chair must decide it.")
}

// ConflictChecker reports the submissions of a conference a user is conflicted with (implemented by
// the review module: hard conflicts plus stored conflicts of any source). Optional: without it only
// authorship (computed here) counts as a conflict.
type ConflictChecker interface {
	ConflictedSubmissionIDs(ctx context.Context, conferenceID, userID uuid.UUID) ([]uuid.UUID, error)
}

// SetConflictChecker wires the review module's conflict information.
func (s *Service) SetConflictChecker(c ConflictChecker) { s.conflicts = c }

// storedConflicts returns the submissions of c the user is conflicted with according to the
// conflict checker (empty when none is wired).
func (s *Service) storedConflicts(ctx context.Context, c confinfo.Conference, u *auth.User) (map[uuid.UUID]bool, error) {
	out := map[uuid.UUID]bool{}
	if s.conflicts == nil {
		return out, nil
	}
	ids, err := s.conflicts.ConflictedSubmissionIDs(ctx, c.ID, u.ID)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

func decided(status string) bool { return status == statusAccepted || status == statusRejected }

// authorView is the status and decision note as the authors know them (the last notified decision).
func authorView(sub db.Submission) (status, note string) {
	switch {
	case sub.Status == statusWithdrawn:
		return statusWithdrawn, ""
	case sub.NotifiedStatus.Valid:
		return sub.NotifiedStatus.String, sub.NotifiedNote
	}
	return statusSubmitted, ""
}

// shown is the status and note for a viewer: chairs see the recorded decision, authors the notified one.
func shown(sub db.Submission, chair bool) (status, note string) {
	if !chair {
		return authorView(sub)
	}
	if decided(sub.Status) {
		return sub.Status, sub.DecisionNote
	}
	return sub.Status, ""
}

// notifiedAccepted: the authors were told the paper is accepted. Author-facing flags (presented,
// camera-ready) depend only on this, never on the recorded status: a decision changed after
// notification stays invisible to the authors until they are notified again.
func notifiedAccepted(sub db.Submission) bool {
	status, _ := authorView(sub)
	return status == statusAccepted
}

// changedSinceNotified: the authors were notified and the recorded decision differs from what they were told.
func changedSinceNotified(sub db.Submission) bool {
	if sub.DecisionNotifiedAt == nil || !sub.NotifiedStatus.Valid {
		return false
	}
	return sub.Status != sub.NotifiedStatus.String || sub.DecisionNote != sub.NotifiedNote
}

// DecisionVisibleToAuthors reports whether the authors of a submission have been notified of a
// decision (accepted or rejected). Used by the review module to gate reviews shown to authors.
func (s *Service) DecisionVisibleToAuthors(ctx context.Context, submissionID uuid.UUID) (bool, error) {
	sub, err := s.q.GetSubmission(ctx, submissionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, httpx.ErrNotFound
	}
	if err != nil {
		return false, err
	}
	return sub.Status != statusWithdrawn && sub.NotifiedStatus.Valid, nil
}

// chairConference checks the chair role for slug and returns the conference.
func (s *Service) chairConference(ctx context.Context, slug string) (*auth.User, confinfo.Conference, error) {
	u, _, err := authz.RequireChair(ctx, s.roles, slug)
	if err != nil {
		return nil, confinfo.Conference{}, err
	}
	c, err := s.confs.BySlug(ctx, slug)
	if err != nil {
		return nil, confinfo.Conference{}, err
	}
	return u, c, nil
}

func uniqueIDs(ids []uuid.UUID) ([]uuid.UUID, error) {
	if len(ids) == 0 {
		return nil, httpx.BadRequest("List at least one submission.")
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range ids {
		if seen[id] {
			return nil, httpx.BadRequest("A submission is listed more than once.")
		}
		seen[id] = true
	}
	return ids, nil
}

// lockAll locks the listed submissions of c; any id that is unknown or of another conference is 404.
func lockAll(ctx context.Context, q *db.Queries, c confinfo.Conference, ids []uuid.UUID) (map[uuid.UUID]db.Submission, error) {
	subs, err := q.ListSubmissionsForUpdate(ctx, db.ListSubmissionsForUpdateParams{ConferenceID: c.ID, Ids: ids})
	if err != nil {
		return nil, err
	}
	if len(subs) != len(ids) {
		return nil, httpx.ErrNotFound
	}
	out := make(map[uuid.UUID]db.Submission, len(subs))
	for _, sub := range subs {
		out[sub.ID] = sub
	}
	return out, nil
}

// ---------- list ----------

func (s *Service) ListDecisions(ctx context.Context, slug string) ([]SubDecisionRow, error) {
	u, c, err := s.chairConference(ctx, slug)
	if err != nil {
		return nil, err
	}
	all, err := s.q.ListConferenceSubmissions(ctx, db.ListConferenceSubmissionsParams{ConferenceID: c.ID})
	if err != nil {
		return nil, err
	}
	subs := make([]db.Submission, 0, len(all))
	for _, sub := range all {
		if sub.Status != statusWithdrawn {
			subs = append(subs, sub)
		}
	}
	return s.decisionRows(ctx, u, c, subs)
}

// decisionRows builds the chairs' decision rows for u. Rows of papers u is conflicted with (author,
// submitter or stored conflict) show only what the authors know: the notified decision and note,
// no decision date, no "changed since notified".
func (s *Service) decisionRows(ctx context.Context, u *auth.User, c confinfo.Conference, subs []db.Submission) ([]SubDecisionRow, error) {
	out := make([]SubDecisionRow, 0, len(subs))
	if len(subs) == 0 {
		return out, nil
	}
	stored, err := s.storedConflicts(ctx, c, u)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(subs))
	for _, sub := range subs {
		ids = append(ids, sub.ID)
	}
	authors, err := s.q.ListAuthors(ctx, ids)
	if err != nil {
		return nil, err
	}
	names, presenters := map[uuid.UUID][]string{}, map[uuid.UUID][]string{}
	for _, a := range authors {
		n := fullName(a.FirstName, a.LastName)
		names[a.SubmissionID] = append(names[a.SubmissionID], n)
		if a.IsPresenter {
			presenters[a.SubmissionID] = append(presenters[a.SubmissionID], n)
		}
	}
	withCR, err := s.q.SubmissionsWithCameraReady(ctx, ids)
	if err != nil {
		return nil, err
	}
	hasCR := map[uuid.UUID]bool{}
	for _, id := range withCR {
		hasCR[id] = true
	}
	for _, sub := range subs {
		row := SubDecisionRow{
			SubmissionId: sub.ID, Number: int(sub.Number), Title: sub.Title, TrackName: trackName(c, sub.TrackID),
			AuthorNames: strings.Join(names[sub.ID], ", "), PresenterNames: strings.Join(presenters[sub.ID], ", "),
			Status: SubStatus(sub.Status), DecisionNote: sub.DecisionNote, DecidedAt: sub.DecidedAt, NotifiedAt: sub.DecisionNotifiedAt,
			ChangedSinceNotified: changedSinceNotified(sub), Presented: sub.Presented, PresentedAt: sub.PresentedAt, HasCameraReady: hasCR[sub.ID],
		}
		if !u.IsSiteAdmin && (stored[sub.ID] || isAuthorOf(u, sub, authors)) {
			status, note := authorView(sub)
			row.Status, row.DecisionNote, row.DecidedAt, row.ChangedSinceNotified = SubStatus(status), note, nil, false
			if row.Presented = sub.Presented && notifiedAccepted(sub); !row.Presented {
				row.PresentedAt = nil
			}
		}
		out = append(out, row)
	}
	return out, nil
}

func trackName(c confinfo.Conference, id uuid.NullUUID) *string {
	if !id.Valid {
		return nil
	}
	for _, t := range c.Tracks {
		if t.ID == id.UUID {
			n := t.Name
			return &n
		}
	}
	return nil
}

// ---------- set ----------

// DecisionInput is one decision to record.
type DecisionInput struct {
	SubmissionID uuid.UUID
	Decision     string // accepted | rejected | submitted (clears the decision)
	Note         string
}

func (s *Service) SetDecisions(ctx context.Context, slug string, items []DecisionInput) ([]SubDecisionRow, error) {
	u, c, err := s.chairConference(ctx, slug)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, httpx.BadRequest("List at least one decision.")
	}
	if c.Status == confDraft {
		return nil, errConfDraft
	}
	ids := make([]uuid.UUID, 0, len(items))
	fields := map[string]string{}
	for i := range items {
		it := &items[i]
		it.Note = strings.TrimSpace(it.Note)
		switch it.Decision {
		case statusAccepted, statusRejected, statusSubmitted:
		default:
			fields["items."+strconv.Itoa(i)+".decision"] = "Choose accepted, rejected or submitted."
		}
		if runes(it.Note) > maxNoteLen {
			fields["items."+strconv.Itoa(i)+".note"] = "The note can be at most 5000 characters."
		}
		ids = append(ids, it.SubmissionID)
	}
	if _, err := uniqueIDs(ids); err != nil {
		return nil, err
	}
	if len(fields) > 0 {
		return nil, httpx.Validation(fields)
	}
	stored, err := s.storedConflicts(ctx, c, u)
	if err != nil {
		return nil, err
	}
	updated := make([]db.Submission, 0, len(items))
	err = pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		subs, err := lockAll(ctx, q, c, ids)
		if err != nil {
			return err
		}
		authors, err := q.ListAuthors(ctx, ids)
		if err != nil {
			return err
		}
		for _, it := range items {
			sub := subs[it.SubmissionID]
			if sub.Status == statusWithdrawn {
				return errWithdrawnPaper(sub.Number)
			}
			if u.IsSiteAdmin {
				continue // site admins may decide their own / conflicted papers
			}
			if isAuthorOf(u, sub, authors) {
				return errOwnPaper(sub.Number)
			}
			if stored[sub.ID] {
				return errConflictedPaper(sub.Number)
			}
		}
		now := s.now()
		for _, it := range items {
			sub, err := q.SetDecision(ctx, db.SetDecisionParams{ID: it.SubmissionID, Status: it.Decision, Note: it.Note, Now: now})
			if err != nil {
				return err
			}
			updated = append(updated, sub)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.decisionRows(ctx, u, c, updated)
}

// isAuthorOf: u submitted sub or is listed as one of its authors (by account or email).
func isAuthorOf(u *auth.User, sub db.Submission, authors []db.Author) bool {
	if sub.SubmitterID == u.ID {
		return true
	}
	for _, a := range authors {
		if a.SubmissionID == sub.ID && ((a.UserID.Valid && a.UserID.UUID == u.ID) || strings.EqualFold(a.Email, u.Email)) {
			return true
		}
	}
	return false
}

// ---------- notify ----------

// NotifyDecisions reveals the recorded decision of each listed accepted/rejected submission to its
// authors and publishes DecisionNotified (decision email, acceptance letter). Undecided and
// withdrawn submissions are skipped.
func (s *Service) NotifyDecisions(ctx context.Context, slug string, ids []uuid.UUID) (notified, skipped int, err error) {
	u, c, err := s.chairConference(ctx, slug)
	if err != nil {
		return 0, 0, err
	}
	if _, err := uniqueIDs(ids); err != nil {
		return 0, 0, err
	}
	stored, err := s.storedConflicts(ctx, c, u)
	if err != nil {
		return 0, 0, err
	}
	err = pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		notified, skipped = 0, 0
		q := s.q.WithTx(tx)
		subs, err := lockAll(ctx, q, c, ids)
		if err != nil {
			return err
		}
		allAuthors, err := q.ListAuthors(ctx, ids)
		if err != nil {
			return err
		}
		for _, sub := range subs { // conflicted chairs may not notify (that would reveal the decision)
			if u.IsSiteAdmin {
				continue // site admins may notify their own / conflicted papers
			}
			if isAuthorOf(u, sub, allAuthors) {
				return errOwnPaper(sub.Number)
			}
			if stored[sub.ID] {
				return errConflictedPaper(sub.Number)
			}
		}
		now := s.now()
		for _, id := range ids {
			if !decided(subs[id].Status) {
				skipped++
				continue
			}
			sub, err := q.MarkDecisionNotified(ctx, db.MarkDecisionNotifiedParams{ID: id, Now: now})
			if err != nil {
				return err
			}
			authors, err := q.ListAuthors(ctx, []uuid.UUID{id})
			if err != nil {
				return err
			}
			rows := make([]authorRow, 0, len(authors))
			names := make([]string, 0, len(authors))
			for _, a := range authors {
				rows = append(rows, authorRow{in: SubAuthorInput{Email: a.Email, IsCorresponding: a.IsCorresponding}})
				names = append(names, fullName(a.FirstName, a.LastName))
			}
			recipients, err := s.recipients(ctx, sub.SubmitterID, rows)
			if err != nil {
				return err
			}
			if err := s.bus.Publish(ctx, tx, events.DecisionNotified{
				SubmissionID: sub.ID, ConferenceID: c.ID, Slug: c.Slug, ConferenceName: c.Name, Acronym: c.Acronym,
				Number: int(sub.Number), Title: sub.Title, AuthorNames: strings.Join(names, ", "), Decision: sub.Status,
				Note: sub.DecisionNote, Recipients: recipients,
			}); err != nil {
				return err
			}
			notified++
		}
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	return notified, skipped, nil
}

// ---------- presented ----------

var errPresentNotAccepted = httpx.NewError(http.StatusConflict, "not_accepted", "Only accepted papers can be marked as presented.")

func (s *Service) MarkPresented(ctx context.Context, slug string, ids []uuid.UUID, presented bool) (int, error) {
	_, c, err := s.chairConference(ctx, slug)
	if err != nil {
		return 0, err
	}
	if _, err := uniqueIDs(ids); err != nil {
		return 0, err
	}
	var n int64
	err = pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		subs, err := lockAll(ctx, q, c, ids)
		if err != nil {
			return err
		}
		for _, sub := range subs {
			if sub.Status != statusAccepted {
				return errPresentNotAccepted
			}
		}
		n, err = q.SetPresented(ctx, db.SetPresentedParams{ConferenceID: c.ID, Ids: ids, Presented: presented, Now: s.now()})
		return err
	})
	if err != nil {
		return 0, err
	}
	return int(n), nil
}
