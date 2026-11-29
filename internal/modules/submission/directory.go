package submission

import (
	"context"
	"errors"
	"io"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/librechair/librechair/internal/modules/submission/db"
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
