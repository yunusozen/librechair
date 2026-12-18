// Package ai: background analysis of submitted papers (summary, key points, draft review and chair-only
// checks). Conferences come from confinfo.Directory, submissions and their files from
// subinfo.Directory and roles from authz.Resolver; this module only touches its own table (ai_analyses).
package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/librechair/librechair/internal/modules/ai/db"
	"github.com/librechair/librechair/internal/platform/aiinfo"
	"github.com/librechair/librechair/internal/platform/auth"
	"github.com/librechair/librechair/internal/platform/authz"
	"github.com/librechair/librechair/internal/platform/confinfo"
	pdb "github.com/librechair/librechair/internal/platform/db"
	"github.com/librechair/librechair/internal/platform/httpx"
	"github.com/librechair/librechair/internal/platform/queue"
	"github.com/librechair/librechair/internal/platform/subinfo"
)

const (
	stPending = "pending"
	stRunning = "running"
	stDone    = "done"
	stFailed  = "failed"
	stSkipped = "skipped"

	kindPaper     = "paper"
	subWithdrawn  = "withdrawn"
	blindDouble   = "double"
	jobAttempts   = 4
	jobTimeout    = 15 * time.Minute
	defaultMaxPDF = 30
)

var (
	errUnavailable = httpx.NewError(http.StatusConflict, "ai_unavailable", "AI assistance is not available: it is switched off for this conference or no AI provider is configured on the server.")
	errNoPaper     = httpx.NewError(http.StatusConflict, "no_paper", "This submission has no paper to analyse.")
	errConflict    = httpx.NewError(http.StatusForbidden, "conflict", "You have a conflict of interest with this paper.")
)

// ConflictChecker reports the submissions of a conference a user is conflicted with (implemented by
// the review module: hard and stored conflicts). Optional: without it only authorship counts.
type ConflictChecker interface {
	ConflictedSubmissionIDs(ctx context.Context, conferenceID, userID uuid.UUID) ([]uuid.UUID, error)
}

// Options configures the module from the server settings.
type Options struct {
	Available bool   // an AI provider is configured (config.AIAvailable)
	Model     string // shown to chairs
	MaxPDFMB  int
}

type Service struct {
	pool      *pgxpool.Pool
	q         *db.Queries
	queue     *queue.Queue
	confs     confinfo.Directory
	subs      subinfo.Directory
	roles     authz.Resolver
	analyzer  Analyzer // nil when !opts.Available
	opts      Options
	conflicts ConflictChecker // optional
}

// SetConflictChecker wires the review module's conflict information.
func (s *Service) SetConflictChecker(c ConflictChecker) { s.conflicts = c }

var _ aiinfo.Reader = (*Service)(nil)

func NewService(pool *pgxpool.Pool, q *queue.Queue, confs confinfo.Directory, subs subinfo.Directory, roles authz.Resolver, analyzer Analyzer, opts Options) *Service {
	if opts.MaxPDFMB <= 0 {
		opts.MaxPDFMB = defaultMaxPDF
	}
	if analyzer == nil {
		opts.Available = false
	}
	return &Service{pool: pool, q: db.New(pool), queue: q, confs: confs, subs: subs, roles: roles, analyzer: analyzer, opts: opts}
}

// SetAnalyzer replaces the provider (tests).
func (s *Service) SetAnalyzer(a Analyzer) { s.analyzer = a; s.opts.Available = a != nil }

// ---------- jobs ----------

type analyzeArgs struct {
	SubmissionID uuid.UUID `json:"submissionId"`
	FileID       uuid.UUID `json:"fileId"`
}

func (analyzeArgs) Kind() string { return "ai_analyze" }

func (analyzeArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: jobAttempts, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: []rivertype.JobState{
		rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRunning, rivertype.JobStateScheduled, rivertype.JobStateRetryable,
	}}}
}

type analyzeWorker struct {
	river.WorkerDefaults[analyzeArgs]
	svc *Service
}

func (w *analyzeWorker) Timeout(*river.Job[analyzeArgs]) time.Duration { return jobTimeout }

func (w *analyzeWorker) Work(ctx context.Context, job *river.Job[analyzeArgs]) error {
	return w.svc.RunAnalysis(ctx, job.Args.SubmissionID, job.Args.FileID, job.Attempt, job.MaxAttempts)
}

