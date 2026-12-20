package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/librechair/librechair/internal/modules/ai/db"
	"github.com/librechair/librechair/internal/platform/confinfo"
	pdb "github.com/librechair/librechair/internal/platform/db"
	"github.com/librechair/librechair/internal/platform/httpx"
	"github.com/librechair/librechair/internal/platform/subinfo"
)

const (
	kindCameraReady = "camera_ready"
	maxTemplateMB   = 10
	maxRulesLen     = 20000
)

var errNoCameraReady = httpx.NewError(http.StatusConflict, "no_camera_ready", "This submission has no camera-ready file to check.")

// FormatChecker is implemented by providers that can check a camera-ready file against format rules.
type FormatChecker interface {
	CheckFormat(ctx context.Context, in FormatInput) (FormatOutput, error)
}

// FormatInput is everything the model gets about one camera-ready file.
type FormatInput struct {
	PDF            []byte
	Template       []byte // the conference's model paper; may be empty
	Rules          string
	ConferenceName string
	Title          string
	Pages          int
	PageSize       string
	Layout         *layoutFacts // measured with poppler; nil when unavailable
	TemplateLayout *layoutFacts
	Images         string // embedded raster image resolution summary from poppler; empty when unavailable
}

// formatItem is one checked rule.
type formatItem struct {
	Name     string `json:"name"`
	Status   string `json:"status"` // pass | fail | warn | unsure
	Detail   string `json:"detail"`
	DetailTr string `json:"detailTr"`
}

// FormatResult is what is stored in ai_format_checks.result.
type FormatResult struct {
	Summary   string       `json:"summary"`
	SummaryTr string       `json:"summaryTr"`
	Pages     int          `json:"pages"`
	Checks    []formatItem `json:"checks"`
}

type FormatOutput struct {
	Result       FormatResult
	Model        string
	InputTokens  int
	OutputTokens int
}

// verdict: fail if any rule failed, unsure if any is unsure, else pass.
func (r FormatResult) verdict() string {
	v := "pass"
	for _, c := range r.Checks {
		switch c.Status {
		case "fail":
			return "fail"
		case "unsure":
			v = "unsure"
		}
	}
	return v
}

func (r FormatResult) counts() (fail, unsure, warn int) {
	for _, c := range r.Checks {
		switch c.Status {
		case "fail":
			fail++
		case "unsure":
			unsure++
		case "warn":
			warn++
		}
	}
	return
}

func normalizeFormat(r FormatResult) FormatResult {
	r.Summary, r.SummaryTr = strings.TrimSpace(r.Summary), strings.TrimSpace(r.SummaryTr)
	out := make([]formatItem, 0, len(r.Checks))
	for _, c := range r.Checks {
		c.Name, c.Detail, c.DetailTr = strings.TrimSpace(c.Name), strings.TrimSpace(c.Detail), strings.TrimSpace(c.DetailTr)
		if c.Name == "" {
			continue
		}
		if c.Status != "pass" && c.Status != "fail" && c.Status != "warn" {
			c.Status = "unsure"
		}
		out = append(out, c)
	}
	r.Checks = out
	return r
}

// ---------- jobs ----------

type formatArgs struct {
	SubmissionID uuid.UUID `json:"submissionId"`
	FileID       uuid.UUID `json:"fileId"`
}

func (formatArgs) Kind() string { return "ai_format_check" }

func (formatArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: jobAttempts, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: []rivertype.JobState{
		rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRunning, rivertype.JobStateScheduled, rivertype.JobStateRetryable,
	}}}
}

type formatWorker struct {
	river.WorkerDefaults[formatArgs]
	svc *Service
}

func (w *formatWorker) Timeout(*river.Job[formatArgs]) time.Duration { return jobTimeout }

func (w *formatWorker) Work(ctx context.Context, job *river.Job[formatArgs]) error {
	return w.svc.RunFormatCheck(ctx, job.Args.SubmissionID, job.Args.FileID, job.Attempt, job.MaxAttempts)
}

func (s *Service) queueFormatTx(ctx context.Context, tx pgx.Tx, subID, fileID uuid.UUID) error {
	if err := s.q.WithTx(tx).QueueFormatCheck(ctx, db.QueueFormatCheckParams{SubmissionID: subID, SourceFileID: nullID(fileID)}); err != nil {
		return err
	}
	_, err := s.queue.InsertTx(ctx, tx, formatArgs{SubmissionID: subID, FileID: fileID}, nil)
	return err
}

