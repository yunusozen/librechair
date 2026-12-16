package submission

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/librechair/librechair/internal/modules/submission/db"
	"github.com/librechair/librechair/internal/platform/confinfo"
	pdb "github.com/librechair/librechair/internal/platform/db"
	"github.com/librechair/librechair/internal/platform/events"
	"github.com/librechair/librechair/internal/platform/httpx"
	"github.com/librechair/librechair/internal/platform/storage"
)

const (
	ctPDF = "application/pdf"
	ctZIP = "application/zip"
)

var (
	magicPDF = []byte("%PDF-")
	magicZIP = []byte("PK\x03\x04")
)

// ErrFileTooLarge builds the 413 error for conference c.
func errFileTooLarge(c confinfo.Conference) *httpx.Error {
	return httpx.NewError(http.StatusRequestEntityTooLarge, "file_too_large",
		fmt.Sprintf("The file is too large. The maximum size for %s is %d MB.", c.Acronym, maxUploadMB(c)))
}

// checkedFile is an upload that passed the type checks.
type checkedFile struct {
	name        string // sanitized original name
	ext         string // pdf | zip
	contentType string
	body        io.Reader
	limit       int64
	conf        confinfo.Conference
}

// checkFile validates name, size and magic bytes of up for kind. field is the form field name used
// in validation errors ("paper" on create, "file" on upload).
func checkFile(up *Upload, kind string, c confinfo.Conference, f string) (checkedFile, error) {
	limit := int64(maxUploadMB(c)) * bytesPerMB
	if up.Size > limit {
		return checkedFile{}, errFileTooLarge(c)
	}
	invalid := func(msg string) (checkedFile, error) {
		return checkedFile{}, httpx.Validation(map[string]string{f: msg})
	}
	br := bufio.NewReader(up.Body)
	head, _ := br.Peek(len(magicPDF))
	if len(head) == 0 {
		return invalid("The file is empty.")
	}
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(up.Name), "."))
	out := checkedFile{name: cleanName(up.Name, kind), body: br, limit: limit, conf: c}
	switch {
	case ext == "pdf" && bytes.HasPrefix(head, magicPDF):
		out.ext, out.contentType = "pdf", ctPDF
	case kind == kindSupplementary && ext == "zip" && bytes.HasPrefix(head, magicZIP):
		out.ext, out.contentType = "zip", ctZIP
	case kind == kindSupplementary:
		return invalid("Supplementary material must be a PDF or ZIP file.")
	default:
		return invalid("Please upload a PDF file.")
	}
	return out, nil
}

// cleanName keeps the base name of a browser-supplied file name, without control characters.
func cleanName(name, kind string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, strings.TrimSpace(name))
	if name == "" || name == "." || name == "/" {
		name = kind
	}
	if r := []rune(name); len(r) > 200 {
		name = string(r[len(r)-200:])
	}
	return name
}

type storedFile struct{ key string }

