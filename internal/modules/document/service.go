// Package document renders acceptance letters, participation and program committee certificates and conference statements to PDF from
// per-conference HTML templates, stores them privately and serves them by unguessable public token.
package document

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/librechair/librechair/internal/modules/document/db"
	"github.com/librechair/librechair/internal/modules/identity"
	"github.com/librechair/librechair/internal/modules/notification"
	"github.com/librechair/librechair/internal/platform/authz"
	"github.com/librechair/librechair/internal/platform/config"
	"github.com/librechair/librechair/internal/platform/confinfo"
	"github.com/librechair/librechair/internal/platform/httpx"
	"github.com/librechair/librechair/internal/platform/pdf"
	"github.com/librechair/librechair/internal/platform/storage"
	"github.com/librechair/librechair/internal/platform/subinfo"
)

const (
	maxHTMLLen    = 200_000
	MaxAssetBytes = 5 << 20
	// maxPerCall bounds the documents rendered synchronously by one issue request.
	maxPerCall = 300
)

// People resolves user accounts (submitter emails). Implemented by identity.
type People interface {
	UsersByIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.PublicUser, error)
}

// Notifier renders and queues emails. Implemented by the notification service.
type Notifier interface {
	ComposeEmail(ctx context.Context, name string, conferenceID, submissionID uuid.NullUUID, to []string,
		data map[string]any, documentIDs []uuid.UUID) (notification.Email, bool, error)
	Enqueue(ctx context.Context, tx pgx.Tx, e notification.Email) (uuid.UUID, error)
}

type Service struct {
	pool     *pgxpool.Pool
	q        *db.Queries
	store    storage.Storage
	renderer pdf.Renderer
	confs    confinfo.Directory
	resolver authz.Resolver
	subs     subinfo.Directory
	people   People
	notifier Notifier
	cfg      config.Config
	now      func() time.Time
}

func NewService(pool *pgxpool.Pool, store storage.Storage, renderer pdf.Renderer, confs confinfo.Directory, resolver authz.Resolver,
	subs subinfo.Directory, people People, notifier Notifier, cfg config.Config) *Service {
	return &Service{pool: pool, q: db.New(pool), store: store, renderer: renderer, confs: confs, resolver: resolver,
		subs: subs, people: people, notifier: notifier, cfg: cfg, now: time.Now}
}

// SetClock replaces the clock (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

var errPDFUnavailable = httpx.NewError(http.StatusServiceUnavailable, "pdf_unavailable",
	"PDF generation is not available on this server. Ask the administrator to configure Gotenberg (GOTENBERG_URL) or install Google Chrome/Chromium.")

func validation(fields map[string]string) error { return httpx.Validation(fields) }

func (s *Service) chair(ctx context.Context, slug string) (confinfo.Conference, error) {
	_, roles, err := authz.RequireChair(ctx, s.resolver, slug)
	if err != nil {
		return confinfo.Conference{}, err
	}
	return s.confs.ByID(ctx, roles.ConferenceID)
}

// chairOf checks the chair role in the conference with id.
func (s *Service) chairOf(ctx context.Context, conferenceID uuid.UUID) (confinfo.Conference, error) {
	c, err := s.confs.ByID(ctx, conferenceID)
	if err != nil {
		return confinfo.Conference{}, err
	}
	if _, _, err := authz.RequireChair(ctx, s.resolver, c.Slug); err != nil {
		return confinfo.Conference{}, err
	}
	return c, nil
}

func validKind(k DocKind) error {
	if !k.Valid() {
		return httpx.ErrNotFound
	}
	return nil
}

// --- templates ---