// queueTx stores a pending analysis of fileID and enqueues the job, inside tx.
func (s *Service) queueTx(ctx context.Context, tx pgx.Tx, subID, fileID uuid.UUID) error {
	if err := s.q.WithTx(tx).QueueAnalysis(ctx, db.QueueAnalysisParams{SubmissionID: subID, SourceFileID: nullID(fileID)}); err != nil {
		return err
	}
	_, err := s.queue.InsertTx(ctx, tx, analyzeArgs{SubmissionID: subID, FileID: fileID}, nil)
	return err
}

// OnPaperUploaded handles events.PaperUploaded: every new paper version of a conference with AI enabled
// is analysed (superseding any earlier analysis).
func (s *Service) OnPaperUploaded(ctx context.Context, subID, fileID uuid.UUID, kind string) error {
	if kind == kindCameraReady {
		return s.onCameraReadyUploaded(ctx, subID, fileID)
	}
	if kind != kindPaper || !s.opts.Available {
		return nil
	}
	sub, err := s.subs.ByID(ctx, subID)
	if errors.Is(err, httpx.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if sub.Status == subWithdrawn {
		return nil
	}
	conf, err := s.confs.ByID(ctx, sub.ConferenceID)
	if errors.Is(err, httpx.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if !conf.AIEnabled {
		return nil
	}
	return pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error { return s.queueTx(ctx, tx, subID, fileID) })
}

// RunAnalysis performs one attempt of an analysis job. It is a no-op when a newer upload (or a newer
// rerun request for another file) superseded fileID. Retryable errors are returned to the queue until
// the last attempt, which marks the analysis failed.
func (s *Service) RunAnalysis(ctx context.Context, subID, fileID uuid.UUID, attempt, maxAttempts int) error {
	key := db.MarkRunningParams{SubmissionID: subID, SourceFileID: nullID(fileID)}
	n, err := s.q.MarkRunning(ctx, key)
	if err != nil {
		return err
	}
	if n == 0 {
		return nil // superseded, finished meanwhile, or removed
	}
	if s.analyzer == nil {
		return s.finish(ctx, subID, fileID, stFailed, "No AI provider is configured on the server.", "", 0, 0)
	}

	in, err := s.input(ctx, subID, fileID)
	var skip *skipError
	switch {
	case errors.As(err, &skip):
		return s.finish(ctx, subID, fileID, stSkipped, skip.msg, "", 0, 0)
	case err != nil:
		return s.retryOrFail(ctx, subID, fileID, attempt, maxAttempts, &retryableError{Message: "The paper could not be loaded.", Err: err})
	}

	out, err := s.analyzer.Analyze(ctx, in)
	if err != nil {
		return s.retryOrFail(ctx, subID, fileID, attempt, maxAttempts, err)
	}
	res := normalize(out.Result)
	raw, err := json.Marshal(res)
	if err != nil {
		return err
	}
	_, err = s.q.MarkDone(ctx, db.MarkDoneParams{SubmissionID: subID, SourceFileID: nullID(fileID), Model: out.Model, Result: raw,
		InputTokens: int32(out.InputTokens), OutputTokens: int32(out.OutputTokens)})
	return err
}

// retryOrFail records a failed attempt: permanent errors and the last attempt end the analysis.
func (s *Service) retryOrFail(ctx context.Context, subID, fileID uuid.UUID, attempt, maxAttempts int, err error) error {
	msg := userMessage(err)
	var ue *usageError
	in, out, model := 0, 0, ""
	if errors.As(err, &ue) {
		in, out, model = ue.inputTokens, ue.outputTokens, ue.model
	}
	var perm *permanentError
	if errors.As(err, &perm) || attempt >= maxAttempts {
		slog.WarnContext(ctx, "ai analysis failed", "submission", subID, "attempt", attempt, "err", err)
		return s.finish(ctx, subID, fileID, stFailed, msg, model, in, out)
	}
	slog.InfoContext(ctx, "ai analysis attempt failed, retrying", "submission", subID, "attempt", attempt, "err", err)
	if _, e := s.q.MarkRetrying(ctx, db.MarkRetryingParams{SubmissionID: subID, SourceFileID: nullID(fileID),
		Error:       fmt.Sprintf("Attempt %d of %d failed: %s Retrying.", attempt, maxAttempts, msg),
		InputTokens: int32(in), OutputTokens: int32(out)}); e != nil {
		return e
	}
	return err
}

func (s *Service) finish(ctx context.Context, subID, fileID uuid.UUID, status, msg, model string, in, out int) error {
	_, err := s.q.MarkFinished(ctx, db.MarkFinishedParams{SubmissionID: subID, SourceFileID: nullID(fileID), Status: status,
		Error: msg, Model: model, InputTokens: int32(in), OutputTokens: int32(out)})
	return err
}

type skipError struct{ msg string }

func (e *skipError) Error() string { return e.msg }

// input loads the paper and its context. Papers that cannot be analysed return a *skipError.
func (s *Service) input(ctx context.Context, subID, fileID uuid.UUID) (Input, error) {
	sub, err := s.subs.ByID(ctx, subID)
	if err != nil {
		return Input{}, err
	}
	conf, err := s.confs.ByID(ctx, sub.ConferenceID)
	if err != nil {
		return Input{}, err
	}
	limit := int64(s.opts.MaxPDFMB) << 20
	file, body, err := s.subs.OpenFile(ctx, subID, fileID)
	if errors.Is(err, httpx.ErrNotFound) {
		return Input{}, &skipError{"The paper file no longer exists."}
	}
	if err != nil {
		return Input{}, err
	}
	defer body.Close()
	if ct := strings.ToLower(file.ContentType); ct != "" && ct != "application/pdf" {
		return Input{}, &skipError{"The paper is not a PDF file, so it was not analysed."}
	}
	tooLarge := &skipError{fmt.Sprintf("The PDF is larger than %d MB, the limit for AI analysis on this server (AI_MAX_PDF_MB).", s.opts.MaxPDFMB)}
	if file.SizeBytes > limit {
		return Input{}, tooLarge
	}
	pdf, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return Input{}, err
	}
	if int64(len(pdf)) > limit {
		return Input{}, tooLarge
	}

	in := Input{PDF: pdf, Title: sub.Title, Abstract: sub.Abstract, Keywords: sub.Keywords, ConferenceName: conf.Name,
		DoubleBlind: conf.BlindReview == blindDouble, ChairInstructions: conf.AIInstructions}
	if conf.Acronym != "" && !strings.Contains(conf.Name, conf.Acronym) {
		in.ConferenceName += " (" + conf.Acronym + ")"
	}
	for _, t := range conf.Topics {
		in.ConferenceTopics = append(in.ConferenceTopics, t.Name)
		for _, id := range sub.TopicIDs {
			if id == t.ID {
				in.PaperTopics = append(in.PaperTopics, t.Name)
			}
		}
	}
	if sub.TrackID.Valid {
		for _, t := range conf.Tracks {
			if t.ID == sub.TrackID.UUID {
				in.Track = t.Name
			}
		}
	}
	return in, nil
}

