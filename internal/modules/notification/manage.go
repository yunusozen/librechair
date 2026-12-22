package notification

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/librechair/librechair/internal/modules/notification/db"
	"github.com/librechair/librechair/internal/platform/auth"
	"github.com/librechair/librechair/internal/platform/authz"
	"github.com/librechair/librechair/internal/platform/confinfo"
	pdb "github.com/librechair/librechair/internal/platform/db"
	"github.com/librechair/librechair/internal/platform/httpx"
	"github.com/librechair/librechair/internal/platform/subinfo"
)

// Chair endpoints: template editor, bulk email, email log.

const (
	maxSubjectLen       = 300
	maxBodyLen          = 100_000
	maxBulkRecipients   = 5000
	bulkSampleSize      = 10
	defaultLogPageLimit = 50
)

var errNotWired = errors.New("notification: module dependencies not set")

func (s *Service) chair(ctx context.Context, slug string) (uuid.UUID, error) {
	if s.resolver == nil {
		return uuid.Nil, errNotWired
	}
	_, roles, err := authz.RequireChair(ctx, s.resolver, slug)
	return roles.ConferenceID, err
}

func (s *Service) ListTemplates(ctx context.Context, slug string) ([]MailTemplate, error) {
	confID, err := s.chair(ctx, slug)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListEmailTemplateOverrides(ctx, confID)
	if err != nil {
		return nil, err
	}
	overrides := make(map[string]db.EmailTemplate, len(rows))
	for _, r := range rows {
		overrides[r.Key] = r
	}
	out := make([]MailTemplate, 0, len(catalog))
	for _, t := range catalog {
		var o *db.EmailTemplate
		if r, ok := overrides[t.Key]; ok {
			o = &r
		}
		m, err := toMailTemplate(t, o)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

func toMailTemplate(t templateInfo, o *db.EmailTemplate) (MailTemplate, error) {
	subject, body, err := defaultSource(t.Key)
	if err != nil {
		return MailTemplate{}, err
	}
	m := MailTemplate{
		Key: t.Key, Name: t.Name, Description: t.Description, Recipients: t.Recipients,
		Subject: subject, Body: body, DefaultSubject: subject, DefaultBody: body, Placeholders: []MailPlaceholder{},
	}
	for _, p := range t.allPlaceholders() {
		m.Placeholders = append(m.Placeholders, MailPlaceholder{Name: "{{." + p.Key + "}}", Description: p.Desc})
	}
	if o != nil {
		m.Subject, m.Body, m.Overridden = o.Subject, o.Body, true
		ts := o.UpdatedAt
		m.UpdatedAt = &ts
	}
	return m, nil
}

// validateTemplate renders subject and body with sample data; errors become 422 field messages.
func validateTemplate(in MailTemplateInput, data map[string]any) (MailRendered, error) {
	fields := map[string]string{}
	if strings.TrimSpace(in.Subject) == "" {
		fields["subject"] = "Subject is required."
	} else if len(in.Subject) > maxSubjectLen {
		fields["subject"] = "Subject is too long."
	}
	if strings.TrimSpace(in.Body) == "" {
		fields["body"] = "Body is required."
	} else if len(in.Body) > maxBodyLen {
		fields["body"] = "Body is too long."
	}
	var out MailRendered
	if fields["subject"] == "" {
		subject, err := renderStrict("subject", in.Subject, data)
		if err != nil {
			fields["subject"] = err.Error()
		}
		out.Subject = oneLine(subject)
	}
	if fields["body"] == "" {
		body, err := renderStrict("body", in.Body, data)
		if err != nil {
			fields["body"] = err.Error()
		}
		out.Body = body
	}
	if len(fields) > 0 {
		return MailRendered{}, httpx.Validation(fields)
	}
	return out, nil
}

func (s *Service) SaveTemplate(ctx context.Context, slug, key string, in MailTemplateInput) (MailTemplate, error) {
	confID, err := s.chair(ctx, slug)
	if err != nil {
		return MailTemplate{}, err
	}
	t, ok := templateByKey(key)
	if !ok {
		return MailTemplate{}, httpx.ErrNotFound
	}
	if _, err := validateTemplate(in, t.sampleData()); err != nil {
		return MailTemplate{}, err
	}
	row, err := s.q.UpsertEmailTemplate(ctx, db.UpsertEmailTemplateParams{ConferenceID: confID, Key: key, Subject: in.Subject, Body: in.Body})
	if err != nil {
		return MailTemplate{}, err
	}
	return toMailTemplate(t, &row)
}

func (s *Service) ResetTemplate(ctx context.Context, slug, key string) error {
	confID, err := s.chair(ctx, slug)
	if err != nil {
		return err
	}
	if _, ok := templateByKey(key); !ok {
		return httpx.ErrNotFound
	}
	return s.q.DeleteEmailTemplate(ctx, db.DeleteEmailTemplateParams{ConferenceID: confID, Key: key})
}

func (s *Service) PreviewTemplate(ctx context.Context, slug, key string, in MailTemplateInput) (MailRendered, error) {
	if _, err := s.chair(ctx, slug); err != nil {
		return MailRendered{}, err
	}
	t, ok := templateByKey(key)
	if !ok {
		return MailRendered{}, httpx.ErrNotFound
	}
	return validateTemplate(in, t.sampleData())
}

// --- bulk email ---

type recipient struct{ Email, Name string }

// recipientSet collects recipients in order, de-duplicated by email (case-insensitive).
type recipientSet struct {
	seen map[string]bool
	list []recipient
}

func (r *recipientSet) add(email, name string) {
	email = strings.TrimSpace(email)
	k := strings.ToLower(email)
	if email == "" || r.seen[k] {
		return
	}
	if r.seen == nil {
		r.seen = map[string]bool{}
	}
	r.seen[k] = true
	r.list = append(r.list, recipient{Email: email, Name: strings.TrimSpace(name)})
}

type BulkResult struct {
	Recipients int      `json:"recipients"`
	Sample     []string `json:"sample"`
	Sent       bool     `json:"sent"`

	// external_list only
	SkippedSuppressed  int      `json:"skippedSuppressed"`
	SkippedAlreadySent int      `json:"skippedAlreadySent"`
	Invalid            []string `json:"invalid"`
}

func (s *Service) SendBulk(ctx context.Context, slug string, in SendBulkEmailJSONBody) (BulkResult, error) {
	confID, err := s.chair(ctx, slug)
	if err != nil {
		return BulkResult{}, err
	}
	if !in.Audience.Valid() {
		return BulkResult{}, httpx.Validation(map[string]string{"audience": "Choose an audience."})
	}
	sample := bulkSample()
	if in.Audience == ExternalList {
		sample["UnsubscribeURL"] = s.cfg.SiteURL + "/unsubscribe/sample-token"
	}
	if _, err := validateTemplate(MailTemplateInput{Subject: in.Subject, Body: in.Body}, sample); err != nil {
		return BulkResult{}, err
	}
	conf, err := s.confs.ByID(ctx, confID)
	if err != nil {
		return BulkResult{}, err
	}
	country := ""
	if in.Country != nil {
		country = countryKey(*in.Country)
	}
	if country != "" && (in.Audience == ExternalList || in.Audience == PcMembers || in.Audience == PendingReviewers) {
		return BulkResult{}, httpx.Validation(map[string]string{"country": "A country can only narrow an author audience."})
	}
	if in.Audience == ExternalList {
		return s.sendAnnouncement(ctx, conf, in)
	} else if in.Recipients != nil {
		return BulkResult{}, httpx.Validation(map[string]string{"recipients": "Recipients are only used with an external list."})
	}
	list, err := s.audience(ctx, conf, in.Audience, country)
	if err != nil {
		return BulkResult{}, err
	}
	res := BulkResult{Recipients: len(list), Sample: []string{}, Invalid: []string{}}
	for i := 0; i < len(list) && i < bulkSampleSize; i++ {
		res.Sample = append(res.Sample, list[i].Email)
	}
	if in.DryRun || len(list) == 0 {
		return res, nil
	}
	if len(list) > maxBulkRecipients {
		return BulkResult{}, httpx.NewError(http.StatusUnprocessableEntity, "too_many_recipients",
			"A bulk email can go to at most 5000 recipients.")
	}
	confURL := s.cfg.SiteURL + "/conferences/" + url.PathEscape(conf.Slug)
	confNull := uuid.NullUUID{UUID: confID, Valid: true}
	err = pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		for _, r := range list {
			name := r.Name
			if name == "" {
				name = "colleague"
			}
			data := map[string]any{"Name": name, "ConferenceName": conf.Name, "Acronym": conf.Acronym, "ConferenceURL": confURL}
			subject, body, err := renderOverride(in.Subject, in.Body, data)
			if err != nil {
				return httpx.Validation(map[string]string{"body": err.Error()})
			}
			if _, err := s.Enqueue(ctx, tx, Email{ConferenceID: confNull, TemplateKey: "bulk", To: []string{r.Email},
				Subject: oneLine(subject), Body: body}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return BulkResult{}, err
	}
	res.Sent = true
	return res, nil
}

// audience resolves a MailAudience to recipients (see api/notification.yaml).
// A non-empty country (a countryKey) keeps only the listed authors from that country; a submitter
// who is not listed as an author has no country and is then left out.
func (s *Service) audience(ctx context.Context, conf confinfo.Conference, a MailAudience, country string) ([]recipient, error) {
	var set recipientSet
	switch a {
	case PcMembers:
		members, err := s.confs.CommitteeMembers(ctx, conf.ID)
		if err != nil {
			return nil, err
		}
		for _, m := range members {
			if m.IsPC {
				set.add(m.Email, m.FullName())
			}
		}
		return set.list, nil
	case PendingReviewers:
		if s.reviews == nil {
			return nil, errNotWired
		}
		ids, err := s.reviews.PendingReviewerIDs(ctx, conf.ID)
		if err != nil {
			return nil, err
		}
		members, err := s.confs.CommitteeMembers(ctx, conf.ID)
		if err != nil {
			return nil, err
		}
		byID := make(map[uuid.UUID]int, len(members))
		for i, m := range members {
			byID[m.UserID] = i
		}
		for _, id := range ids {
			if i, ok := byID[id]; ok {
				set.add(members[i].Email, members[i].FullName())
			}
		}
		return set.list, nil
	}

	// Decision audiences use the decision as last notified to the authors, never the recorded one:
	// a bulk email must not reveal a decision before the chairs notify it.
	include := func(sub subinfo.Submission) bool {
		if sub.Status == "withdrawn" {
			return false
		}
		switch a {
		case AllAuthors:
			return true
		case AcceptedAuthors, Presenters:
			return sub.NotifiedStatus == "accepted"
		case PresentedAuthors:
			return sub.Presented && sub.NotifiedStatus == "accepted"
		case CameraReadyMissing:
			return sub.Presented && sub.NotifiedStatus == "accepted" && !hasCameraReady(sub)
		case RejectedAuthors:
			return sub.NotifiedStatus == "rejected"
		case UndecidedAuthors:
			return sub.NotifiedStatus == ""
		}
		return false
	}
	subs, err := s.subs.ByConference(ctx, conf.ID)
	if err != nil {
		return nil, err
	}
	var submitters []uuid.UUID
	for _, sub := range subs {
		if include(sub) && a != Presenters {
			submitters = append(submitters, sub.SubmitterID)
		}
	}
	users, err := s.people.UsersByIDs(ctx, submitters)
	if err != nil {
		return nil, err
	}
	for _, sub := range subs {
		if !include(sub) {
			continue
		}
		if a == Presenters {
			for _, au := range sub.Authors {
				if au.IsPresenter && fromCountry(au, country) {
					set.add(au.Email, au.FullName())
				}
			}
			continue
		}
		if u, ok := users[sub.SubmitterID]; ok && country == "" {
			set.add(u.Email, u.FullName())
		}
		for _, au := range sub.Authors {
			if fromCountry(au, country) {
				set.add(au.Email, au.FullName())
			}
		}
	}
	return set.list, nil
}

func fromCountry(a subinfo.Author, country string) bool {
	return country == "" || countryKey(a.Country) == country
}

// countryKey folds the free-text spellings of a country: case, the Turkish dotted i and ü, and
// Turkey/Türkiye.
func countryKey(s string) string {
	k := strings.NewReplacer("\u0307", "", "ü", "u").Replace(strings.ToLower(strings.TrimSpace(s)))
	if k == "turkiye" {
		return "turkey"
	}
	return k
}

// --- email log ---

type MailLogPage struct {
	Items []MailLogItem `json:"items"`
	Total int           `json:"total"`
}

func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// conflictedSubmissions returns the submissions the current chair is conflicted with; emails about
// them (review assignments and reminders name the reviewer) are hidden from that chair's email log.
func (s *Service) conflictedSubmissions(ctx context.Context, confID uuid.UUID) ([]uuid.UUID, error) {
	u := auth.UserFrom(ctx)
	if s.reviews == nil || u == nil {
		return []uuid.UUID{}, nil
	}
	ids, err := s.reviews.ConflictedSubmissionIDs(ctx, confID, u.ID)
	return nonNilIDs(ids), err
}

func (s *Service) ListEmails(ctx context.Context, slug string, p ListConferenceEmailsParams) (MailLogPage, error) {
	confID, err := s.chair(ctx, slug)
	if err != nil {
		return MailLogPage{}, err
	}
	hidden, err := s.conflictedSubmissions(ctx, confID)
	if err != nil {
		return MailLogPage{}, err
	}
	limit, offset := defaultLogPageLimit, 0
	if p.Limit != nil {
		limit = min(max(*p.Limit, 1), 200)
	}
	if p.Offset != nil {
		offset = max(*p.Offset, 0)
	}
	var key, status pgtype.Text
	if p.TemplateKey != nil && *p.TemplateKey != "" {
		key = pgtype.Text{String: *p.TemplateKey, Valid: true}
	}
	if p.Status != nil {
		status = pgtype.Text{String: string(*p.Status), Valid: true}
	}
	search := ""
	if p.Search != nil {
		search = likeEscape(strings.TrimSpace(*p.Search))
	}
	rows, err := s.q.ListConferenceEmails(ctx, db.ListConferenceEmailsParams{
		ConferenceID: confID, TemplateKey: key, Status: status, Search: search, HiddenSubmissionIds: hidden,
		Lim: int32(limit), Off: int32(offset),
	})
	if err != nil {
		return MailLogPage{}, err
	}
	total, err := s.q.CountConferenceEmails(ctx, db.CountConferenceEmailsParams{ConferenceID: confID, TemplateKey: key,
		Status: status, Search: search, HiddenSubmissionIds: hidden})
	if err != nil {
		return MailLogPage{}, err
	}
	out := MailLogPage{Items: make([]MailLogItem, 0, len(rows)), Total: int(total)}
	for _, r := range rows {
		out.Items = append(out.Items, MailLogItem{
			Id: r.ID, TemplateKey: r.TemplateKey, To: nonNil(r.ToAddresses), Subject: r.Subject, Status: MailLogItemStatus(r.Status),
			Error: r.Error, SubmissionId: nullID(r.SubmissionID), CreatedAt: r.CreatedAt, SentAt: r.SentAt,
		})
	}
	return out, nil
}

func (s *Service) GetEmail(ctx context.Context, slug string, id uuid.UUID) (MailLogDetail, error) {
	confID, err := s.chair(ctx, slug)
	if err != nil {
		return MailLogDetail{}, err
	}
	r, err := s.q.GetConferenceEmail(ctx, db.GetConferenceEmailParams{ID: id, ConferenceID: uuid.NullUUID{UUID: confID, Valid: true}})
	if errors.Is(err, pgx.ErrNoRows) {
		return MailLogDetail{}, httpx.ErrNotFound
	}
	if err != nil {
		return MailLogDetail{}, err
	}
	if r.SubmissionID.Valid {
		hidden, err := s.conflictedSubmissions(ctx, confID)
		if err != nil {
			return MailLogDetail{}, err
		}
		if slices.Contains(hidden, r.SubmissionID.UUID) {
			return MailLogDetail{}, httpx.ErrNotFound
		}
	}
	body := r.BodyText
	switch r.TemplateKey {
	case "committee_invitation":
		body = redactInvitationTokens(body)
	case announcementKey:
		// the link would let anyone reading the log unsubscribe the recipient
		body = unsubscribeLink.ReplaceAllString(body, "/unsubscribe/…")
	}
	return MailLogDetail{
		Id: r.ID, TemplateKey: r.TemplateKey, To: nonNil(r.ToAddresses), Cc: nonNil(r.CcAddresses), Subject: r.Subject, Body: body,
		Status: MailLogDetailStatus(r.Status), Error: r.Error, SubmissionId: nullID(r.SubmissionID), CreatedAt: r.CreatedAt,
		SentAt: r.SentAt, AttachmentCount: len(r.AttachmentDocumentIds),
	}, nil
}

// invitationLink matches the accept link of a committee invitation (/invitations/<token>).
var invitationLink = regexp.MustCompile(`/invitations/[^\s/?#"'<>]+`)

// redactInvitationTokens hides invitation tokens: anyone holding the link could accept the
// invitation in the invitee's place, so the email log never shows it.
func redactInvitationTokens(body string) string {
	return invitationLink.ReplaceAllString(body, "/invitations/…")
}

func nullID(id uuid.NullUUID) *uuid.UUID {
	if !id.Valid {
		return nil
	}
	v := id.UUID
	return &v
}

// hasCameraReady: a camera-ready file was uploaded for the paper.
func hasCameraReady(sub subinfo.Submission) bool {
	for _, f := range sub.Files {
		if f.Kind == "camera_ready" {
			return true
		}
	}
	return false
}