func (s *Service) templateRow(ctx context.Context, confID uuid.UUID, kind DocKind) (*db.DocumentTemplate, error) {
	row, err := s.q.GetTemplate(ctx, db.GetTemplateParams{ConferenceID: confID, Kind: string(kind)})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func toDocTemplate(kind DocKind, row *db.DocumentTemplate) DocTemplate {
	b := builtins[kind]
	t := DocTemplate{Kind: kind, Html: b.HTML, Css: b.CSS, Landscape: b.Landscape, IsDefault: true, Placeholders: placeholders}
	if row != nil {
		t.SignerName, t.SignerTitle = row.SignerName, row.SignerTitle
		t.HasBackground, t.HasSignature = row.BackgroundStorageKey != "", row.SignatureStorageKey != ""
		ts := row.UpdatedAt
		t.UpdatedAt = &ts
		if row.Html != "" {
			t.Html, t.Css, t.Landscape, t.IsDefault = row.Html, row.Css, row.Landscape, false
		}
	}
	return t
}

func (s *Service) ListTemplates(ctx context.Context, slug string) ([]DocTemplate, error) {
	c, err := s.chair(ctx, slug)
	if err != nil {
		return nil, err
	}
	out := make([]DocTemplate, 0, 4)
	for _, k := range []DocKind{AcceptanceLetter, Certificate, CommitteeCertificate, ConferenceStatement} {
		row, err := s.templateRow(ctx, c.ID, k)
		if err != nil {
			return nil, err
		}
		out = append(out, toDocTemplate(k, row))
	}
	return out, nil
}

func (s *Service) SaveTemplate(ctx context.Context, slug string, kind DocKind, in DocTemplateInput) (DocTemplate, error) {
	if err := validKind(kind); err != nil {
		return DocTemplate{}, err
	}
	c, err := s.chair(ctx, slug)
	if err != nil {
		return DocTemplate{}, err
	}
	if err := s.validateHTML(kind, in); err != nil {
		return DocTemplate{}, err
	}
	row, err := s.q.SaveTemplate(ctx, db.SaveTemplateParams{ConferenceID: c.ID, Kind: string(kind), Html: in.Html, Css: in.Css,
		Landscape: in.Landscape, SignerName: in.SignerName, SignerTitle: in.SignerTitle})
	if err != nil {
		return DocTemplate{}, err
	}
	return toDocTemplate(kind, &row), nil
}

func (s *Service) ResetTemplate(ctx context.Context, slug string, kind DocKind) error {
	if err := validKind(kind); err != nil {
		return err
	}
	c, err := s.chair(ctx, slug)
	if err != nil {
		return err
	}
	return s.q.ResetTemplate(ctx, db.ResetTemplateParams{ConferenceID: c.ID, Kind: string(kind), Landscape: builtins[kind].Landscape})
}

// loadTemplate returns the effective template with its images as data URIs.
func (s *Service) loadTemplate(ctx context.Context, confID uuid.UUID, kind DocKind) (tmpl, error) {
	row, err := s.templateRow(ctx, confID, kind)
	if err != nil {
		return tmpl{}, err
	}
	dt := toDocTemplate(kind, row)
	t := tmpl{Kind: kind, HTML: dt.Html, CSS: dt.Css, Landscape: dt.Landscape, SignerName: dt.SignerName, SignerTitle: dt.SignerTitle}
	if row != nil {
		if t.BackgroundURL, err = s.assetURI(ctx, row.BackgroundStorageKey); err != nil {
			return tmpl{}, err
		}
		if t.SignatureURL, err = s.assetURI(ctx, row.SignatureStorageKey); err != nil {
			return tmpl{}, err
		}
	}
	return t, nil
}

func (s *Service) PreviewTemplate(ctx context.Context, slug string, kind DocKind, in DocTemplateInput) ([]byte, error) {
	if err := validKind(kind); err != nil {
		return nil, err
	}
	c, err := s.chair(ctx, slug)
	if err != nil {
		return nil, err
	}
	if err := s.validateHTML(kind, in); err != nil {
		return nil, err
	}
	saved, err := s.loadTemplate(ctx, c.ID, kind)
	if err != nil {
		return nil, err
	}
	t := tmpl{Kind: kind, HTML: in.Html, CSS: in.Css, Landscape: in.Landscape, SignerName: in.SignerName, SignerTitle: in.SignerTitle,
		BackgroundURL: saved.BackgroundURL, SignatureURL: saved.SignatureURL}
	data := s.sampleData(kind)
	if kind == ConferenceStatement {
		// The statement names no person, so its preview is the real draft, with the current figures.
		if data, err = s.statementData(ctx, c, uuid.New()); err != nil {
			return nil, err
		}
	}
	out, err := s.renderPDF(ctx, t, data)
	if isUnavailable(err) {
		return nil, errPDFUnavailable
	}
	return out, err
}

// CopyTemplates copies the template text and signer of a conference (cloning); images are not copied.
func (s *Service) CopyTemplates(ctx context.Context, sourceID, newID uuid.UUID) error {
	return s.q.CopyTemplates(ctx, db.CopyTemplatesParams{NewConferenceID: newID, SourceConferenceID: sourceID})
}

// --- assets ---

// imageType returns the content type of a PNG or JPEG by its magic bytes, or "".
func imageType(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case bytes.HasPrefix(b, []byte("\xff\xd8\xff")):
		return "image/jpeg"
	}
	return ""
}

