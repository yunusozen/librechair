package submission

import (
	"context"
	"errors"
	"io"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/librechair/librechair/internal/modules/submission/db"
	"github.com/librechair/librechair/internal/platform/authz"
	"github.com/librechair/librechair/internal/platform/httpx"
	"github.com/librechair/librechair/internal/platform/subinfo"
)

var _ subinfo.Directory = (*Service)(nil)

func (s *Service) ByConference(ctx context.Context, conferenceID uuid.UUID) ([]subinfo.Submission, error) {
	subs, err := s.q.ListConferenceSubmissions(ctx, db.ListConferenceSubmissionsParams{ConferenceID: conferenceID})
	if err != nil {
		return nil, err
	}
	return s.toInfo(ctx, subs)
}

func (s *Service) ByID(ctx context.Context, id uuid.UUID) (subinfo.Submission, error) {
	sub, err := s.q.GetSubmission(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return subinfo.Submission{}, httpx.ErrNotFound
	}
	if err != nil {
		return subinfo.Submission{}, err
	}
	out, err := s.toInfo(ctx, []db.Submission{sub})
	if err != nil {
		return subinfo.Submission{}, err
	}
	return out[0], nil
}

func (s *Service) OpenFile(ctx context.Context, submissionID, fileID uuid.UUID) (subinfo.File, io.ReadCloser, error) {
	f, err := s.q.GetFile(ctx, db.GetFileParams{ID: fileID, SubmissionID: submissionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return subinfo.File{}, nil, httpx.ErrNotFound
	}
	if err != nil {
		return subinfo.File{}, nil, err
	}
	body, err := s.store.Open(ctx, f.StorageKey)
	if err != nil {
		return subinfo.File{}, nil, err
	}
	return fileInfo(f), body, nil
}

func fileInfo(f db.SubmissionFile) subinfo.File {
	return subinfo.File{ID: f.ID, Kind: f.Kind, Version: int(f.Version), ContentType: f.ContentType, SizeBytes: f.SizeBytes, UploadedAt: f.UploadedAt}
}

func (s *Service) toInfo(ctx context.Context, subs []db.Submission) ([]subinfo.Submission, error) {
	ids := make([]uuid.UUID, len(subs))
	for i, sub := range subs {
		ids[i] = sub.ID
	}
	authors, err := s.q.ListAuthors(ctx, ids)
	if err != nil {
		return nil, err
	}
	files, err := s.q.ListFilesForSubmissions(ctx, ids)
	if err != nil {
		return nil, err
	}
	topics, err := s.q.ListTopicsForSubmissions(ctx, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[uuid.UUID]*subinfo.Submission, len(subs))
	out := make([]subinfo.Submission, len(subs))
	for i, sub := range subs {
		out[i] = subinfo.Submission{ID: sub.ID, ConferenceID: sub.ConferenceID, Number: int(sub.Number), Title: sub.Title,
			Abstract: sub.Abstract, Keywords: nonNil(sub.Keywords), TrackID: sub.TrackID, Status: sub.Status, SubmitterID: sub.SubmitterID,
			DecisionNote: sub.DecisionNote, Presented: sub.Presented, CreatedAt: sub.CreatedAt,
			NotifiedStatus: sub.NotifiedStatus.String, NotifiedNote: sub.NotifiedNote, DecisionNotifiedAt: sub.DecisionNotifiedAt,
			TopicIDs: []uuid.UUID{}, Authors: []subinfo.Author{}, Files: []subinfo.File{}}
		byID[sub.ID] = &out[i]
	}
	for _, a := range authors {
		if p := byID[a.SubmissionID]; p != nil {
			p.Authors = append(p.Authors, subinfo.Author{ID: a.ID, UserID: a.UserID, FirstName: a.FirstName, LastName: a.LastName,
				Email: a.Email, Affiliation: a.Affiliation, Country: a.Country, IsCorresponding: a.IsCorresponding, IsPresenter: a.IsPresenter})
		}
	}
	for _, f := range files {
		if p := byID[f.SubmissionID]; p != nil {
			p.Files = append(p.Files, fileInfo(f))
		}
	}
	for _, t := range topics {
		if p := byID[t.SubmissionID]; p != nil {
			p.TopicIDs = append(p.TopicIDs, t.TopicID)
		}
	}
	return out, nil
}

// ConferenceDirectory returns registered users linked to this conference through its committee or submissions.
func (s *Service) ConferenceDirectory(ctx context.Context, slug string) ([]SubDirectoryPerson, error) {
	_, roles, err := authz.RequireChair(ctx, s.roles, slug)
	if err != nil {
		return nil, err
	}
	members, err := s.confs.CommitteeMembers(ctx, roles.ConferenceID)
	if err != nil {
		return nil, err
	}
	subs, err := s.ByConference(ctx, roles.ConferenceID)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(members)+len(subs))
	rolesByID := map[uuid.UUID]map[SubDirectoryPersonRoles]bool{}
	add := func(id uuid.UUID, role SubDirectoryPersonRoles) {
		if _, ok := rolesByID[id]; !ok {
			rolesByID[id] = map[SubDirectoryPersonRoles]bool{}
			ids = append(ids, id)
		}
		rolesByID[id][role] = true
	}
	for _, m := range members {
		if m.IsChair {
			add(m.UserID, Chair)
		}
		if m.IsPC {
			add(m.UserID, Reviewer)
		}
	}
	emailCache := map[string]uuid.UUID{}
	for _, sub := range subs {
		add(sub.SubmitterID, Submitter)
		for _, a := range sub.Authors {
			if a.UserID.Valid {
				add(a.UserID.UUID, Author)
				continue
			}
			email := strings.ToLower(strings.TrimSpace(a.Email))
			id, seen := emailCache[email]
			if !seen {
				user, e := s.people.UserByEmail(ctx, email)
				if e != nil && !errors.Is(e, httpx.ErrNotFound) {
					return nil, e
				}
				if e == nil {
					id = user.ID
				}
				emailCache[email] = id
			}
			if id != uuid.Nil {
				add(id, Author)
			}
		}
	}
	people, err := s.people.UsersByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]SubDirectoryPerson, 0, len(people))
	for id, u := range people {
		person := SubDirectoryPerson{Id: id, Email: u.Email, FirstName: u.FirstName, LastName: u.LastName, Title: u.Title, Affiliation: u.Affiliation, Roles: []SubDirectoryPersonRoles{}}
		for _, role := range []SubDirectoryPersonRoles{Chair, Reviewer, Submitter, Author} {
			if rolesByID[id][role] {
				person.Roles = append(person.Roles, role)
			}
		}
		out = append(out, person)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].LastName+" "+out[i].FirstName+" "+out[i].Email), strings.ToLower(out[j].LastName+" "+out[j].FirstName+" "+out[j].Email)
		return a < b
	})
	return out, nil
}