func currentCameraReady(sub subinfo.Submission) (subinfo.File, bool) {
	for _, f := range sub.Files {
		if f.Kind == kindCameraReady {
			return f, true
		}
	}
	return subinfo.File{}, false
}

// hasRules reports whether the conference has format rules to check against.
func (s *Service) hasRules(ctx context.Context, confID uuid.UUID) bool {
	r, err := s.q.GetFormatRules(ctx, confID)
	return err == nil && strings.TrimSpace(r.Rules) != ""
}

// onCameraReadyUploaded checks every new camera-ready file when AI is on and the conference has rules.
func (s *Service) onCameraReadyUploaded(ctx context.Context, subID, fileID uuid.UUID) error {
	if !s.opts.Available {
		return nil
	}
	sub, err := s.subs.ByID(ctx, subID)
	if errors.Is(err, httpx.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	conf, err := s.confs.ByID(ctx, sub.ConferenceID)
	if errors.Is(err, httpx.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if !conf.AIEnabled || !s.hasRules(ctx, conf.ID) {
		return nil
	}
	return pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error { return s.queueFormatTx(ctx, tx, subID, fileID) })
}

// RunFormatCheck performs one attempt of a format check job.
func (s *Service) RunFormatCheck(ctx context.Context, subID, fileID uuid.UUID, attempt, maxAttempts int) error {
	n, err := s.q.MarkFormatRunning(ctx, db.MarkFormatRunningParams{SubmissionID: subID, SourceFileID: nullID(fileID)})
	if err != nil {
		return err
	}
	if n == 0 {
		return nil
	}
	checker, _ := s.analyzer.(FormatChecker)
	if checker == nil {
		return s.finishFormat(ctx, subID, fileID, stFailed, "No AI provider is configured on the server.", "", 0, 0)
	}
	in, err := s.formatInput(ctx, subID, fileID)
	var skip *skipError
	switch {
	case errors.As(err, &skip):
		return s.finishFormat(ctx, subID, fileID, stSkipped, skip.msg, "", 0, 0)
	case err != nil:
		return s.retryOrFailFormat(ctx, subID, fileID, attempt, maxAttempts, &retryableError{Message: "The file could not be loaded.", Err: err})
	}
	out, err := checker.CheckFormat(ctx, in)
	if err != nil {
		return s.retryOrFailFormat(ctx, subID, fileID, attempt, maxAttempts, err)
	}
	res := normalizeFormat(out.Result)
	res.Pages = in.Pages
	raw, err := json.Marshal(res)
	if err != nil {
		return err
	}
	_, err = s.q.MarkFormatDone(ctx, db.MarkFormatDoneParams{SubmissionID: subID, SourceFileID: nullID(fileID), Model: out.Model, Result: raw,
		InputTokens: int32(out.InputTokens), OutputTokens: int32(out.OutputTokens)})
	return err
}

func (s *Service) retryOrFailFormat(ctx context.Context, subID, fileID uuid.UUID, attempt, maxAttempts int, err error) error {
	msg := userMessage(err)
	var ue *usageError
	in, out, model := 0, 0, ""
	if errors.As(err, &ue) {
		in, out, model = ue.inputTokens, ue.outputTokens, ue.model
	}
	var perm *permanentError
	if errors.As(err, &perm) || attempt >= maxAttempts {
		slog.WarnContext(ctx, "ai format check failed", "submission", subID, "attempt", attempt, "err", err)
		return s.finishFormat(ctx, subID, fileID, stFailed, msg, model, in, out)
	}
	if _, e := s.q.MarkFormatRetrying(ctx, db.MarkFormatRetryingParams{SubmissionID: subID, SourceFileID: nullID(fileID),
		Error:       fmt.Sprintf("Attempt %d of %d failed: %s Retrying.", attempt, maxAttempts, msg),
		InputTokens: int32(in), OutputTokens: int32(out)}); e != nil {
		return e
	}
	return err
}

func (s *Service) finishFormat(ctx context.Context, subID, fileID uuid.UUID, status, msg, model string, in, out int) error {
	_, err := s.q.MarkFormatFinished(ctx, db.MarkFormatFinishedParams{SubmissionID: subID, SourceFileID: nullID(fileID), Status: status,
		Error: msg, Model: model, InputTokens: int32(in), OutputTokens: int32(out)})
	return err
}

func (s *Service) formatInput(ctx context.Context, subID, fileID uuid.UUID) (FormatInput, error) {
	sub, err := s.subs.ByID(ctx, subID)
	if err != nil {
		return FormatInput{}, err
	}
	conf, err := s.confs.ByID(ctx, sub.ConferenceID)
	if err != nil {
		return FormatInput{}, err
	}
	rules, err := s.q.GetFormatRules(ctx, conf.ID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && strings.TrimSpace(rules.Rules) == "") {
		return FormatInput{}, &skipError{"The conference has no format rules to check against."}
	}
	if err != nil {
		return FormatInput{}, err
	}
	limit := int64(s.opts.MaxPDFMB) << 20
	file, body, err := s.subs.OpenFile(ctx, subID, fileID)
	if errors.Is(err, httpx.ErrNotFound) {
		return FormatInput{}, &skipError{"The camera-ready file no longer exists."}
	}
	if err != nil {
		return FormatInput{}, err
	}
	defer body.Close()
	if ct := strings.ToLower(file.ContentType); ct != "" && ct != "application/pdf" {
		return FormatInput{}, &skipError{"The camera-ready file is not a PDF, so it was not checked."}
	}
	tooLarge := &skipError{fmt.Sprintf("The PDF is larger than %d MB, the limit for AI analysis on this server (AI_MAX_PDF_MB).", s.opts.MaxPDFMB)}
	if file.SizeBytes > limit {
		return FormatInput{}, tooLarge
	}
	pdf, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return FormatInput{}, err
	}
	if int64(len(pdf)) > limit {
		return FormatInput{}, tooLarge
	}
	in := FormatInput{PDF: pdf, Template: rules.TemplatePdf, Rules: rules.Rules, ConferenceName: conf.Name, Title: sub.Title}
	in.Pages, in.PageSize = pdfFacts(pdf)
	if in.Pages == 0 {
		// pdfcpu cannot read every PDF; poppler is more tolerant.
		in.Pages, in.PageSize = pdfinfoFacts(ctx, pdf)
	}
	in.Layout = measurePDF(ctx, pdf)
	in.Images = imageFacts(ctx, pdf) + abstractFacts(ctx, pdf)
	if len(rules.TemplatePdf) > 0 {
		in.TemplateLayout = measurePDF(ctx, rules.TemplatePdf)
	}
	return in, nil
}

