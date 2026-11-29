package review

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/librechair/librechair/internal/modules/review/db"
	"github.com/librechair/librechair/internal/platform/auth"
	"github.com/librechair/librechair/internal/platform/httpx"
)

type discussion struct {
	user    *auth.User
	isChair bool
	labels  map[uuid.UUID]string // non-declined reviewers of the paper -> "Reviewer N"
	names   func(ids []uuid.UUID) (map[uuid.UUID]string, error)
}

// discussionAccess: chairs, and reviewers assigned to the paper whose review is submitted. Users
// with a conflict of interest (author or stored) never get access.
func (s *Service) discussionAccess(ctx context.Context, slug string, subID uuid.UUID) (discussion, uuid.UUID, error) {
	ca, err := s.access(ctx, slug, false)
	if err != nil {
		return discussion{}, uuid.Nil, err
	}
	sub, err := s.submissionIn(ctx, ca.conf, subID)
	if err != nil {
		return discussion{}, uuid.Nil, err
	}
	if sub.Status == subWithdrawn && !ca.roles.IsChair {
		return discussion{}, uuid.Nil, httpx.ErrNotFound
	}
	d, err := s.paperData(ctx, s.q, ca.conf, sub)
	if err != nil {
		return discussion{}, uuid.Nil, err
	}
	me := ca.user
	if _, ok := conflictOf(sub, me.ID, me.Email, d.conflicts[sub.ID]); ok {
		return discussion{}, uuid.Nil, errChairConflict
	}
	as := d.assignments[sub.ID]
	if !ca.roles.IsChair {
		allowed := false
		for _, a := range as {
			if a.ReviewerID == me.ID && a.Status != stDeclined && d.submitted(a) {
				allowed = true
			}
		}
		if !allowed {
			return discussion{}, uuid.Nil, httpx.ErrForbidden
		}
	}
	labels := reviewerLabels(as)
	for _, a := range as {
		if a.Status == stDeclined {
			delete(labels, a.ReviewerID)
		}
	}
	return discussion{user: me, isChair: ca.roles.IsChair, labels: labels,
		names: func(ids []uuid.UUID) (map[uuid.UUID]string, error) { return s.names(ctx, ids, ca.members) }}, sub.ID, nil
}

// label: chairs see real names; reviewers see "Reviewer N" for assigned reviewers and "Chair" otherwise.
func (d discussion) label(authorID uuid.UUID, names map[uuid.UUID]string) string {
	if d.isChair {
		return names[authorID]
	}
	if l, ok := d.labels[authorID]; ok {
		return l
	}
	return "Chair"
}

func (d discussion) toComments(cs []db.DiscussionComment) ([]RevComment, error) {
	var names map[uuid.UUID]string
	if d.isChair {
		ids := make([]uuid.UUID, 0, len(cs))
		for _, c := range cs {
			ids = append(ids, c.AuthorID)
		}
		var err error
		if names, err = d.names(ids); err != nil {
			return nil, err
		}
	}
	out := make([]RevComment, 0, len(cs))
	for _, c := range cs {
		out = append(out, RevComment{Id: c.ID, AuthorLabel: d.label(c.AuthorID, names), IsMine: c.AuthorID == d.user.ID, Body: c.Body, CreatedAt: c.CreatedAt})
	}
	return out, nil
}

func (s *Service) ListDiscussion(ctx context.Context, slug string, subID uuid.UUID) ([]RevComment, error) {
	d, id, err := s.discussionAccess(ctx, slug, subID)
	if err != nil {
		return nil, err
	}
	cs, err := s.q.ListComments(ctx, id)
	if err != nil {
		return nil, err
	}
	return d.toComments(cs)
}

func (s *Service) PostComment(ctx context.Context, slug string, subID uuid.UUID, body string) (RevComment, error) {
	d, id, err := s.discussionAccess(ctx, slug, subID)
	if err != nil {
		return RevComment{}, err
	}
	body = strings.TrimSpace(body)
	switch {
	case body == "":
		return RevComment{}, httpx.Validation(map[string]string{"body": "Please write a comment."})
	case runes(body) > maxCommentLen:
		return RevComment{}, httpx.Validation(map[string]string{"body": "The comment can be at most 10000 characters."})
	}
	c, err := s.q.CreateComment(ctx, db.CreateCommentParams{SubmissionID: id, AuthorID: d.user.ID, Body: body, CreatedAt: s.now()})
	if err != nil {
		return RevComment{}, err
	}
	out, err := d.toComments([]db.DiscussionComment{c})
	if err != nil {
		return RevComment{}, err
	}
	return out[0], nil
}
