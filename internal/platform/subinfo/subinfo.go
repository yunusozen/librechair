// Package subinfo is the read-only view of submissions that other modules (review, ai, document)
// need. Implemented by the submission module. No authorization is applied: callers must check access.
package subinfo

import (
	"context"
	"io"
	"time"

	"github.com/google/uuid"
)

type Submission struct {
	ID           uuid.UUID
	ConferenceID uuid.UUID
	Number       int
	Title        string
	Abstract     string
	Keywords     []string
	TrackID      uuid.NullUUID
	TopicIDs     []uuid.UUID
	Status       string // RECORDED status (chairs' view): submitted | accepted | rejected | withdrawn
	SubmitterID  uuid.UUID
	DecisionNote string // recorded note (chairs' view)
	// Decision as last notified to the authors: "" (never notified) | accepted | rejected.
	// Anything shown to authors, or derived for them (letters, bulk audiences), must use this.
	NotifiedStatus     string
	NotifiedNote       string
	DecisionNotifiedAt *time.Time
	Presented          bool
	Authors            []Author
	Files              []File // newest version first within each kind (paper, supplementary, camera_ready)
	CreatedAt          time.Time
}

type Author struct {
	ID              uuid.UUID
	UserID          uuid.NullUUID
	FirstName       string
	LastName        string
	Email           string
	Affiliation     string
	Country         string
	IsCorresponding bool
	IsPresenter     bool
}

func (a Author) FullName() string { return a.FirstName + " " + a.LastName }

type File struct {
	ID          uuid.UUID
	Kind        string // paper | supplementary | camera_ready
	Version     int
	ContentType string
	SizeBytes   int64
	UploadedAt  time.Time
}

// CurrentPaper returns the newest "paper" file, if any.
func (s Submission) CurrentPaper() (File, bool) {
	for _, f := range s.Files {
		if f.Kind == "paper" {
			return f, true
		}
	}
	return File{}, false
}

type Directory interface {
	// ByConference returns all submissions of a conference (including withdrawn), ordered by number.
	ByConference(ctx context.Context, conferenceID uuid.UUID) ([]Submission, error)
	// ByID returns httpx.ErrNotFound when missing.
	ByID(ctx context.Context, id uuid.UUID) (Submission, error)
	// OpenFile streams a file of the submission (httpx.ErrNotFound if it doesn't belong to it).
	OpenFile(ctx context.Context, submissionID, fileID uuid.UUID) (File, io.ReadCloser, error)
}