// pdfFacts measures the page count and the size of the first page; zero values when unreadable.
func pdfFacts(pdf []byte) (int, string) {
	rs := bytes.NewReader(pdf)
	n, err := api.PageCount(context.Background(), rs, nil)
	if err != nil {
		return 0, ""
	}
	size := ""
	if _, err := rs.Seek(0, io.SeekStart); err == nil {
		if dims, err := api.PageDims(context.Background(), rs, nil); err == nil && len(dims) > 0 {
			w, h := dims[0].Width, dims[0].Height
			name := ""
			if near(w, 595.28) && near(h, 841.89) {
				name = " (A4)"
			} else if near(w, 612) && near(h, 792) {
				name = " (US Letter)"
			}
			size = fmt.Sprintf("%.0f x %.0f pt%s", w, h, name)
		}
	}
	return n, size
}

// pdfinfoFacts is the poppler fallback for pdfFacts; zero values when pdfinfo is missing or fails.
func pdfinfoFacts(ctx context.Context, pdf []byte) (int, string) {
	if _, err := exec.LookPath("pdfinfo"); err != nil {
		return 0, ""
	}
	f, err := os.CreateTemp("", "lc-pdfinfo-*.pdf")
	if err != nil {
		return 0, ""
	}
	defer os.Remove(f.Name())
	_, werr := f.Write(pdf)
	f.Close()
	if werr != nil {
		return 0, ""
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "pdfinfo", f.Name()).Output()
	if err != nil {
		return 0, ""
	}
	pages, size := 0, ""
	for _, line := range strings.Split(string(out), "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch strings.TrimSpace(k) {
		case "Pages":
			pages, _ = strconv.Atoi(v)
		case "Page size":
			size = v // e.g. "595.276 x 841.89 pts (A4)"
		}
	}
	return pages, size
}

func near(a, b float64) bool { return a-b < 3 && b-a < 3 }

// ---------- chair endpoints ----------

func (s *Service) GetFormatRules(ctx context.Context, slug string) (FormatRules, error) {
	conf, err := s.chair(ctx, slug)
	if err != nil {
		return FormatRules{}, err
	}
	return s.formatRules(ctx, conf.ID)
}