func (s *Service) assetURI(ctx context.Context, key string) (tmplURL, error) {
	if key == "" {
		return "", nil
	}
	b, err := s.readAll(ctx, key)
	if errors.Is(err, storage.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	ct := imageType(b)
	if ct == "" {
		return "", nil
	}
	return dataURI(ct, b), nil
}

func (s *Service) readAll(ctx context.Context, key string) ([]byte, error) {
	rc, err := s.store.Open(ctx, key)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

func assetKey(row *db.DocumentTemplate, asset Asset) string {
	if row == nil {
		return ""
	}
	if asset == Background {
		return row.BackgroundStorageKey
	}
	return row.SignatureStorageKey
}

func (s *Service) setAssetKey(ctx context.Context, q *db.Queries, confID uuid.UUID, kind DocKind, asset Asset, key string) error {
	if asset == Background {
		return q.SetBackgroundKey(ctx, db.SetBackgroundKeyParams{ConferenceID: confID, Kind: string(kind), BackgroundStorageKey: key})
	}
	return q.SetSignatureKey(ctx, db.SetSignatureKeyParams{ConferenceID: confID, Kind: string(kind), SignatureStorageKey: key})
}

func validAsset(kind DocKind, asset Asset) error {
	if !kind.Valid() || !asset.Valid() {
		return httpx.ErrNotFound
	}
	return nil
}

// UploadAsset stores a PNG/JPEG image for the template (creating the template row from the default if needed).
func (s *Service) UploadAsset(ctx context.Context, slug string, kind DocKind, asset Asset, data []byte) error {
	if err := validAsset(kind, asset); err != nil {
		return err
	}
	c, err := s.chair(ctx, slug)
	if err != nil {
		return err
	}
	if len(data) > MaxAssetBytes {
		return errAssetTooLarge
	}
	ct := imageType(data)
	if ct == "" {
		return validation(map[string]string{"file": "Upload a PNG or JPEG image."})
	}
	ext := ".png"
	if ct == "image/jpeg" {
		ext = ".jpg"
	}
	key := "document-assets/" + c.ID.String() + "/" + string(kind) + "-" + string(asset) + "-" + uuid.NewString() + ext
	if _, err := s.store.Put(ctx, key, bytes.NewReader(data)); err != nil {
		return err
	}
	if err := s.q.EnsureTemplate(ctx, db.EnsureTemplateParams{ConferenceID: c.ID, Kind: string(kind), Landscape: builtins[kind].Landscape}); err != nil {
		_ = s.store.Delete(ctx, key)
		return err
	}
	row, err := s.templateRow(ctx, c.ID, kind)
	if err != nil {
		_ = s.store.Delete(ctx, key)
		return err
	}
	if err := s.setAssetKey(ctx, s.q, c.ID, kind, asset, key); err != nil {
		_ = s.store.Delete(ctx, key)
		return err
	}
	if old := assetKey(row, asset); old != "" {
		_ = s.store.Delete(ctx, old)
	}
	return nil
}

var errAssetTooLarge = httpx.NewError(http.StatusRequestEntityTooLarge, "file_too_large", "The image is too large. The maximum size is 5 MB.")

func (s *Service) GetAsset(ctx context.Context, slug string, kind DocKind, asset Asset) ([]byte, string, error) {
	if err := validAsset(kind, asset); err != nil {
		return nil, "", err
	}
	c, err := s.chair(ctx, slug)
	if err != nil {
		return nil, "", err
	}
	row, err := s.templateRow(ctx, c.ID, kind)
	if err != nil {
		return nil, "", err
	}
	key := assetKey(row, asset)
	if key == "" {
		return nil, "", httpx.ErrNotFound
	}
	b, err := s.readAll(ctx, key)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, "", httpx.ErrNotFound
	}
	if err != nil {
		return nil, "", err
	}
	return b, imageType(b), nil
}

func (s *Service) DeleteAsset(ctx context.Context, slug string, kind DocKind, asset Asset) error {
	if err := validAsset(kind, asset); err != nil {
		return err
	}
	c, err := s.chair(ctx, slug)
	if err != nil {
		return err
	}
	row, err := s.templateRow(ctx, c.ID, kind)
	if err != nil || row == nil {
		return err
	}
	key := assetKey(row, asset)
	if key == "" {
		return nil
	}
	if err := s.setAssetKey(ctx, s.q, c.ID, kind, asset, ""); err != nil {
		return err
	}
	return s.store.Delete(ctx, key)
}