// discard deletes a stored file whose database transaction failed.
func (s *Service) discard(f *storedFile) {
	if f == nil {
		return
	}
	if err := s.store.Delete(context.Background(), f.key); err != nil {
		slog.Error("submission: delete orphaned file", "key", f.key, "err", err)
	}
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// storeFile writes file to storage and records the next version of kind. It must run inside the
// transaction that locked the submission (or created it); *stored is set so the caller can delete
// the file if the transaction fails.
func (s *Service) storeFile(ctx context.Context, q *db.Queries, sub db.Submission, kind string, file checkedFile, userID uuid.UUID, stored **storedFile) (db.SubmissionFile, error) {
	version, err := q.NextFileVersion(ctx, db.NextFileVersionParams{SubmissionID: sub.ID, Kind: kind})
	if err != nil {
		return db.SubmissionFile{}, err
	}
	key := fmt.Sprintf("conferences/%s/submissions/%s/%s-v%d-%s.%s", sub.ConferenceID, sub.ID, kind, version, randomHex(8), file.ext)
	*stored = &storedFile{key: key}
	h := sha256.New()
	n, err := s.store.Put(ctx, key, io.TeeReader(io.LimitReader(file.body, file.limit+1), h))
	if err != nil {
		return db.SubmissionFile{}, err
	}
	if n > file.limit {
		return db.SubmissionFile{}, errFileTooLarge(file.conf)
	}
	return q.CreateFile(ctx, db.CreateFileParams{
		SubmissionID: sub.ID, Kind: kind, StorageKey: key, OriginalName: file.name, ContentType: file.contentType,
		SizeBytes: n, Sha256: hex.EncodeToString(h.Sum(nil)), Version: int16(version),
		UploadedBy: uuid.NullUUID{UUID: userID, Valid: true},
	})
}

// ---------- upload a new version ----------

// UploadLimit checks that the caller is an author of id and returns the request body limit.
func (s *Service) UploadLimit(ctx context.Context, id uuid.UUID) (int64, error) {
	l, err := s.load(ctx, id)
	if err != nil {
		return 0, err
	}
	if err := l.requireAuthor(); err != nil {
		return 0, err
	}
	return maxBodyBytes(l.conf), nil
}

// checkUpload applies the phase rules for uploading kind to l.
func (s *Service) checkUpload(l loaded, kind string) error {
	switch kind {
	case kindPaper, kindSupplementary:
		if err := s.checkEditable(l); err != nil {
			return err
		}
		if kind == kindSupplementary && !l.conf.AllowSupplementary {
			return errNoSupplementary
		}
	case kindCameraReady:
		if !notifiedAccepted(l.sub) { // the authors must have been told (no hint before notification)
			return errNotAccepted
		}
		if !l.conf.CameraReadyOpen(s.now()) {
			return errCameraReadyClosed
		}
		if !cameraReadyAllowed(l.sub) {
			return errNotPresented
		}
	default:
		return httpx.Validation(map[string]string{"kind": "Choose paper, supplementary or camera_ready."})
	}
	return nil
}

func (s *Service) Upload(ctx context.Context, id uuid.UUID, kind string, up *Upload) (SubFile, error) {
	l, err := s.load(ctx, id)
	if err != nil {
		return SubFile{}, err
	}
	if err := l.requireAuthor(); err != nil {
		return SubFile{}, err
	}
	if err := s.checkUpload(l, kind); err != nil {
		return SubFile{}, err
	}
	if up == nil {
		return SubFile{}, httpx.Validation(map[string]string{"file": "Please choose a file."})
	}
	file, err := checkFile(up, kind, l.conf, "file")
	if err != nil {
		return SubFile{}, err
	}
	var stored *storedFile
	var created db.SubmissionFile
	err = pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		sub, err := q.GetSubmissionForUpdate(ctx, id)
		if err != nil {
			return err
		}
		l.sub = sub // re-check under the row lock (a concurrent withdraw or decision)
		if err := s.checkUpload(l, kind); err != nil {
			return err
		}
		if created, err = s.storeFile(ctx, q, sub, kind, file, l.v.user.ID, &stored); err != nil {
			return err
		}
		if err := q.TouchSubmission(ctx, id); err != nil {
			return err
		}
		recipients := []string{}
		if kind == kindCameraReady {
			if recipients, err = s.storedRecipients(ctx, q, sub); err != nil {
				return err
			}
		}
		return s.bus.Publish(ctx, tx, events.PaperUploaded{
			SubmissionID: id, ConferenceID: l.conf.ID, FileID: created.ID, Kind: kind, Version: int(created.Version),
			Acronym: l.conf.Acronym, Number: int(sub.Number), Title: sub.Title, Recipients: recipients,
		})
	})
	if err != nil {
		s.discard(stored)
		return SubFile{}, err
	}
	return toFile(created), nil
}

// ---------- download ----------

// Download is an open file ready to stream; the caller closes Body.
type Download struct {
	Filename    string
	ContentType string
	Size        int64
	Body        io.ReadCloser
}

func (s *Service) Open(ctx context.Context, subID, fileID uuid.UUID) (Download, error) {
	l, err := s.load(ctx, subID)
	if err != nil {
		return Download{}, err
	}
	f, err := s.q.GetFile(ctx, db.GetFileParams{ID: fileID, SubmissionID: subID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Download{}, httpx.ErrNotFound
	}
	if err != nil {
		return Download{}, err
	}
	body, err := s.store.Open(ctx, f.StorageKey)
	if errors.Is(err, storage.ErrNotFound) {
		slog.ErrorContext(ctx, "submission: stored file missing", "key", f.StorageKey, "file", f.ID)
		return Download{}, httpx.ErrNotFound
	}
	if err != nil {
		return Download{}, err
	}
	return Download{Filename: downloadName(l.conf.Acronym, f, l.sub.Number), ContentType: f.ContentType, Size: f.SizeBytes, Body: body}, nil
}

// downloadName builds e.g. ICAE2027_paper_12_v2.pdf.
func downloadName(acronym string, f db.SubmissionFile, number int32) string {
	acr := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-':
			return r
		case r == ' ' || r == '\t':
			return -1
		default:
			return '-'
		}
	}, acronym)
	if acr == "" {
		acr = "submission"
	}
	ext := strings.TrimPrefix(filepath.Ext(f.StorageKey), ".")
	if ext == "" {
		ext = "pdf"
	}
	return acr + "_" + f.Kind + "_" + strconv.Itoa(int(number)) + "_v" + strconv.Itoa(int(f.Version)) + "." + ext
}