func (s *Service) formatRules(ctx context.Context, confID uuid.UUID) (FormatRules, error) {
	row, err := s.q.GetFormatRules(ctx, confID)
	if errors.Is(err, pgx.ErrNoRows) {
		return FormatRules{}, nil
	}
	if err != nil {
		return FormatRules{}, err
	}
	t := row.UpdatedAt
	return FormatRules{Rules: row.Rules, HasTemplate: len(row.TemplatePdf) > 0, TemplateName: row.TemplateName, TemplateSize: len(row.TemplatePdf), UpdatedAt: &t}, nil
}

func (s *Service) SetFormatRules(ctx context.Context, slug, rules string) (FormatRules, error) {
	conf, err := s.chair(ctx, slug)
	if err != nil {
		return FormatRules{}, err
	}
	if len(rules) > maxRulesLen {
		return FormatRules{}, httpx.Validation(map[string]string{"rules": "The rules are too long."})
	}
	if err := s.q.UpsertFormatRules(ctx, db.UpsertFormatRulesParams{ConferenceID: conf.ID, Rules: strings.TrimSpace(rules)}); err != nil {
		return FormatRules{}, err
	}
	return s.formatRules(ctx, conf.ID)
}

func (s *Service) SetFormatTemplate(ctx context.Context, slug, name string, body io.Reader) (FormatRules, error) {
	conf, err := s.chair(ctx, slug)
	if err != nil {
		return FormatRules{}, err
	}
	limit := int64(maxTemplateMB) << 20
	pdf, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return FormatRules{}, err
	}
	switch {
	case int64(len(pdf)) > limit:
		return FormatRules{}, httpx.BadRequest(fmt.Sprintf("The template is larger than %d MB.", maxTemplateMB))
	case !bytes.HasPrefix(pdf, []byte("%PDF-")):
		return FormatRules{}, httpx.BadRequest("The template must be a PDF file.")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = "template.pdf"
	}
	if r := []rune(name); len(r) > 200 {
		name = string(r[:200])
	}
	if err := s.q.SetFormatTemplate(ctx, db.SetFormatTemplateParams{ConferenceID: conf.ID, TemplateName: name, TemplatePdf: pdf}); err != nil {
		return FormatRules{}, err
	}
	return s.formatRules(ctx, conf.ID)
}

func (s *Service) DeleteFormatTemplate(ctx context.Context, slug string) error {
	conf, err := s.chair(ctx, slug)
	if err != nil {
		return err
	}
	return s.q.ClearFormatTemplate(ctx, conf.ID)
}

func (s *Service) ListFormatChecks(ctx context.Context, slug string) (FormatOverview, error) {
	conf, err := s.chair(ctx, slug)
	if err != nil {
		return FormatOverview{}, err
	}
	subs, err := s.subs.ByConference(ctx, conf.ID)
	if err != nil {
		return FormatOverview{}, err
	}
	var withFile []subinfo.Submission
	for _, sub := range subs {
		if _, ok := currentCameraReady(sub); ok && sub.Status != subWithdrawn {
			withFile = append(withFile, sub)
		}
	}
	rows := map[uuid.UUID]db.AiFormatCheck{}
	if len(withFile) > 0 {
		ids := make([]uuid.UUID, 0, len(withFile))
		for _, sub := range withFile {
			ids = append(ids, sub.ID)
		}
		list, err := s.q.ListFormatChecks(ctx, ids)
		if err != nil {
			return FormatOverview{}, err
		}
		for _, r := range list {
			rows[r.SubmissionID] = r
		}
	}
	out := FormatOverview{Available: s.opts.Available, Enabled: conf.AIEnabled, HasRules: s.hasRules(ctx, conf.ID), Items: []FormatOverviewItem{}}
	if s.opts.Model != "" {
		out.Model = &s.opts.Model
	}
	for _, sub := range withFile {
		it := FormatOverviewItem{SubmissionId: sub.ID, Number: sub.Number, Title: sub.Title, Presented: sub.Presented, Status: None}
		if row, ok := rows[sub.ID]; ok {
			it.Status = AiStatus(row.Status)
			it.Error = strPtr(row.Error)
			it.InputTokens, it.OutputTokens = int(row.InputTokens), int(row.OutputTokens)
			it.CompletedAt = row.CompletedAt
			if row.Status == stDone {
				res := decodeFormat(row)
				v := FormatOverviewItemVerdict(res.verdict())
				it.Verdict = &v
				it.FailCount, it.UnsureCount, it.WarnCount = res.counts()
			}
		}
		out.TotalInputTokens += it.InputTokens
		out.TotalOutputTokens += it.OutputTokens
		out.Items = append(out.Items, it)
	}
	return out, nil
}

