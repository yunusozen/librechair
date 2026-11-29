// Package confinfo is the read-only view of a conference that other modules need
// (deadlines, phase, upload limits, tracks, topics). Implemented by the conference module.
package confinfo

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type Conference struct {
	ID                    uuid.UUID
	Slug                  string
	Name                  string
	Acronym               string
	Status                string // draft | open | review | decisions | camera_ready | finished | archived
	Timezone              string
	SubmissionDeadline    *time.Time
	ReviewDeadline        *time.Time
	CameraReadyDeadline   *time.Time
	BlindReview           string // single | double
	ReviewersPerPaper     int
	MaxUploadMB           int
	AllowSupplementary    bool
	AuthorsSeeReviews     bool
	PCSeeOtherReviews     bool
	BiddingOpen           bool
	ReminderDaysBefore    int
	AIEnabled             bool
	AIInstructions        string
	ContactEmail          string
	Location              string
	StartDate             *time.Time // date only (UTC midnight); nil when not set
	EndDate               *time.Time
	CertificateRecipients string // presenters | all
	Tracks                []Item
	Topics                []Item
}

type Item struct {
	ID   uuid.UUID
	Name string
}

// SubmissionOpen reports whether new submissions and paper updates are accepted now.
func (c Conference) SubmissionOpen(now time.Time) bool {
	return c.Status == "open" && (c.SubmissionDeadline == nil || !now.After(*c.SubmissionDeadline))
}

// CameraReadyOpen reports whether accepted papers may upload their final version.
func (c Conference) CameraReadyOpen(now time.Time) bool {
	return (c.Status == "decisions" || c.Status == "camera_ready") &&
		(c.CameraReadyDeadline == nil || !now.After(*c.CameraReadyDeadline))
}

func (c Conference) HasTrack(id uuid.UUID) bool { return has(c.Tracks, id) }
func (c Conference) HasTopic(id uuid.UUID) bool { return has(c.Topics, id) }

func has(items []Item, id uuid.UUID) bool {
	for _, it := range items {
		if it.ID == id {
			return true
		}
	}
	return false
}

// Directory loads conferences. Not-found returns httpx.ErrNotFound. No authorization is applied:
// callers combine it with authz.Resolver.
type Directory interface {
	BySlug(ctx context.Context, slug string) (Conference, error)
	ByID(ctx context.Context, id uuid.UUID) (Conference, error)
	ChairEmails(ctx context.Context, id uuid.UUID) ([]string, error)
	// CommitteeMembers lists chairs and PC members with their expertise topics.
	CommitteeMembers(ctx context.Context, id uuid.UUID) ([]Member, error)
}

// Member of a conference's program committee.
type Member struct {
	UserID      uuid.UUID
	FirstName   string
	LastName    string
	Title       string
	Email       string
	Affiliation string
	IsChair     bool
	IsPC        bool // has the PC (reviewer) role
	MaxReviews  *int // nil = no limit
	TopicIDs    []uuid.UUID
}

func (m Member) FullName() string { return m.FirstName + " " + m.LastName }