// ---------- reader for other modules ----------

// ForSubmission implements aiinfo.Reader.
func (s *Service) ForSubmission(ctx context.Context, submissionID uuid.UUID) (*aiinfo.Analysis, error) {
	row, err := s.q.GetAnalysis(ctx, submissionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	a := toInfo(row)
	return &a, nil
}

func toInfo(row db.AiAnalysis) aiinfo.Analysis {
	return aiinfo.Analysis{SubmissionID: row.SubmissionID, Status: row.Status, Model: row.Model, Result: decodeResult(row),
		Error: row.Error, CompletedAt: row.CompletedAt}
}

// decodeResult returns the stored result with nil lists replaced by empty ones (only done rows have one).
func decodeResult(row db.AiAnalysis) aiinfo.Result {
	var r aiinfo.Result
	if row.Status == stDone && len(row.Result) > 0 {
		if err := json.Unmarshal(row.Result, &r); err != nil {
			slog.Error("ai: stored result is not valid JSON", "submission", row.SubmissionID, "err", err)
			r = aiinfo.Result{}
		}
	}
	r.KeyPoints = nonNil(r.KeyPoints)
	r.Warnings.Anonymity = nonNil(r.Warnings.Anonymity)
	r.Warnings.Scope = nonNil(r.Warnings.Scope)
	r.Warnings.Format = nonNil(r.Warnings.Format)
	r.Tr.KeyPoints = nonNil(r.Tr.KeyPoints)
	r.Tr.Warnings.Anonymity = nonNil(r.Tr.Warnings.Anonymity)
	r.Tr.Warnings.Scope = nonNil(r.Tr.Warnings.Scope)
	r.Tr.Warnings.Format = nonNil(r.Tr.Warnings.Format)
	return r
}

// ---------- chair endpoints ----------

func (s *Service) chair(ctx context.Context, slug string) (confinfo.Conference, error) {
	if _, _, err := authz.RequireChair(ctx, s.roles, slug); err != nil {
		return confinfo.Conference{}, err
	}
	return s.confs.BySlug(ctx, slug)
}

// conflicted reports whether the caller is conflicted with sub: submitter or listed author (by
// account or email), or a stored conflict known to the conflict checker. Chairs get nothing about
// the AI analysis of such papers (it contains anonymity warnings and a draft review).
func (s *Service) conflicted(ctx context.Context, sub subinfo.Submission, stored map[uuid.UUID]bool) bool {
	u := auth.UserFrom(ctx)
	if u == nil {
		return true
	}
	if stored[sub.ID] || sub.SubmitterID == u.ID {
		return true
	}
	for _, a := range sub.Authors {
		if (a.UserID.Valid && a.UserID.UUID == u.ID) || (u.Email != "" && strings.EqualFold(strings.TrimSpace(a.Email), u.Email)) {
			return true
		}
	}
	return false
}

// storedConflicts returns the submissions of conf the caller is conflicted with per the checker.
func (s *Service) storedConflicts(ctx context.Context, conf confinfo.Conference) (map[uuid.UUID]bool, error) {
	out := map[uuid.UUID]bool{}
	u := auth.UserFrom(ctx)
	if s.conflicts == nil || u == nil {
		return out, nil
	}
	ids, err := s.conflicts.ConflictedSubmissionIDs(ctx, conf.ID, u.ID)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// chairPaper loads a submission of conf for a chair who is not conflicted with it (403 conflict).
func (s *Service) chairPaper(ctx context.Context, conf confinfo.Conference, id uuid.UUID) (subinfo.Submission, error) {
	sub, err := s.submissionIn(ctx, conf, id)
	if err != nil {
		return sub, err
	}
	stored, err := s.storedConflicts(ctx, conf)
	if err != nil {
		return sub, err
	}
	if s.conflicted(ctx, sub, stored) {
		return sub, errConflict
	}
	return sub, nil
}

func (s *Service) usable(conf confinfo.Conference) bool { return s.opts.Available && conf.AIEnabled }

func (s *Service) List(ctx context.Context, slug string) (AiOverview, error) {
	conf, err := s.chair(ctx, slug)
	if err != nil {
		return AiOverview{}, err
	}
	subs, err := s.subs.ByConference(ctx, conf.ID)
	if err != nil {
		return AiOverview{}, err
	}
	rows, err := s.rows(ctx, subs)
	if err != nil {
		return AiOverview{}, err
	}
	stored, err := s.storedConflicts(ctx, conf)
	if err != nil {
		return AiOverview{}, err
	}
	out := AiOverview{Available: s.opts.Available, Enabled: conf.AIEnabled, Model: s.opts.Model, Items: []AiOverviewItem{}}
	for _, sub := range subs {
		if sub.Status == subWithdrawn || s.conflicted(ctx, sub, stored) {
			continue // papers the chair is conflicted with are left out (and out of the totals)
		}
		it := AiOverviewItem{SubmissionId: sub.ID, Number: sub.Number, Title: sub.Title, Status: None}
		if row, ok := rows[sub.ID]; ok {
			it.Status = AiStatus(row.Status)
			it.Model = strPtr(row.Model)
			it.Error = strPtr(row.Error)
			it.WarningCount = warningCount(decodeResult(row).Warnings)
			it.InputTokens, it.OutputTokens = int(row.InputTokens), int(row.OutputTokens)
			it.CompletedAt = row.CompletedAt
		}
		out.TotalInputTokens += it.InputTokens
		out.TotalOutputTokens += it.OutputTokens
		out.Items = append(out.Items, it)
	}
	return out, nil
}

func (s *Service) rows(ctx context.Context, subs []subinfo.Submission) (map[uuid.UUID]db.AiAnalysis, error) {
	ids := make([]uuid.UUID, 0, len(subs))
	for _, sub := range subs {
		ids = append(ids, sub.ID)
	}
	out := map[uuid.UUID]db.AiAnalysis{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.q.ListAnalyses(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.SubmissionID] = r
	}
	return out, nil
}

// submissionIn loads a submission of conf (404 for other conferences).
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

func (s *Service) Get(ctx context.Context, slug string, subID uuid.UUID) (AiAnalysis, error) {
	conf, err := s.chair(ctx, slug)
	if err != nil {
		return AiAnalysis{}, err
	}
	sub, err := s.chairPaper(ctx, conf, subID)
	if err != nil {
		return AiAnalysis{}, err
	}
	out := AiAnalysis{SubmissionId: sub.ID, Number: sub.Number, Title: sub.Title, Status: None, KeyPoints: []string{},
		Warnings: AiWarnings{Anonymity: []string{}, Scope: []string{}, Format: []string{}}}
	row, err := s.q.GetAnalysis(ctx, sub.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return AiAnalysis{}, err
	}
	res := decodeResult(row)
	out.Status = AiStatus(row.Status)
	out.Model, out.Error = strPtr(row.Model), strPtr(row.Error)
	out.InputTokens, out.OutputTokens = int(row.InputTokens), int(row.OutputTokens)
	out.CompletedAt = row.CompletedAt
	out.KeyPoints = res.KeyPoints
	out.Warnings = AiWarnings{Anonymity: res.Warnings.Anonymity, Scope: res.Warnings.Scope, Format: res.Warnings.Format}
	if row.Status == stDone {
		out.Summary = &res.Summary
		d := res.Draft
		out.Draft = &AiDraft{Summary: d.Summary, Strengths: d.Strengths, Weaknesses: d.Weaknesses, CommentsToAuthors: d.CommentsToAuthors,
			ConfidentialComments: d.ConfidentialComments, OverallScore: d.OverallScore, Confidence: d.Confidence, Originality: d.Originality,
			TechnicalQuality: d.TechnicalQuality, Clarity: d.Clarity, Relevance: d.Relevance}
		if t := res.Tr; t.Summary != "" {
			out.Translation = &AiTranslation{Summary: t.Summary, KeyPoints: t.KeyPoints,
				Draft:    AiDraftText{Summary: t.Draft.Summary, Strengths: t.Draft.Strengths, Weaknesses: t.Draft.Weaknesses, CommentsToAuthors: t.Draft.CommentsToAuthors, ConfidentialComments: t.Draft.ConfidentialComments},
				Warnings: AiWarnings{Anonymity: t.Warnings.Anonymity, Scope: t.Warnings.Scope, Format: t.Warnings.Format}}
		}
	}
	if row.SourceFileID.Valid {
		for _, f := range sub.Files {
			if f.ID == row.SourceFileID.UUID {
				v := f.Version
				out.PaperVersion = &v
			}
		}
	}
	return out, nil
}

// Rerun queues a fresh analysis of the current paper version.
func (s *Service) Rerun(ctx context.Context, slug string, subID uuid.UUID) error {
	conf, err := s.chair(ctx, slug)
	if err != nil {
		return err
	}
	sub, err := s.chairPaper(ctx, conf, subID)
	if err != nil {
		return err
	}
	if !s.usable(conf) {
		return errUnavailable
	}
	if sub.Status == subWithdrawn {
		return httpx.ErrNotFound
	}
	paper, ok := sub.CurrentPaper()
	if !ok {
		return errNoPaper
	}
	return pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error { return s.queueTx(ctx, tx, sub.ID, paper.ID) })
}

// AnalyzeAll queues every active submission whose current paper has no analysis or a failed one.
func (s *Service) AnalyzeAll(ctx context.Context, slug string) (int, error) {
	conf, err := s.chair(ctx, slug)
	if err != nil {
		return 0, err
	}
	if !s.usable(conf) {
		return 0, errUnavailable
	}
	subs, err := s.subs.ByConference(ctx, conf.ID)
	if err != nil {
		return 0, err
	}
	rows, err := s.rows(ctx, subs)
	if err != nil {
		return 0, err
	}
	n := 0
	err = pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		for _, sub := range subs {
			if sub.Status == subWithdrawn {
				continue
			}
			paper, ok := sub.CurrentPaper()
			if !ok {
				continue
			}
			row, has := rows[sub.ID]
			stale := has && (!row.SourceFileID.Valid || row.SourceFileID.UUID != paper.ID)
			if has && row.Status != stFailed && !stale {
				continue
			}
			if err := s.queueTx(ctx, tx, sub.ID, paper.ID); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return n, err
}

// ---------- helpers ----------

func nullID(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: true} }

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