func decodeFormat(row db.AiFormatCheck) FormatResult {
	var r FormatResult
	if row.Status == stDone && len(row.Result) > 0 {
		if err := json.Unmarshal(row.Result, &r); err != nil {
			slog.Error("ai: stored format result is not valid JSON", "submission", row.SubmissionID, "err", err)
			r = FormatResult{}
		}
	}
	if r.Checks == nil {
		r.Checks = []formatItem{}
	}
	return r
}

func (s *Service) GetFormatCheck(ctx context.Context, slug string, subID uuid.UUID) (FormatCheck, error) {
	conf, err := s.chair(ctx, slug)
	if err != nil {
		return FormatCheck{}, err
	}
	sub, err := s.submissionIn(ctx, conf, subID)
	if err != nil {
		return FormatCheck{}, err
	}
	out := FormatCheck{SubmissionId: sub.ID, Number: sub.Number, Title: sub.Title, Status: None, Checks: []FormatItem{}}
	row, err := s.q.GetFormatCheck(ctx, sub.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return FormatCheck{}, err
	}
	out.Status = AiStatus(row.Status)
	out.Model, out.Error = strPtr(row.Model), strPtr(row.Error)
	out.InputTokens, out.OutputTokens = int(row.InputTokens), int(row.OutputTokens)
	out.CompletedAt = row.CompletedAt
	if row.Status == stDone {
		res := decodeFormat(row)
		v := FormatCheckVerdict(res.verdict())
		out.Verdict = &v
		out.Summary, out.SummaryTr = &res.Summary, &res.SummaryTr
		if res.Pages > 0 {
			out.Pages = &res.Pages
		}
		for _, c := range res.Checks {
			out.Checks = append(out.Checks, FormatItem{Name: c.Name, Status: FormatItemStatus(c.Status), Detail: c.Detail, DetailTr: c.DetailTr})
		}
	}
	return out, nil
}

func (s *Service) formatUsable(ctx context.Context, conf confinfo.Conference) error {
	if !s.usable(conf) {
		return errUnavailable
	}
	if !s.hasRules(ctx, conf.ID) {
		return httpx.NewError(http.StatusConflict, "no_rules", "Save the format rules first.")
	}
	return nil
}

func (s *Service) RerunFormatCheck(ctx context.Context, slug string, subID uuid.UUID) error {
	conf, err := s.chair(ctx, slug)
	if err != nil {
		return err
	}
	sub, err := s.submissionIn(ctx, conf, subID)
	if err != nil {
		return err
	}
	if err := s.formatUsable(ctx, conf); err != nil {
		return err
	}
	f, ok := currentCameraReady(sub)
	if !ok || sub.Status == subWithdrawn {
		return errNoCameraReady
	}
	return pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error { return s.queueFormatTx(ctx, tx, sub.ID, f.ID) })
}

func (s *Service) CheckAllFormats(ctx context.Context, slug string) (int, error) {
	conf, err := s.chair(ctx, slug)
	if err != nil {
		return 0, err
	}
	if err := s.formatUsable(ctx, conf); err != nil {
		return 0, err
	}
	subs, err := s.subs.ByConference(ctx, conf.ID)
	if err != nil {
		return 0, err
	}
	var ids []uuid.UUID
	for _, sub := range subs {
		ids = append(ids, sub.ID)
	}
	rows := map[uuid.UUID]db.AiFormatCheck{}
	if len(ids) > 0 {
		list, err := s.q.ListFormatChecks(ctx, ids)
		if err != nil {
			return 0, err
		}
		for _, r := range list {
			rows[r.SubmissionID] = r
		}
	}
	// Once papers are marked as presented, only those are published and certified: skip the rest.
	presentedMode := false
	for _, sub := range subs {
		presentedMode = presentedMode || sub.Presented
	}
	n := 0
	err = pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		for _, sub := range subs {
			f, ok := currentCameraReady(sub)
			if !ok || sub.Status == subWithdrawn || (presentedMode && !sub.Presented) {
				continue
			}
			row, has := rows[sub.ID]
			stale := has && (!row.SourceFileID.Valid || row.SourceFileID.UUID != f.ID)
			if has && row.Status != stFailed && !stale {
				continue
			}
			if err := s.queueFormatTx(ctx, tx, sub.ID, f.ID); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return n, err
}
